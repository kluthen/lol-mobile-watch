package lcu

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func TestParseLockfile(t *testing.T) {
	lf, err := ParseLockfile([]byte("LeagueClient:1234:54321:s3cr3t:https\n"))
	if err != nil || lf.Port != "54321" || lf.Password != "s3cr3t" {
		t.Fatalf("got %+v, %v", lf, err)
	}
	if _, err := ParseLockfile([]byte("garbage")); err == nil {
		t.Fatal("expected error")
	}
}

func TestNotRunning(t *testing.T) {
	c := New(t.TempDir())
	if _, err := c.Phase(context.Background()); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("got %v", err)
	}
}

func TestPhaseAndLaunch(t *testing.T) {
	var launched map[string]string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, _ := r.BasicAuth(); u != "riot" || p != "pw" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /lol-gameflow/v1/gameflow-phase":
			_, _ = w.Write([]byte(`"Lobby"`))
		case "GET /lol-chat/v1/friends":
			_, _ = w.Write([]byte(`[{"puuid":"other","lol":{"gameId":"8","spectatorKey":"no"}},
				{"puuid":"ami","lol":{"gameId":"7","gameQueueType":"ARAM","spectatorKey":"cle"}}]`))
		case "POST /lol-spectator/v1/spectate/launch":
			_ = json.NewDecoder(r.Body).Decode(&launched)
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "lockfile"), []byte("LeagueClient:1:"+u.Port()+":pw:https"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := New(dir)
	ctx := context.Background()

	phase, err := c.Phase(ctx)
	if err != nil || phase != "Lobby" {
		t.Fatalf("phase %q, %v", phase, err)
	}
	if err := c.Launch(ctx, 9); !errors.Is(err, ErrNoFriend) || launched != nil {
		t.Fatalf("no friend in game: %v, launched %q", err, launched)
	}
	if err := c.Launch(ctx, 7); err != nil {
		t.Fatal(err)
	}
	if launched["puuid"] != "ami" || launched["spectatorKey"] != "cle" || launched["gameQueueType"] != "ARAM" {
		t.Fatalf("launched %q", launched)
	}
}
