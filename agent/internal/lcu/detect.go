package lcu

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// DetectDir finds the League of Legends install dir on Windows:
// first from C:\ProgramData\Riot Games\RiotClientInstalls.json, then common paths.
// Returns "" when nothing is found (and always on non-Windows).
func DetectDir() string {
	if runtime.GOOS != "windows" {
		return ""
	}
	pd := os.Getenv("ProgramData")
	if pd == "" {
		pd = `C:\ProgramData`
	}
	if b, err := os.ReadFile(filepath.Join(pd, "Riot Games", "RiotClientInstalls.json")); err == nil {
		var installs struct {
			Associated map[string]string `json:"associated_client"`
		}
		if json.Unmarshal(b, &installs) == nil {
			for dir := range installs.Associated {
				if strings.Contains(strings.ToLower(dir), "league of legends") && isDir(dir) {
					return filepath.Clean(dir)
				}
			}
		}
	}
	for _, d := range []string{`C:\Riot Games\League of Legends`, `D:\Riot Games\League of Legends`} {
		if isDir(d) {
			return d
		}
	}
	return ""
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}
