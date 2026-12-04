// Package replay drives the spectator camera through the game's Replay API
// (https://127.0.0.1:2999, self-signed; on only with EnableReplayApi=1 in game.cfg).
//
// Verified on a live spectate (2026-12-04): POST /replay/render {"selectionName", "cameraAttached"}
// makes the camera follow a player, where selectionName is the player's summonerName without its
// "#tag" (hidden names: the champion name). Other names are accepted but select nothing, so the
// selection is read back.
package replay

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var (
	ErrNotReady    = errors.New("partie pas encore chargée")
	ErrNoPlayer    = errors.New("joueur absent de la partie")
	ErrNotSelected = errors.New("le jeu n'a pas pris la sélection")
)

// Target is the player to follow, as the relay sends it.
type Target struct {
	RiotID   string `json:"riot_id,omitempty"`  // "Name#TAG"; hidden players: what Riot's API gives
	Champion string `json:"champion,omitempty"` // Data Dragon champion id ("MonkeyKing")
}

func (t Target) String() string {
	if t.RiotID != "" {
		return t.RiotID
	}
	return t.Champion
}

type Player struct {
	Team            string `json:"team"` // ORDER (blue) | CHAOS (red)
	ChampionName    string `json:"championName"`
	RawChampionName string `json:"rawChampionName"` // game_character_displayname_<id>
	RiotID          string `json:"riotId"`          // "#" when hidden
	SummonerName    string `json:"summonerName"`    // champion name when hidden
}

// SelectionName is what /replay/render wants for this player.
func (p Player) SelectionName() string {
	name, _, _ := strings.Cut(p.SummonerName, "#")
	return name
}

// Find picks the target among the players: Riot ID first, then champion.
func Find(players []Player, t Target) (Player, error) {
	if t.RiotID != "" {
		for _, p := range players {
			if p.RiotID != "#" && strings.EqualFold(p.RiotID, t.RiotID) {
				return p, nil
			}
		}
	}
	if t.Champion != "" {
		for _, p := range players {
			if strings.EqualFold(strings.TrimPrefix(p.RawChampionName, "game_character_displayname_"), t.Champion) ||
				strings.EqualFold(p.ChampionName, t.Champion) {
				return p, nil
			}
		}
	}
	// Hidden players: Riot's API gives the champion name as their Riot ID.
	if t.RiotID != "" && !strings.Contains(t.RiotID, "#") {
		for _, p := range players {
			if strings.EqualFold(p.SummonerName, t.RiotID) || strings.EqualFold(p.ChampionName, t.RiotID) {
				return p, nil
			}
		}
	}
	return Player{}, fmt.Errorf("%w: %s", ErrNoPlayer, t)
}

type Client struct {
	Base string // default https://127.0.0.1:2999
	HTTP *http.Client
}

func New() *Client {
	return &Client{
		Base: "https://127.0.0.1:2999",
		HTTP: &http.Client{
			Timeout: 3 * time.Second,
			// Loopback only, served by the game with its own self-signed certificate.
			Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}},
		},
	}
}

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.Base+path, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("%w (%v)", ErrNotReady, err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("replay API %s %s: HTTP %d %s", method, path, res.StatusCode, strings.TrimSpace(string(b)))
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

// Players lists the game's players once the game runs. While it loads (no server yet, or the
// server answering 404 "Invalid URI format" to /replay/playback, seen live), it is ErrNotReady.
func (c *Client) Players(ctx context.Context) ([]Player, error) {
	var pb struct {
		Time float64 `json:"time"`
	}
	if err := c.do(ctx, http.MethodGet, "/replay/playback", nil, &pb); err != nil {
		return nil, fmt.Errorf("%w (%v)", ErrNotReady, err)
	}
	if pb.Time <= 0 {
		return nil, ErrNotReady
	}
	var ps []Player
	if err := c.do(ctx, http.MethodGet, "/liveclientdata/playerlist", nil, &ps); err != nil {
		return nil, fmt.Errorf("%w (%v)", ErrNotReady, err)
	}
	if len(ps) == 0 {
		return nil, ErrNotReady
	}
	return ps, nil
}

// Follow attaches the camera to the target and checks the game took it. It returns the
// selection name in use.
func (c *Client) Follow(ctx context.Context, t Target) (string, error) {
	players, err := c.Players(ctx)
	if err != nil {
		return "", err
	}
	p, err := Find(players, t)
	if err != nil {
		return "", err
	}
	name := p.SelectionName()
	if err := c.do(ctx, http.MethodPost, "/replay/render", map[string]any{"selectionName": name, "cameraAttached": true}, nil); err != nil {
		return "", err
	}
	var r struct {
		SelectionName string `json:"selectionName"`
	}
	if err := c.do(ctx, http.MethodGet, "/replay/render", nil, &r); err != nil {
		return "", err
	}
	if r.SelectionName != name {
		return "", fmt.Errorf("%w: %q", ErrNotSelected, name)
	}
	return name, nil
}

// Enable sets EnableReplayApi=1 in <lolDir>/Config/game.cfg (read by the game at launch).
// It changes nothing when already set.
func Enable(lolDir string) error {
	path := filepath.Join(lolDir, "Config", "game.cfg")
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	out, changed := enableIn(b)
	if !changed {
		return nil
	}
	return os.WriteFile(path, out, 0o644)
}

func enableIn(cfg []byte) ([]byte, bool) {
	var out bytes.Buffer
	nl := "\n"
	if bytes.Contains(cfg, []byte("\r\n")) {
		nl = "\r\n"
	}
	sc := bufio.NewScanner(bytes.NewReader(cfg))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	found, changed, inGeneral := false, false, false
	for sc.Scan() {
		line := sc.Text()
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "[") {
			if inGeneral && !found { // end of [General] without the key: add it
				out.WriteString("EnableReplayApi=1" + nl)
				found, changed = true, true
			}
			inGeneral = strings.EqualFold(trim, "[General]")
		}
		if k, _, ok := strings.Cut(trim, "="); ok && strings.EqualFold(k, "EnableReplayApi") {
			found = true
			if trim != "EnableReplayApi=1" {
				line, changed = "EnableReplayApi=1", true
			}
		}
		out.WriteString(line + nl)
	}
	if !found {
		if !inGeneral {
			out.WriteString("[General]" + nl)
		}
		out.WriteString("EnableReplayApi=1" + nl)
		changed = true
	}
	return out.Bytes(), changed
}
