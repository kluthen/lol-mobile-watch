// Package config loads the agent configuration (JSON) and its small persisted state.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type Config struct {
	// Local web UI + API. Keep on loopback unless APIToken is set.
	Listen   string `json:"listen"`
	APIToken string `json:"api_token"`

	// Identity of this PC (also the default MediaMTX path).
	AgentID string `json:"agent_id"`

	// League of Legends install dir (holds the "lockfile"). Empty = auto-detect.
	LoLDir string `json:"lol_dir"`
	// Spectator endpoint; {platform} is replaced by the lowercase platform (euw1…).
	SpectatorHost string `json:"spectator_host"`

	// obs-websocket v5 (OBS ≥ 28, Tools → WebSocket Server Settings).
	OBSURL      string `json:"obs_ws_url"`
	OBSPassword string `json:"obs_password"`
	OBSScene    string `json:"obs_scene"` // empty = keep current scene

	// MediaMTX the stream is published to (WHIP): <mediamtx_url>/<path>/whip.
	// On the VPS, publishing is tailnet-only (this PC must be on Tailscale).
	MediaMTXURL string `json:"mediamtx_url"`
	// Where viewers read it (WHEP), shown in the UI: <mediamtx_public_url>/<path>/whep.
	// Empty = same as mediamtx_url.
	MediaMTXPublicURL string `json:"mediamtx_public_url"`
	MediaMTXBearer    string `json:"mediamtx_bearer"`
	StreamPath        string `json:"stream_path"` // empty = agent_id

	// Relay API the agent takes commands from (e.g. https://lol.upsilon-hub.com) and its
	// agents' token (AGENT_TOKEN on the API). Empty URL: local API only.
	CentralURL   string `json:"central_url"`
	CentralToken string `json:"central_token"`

	path string
}

func Defaults() Config {
	host, _ := os.Hostname()
	return Config{
		Listen:            "127.0.0.1:8765",
		AgentID:           sanitizeID(host),
		SpectatorHost:     "spectator.{platform}.lol.pvp.net:8080",
		OBSURL:            "ws://127.0.0.1:4455",
		OBSScene:          "Spectateur",
		MediaMTXURL:       "http://100.126.172.117:8889",
		MediaMTXPublicURL: "https://lol.upsilon-hub.com/mtx",
	}
}

// DefaultPath is %APPDATA%\lmw-agent\config.json on Windows, ~/.config/lmw-agent/config.json on Linux.
func DefaultPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "lmw-agent", "config.json")
}

// Load reads the config at path, creating it with defaults if it does not exist.
func Load(path string) (Config, error) {
	c := Defaults()
	c.path = path
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		if err := c.write(); err != nil {
			return c, fmt.Errorf("create default config: %w", err)
		}
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, fmt.Errorf("parse %s: %w", path, err)
	}
	if c.StreamPath == "" {
		c.StreamPath = c.AgentID
	}
	return c, nil
}

func (c Config) Path() string { return c.path }

func (c Config) write() error {
	if err := os.MkdirAll(filepath.Dir(c.path), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(c, "", "  ")
	return os.WriteFile(c.path, append(b, '\n'), 0o600)
}

// State is what the agent remembers across restarts.
type State struct {
	Enabled bool `json:"enabled"`
}

func statePath(cfgPath string) string { return filepath.Join(filepath.Dir(cfgPath), "state.json") }

func LoadState(cfgPath string) State {
	var s State
	if b, err := os.ReadFile(statePath(cfgPath)); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	return s
}

func SaveState(cfgPath string, s State) error {
	b, _ := json.Marshal(s)
	return os.WriteFile(statePath(cfgPath), b, 0o600)
}

func sanitizeID(s string) string {
	out := make([]rune, 0, len(s))
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
			out = append(out, r)
		case r >= 'A' && r <= 'Z':
			out = append(out, r+('a'-'A'))
		}
	}
	if len(out) == 0 {
		return "agent"
	}
	return string(out)
}
