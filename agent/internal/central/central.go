// Package central connects the agent to the relay API, so viewers can start a watch from the
// mobile app. The agent only goes out (it sits behind a home router):
//
//   - POST <url>/api/agent/status every few seconds, and right after a command: agent.Status()
//   - GET  <url>/api/agent/commands, long-polled: a closed set of commands, watch, follow and
//     stop, mapped onto Agent.Watch, Agent.Follow and Agent.Stop.
//
// Both carry X-Agent-ID and Authorization: Bearer <token>. The relay chooses the stream path.
package central

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/kluthen/lol-mobile-watch/agent/internal/agent"
	"github.com/kluthen/lol-mobile-watch/agent/internal/replay"
)

type Config struct {
	URL     string // e.g. https://lol.upsilon-hub.com
	Token   string
	AgentID string

	StatusEvery time.Duration // default 3 s
	RetryAfter  time.Duration // after a failed call, default 5 s
	Client      *http.Client
}

// Agent is what the relay drives (real: *agent.Agent).
type Agent interface {
	Status() agent.Status
	Watch(ctx context.Context, r agent.WatchRequest) (*agent.Session, error)
	Follow(ctx context.Context, t replay.Target) error
	Stop(ctx context.Context) error
}

// Command mirrors the relay's command.
type Command struct {
	Type       string         `json:"type"` // watch | follow | stop
	SessionID  string         `json:"session_id"`
	Watch      *WatchCommand  `json:"watch,omitempty"`
	Follow     *replay.Target `json:"follow,omitempty"`
	StreamPath string         `json:"stream_path,omitempty"` // follow, stop: only this session
}

// WatchCommand is the agent's watch request plus the relay the API chose ("" if it does not).
type WatchCommand struct {
	agent.WatchRequest
	MediaMTXURL string `json:"mediamtx_url,omitempty"`
}

func validRelay(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.User == nil &&
		u.RawQuery == "" && u.Fragment == ""
}

// Run reports status and runs commands until ctx is done. Without a URL it only logs.
func Run(ctx context.Context, cfg Config, a Agent, log *slog.Logger) {
	if cfg.URL == "" {
		log.Info("service central non configuré: mode autonome (API locale uniquement)")
		return
	}
	if cfg.Token == "" {
		log.Error("central_url sans central_token: connexion au service central impossible")
		return
	}
	if cfg.StatusEvery == 0 {
		cfg.StatusEvery = 3 * time.Second
	}
	if cfg.RetryAfter == 0 {
		cfg.RetryAfter = 5 * time.Second
	}
	if cfg.Client == nil {
		cfg.Client = &http.Client{Timeout: 45 * time.Second} // above the relay's 25 s long-poll
	}
	c := &client{cfg: cfg, a: a, log: log, kick: make(chan struct{}, 1)}
	log.Info("service central", "url", cfg.URL, "agent_id", cfg.AgentID)
	go c.reportLoop(ctx)
	c.commandLoop(ctx)
}

type client struct {
	cfg  Config
	a    Agent
	log  *slog.Logger
	kick chan struct{} // report now
	down atomic.Bool   // last call failed (log once per outage)
}

func (c *client) reportNow() {
	select {
	case c.kick <- struct{}{}:
	default:
	}
}

func (c *client) reportLoop(ctx context.Context) {
	t := time.NewTicker(c.cfg.StatusEvery)
	defer t.Stop()
	for {
		body, _ := json.Marshal(c.a.Status())
		if _, err := c.call(ctx, http.MethodPost, "/api/agent/status", body); err != nil && ctx.Err() == nil {
			c.log.Debug("statut non envoyé", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-c.kick:
		}
	}
}

func (c *client) commandLoop(ctx context.Context) {
	for ctx.Err() == nil {
		b, err := c.call(ctx, http.MethodGet, "/api/agent/commands", nil)
		if err != nil {
			select {
			case <-ctx.Done():
			case <-time.After(c.cfg.RetryAfter):
			}
			continue
		}
		if len(b) == 0 { // 204: nothing to do
			continue
		}
		var cmd Command
		if err := json.Unmarshal(b, &cmd); err != nil {
			c.log.Warn("commande illisible", "err", err)
			continue
		}
		c.handle(ctx, cmd)
	}
}

func (c *client) handle(ctx context.Context, cmd Command) {
	switch cmd.Type {
	case "watch":
		if cmd.Watch == nil {
			return
		}
		req := cmd.Watch.WatchRequest
		if relay := cmd.Watch.MediaMTXURL; relay != "" {
			if !validRelay(relay) {
				c.log.Warn("adresse de relais refusée", "session", cmd.SessionID)
				return
			}
			req.MediaMTXURL = relay
		}
		c.log.Info("commande watch", "session", cmd.SessionID, "platform", req.Platform, "game", req.GameID, "path", req.StreamPath, "relay", req.MediaMTXURL)
		// Watch blocks until the stream runs (or fails): keep polling meanwhile, so a stop can come.
		go func() {
			if _, err := c.a.Watch(ctx, req); err != nil {
				c.log.Warn("watch demandé par le service central échoué", "session", cmd.SessionID, "err", err)
			}
			c.reportNow()
		}()
		c.reportNow()
	case "follow":
		st := c.a.Status()
		if cmd.Follow == nil || st.Session == nil || st.Session.StreamPath != cmd.StreamPath {
			return
		}
		if err := c.a.Follow(ctx, *cmd.Follow); err != nil {
			c.log.Warn("suivi demandé par le service central", "session", cmd.SessionID, "err", err)
		}
		c.reportNow()
	case "stop":
		st := c.a.Status()
		if st.Session == nil || (cmd.StreamPath != "" && st.Session.StreamPath != cmd.StreamPath) {
			return // another session (or none): not ours to stop
		}
		c.log.Info("commande stop", "session", cmd.SessionID, "path", st.Session.StreamPath)
		if err := c.a.Stop(ctx); err != nil {
			c.log.Warn("stop demandé par le service central", "err", err)
		}
		c.reportNow()
	default:
		c.log.Warn("commande inconnue ignorée", "type", cmd.Type)
	}
}

// call returns the body of a 2xx answer (empty for 204).
func (c *client) call(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.cfg.URL, "/")+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.cfg.Token)
	req.Header.Set("X-Agent-ID", c.cfg.AgentID)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.cfg.Client.Do(req)
	if err == nil {
		defer res.Body.Close()
		var b []byte
		b, err = io.ReadAll(io.LimitReader(res.Body, 64<<10))
		if err == nil && res.StatusCode/100 != 2 {
			err = fmt.Errorf("HTTP %d: %s", res.StatusCode, strings.TrimSpace(string(b)))
		}
		if err == nil {
			if c.down.Swap(false) {
				c.log.Info("service central joignable")
			}
			return b, nil
		}
	}
	if ctx.Err() == nil && !c.down.Swap(true) {
		c.log.Warn("service central injoignable", "url", c.cfg.URL, "err", err)
	}
	return nil, err
}
