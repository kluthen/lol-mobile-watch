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

func TestSpectatorArgs(t *testing.T) {
	got := SpectatorArgs(LaunchArgs{SpectatorHost: "spectator.euw1.lol.pvp.net:8080", EncryptionKey: "KEY", GameID: 42, Platform: "euw1"})
	want := []string{"spectator spectator.euw1.lol.pvp.net:8080 KEY 42 EUW1", "-UseRads", "-GameBaseDir=.."}
	if len(got) != len(want) {
		t.Fatalf("got %q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("arg %d: got %q want %q", i, got[i], want[i])
		}
	}
}

func TestNotRunning(t *testing.T) {
	c := New(t.TempDir())
	if _, err := c.Phase(context.Background()); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("got %v", err)
	}
}

func TestPhaseAndLaunch(t *testing.T) {
	var launched []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, _ := r.BasicAuth(); u != "riot" || p != "pw" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /lol-gameflow/v1/gameflow-phase":
			_, _ = w.Write([]byte(`"Lobby"`))
		case "POST /lol-gameflow/v1/watch/launch":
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
	if err := c.Launch(ctx, LaunchArgs{SpectatorHost: "h:8080", EncryptionKey: "K", GameID: 7, Platform: "EUW1"}); err != nil {
		t.Fatal(err)
	}
	if len(launched) != 3 || launched[0] != "spectator h:8080 K 7 EUW1" {
		t.Fatalf("launched %q", launched)
	}
}
