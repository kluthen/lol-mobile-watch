//go:build windows

package proc

import (
	"os/exec"
	"strings"
)

// GameRunning reports whether the game process (player or spectator) is running.
func GameRunning() bool {
	out, err := exec.Command("tasklist", "/FI", "IMAGENAME eq "+GameProcess, "/NH", "/FO", "CSV").Output()
	return err == nil && strings.Contains(string(out), GameProcess)
}

// KillGame closes the spectator game window.
func KillGame() error {
	if !GameRunning() {
		return nil
	}
	return exec.Command("taskkill", "/IM", GameProcess, "/F").Run()
}
