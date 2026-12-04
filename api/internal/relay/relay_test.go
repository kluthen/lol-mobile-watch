package relay

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time      { return c.t }
func (c *clock) add(d time.Duration) { c.t = c.t.Add(d) }
func newHub(t *testing.T) (*Hub, *clock) {
	t.Helper()
	c := &clock{t: time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)}
	h := New(Config{PollWait: 50 * time.Millisecond}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	h.Now = c.now
	return h, c
}

var req = WatchRequest{Platform: "EUW1", GameID: 7412345678, EncryptionKey: "abcdEFGH1234+/=="}

func ready() AgentStatus {
	var st AgentStatus
	st.Enabled, st.Ready = true, true
	st.LoL.Available, st.OBS.Available = true, true
	return st
}

func agentSession(path, state, msg string) AgentStatus {
	st := ready()
	st.Ready = false
	st.Session = &struct {
		GameID     int64  `json:"game_id"`
		StreamPath string `json:"stream_path"`
		State      string `json:"state"`
		Error      string `json:"error,omitempty"`
	}{GameID: req.GameID, StreamPath: path, State: state, Error: msg}
	return st
}

func poll(t *testing.T, h *Hub, id string) *Command {
	t.Helper()
	c, err := h.Poll(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func state(t *testing.T, h *Hub, id string) Session {
	t.Helper()
	s, err := h.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestNoAgent(t *testing.T) {
	h, _ := newHub(t)
	if _, err := h.Watch(req); !errors.Is(err, ErrNoAgent) {
		t.Fatalf("got %v, want ErrNoAgent", err)
	}
	h.Report("pc1", AgentStatus{Enabled: true}) // online, not ready
	if _, err := h.Watch(req); !errors.Is(err, ErrNoAgent) {
		t.Fatalf("not ready agent: got %v", err)
	}
}

func TestInvalid(t *testing.T) {
	h, _ := newHub(t)
	h.Report("pc1", ready())
	bad := req
	bad.EncryptionKey = "x; rm -rf"
	if _, err := h.Watch(bad); !errors.Is(err, ErrInvalid) {
		t.Fatalf("got %v, want ErrInvalid", err)
	}
}

func TestHappyPath(t *testing.T) {
	h, c := newHub(t)
	h.Report("pc1", ready())

	s, err := h.Watch(req)
	if err != nil {
		t.Fatal(err)
	}
	if s.State != Pending || s.StreamPath != "euw1-7412345678" {
		t.Fatalf("session %+v", s)
	}
	if av := h.Available(); av.Online != 1 || av.Ready != 0 {
		t.Fatalf("availability %+v", av)
	}

	cmd := poll(t, h, "pc1")
	if cmd == nil || cmd.Type != "watch" || cmd.Watch.StreamPath != s.StreamPath || cmd.Watch.EncryptionKey != req.EncryptionKey {
		t.Fatalf("command %+v", cmd)
	}
	if got := state(t, h, s.ID).State; got != Starting {
		t.Fatalf("after pickup: %s", got)
	}

	// The agent has not set its session yet: within the grace period, nothing happens.
	c.add(3 * time.Second)
	h.Report("pc1", ready())
	if got := state(t, h, s.ID).State; got != Starting {
		t.Fatalf("grace: %s", got)
	}

	h.Report("pc1", agentSession(s.StreamPath, "starting", ""))
	c.add(20 * time.Second)
	h.Report("pc1", agentSession(s.StreamPath, "streaming", ""))
	if got := state(t, h, s.ID).State; got != Streaming {
		t.Fatalf("streaming: %s", got)
	}

	// A second viewer joins the same session; no new command.
	s2, err := h.Watch(req)
	if err != nil || s2.ID != s.ID {
		t.Fatalf("join: %v %+v", err, s2)
	}
	if cmd := poll(t, h, "pc1"); cmd != nil {
		t.Fatalf("unexpected command %+v", cmd)
	}
}

func TestViewersLeave(t *testing.T) {
	h, c := newHub(t)
	h.Report("pc1", ready())
	s, _ := h.Watch(req)
	poll(t, h, "pc1")
	h.Report("pc1", agentSession(s.StreamPath, "streaming", ""))

	for i := 0; i < 4; i++ { // agent keeps reporting, nobody asks for the session
		c.add(20 * time.Second)
		h.Report("pc1", agentSession(s.StreamPath, "streaming", ""))
	}
	got := state(t, h, s.ID)
	if got.State != Ended {
		t.Fatalf("state %s", got.State)
	}
	cmd := poll(t, h, "pc1")
	if cmd == nil || cmd.Type != "stop" || cmd.StreamPath != s.StreamPath {
		t.Fatalf("command %+v", cmd)
	}
	// Once stopped, the agent is ready for a new session of the same game.
	h.Report("pc1", ready())
	s2, err := h.Watch(req)
	if err != nil || s2.ID == s.ID {
		t.Fatalf("restart: %v %+v", err, s2)
	}
}

func TestAgentError(t *testing.T) {
	h, _ := newHub(t)
	h.Report("pc1", ready())
	s, _ := h.Watch(req)
	poll(t, h, "pc1")
	h.Report("pc1", agentSession(s.StreamPath, "error", "lancement du spectateur: boom"))

	got := state(t, h, s.ID)
	if got.State != Failed || got.Error != "lancement du spectateur: boom" {
		t.Fatalf("session %+v", got)
	}
	if cmd := poll(t, h, "pc1"); cmd == nil || cmd.Type != "stop" {
		t.Fatalf("command %+v", cmd)
	}
}

func TestAgentGone(t *testing.T) {
	h, c := newHub(t)
	h.Report("pc1", ready())
	s, _ := h.Watch(req)
	poll(t, h, "pc1")
	c.add(25 * time.Second)
	if got := state(t, h, s.ID); got.State != Failed {
		t.Fatalf("session %+v", got)
	}
	if av := h.Available(); av.Online != 0 {
		t.Fatalf("availability %+v", av)
	}
}

func TestNotPickedUp(t *testing.T) {
	h, c := newHub(t)
	h.Report("pc1", ready())
	s, _ := h.Watch(req)
	for i := 0; i < 4; i++ { // reports, but never polls
		c.add(10 * time.Second)
		h.Report("pc1", ready())
		state(t, h, s.ID)
	}
	if got := state(t, h, s.ID); got.State != Failed {
		t.Fatalf("session %+v", got)
	}
	// The queued watch is dropped rather than followed by a stop.
	if cmd := poll(t, h, "pc1"); cmd != nil {
		t.Fatalf("command %+v", cmd)
	}
}

func TestLostOnAgent(t *testing.T) {
	h, c := newHub(t)
	h.Report("pc1", ready())
	s, _ := h.Watch(req)
	poll(t, h, "pc1")
	h.Report("pc1", agentSession(s.StreamPath, "streaming", ""))
	c.add(20 * time.Second)
	h.Report("pc1", ready()) // stopped locally
	if got := state(t, h, s.ID); got.State != Failed {
		t.Fatalf("session %+v", got)
	}
}

func TestOrphanStoppedOnce(t *testing.T) {
	h, _ := newHub(t)
	h.Report("pc1", agentSession("euw1-42", "streaming", ""))
	if cmd := poll(t, h, "pc1"); cmd == nil || cmd.Type != "stop" || cmd.StreamPath != "euw1-42" {
		t.Fatalf("command %+v", cmd)
	}
	h.Report("pc1", agentSession("euw1-42", "streaming", ""))
	if cmd := poll(t, h, "pc1"); cmd != nil {
		t.Fatalf("second stop %+v", cmd)
	}
	// A manual session on the agent's own path is left alone.
	h.Report("pc2", agentSession("bastienbureau", "streaming", ""))
	if cmd := poll(t, h, "pc2"); cmd != nil {
		t.Fatalf("manual session stopped %+v", cmd)
	}
}

func TestPollWakesUp(t *testing.T) {
	h, _ := newHub(t)
	h.cfg.PollWait = 2 * time.Second
	h.Report("pc1", ready())
	got := make(chan *Command, 1)
	go func() { c, _ := h.Poll(context.Background(), "pc1"); got <- c }()
	time.Sleep(50 * time.Millisecond)
	if _, err := h.Watch(req); err != nil {
		t.Fatal(err)
	}
	select {
	case c := <-got:
		if c == nil || c.Type != "watch" {
			t.Fatalf("command %+v", c)
		}
	case <-time.After(time.Second):
		t.Fatal("poll not woken by the new command")
	}
}
