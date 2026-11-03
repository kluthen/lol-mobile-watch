package agent

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/kluthen/lol-mobile-watch/agent/internal/lcu"
	"github.com/kluthen/lol-mobile-watch/agent/internal/obs"
)

type fakeLoL struct {
	err      error
	launched *lcu.LaunchArgs
	failNext error
}

func (f *fakeLoL) Phase(context.Context) (string, error) { return "None", f.err }
func (f *fakeLoL) Launch(_ context.Context, a lcu.LaunchArgs) error {
	if f.failNext != nil {
		return f.failNext
	}
	f.launched = &a
	return nil
}

type fakeOBS struct {
	err       error
	streaming bool
	server    string
}

func (f *fakeOBS) Status(context.Context) (obs.Status, error) {
	return obs.Status{Streaming: f.streaming}, f.err
}
func (f *fakeOBS) ConfigureWHIP(_ context.Context, s, _ string) error { f.server = s; return nil }
func (f *fakeOBS) SetScene(context.Context, string) error             { return nil }
func (f *fakeOBS) StartStream(context.Context) error                  { f.streaming = true; return nil }
func (f *fakeOBS) StopStream(context.Context) error                   { f.streaming = false; return nil }
func (f *fakeOBS) WaitStreaming(_ context.Context, want bool) error {
	if f.streaming != want {
		return errors.New("timeout")
	}
	return nil
}

func newAgent(l *fakeLoL, o *fakeOBS, enabled bool) (*Agent, *int) {
	kills := 0
	a := New(l, o, enabled, Options{
		SpectatorHost: "spectator.{platform}.lol.pvp.net:8080",
		MediaMTXURL:   "http://mtx:8889/", DefaultPath: "bureau",
		KillGame: func() error { kills++; return nil },
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return a, &kills
}

var req = WatchRequest{Platform: "EUW1", GameID: 123, EncryptionKey: "abcDEF123+/="}

func TestWatchAndStop(t *testing.T) {
	l, o := &fakeLoL{}, &fakeOBS{}
	a, kills := newAgent(l, o, true)
	ctx := context.Background()

	s, err := a.Watch(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if s.State != "streaming" || s.WHEPURL != "http://mtx:8889/bureau/whep" || o.server != "http://mtx:8889/bureau/whip" {
		t.Fatalf("session %+v server %q", s, o.server)
	}
	if l.launched.SpectatorHost != "spectator.euw1.lol.pvp.net:8080" || l.launched.GameID != 123 {
		t.Fatalf("launched %+v", l.launched)
	}
	if a.Status().Ready {
		t.Fatal("should not be ready during a session")
	}
	if _, err := a.Watch(ctx, req); !errors.Is(err, ErrBusy) {
		t.Fatalf("second watch: %v", err)
	}
	if err := a.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if o.streaming || *kills != 1 || a.Status().Session != nil || !a.Status().Ready {
		t.Fatalf("after stop: streaming=%v kills=%d status=%+v", o.streaming, *kills, a.Status())
	}
}

func TestWatchRefused(t *testing.T) {
	ctx := context.Background()
	if a, _ := newAgent(&fakeLoL{}, &fakeOBS{}, false); true {
		if _, err := a.Watch(ctx, req); !errors.Is(err, ErrDisabled) {
			t.Fatalf("disabled: %v", err)
		}
	}
	a, _ := newAgent(&fakeLoL{err: lcu.ErrNotRunning}, &fakeOBS{}, true)
	if _, err := a.Watch(ctx, req); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("lol down: %v", err)
	}
	a, _ = newAgent(&fakeLoL{}, &fakeOBS{err: errors.New("down")}, true)
	if _, err := a.Watch(ctx, req); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("obs down: %v", err)
	}
}

func TestWatchLaunchFailureLeavesErrorSession(t *testing.T) {
	l, o := &fakeLoL{failNext: errors.New("boom")}, &fakeOBS{}
	a, _ := newAgent(l, o, true)
	s, err := a.Watch(context.Background(), req)
	if err == nil || s == nil || s.State != "error" || o.streaming {
		t.Fatalf("session %+v err %v streaming %v", s, err, o.streaming)
	}
	// An errored session does not block a retry.
	l.failNext = nil
	if _, err := a.Watch(context.Background(), req); err != nil {
		t.Fatalf("retry: %v", err)
	}
}

func TestDisableStopsSession(t *testing.T) {
	o := &fakeOBS{}
	a, kills := newAgent(&fakeLoL{}, o, true)
	if _, err := a.Watch(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if err := a.SetEnabled(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if o.streaming || *kills != 1 || a.Status().Enabled {
		t.Fatal("disable should stop the session")
	}
}

func TestValidate(t *testing.T) {
	bad := []WatchRequest{
		{Platform: "EUW1; rm", GameID: 1, EncryptionKey: "abcdefgh"},
		{Platform: "EUW1", GameID: 0, EncryptionKey: "abcdefgh"},
		{Platform: "EUW1", GameID: 1, EncryptionKey: "abc def gh"},
		{Platform: "EUW1", GameID: 1, EncryptionKey: "abcdefgh", StreamPath: "../x"},
	}
	for _, r := range bad {
		if !errors.Is(r.Validate(), ErrInvalid) {
			t.Errorf("accepted %+v", r)
		}
	}
	if err := req.Validate(); err != nil {
		t.Fatal(err)
	}
}
