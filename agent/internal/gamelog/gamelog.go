// Package gamelog reads the League game's own log (r3dlog) to tell when a spectator launch has
// given up. The game shows an error box and keeps running until someone clicks it, so the
// process alone does not say it failed.
package gamelog

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Each launch writes Logs/GameLogs/<local time, 2006-01-02T15-04-05>/<same>_r3dlog.txt.
const dirLayout = "2006-01-02T15-04-05"

var markers = []struct{ text, reason string }{
	{"download disabled due to errors fetching data chunks", "le serveur spectateur n'a pas fourni la partie (errors fetching data chunks)"},
	{"Replay grid connection failed", "connexion au serveur spectateur refusée"},
	{"to GAMESTATE_EXIT for reason ", ""}, // reason taken from the line
}

// Failure returns why the game launched at or after since gave up, or "" while it has not
// (or when there is no log of that launch yet).
func Failure(lolDir string, since time.Time) string {
	path := latestLog(filepath.Join(lolDir, "Logs", "GameLogs"), since)
	if path == "" {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		for _, m := range markers {
			i := strings.Index(line, m.text)
			if i < 0 {
				continue
			}
			if m.reason != "" {
				return m.reason
			}
			return "le jeu spectateur s'est arrêté: " + strings.TrimSpace(line[i+len(m.text):])
		}
	}
	return ""
}

// latestLog is the r3dlog of the newest launch started at or after since (a few seconds of slack).
func latestLog(dir string, since time.Time) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	var best string
	var bestT time.Time
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		t, err := time.ParseInLocation(dirLayout, e.Name(), time.Local)
		if err != nil || t.Before(since.Add(-5*time.Second)) || t.Before(bestT) {
			continue
		}
		best, bestT = e.Name(), t
	}
	if best == "" {
		return ""
	}
	matches, _ := filepath.Glob(filepath.Join(dir, best, "*_r3dlog.txt"))
	if len(matches) == 0 {
		return ""
	}
	return matches[0]
}
