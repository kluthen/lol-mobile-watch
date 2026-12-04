package central

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/kluthen/lol-mobile-watch/agent/internal/agent"
	"github.com/kluthen/lol-mobile-watch/agent/internal/replay"
)

type fakeAgent struct {
	mu      sync.Mutex
	session *agent.Session
	watched []agent.WatchRequest
	stops   int
	follows []replay.Target
}

func (f *fakeAgent) Follow(_ context.Context, t replay.Target) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.follows = append(f.follows, t)
	return nil
}

func (f *fakeAgent) Status() agent.Status {
	f.mu.Lock()
	defer f.mu.Unlock()
	st := agent.Status{Enabled: true, Ready: f.session == nil}
	if f.session != nil {
		s := *f.session
		st.Session = &s
	}
	return st
}

func (f *fakeAgent) Watch(_ context.Context, r agent.WatchRequest) (*agent.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.watched = append(f.watched, r)
	f.session = &agent.Session{GameID: r.GameID, StreamPath: r.StreamPath, State: "streaming"}
	return f.session, nil
}

func (f *fakeAgent) Stop(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stops++
	f.session = nil
	return nil
}

func (f *fakeAgent) snapshot() (int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.watched), f.stops
}

// fakeRelay hands out the queued commands, one per poll, and records statuses.
type fakeRelay struct {
	mu       sync.Mutex
	cmds     []string
	statuses []agent.Status
	badAuth  int
}

func (r *fakeRelay) handler(t *testing.T) http.Handler {
	mux := http.NewServeMux()
	auth := func(w http.ResponseWriter, req *http.Request) bool {
		if req.Header.Get("Authorization") != "Bearer tok" || req.Header.Get("X-Agent-ID") != "pc1" {
			r.mu.Lock()
			r.badAuth++
			r.mu.Unlock()
			w.WriteHeader(401)
			return false
		}
		return true
	}
	mux.HandleFunc("POST /api/agent/status", func(w http.ResponseWriter, req *http.Request) {
		if !auth(w, req) {
			return
		}
		var st agent.Status
		if err := json.NewDecoder(req.Body).Decode(&st); err != nil {
			t.Errorf("status body: %v", err)
		}
		r.mu.Lock()
		r.statuses = append(r.statuses, st)
		r.mu.Unlock()
		w.WriteHeader(204)
	})
	mux.HandleFunc("GET /api/agent/commands", func(w http.ResponseWriter, req *http.Request) {
		if !auth(w, req) {
			return
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		if len(r.cmds) == 0 {
			time.Sleep(20 * time.Millisecond) // short long-poll
			w.WriteHeader(204)
			return
		}
		c := r.cmds[0]
		r.cmds = r.cmds[1:]
		_, _ = io.WriteString(w, c)
	})
	return mux
}

func (r *fakeRelay) last() *agent.Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.statuses) == 0 {
		return nil
	}
	s := r.statuses[len(r.statuses)-1]
	return &s
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestCommands(t *testing.T) {
	relay := &fakeRelay{cmds: []string{
		`{"type":"watch","session_id":"s1","watch":{"platform":"EUW1","game_id":42,"encryption_key":"abcdEFGH1234","stream_path":"euw1-42"}}`,
		`{"type":"stop","session_id":"other","stream_path":"euw1-99"}`,                              // not ours: ignored
		`{"type":"follow","session_id":"other","stream_path":"euw1-99","follow":{"riot_id":"X#1"}}`, // not ours
		`{"type":"follow","session_id":"s1","stream_path":"euw1-42","follow":{"riot_id":"Caps#EUW","champion":"Ahri"}}`,
		`{"type":"bogus"}`,
	}}
	srv := httptest.NewServer(relay.handler(t))
	defer srv.Close()
	fa := &fakeAgent{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go Run(ctx, Config{URL: srv.URL + "/", Token: "tok", AgentID: "pc1", StatusEvery: 20 * time.Millisecond, RetryAfter: 10 * time.Millisecond},
		fa, slog.New(slog.NewTextHandler(io.Discard, nil)))

	waitFor(t, "watch", func() bool { n, _ := fa.snapshot(); return n == 1 })
	if w := fa.watched[0]; w.Platform != "EUW1" || w.GameID != 42 || w.EncryptionKey != "abcdEFGH1234" || w.StreamPath != "euw1-42" {
		t.Fatalf("watch request %+v", w)
	}
	waitFor(t, "streaming status", func() bool {
		st := relay.last()
		return st != nil && st.Session != nil && st.Session.State == "streaming"
	})
	time.Sleep(100 * time.Millisecond) // the stray stop and the bogus command went through
	if _, stops := fa.snapshot(); stops != 0 {
		t.Fatalf("stop for another path was applied")
	}
	fa.mu.Lock()
	follows := fa.follows
	fa.mu.Unlock()
	if len(follows) != 1 || follows[0] != (replay.Target{RiotID: "Caps#EUW", Champion: "Ahri"}) {
		t.Fatalf("follows %+v", follows)
	}

	relay.mu.Lock()
	relay.cmds = append(relay.cmds, `{"type":"stop","session_id":"s1","stream_path":"euw1-42"}`)
	relay.mu.Unlock()
	waitFor(t, "stop", func() bool { _, n := fa.snapshot(); return n == 1 })
	waitFor(t, "ready status", func() bool { st := relay.last(); return st != nil && st.Ready })
	if relay.badAuth != 0 {
		t.Fatalf("%d calls without the right headers", relay.badAuth)
	}
}

func TestRetriesWhenDown(t *testing.T) {
	relay := &fakeRelay{}
	srv := httptest.NewServer(relay.handler(t))
	url := srv.URL
	srv.Close() // down at start

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	done := make(chan struct{})
	go func() {
		Run(ctx, Config{URL: url, Token: "tok", AgentID: "pc1", StatusEvery: 20 * time.Millisecond, RetryAfter: 10 * time.Millisecond},
			&fakeAgent{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after ctx ended")
	}
}
