package gamelog

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeLog(t *testing.T, lolDir string, at time.Time, lines string) {
	t.Helper()
	name := at.Format(dirLayout)
	dir := filepath.Join(lolDir, "Logs", "GameLogs", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+"_r3dlog.txt"), []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
}

const (
	start  = "000002.042| ALWAYS| ReplayDownloader: ==== Fetch MetaData Phase ====\n"
	chunks = "000107.532|  ERROR| ReplayDownloader: download disabled due to errors fetching data chunks.\n"
	exit   = "000137.657| ALWAYS|  FLOW| Switching Game State from GAMESTATE_PREGAME to GAMESTATE_EXIT for reason Replay download failed.\n"
	ok     = "000095.011| ALWAYS|  FLOW| Replay connection ready\n"
)

func TestFailure(t *testing.T) {
	lol := t.TempDir()
	launch := time.Now().Truncate(time.Second)

	if got := Failure(lol, launch); got != "" {
		t.Fatalf("no logs: %q", got)
	}

	// An older failed game must not count for this launch.
	writeLog(t, lol, launch.Add(-10*time.Minute), start+chunks+exit)
	if got := Failure(lol, launch); got != "" {
		t.Fatalf("old log counted: %q", got)
	}

	// This launch's log, written 2 s after the launch: fine so far.
	writeLog(t, lol, launch.Add(2*time.Second), start+ok)
	if got := Failure(lol, launch); got != "" {
		t.Fatalf("healthy game: %q", got)
	}

	// Then it fails.
	writeLog(t, lol, launch.Add(2*time.Second), start+chunks)
	if got := Failure(lol, launch); got == "" {
		t.Fatal("chunks error not seen")
	}
}

func TestExitReason(t *testing.T) {
	lol := t.TempDir()
	launch := time.Now().Truncate(time.Second)
	writeLog(t, lol, launch, start+exit)
	if got, want := Failure(lol, launch), "le jeu spectateur s'est arrêté: Replay download failed."; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
