package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kluthen/lol-mobile-watch/api/internal/relay"
)

func relayServer(token string) http.Handler {
	hub := relay.New(relay.Config{PollWait: 50 * time.Millisecond}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return (&Server{Relay: hub, AgentToken: token}).Handler()
}

func do(h http.Handler, method, path, body string, hdr map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestAgentAuth(t *testing.T) {
	agent := map[string]string{"Authorization": "Bearer s3cret", "X-Agent-ID": "pc1"}
	for _, tc := range []struct {
		name  string
		token string
		hdr   map[string]string
		want  int
	}{
		{"no token configured", "", agent, 401},
		{"no header", "s3cret", map[string]string{"X-Agent-ID": "pc1"}, 401},
		{"wrong token", "s3cret", map[string]string{"Authorization": "Bearer nope", "X-Agent-ID": "pc1"}, 401},
		{"bad agent id", "s3cret", map[string]string{"Authorization": "Bearer s3cret", "X-Agent-ID": "PC 1"}, 400},
		{"ok", "s3cret", agent, 204},
	} {
		if w := do(relayServer(tc.token), "POST", "/api/agent/status", `{"ready":true}`, tc.hdr); w.Code != tc.want {
			t.Errorf("%s: got %d, want %d", tc.name, w.Code, tc.want)
		}
	}
}

func TestWatchOverHTTP(t *testing.T) {
	h := relayServer("s3cret")
	agent := map[string]string{"Authorization": "Bearer s3cret", "X-Agent-ID": "pc1"}
	body := `{"platform":"EUW1","game_id":42,"encryption_key":"abcdEFGH1234"}`

	if w := do(h, "POST", "/api/watch", body, nil); w.Code != 503 {
		t.Fatalf("no agent: %d %s", w.Code, w.Body)
	}
	do(h, "POST", "/api/agent/status", `{"enabled":true,"ready":true,"lol":{"available":true},"obs":{"available":true},"session":null}`, agent)

	w := do(h, "POST", "/api/watch", body, nil)
	var s relay.Session
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &s) != nil || s.StreamPath != "euw1-42" {
		t.Fatalf("watch: %d %s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "abcdEFGH1234") {
		t.Fatal("the encryption key leaks into the session")
	}

	w = do(h, "GET", "/api/agent/commands", "", agent)
	var c relay.Command
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &c) != nil || c.Type != "watch" || c.Watch.GameID != 42 {
		t.Fatalf("commands: %d %s", w.Code, w.Body)
	}
	if w = do(h, "GET", "/api/agent/commands", "", agent); w.Code != 204 {
		t.Fatalf("empty poll: %d", w.Code)
	}
	if w = do(h, "GET", "/api/sessions/"+s.ID, "", nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"state":"starting"`) {
		t.Fatalf("session: %d %s", w.Code, w.Body)
	}
	if w = do(h, "GET", "/api/sessions/nope", "", nil); w.Code != 404 {
		t.Fatalf("unknown session: %d", w.Code)
	}
}

func TestFollowOverHTTP(t *testing.T) {
	h := relayServer("s3cret")
	agent := map[string]string{"Authorization": "Bearer s3cret", "X-Agent-ID": "pc1"}
	do(h, "POST", "/api/agent/status", `{"enabled":true,"ready":true,"session":null}`, agent)
	w := do(h, "POST", "/api/watch", `{"platform":"EUW1","game_id":42,"encryption_key":"abcdEFGH1234","follow":{"riot_id":"Faker#KR1","champion":"Azir"}}`, nil)
	var s relay.Session
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &s) != nil || s.Follow == nil || s.Follow.RiotID != "Faker#KR1" {
		t.Fatalf("watch: %d %s", w.Code, w.Body)
	}
	for body, want := range map[string]int{
		`{"riot_id":"Caps#EUW","champion":"Ahri"}`: 200,
		`{}`:                    400,
		`{"champion":"Kai'Sa"}`: 400,
		`not json`:              400,
	} {
		if w := do(h, "POST", "/api/sessions/"+s.ID+"/follow", body, nil); w.Code != want {
			t.Errorf("%s: %d %s", body, w.Code, w.Body)
		}
	}
	if w := do(h, "POST", "/api/sessions/nope/follow", `{"riot_id":"Caps#EUW"}`, nil); w.Code != 404 {
		t.Errorf("unknown session: %d", w.Code)
	}
}
