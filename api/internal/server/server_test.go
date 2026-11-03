package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kluthen/lol-mobile-watch/api/internal/riot"
)

// fakeRiotAPI serves canned Riot responses; hosts are the first path segment.
func fakeRiotAPI(t *testing.T, key string) *riot.Client {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /europe/riot/account/v1/accounts/by-riot-id/{name}/{tag}", func(w http.ResponseWriter, r *http.Request) {
		switch r.PathValue("name") + "#" + r.PathValue("tag") {
		case "Joueur Un#EUW":
			_, _ = w.Write([]byte(`{"puuid":"p-ingame","gameName":"Joueur Un","tagLine":"EUW"}`))
		case "Idle#EUW":
			_, _ = w.Write([]byte(`{"puuid":"p-idle","gameName":"Idle","tagLine":"EUW"}`))
		default:
			http.NotFound(w, r)
		}
	})
	mux.HandleFunc("GET /euw1/lol/summoner/v4/summoners/by-puuid/{puuid}", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"profileIconId":29,"summonerLevel":312}`))
	})
	game := `{"gameId":7012345678,"platformId":"EUW1","gameMode":"CLASSIC","gameType":"MATCHED","mapId":11,
	  "gameQueueConfigId":420,"gameStartTime":1762160000000,"gameLength":754,
	  "observers":{"encryptionKey":"AbC123+/="},
	  "participants":[{"puuid":"p-ingame","riotId":"Joueur Un#EUW","championId":103,"teamId":100,"spell1Id":4,"spell2Id":14,"profileIconId":29}],
	  "bannedChampions":[{"championId":157,"teamId":200,"pickTurn":1}]}`
	mux.HandleFunc("GET /euw1/lol/spectator/v5/active-games/by-summoner/{puuid}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("puuid") != "p-ingame" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(game))
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Riot-Token") != key {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	c := riot.New(key)
	c.BaseURL = func(host string) string { return srv.URL + "/" + host }
	return c
}

func get(t *testing.T, h http.Handler, path string, out any) int {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatalf("%s: %v (%s)", path, err, rec.Body)
		}
	}
	return rec.Code
}

func TestPlayerInGame(t *testing.T) {
	h := (&Server{Riot: fakeRiotAPI(t, "k")}).Handler()
	var resp PlayerResponse
	if code := get(t, h, "/api/players/EUW1/Joueur%20Un/EUW", &resp); code != 200 {
		t.Fatalf("code %d", code)
	}
	if !resp.InGame || resp.Game == nil || resp.Player.SummonerLevel != 312 {
		t.Fatalf("resp %+v", resp)
	}
	w := resp.Game.Watch
	if w.Platform != "EUW1" || w.GameID != 7012345678 || w.EncryptionKey != "AbC123+/=" {
		t.Fatalf("watch %+v", w)
	}
	if resp.Game.Participants[0].ChampionID != 103 || len(resp.Game.Bans) != 1 {
		t.Fatalf("game %+v", resp.Game)
	}
}

func TestPlayerNotInGame(t *testing.T) {
	h := (&Server{Riot: fakeRiotAPI(t, "k")}).Handler()
	var resp PlayerResponse
	if code := get(t, h, "/api/players/euw1/Idle/EUW", &resp); code != 200 || resp.InGame || resp.Game != nil {
		t.Fatalf("code %d resp %+v", code, resp)
	}
}

func TestPlayerErrors(t *testing.T) {
	h := (&Server{Riot: fakeRiotAPI(t, "k")}).Handler()
	cases := map[string]int{
		"/api/players/euw1/Nobody/EUW":   404,
		"/api/players/xx9/Idle/EUW":      400,
		"/api/players/euw1/ab/EUW":       400,
		"/api/players/euw1/Idle/TOOLONG": 400,
	}
	for path, want := range cases {
		var e map[string]string
		if code := get(t, h, path, &e); code != want || e["error"] == "" {
			t.Errorf("%s: code %d (want %d) body %v", path, code, want, e)
		}
	}
	// Bad key → 502 with an explicit message.
	bad := (&Server{Riot: func() *riot.Client { c := fakeRiotAPI(t, "k"); c.Key = "wrong"; return c }()}).Handler()
	var e map[string]string
	if code := get(t, bad, "/api/players/euw1/Idle/EUW", &e); code != 502 || !strings.Contains(e["error"], "clé") {
		t.Fatalf("bad key: %d %v", code, e)
	}
}
