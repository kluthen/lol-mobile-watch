package agent

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/kluthen/lol-mobile-watch/agent/internal/replay"
)

type fakeCamera struct {
	mu      sync.Mutex
	loading bool
	calls   []replay.Target
}

func (f *fakeCamera) Follow(_ context.Context, t replay.Target) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, t)
	switch {
	case f.loading:
		return "", replay.ErrNotReady
	case t.RiotID == "Gone#EUW":
		return "", replay.ErrNoPlayer
	}
	return t.RiotID + "!", nil
}

func TestFollowAfterLoad(t *testing.T) {
	l, o := &fakeLoL{}, &fakeOBS{}
	a, _ := newAgent(l, o, true)
	cam := &fakeCamera{loading: true}
	prepared := 0
	a.opts.Camera = cam
	a.opts.PrepareLaunch = func() error { prepared++; return errors.New("no game.cfg") } // only logged
	ctx := context.Background()

	r := req
	r.Follow = &replay.Target{RiotID: "Faker#KR1", Champion: "Azir"}
	if _, err := a.Watch(ctx, r); err != nil {
		t.Fatal(err)
	}
	if prepared != 1 {
		t.Fatalf("PrepareLaunch called %d times", prepared)
	}

	a.applyFollow(ctx) // still loading: pending, no error
	if s := a.Status().Session; s.Following != "" || s.FollowError != "" {
		t.Fatalf("while loading: %+v", s)
	}
	cam.loading = false
	a.applyFollow(ctx)
	if s := a.Status().Session; s.Following != "Faker#KR1!" {
		t.Fatalf("after load: %+v", s)
	}
	n := len(cam.calls)
	a.applyFollow(ctx) // done: no more calls
	if len(cam.calls) != n {
		t.Fatal("camera called again once applied")
	}
}

func TestFollowSwitchAndErrors(t *testing.T) {
	a, _ := newAgent(&fakeLoL{}, &fakeOBS{}, true)
	cam := &fakeCamera{}
	a.opts.Camera = cam
	ctx := context.Background()

	if err := a.Follow(ctx, replay.Target{RiotID: "Faker#KR1"}); !errors.Is(err, ErrNoSession) {
		t.Fatalf("no session: %v", err)
	}
	if _, err := a.Watch(ctx, req); err != nil {
		t.Fatal(err)
	}
	if err := a.Follow(ctx, replay.Target{}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty target: %v", err)
	}
	if err := a.Follow(ctx, replay.Target{Champion: "Kai'Sa"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad champion: %v", err)
	}

	if err := a.Follow(ctx, replay.Target{RiotID: "Gone#EUW"}); err != nil {
		t.Fatal(err)
	}
	a.applyFollow(ctx) // also run by Follow in the background; either way once
	if s := a.Status().Session; s.FollowError == "" || s.Following != "" {
		t.Fatalf("absent player: %+v", s)
	}

	if err := a.Follow(ctx, replay.Target{RiotID: "Caps#EUW"}); err != nil {
		t.Fatal(err)
	}
	a.applyFollow(ctx)
	if s := a.Status().Session; s.Following != "Caps#EUW!" || s.FollowError != "" {
		t.Fatalf("switch: %+v", s)
	}
}
