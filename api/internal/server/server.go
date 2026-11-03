// Package server exposes the relay API's HTTP endpoints used by the mobile app.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/kluthen/lol-mobile-watch/api/internal/riot"
)

type Riot interface {
	AccountByRiotID(ctx context.Context, platform, gameName, tagLine string) (riot.Account, error)
	SummonerByPUUID(ctx context.Context, platform, puuid string) (riot.Summoner, error)
	ActiveGame(ctx context.Context, platform, puuid string) (riot.Game, error)
}

type Server struct{ Riot Riot }

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("ok\n")) })
	mux.HandleFunc("GET /api/platforms", s.platforms)
	mux.HandleFunc("GET /api/players/{platform}/{gameName}/{tagLine}", s.player)
	return mux
}

// --- response shapes (snake_case, decoupled from Riot's) ---

type Player struct {
	PUUID         string `json:"puuid"`
	GameName      string `json:"game_name"`
	TagLine       string `json:"tag_line"`
	Platform      string `json:"platform"`
	SummonerLevel int64  `json:"summoner_level,omitempty"`
	ProfileIconID int    `json:"profile_icon_id,omitempty"`
}

type Participant struct {
	PUUID         string `json:"puuid,omitempty"`
	RiotID        string `json:"riot_id"`
	ChampionID    int    `json:"champion_id"`
	TeamID        int    `json:"team_id"`
	Spell1ID      int    `json:"spell1_id"`
	Spell2ID      int    `json:"spell2_id"`
	ProfileIconID int    `json:"profile_icon_id"`
	Bot           bool   `json:"bot,omitempty"`
}

type Ban struct {
	ChampionID int `json:"champion_id"`
	TeamID     int `json:"team_id"`
}

// WatchRequest is exactly what the Windows agent's POST /api/watch expects.
type WatchRequest struct {
	Platform      string `json:"platform"`
	GameID        int64  `json:"game_id"`
	EncryptionKey string `json:"encryption_key"`
}

type Game struct {
	GameID        int64         `json:"game_id"`
	Platform      string        `json:"platform"`
	GameMode      string        `json:"game_mode"`
	GameType      string        `json:"game_type"`
	QueueID       int           `json:"queue_id"`
	MapID         int           `json:"map_id"`
	GameStartTime int64         `json:"game_start_time"`
	GameLength    int64         `json:"game_length"`
	Participants  []Participant `json:"participants"`
	Bans          []Ban         `json:"bans"`
	Watch         WatchRequest  `json:"watch"`
}

type PlayerResponse struct {
	Player Player `json:"player"`
	InGame bool   `json:"in_game"`
	Game   *Game  `json:"game"`
}

func toGame(g riot.Game) Game {
	out := Game{
		GameID: g.GameID, Platform: strings.ToUpper(g.PlatformID), GameMode: g.GameMode, GameType: g.GameType,
		QueueID: g.GameQueueConfigID, MapID: g.MapID, GameStartTime: g.GameStartTime, GameLength: g.GameLength,
		Participants: make([]Participant, 0, len(g.Participants)), Bans: make([]Ban, 0, len(g.BannedChampions)),
		Watch: WatchRequest{Platform: strings.ToUpper(g.PlatformID), GameID: g.GameID, EncryptionKey: g.Observers.EncryptionKey},
	}
	for _, p := range g.Participants {
		out.Participants = append(out.Participants, Participant{
			PUUID: p.PUUID, RiotID: p.RiotID, ChampionID: p.ChampionID, TeamID: p.TeamID,
			Spell1ID: p.Spell1ID, Spell2ID: p.Spell2ID, ProfileIconID: p.ProfileIconID, Bot: p.Bot,
		})
	}
	for _, b := range g.BannedChampions {
		out.Bans = append(out.Bans, Ban{ChampionID: b.ChampionID, TeamID: b.TeamID})
	}
	return out
}

// --- handlers ---

func (s *Server) platforms(w http.ResponseWriter, r *http.Request) {
	list := make([]string, 0, len(riot.Platforms))
	for p := range riot.Platforms {
		list = append(list, p)
	}
	sort.Strings(list)
	writeJSON(w, http.StatusOK, list)
}

func platformParam(r *http.Request) (string, bool) {
	p := strings.ToLower(r.PathValue("platform"))
	_, ok := riot.Platforms[p]
	return p, ok
}

func (s *Server) player(w http.ResponseWriter, r *http.Request) {
	platform, ok := platformParam(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "plateforme inconnue")
		return
	}
	name, tag := strings.TrimSpace(r.PathValue("gameName")), strings.TrimSpace(strings.TrimPrefix(r.PathValue("tagLine"), "#"))
	if n := utf8.RuneCountInString(name); n < 3 || n > 16 {
		writeErr(w, http.StatusBadRequest, "nom de joueur invalide (3 à 16 caractères)")
		return
	}
	if n := utf8.RuneCountInString(tag); n < 2 || n > 5 {
		writeErr(w, http.StatusBadRequest, "tag invalide (2 à 5 caractères, ex. EUW)")
		return
	}
	ctx := r.Context()

	acc, err := s.Riot.AccountByRiotID(ctx, platform, name, tag)
	if errors.Is(err, riot.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "joueur introuvable: "+name+"#"+tag)
		return
	}
	if err != nil {
		writeRiotErr(w, err)
		return
	}
	resp := PlayerResponse{Player: Player{PUUID: acc.PUUID, GameName: acc.GameName, TagLine: acc.TagLine, Platform: strings.ToUpper(platform)}}

	// Optional: level and icon (a player may have no LoL profile on this platform).
	if sum, err := s.Riot.SummonerByPUUID(ctx, platform, acc.PUUID); err == nil {
		resp.Player.SummonerLevel, resp.Player.ProfileIconID = sum.SummonerLevel, sum.ProfileIconID
	} else if !errors.Is(err, riot.ErrNotFound) {
		writeRiotErr(w, err)
		return
	}

	g, err := s.Riot.ActiveGame(ctx, platform, acc.PUUID)
	switch {
	case errors.Is(err, riot.ErrNotFound):
	case err != nil:
		writeRiotErr(w, err)
		return
	default:
		game := toGame(g)
		resp.InGame, resp.Game = true, &game
	}
	writeJSON(w, http.StatusOK, resp)
}

func writeRiotErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, riot.ErrBadKey):
		writeErr(w, http.StatusBadGateway, err.Error())
	case errors.Is(err, riot.ErrRateLimit):
		writeErr(w, http.StatusTooManyRequests, err.Error())
	case errors.Is(err, riot.ErrBadRequest):
		writeErr(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, riot.ErrNotFound):
		writeErr(w, http.StatusNotFound, err.Error())
	default:
		writeErr(w, http.StatusBadGateway, err.Error())
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}
