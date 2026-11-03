// Package lcu talks to the local League Client (LCU) API, found through its lockfile.
package lcu

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ErrNotRunning means no lockfile: the League client is not started.
var ErrNotRunning = errors.New("client League non lancé (lockfile absent)")

type Lockfile struct {
	PID      string
	Port     string
	Password string
	Protocol string
}

// ParseLockfile parses "LeagueClient:<pid>:<port>:<password>:<protocol>".
func ParseLockfile(b []byte) (Lockfile, error) {
	f := strings.Split(strings.TrimSpace(string(b)), ":")
	if len(f) != 5 || f[2] == "" || f[3] == "" {
		return Lockfile{}, fmt.Errorf("lockfile inattendu: %q", b)
	}
	return Lockfile{PID: f[1], Port: f[2], Password: f[3], Protocol: f[4]}, nil
}

type Client struct {
	Dir  string // League install dir (contains "lockfile")
	HTTP *http.Client
}

func New(dir string) *Client {
	if dir == "" {
		dir = DetectDir()
	}
	return &Client{
		Dir: dir,
		HTTP: &http.Client{
			Timeout: 10 * time.Second,
			// The LCU serves a Riot self-signed cert on 127.0.0.1 (curl -k).
			// TODO: pin Riot's public root (riotgames.pem) instead of skipping verification.
			Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}},
		},
	}
}

func (c *Client) lockfile() (Lockfile, error) {
	if c.Dir == "" {
		return Lockfile{}, errors.New("dossier League of Legends introuvable (renseigner lol_dir)")
	}
	b, err := os.ReadFile(filepath.Join(c.Dir, "lockfile"))
	if errors.Is(err, os.ErrNotExist) {
		return Lockfile{}, ErrNotRunning
	}
	if err != nil {
		return Lockfile{}, err
	}
	return ParseLockfile(b)
}

func (c *Client) do(ctx context.Context, method, path string, body any) ([]byte, error) {
	lf, err := c.lockfile()
	if err != nil {
		return nil, err
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, "https://127.0.0.1:"+lf.Port+path, rd)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth("riot", lf.Password)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("LCU injoignable: %w", err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return out, fmt.Errorf("LCU %s %s: HTTP %d: %s", method, path, resp.StatusCode, bytes.TrimSpace(out))
	}
	return out, nil
}

// Phase returns the gameflow phase ("None", "Lobby", "InProgress", "WatchInProgress"…).
// It doubles as the "client available" probe.
func (c *Client) Phase(ctx context.Context) (string, error) {
	b, err := c.do(ctx, http.MethodGet, "/lol-gameflow/v1/gameflow-phase", nil)
	if err != nil {
		return "", err
	}
	var phase string
	if err := json.Unmarshal(b, &phase); err != nil {
		return strings.Trim(string(b), "\" \n"), nil
	}
	return phase, nil
}

type LaunchArgs struct {
	SpectatorHost string // e.g. spectator.euw1.lol.pvp.net:8080
	EncryptionKey string
	GameID        int64
	Platform      string // e.g. EUW1
}

// SpectatorArgs builds the argument list expected by /lol-gameflow/v1/watch/launch.
func SpectatorArgs(a LaunchArgs) []string {
	return []string{
		fmt.Sprintf("spectator %s %s %d %s", a.SpectatorHost, a.EncryptionKey, a.GameID, strings.ToUpper(a.Platform)),
		"-UseRads",
		"-GameBaseDir=..",
	}
}

// Launch asks the client to start the game in spectator mode.
func (c *Client) Launch(ctx context.Context, a LaunchArgs) error {
	_, err := c.do(ctx, http.MethodPost, "/lol-gameflow/v1/watch/launch", SpectatorArgs(a))
	return err
}
