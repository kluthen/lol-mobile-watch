//go:build !windows

package proc

// On Linux (dev) there is no game: these are no-ops.

func GameRunning() bool { return false }
func KillGame() error   { return nil }
