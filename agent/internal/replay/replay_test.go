package replay

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Players as the live spectate of 2026-12-04 listed them (two hidden).
var players = []Player{
	{Team: "ORDER", ChampionName: "Camille", RawChampionName: "game_character_displayname_Camille", RiotID: "#", SummonerName: "Camille"},
	{Team: "ORDER", ChampionName: "Zoé", RawChampionName: "game_character_displayname_Zoe", RiotID: "Harbo#000", SummonerName: "Harbo#000"},
	{Team: "CHAOS", ChampionName: "Tryndamere", RawChampionName: "game_character_displayname_Tryndamere", RiotID: "SSO Axel#MMM2", SummonerName: "SSO Axel#MMM2"},
	{Team: "CHAOS", ChampionName: "Wukong", RawChampionName: "game_character_displayname_MonkeyKing", RiotID: "#", SummonerName: "Wukong"},
}

func TestFind(t *testing.T) {
	for _, tc := range []struct {
		t    Target
		want string // selection name, "" = not found
	}{
		{Target{RiotID: "SSO Axel#MMM2"}, "SSO Axel"},
		{Target{RiotID: "sso axel#mmm2"}, "SSO Axel"},
		{Target{RiotID: "Gone#EUW", Champion: "Zoe"}, "Harbo"},      // renamed: champion wins
		{Target{RiotID: "Camille", Champion: "Camille"}, "Camille"}, // hidden
		{Target{RiotID: "Wukong", Champion: "MonkeyKing"}, "Wukong"},
		{Target{RiotID: "Wukong"}, "Wukong"}, // hidden, no champion key: name match
		{Target{RiotID: "Gone#EUW"}, ""},
		{Target{}, ""},
	} {
		p, err := Find(players, tc.t)
		got := ""
		if err == nil {
			got = p.SelectionName()
		} else if !errors.Is(err, ErrNoPlayer) {
			t.Fatalf("%+v: %v", tc.t, err)
		}
		if got != tc.want {
			t.Errorf("%+v: got %q, want %q", tc.t, got, tc.want)
		}
	}
}

// fakeGame mimics the Replay API: selection only sticks for a real selection name.
func fakeGame(t *testing.T, time float64) (*Client, *string) {
	selected := new(string)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /replay/playback", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"time": time})
	})
	mux.HandleFunc("GET /liveclientdata/playerlist", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(players)
	})
	mux.HandleFunc("POST /replay/render", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			SelectionName string `json:"selectionName"`
		}
		_ = json.NewDecoder(r.Body).Decode(&b)
		for _, p := range players {
			if p.SelectionName() == b.SelectionName {
				*selected = b.SelectionName
			}
		}
	})
	mux.HandleFunc("GET /replay/render", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"selectionName": *selected, "cameraAttached": true})
	})
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	c := New()
	c.Base = srv.URL
	return c, selected
}

func TestFollow(t *testing.T) {
	c, selected := fakeGame(t, 600)
	name, err := c.Follow(context.Background(), Target{RiotID: "SSO Axel#MMM2", Champion: "Tryndamere"})
	if err != nil || name != "SSO Axel" || *selected != "SSO Axel" {
		t.Fatalf("follow: %q %v (selected %q)", name, err, *selected)
	}
	if _, err := c.Follow(context.Background(), Target{RiotID: "Gone#EUW"}); !errors.Is(err, ErrNoPlayer) {
		t.Fatalf("absent player: %v", err)
	}
}

func TestFollowWhileLoading(t *testing.T) {
	c, _ := fakeGame(t, 0)
	if _, err := c.Follow(context.Background(), Target{RiotID: "SSO Axel#MMM2"}); !errors.Is(err, ErrNotReady) {
		t.Fatalf("loading: %v", err)
	}
	c404 := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"errorCode":"RESOURCE_NOT_FOUND","httpStatus":404,"message":"Invalid URI format"}`, 404)
	}))
	defer c404.Close()
	c.Base = c404.URL // game loading: the API is up, its replay routes not yet
	if _, err := c.Follow(context.Background(), Target{RiotID: "SSO Axel#MMM2"}); !errors.Is(err, ErrNotReady) {
		t.Fatalf("404 while loading: %v", err)
	}
	c.Base = "https://127.0.0.1:1" // game not started
	if _, err := c.Follow(context.Background(), Target{RiotID: "SSO Axel#MMM2"}); !errors.Is(err, ErrNotReady) {
		t.Fatalf("no game: %v", err)
	}
}

func TestEnableIn(t *testing.T) {
	for name, tc := range map[string]struct{ in, want string }{
		"off":     {"[General]\r\nWindowMode=0\r\nEnableReplayApi=0\r\n[HUD]\r\nX=1\r\n", "[General]\r\nWindowMode=0\r\nEnableReplayApi=1\r\n[HUD]\r\nX=1\r\n"},
		"missing": {"[General]\nWindowMode=0\n[HUD]\nX=1\n", "[General]\nWindowMode=0\nEnableReplayApi=1\n[HUD]\nX=1\n"},
		"last":    {"[HUD]\nX=1\n[General]\nWindowMode=0\n", "[HUD]\nX=1\n[General]\nWindowMode=0\nEnableReplayApi=1\n"},
		"none":    {"[HUD]\nX=1\n", "[HUD]\nX=1\n[General]\nEnableReplayApi=1\n"},
	} {
		out, changed := enableIn([]byte(tc.in))
		if !changed || string(out) != tc.want {
			t.Errorf("%s: changed=%v\n%q\nwant\n%q", name, changed, out, tc.want)
		}
	}
	on := "[General]\r\nEnableReplayApi=1\r\n"
	if out, changed := enableIn([]byte(on)); changed || string(out) != on {
		t.Errorf("already on: changed=%v %q", changed, out)
	}
	if strings.Count(string(must(enableIn([]byte("[General]\nEnableReplayApi=0\n")))), "EnableReplayApi") != 1 {
		t.Error("duplicated key")
	}
}

func must(b []byte, _ bool) []byte { return b }
