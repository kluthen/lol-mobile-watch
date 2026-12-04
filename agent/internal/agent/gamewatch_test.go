package agent

import (
	"context"
	"testing"
	"time"
)

func TestGameFailureAbortsSession(t *testing.T) {
	l, o := &fakeLoL{}, &fakeOBS{}
	a, kills := newAgent(l, o, true)
	failure := ""
	a.opts.GameFailure = func(time.Time) string { return failure }
	a.opts.GameRunning = func() bool { return true }
	ctx := context.Background()

	if _, err := a.Watch(ctx, req); err != nil {
		t.Fatal(err)
	}
	a.Refresh(ctx)
	if st := a.Status(); st.Session.State != "streaming" || !o.streaming {
		t.Fatalf("healthy game aborted: %+v", st.Session)
	}

	failure = "le serveur spectateur n'a pas fourni la partie"
	a.Refresh(ctx)
	st := a.Status()
	if st.Session == nil || st.Session.State != "error" || st.Session.Error != failure {
		t.Fatalf("session %+v", st.Session)
	}
	if o.streaming || *kills != 1 {
		t.Fatalf("stream still on (%v) or game not killed (%d)", o.streaming, *kills)
	}

	// Further refreshes leave it alone; Stop clears it.
	a.Refresh(ctx)
	if *kills != 1 {
		t.Fatalf("killed again: %d", *kills)
	}
	if err := a.Stop(ctx); err != nil || !a.Status().Ready {
		t.Fatalf("stop: %v %+v", err, a.Status())
	}
}

func TestGameClosedAbortsAfterGrace(t *testing.T) {
	l, o := &fakeLoL{}, &fakeOBS{}
	a, _ := newAgent(l, o, true)
	a.opts.GameRunning = func() bool { return false }
	a.opts.GameGrace = time.Hour
	ctx := context.Background()

	if _, err := a.Watch(ctx, req); err != nil {
		t.Fatal(err)
	}
	a.Refresh(ctx) // within the grace: the game may still be starting
	if st := a.Status(); st.Session.State != "streaming" {
		t.Fatalf("aborted within grace: %+v", st.Session)
	}

	a.opts.GameGrace = time.Nanosecond
	a.Refresh(ctx)
	if st := a.Status(); st.Session.State != "error" || st.Session.Error != "le jeu spectateur s'est fermé" || o.streaming {
		t.Fatalf("session %+v streaming=%v", st.Session, o.streaming)
	}
}
