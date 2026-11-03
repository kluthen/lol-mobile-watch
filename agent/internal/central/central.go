// Package central will register this agent with the central relay service.
//
// Planned flow (not implemented):
//  1. First start: exchange EnrollmentToken (one-shot, issued by a group member)
//     for a durable agent identity (id + secret), stored next to the config.
//  2. Open an outbound WebSocket to CentralURL, send heartbeats with agent.Status().
//  3. Receive a closed set of commands only — watch{platform,game_id,key,path,
//     mediamtx_url} and stop — and map them onto agent.Watch / agent.Stop.
//     The central service picks which MediaMTX the stream goes to.
package central

import (
	"context"
	"log/slog"

	"github.com/kluthen/lol-mobile-watch/agent/internal/agent"
)

type Config struct {
	URL             string
	EnrollmentToken string
}

// Run is a placeholder: it only logs whether registration is configured.
func Run(ctx context.Context, cfg Config, a *agent.Agent, log *slog.Logger) {
	if cfg.URL == "" {
		log.Info("service central non configuré: mode autonome (API locale uniquement)")
		return
	}
	log.Warn("inscription au service central pas encore implémentée", "central_url", cfg.URL)
	_ = a
	<-ctx.Done()
}
