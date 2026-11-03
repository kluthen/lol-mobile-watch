// Package riot is a small Riot Games API client (account-v1, summoner-v4, spectator-v5)
// with an in-memory TTL cache to stay well under the development key rate limits.
package riot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Platforms maps each LoL platform to its regional routing value (account-v1).
var Platforms = map[string]string{
	"euw1": "europe", "eun1": "europe", "tr1": "europe", "ru": "europe", "me1": "europe",
	"na1": "americas", "br1": "americas", "la1": "americas", "la2": "americas",
	"kr": "asia", "jp1": "asia",
	"oc1": "sea", "sg2": "sea", "tw2": "sea", "vn2": "sea",
}

// accountRegion: account-v1 is served by americas/asia/europe only (data is global).
func accountRegion(platform string) string {
	if r := Platforms[platform]; r != "sea" && r != "" {
		return r
	}
	return "asia"
}

var (
	ErrNotFound   = errors.New("introuvable")
	ErrBadKey     = errors.New("clé Riot API refusée (expirée ou invalide)")
	ErrRateLimit  = errors.New("limite de requêtes Riot atteinte, réessayer plus tard")
	ErrBadRequest = errors.New("requête invalide")
)

type Client struct {
	Key  string
	HTTP *http.Client
	// BaseURL returns the base URL for a routing host ("euw1", "europe"…).
	BaseURL func(host string) string

	cache cache
}

func New(key string) *Client {
	return &Client{
		Key:     key,
		HTTP:    &http.Client{Timeout: 10 * time.Second},
		BaseURL: func(host string) string { return "https://" + host + ".api.riotgames.com" },
	}
}

func (c *Client) get(ctx context.Context, host, path string, ttl time.Duration, out any) error {
	key := host + path
	if b, err, ok := c.cache.get(key); ok {
		if err != nil {
			return err
		}
		return json.Unmarshal(b, out)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL(host)+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-Riot-Token", c.Key)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("Riot API injoignable: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))

	switch {
	case resp.StatusCode == http.StatusOK:
		c.cache.put(key, body, nil, ttl)
		return json.Unmarshal(body, out)
	case resp.StatusCode == http.StatusNotFound:
		c.cache.put(key, nil, ErrNotFound, ttl) // negative cache (e.g. "not in game")
		return ErrNotFound
	case resp.StatusCode == http.StatusUnauthorized, resp.StatusCode == http.StatusForbidden:
		return ErrBadKey
	case resp.StatusCode == http.StatusTooManyRequests:
		if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil {
			return fmt.Errorf("%w (dans %ds)", ErrRateLimit, s)
		}
		return ErrRateLimit
	case resp.StatusCode == http.StatusBadRequest:
		return ErrBadRequest
	default:
		return fmt.Errorf("Riot API HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
}

type Account struct {
	PUUID    string `json:"puuid"`
	GameName string `json:"gameName"`
	TagLine  string `json:"tagLine"`
}

func (c *Client) AccountByRiotID(ctx context.Context, platform, gameName, tagLine string) (Account, error) {
	var a Account
	path := "/riot/account/v1/accounts/by-riot-id/" + url.PathEscape(gameName) + "/" + url.PathEscape(tagLine)
	err := c.get(ctx, accountRegion(platform), path, time.Hour, &a)
	return a, err
}

type Summoner struct {
	ProfileIconID int   `json:"profileIconId"`
	SummonerLevel int64 `json:"summonerLevel"`
}

func (c *Client) SummonerByPUUID(ctx context.Context, platform, puuid string) (Summoner, error) {
	var s Summoner
	err := c.get(ctx, platform, "/lol/summoner/v4/summoners/by-puuid/"+url.PathEscape(puuid), 10*time.Minute, &s)
	return s, err
}

// Game is spectator-v5 CurrentGameInfo (fields the app uses).
type Game struct {
	GameID            int64  `json:"gameId"`
	PlatformID        string `json:"platformId"`
	GameMode          string `json:"gameMode"`
	GameType          string `json:"gameType"`
	MapID             int    `json:"mapId"`
	GameQueueConfigID int    `json:"gameQueueConfigId"`
	GameStartTime     int64  `json:"gameStartTime"` // epoch ms (0 while loading)
	GameLength        int64  `json:"gameLength"`    // seconds
	Observers         struct {
		EncryptionKey string `json:"encryptionKey"`
	} `json:"observers"`
	Participants []struct {
		PUUID         string `json:"puuid"`
		RiotID        string `json:"riotId"`
		ChampionID    int    `json:"championId"`
		TeamID        int    `json:"teamId"`
		Spell1ID      int    `json:"spell1Id"`
		Spell2ID      int    `json:"spell2Id"`
		ProfileIconID int    `json:"profileIconId"`
		Bot           bool   `json:"bot"`
	} `json:"participants"`
	BannedChampions []struct {
		ChampionID int `json:"championId"`
		TeamID     int `json:"teamId"`
		PickTurn   int `json:"pickTurn"`
	} `json:"bannedChampions"`
}

// ActiveGame returns the game the player is in, or ErrNotFound if not in game.
func (c *Client) ActiveGame(ctx context.Context, platform, puuid string) (Game, error) {
	var g Game
	err := c.get(ctx, platform, "/lol/spectator/v5/active-games/by-summoner/"+url.PathEscape(puuid), 15*time.Second, &g)
	return g, err
}

// cache is a tiny TTL cache, bounded by periodic sweeping on put.
type cache struct {
	mu    sync.Mutex
	items map[string]entry
}

type entry struct {
	body    []byte
	err     error
	expires time.Time
}

func (c *cache) get(k string) ([]byte, error, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.items[k]
	if !ok || time.Now().After(e.expires) {
		return nil, nil, false
	}
	return e.body, e.err, true
}

func (c *cache) put(k string, body []byte, err error, ttl time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.items == nil {
		c.items = map[string]entry{}
	}
	if len(c.items) > 5000 {
		now := time.Now()
		for key, e := range c.items {
			if now.After(e.expires) {
				delete(c.items, key)
			}
		}
	}
	c.items[k] = entry{body: body, err: err, expires: time.Now().Add(ttl)}
}
