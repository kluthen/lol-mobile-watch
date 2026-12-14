// Command api is the relay API (for now: Riot lookups for the mobile app).
//
// Env: RIOT_API (required), LISTEN (default :8091), AGENT_TOKEN (Windows agents' shared
// secret; empty: no agent can connect), DATABASE_URL (PostgreSQL holding the relay state,
// needed with several replicas; empty: in memory).
// For local dev, a .env file in the working directory or its parent is loaded
// (existing environment variables win).
package main

import (
	"bufio"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/kluthen/lol-mobile-watch/api/internal/relay"
	"github.com/kluthen/lol-mobile-watch/api/internal/riot"
	"github.com/kluthen/lol-mobile-watch/api/internal/server"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	for _, p := range []string{".env", filepath.Join("..", ".env")} {
		if loadDotEnv(p) {
			log.Info("variables chargées", "fichier", p)
			break
		}
	}
	key := os.Getenv("RIOT_API")
	if key == "" {
		log.Error("RIOT_API manquant (clé Riot API, voir .env.example)")
		os.Exit(1)
	}
	listen := os.Getenv("LISTEN")
	if listen == "" {
		listen = ":8091"
	}

	agentToken := os.Getenv("AGENT_TOKEN")
	if agentToken == "" {
		log.Warn("AGENT_TOKEN vide: aucun agent Windows ne peut se connecter")
	}
	cfg := relay.Config{}
	if url := os.Getenv("DATABASE_URL"); url != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		db, err := relay.OpenPostgres(ctx, url)
		cancel()
		if err != nil {
			log.Error("base de données", "err", err)
			os.Exit(1)
		}
		defer db.Close()
		cfg.Store = db
		log.Info("état du relais partagé dans PostgreSQL")
	}
	hub := relay.New(cfg, log)

	srv := &http.Server{
		Addr:              listen,
		Handler:           logRequests(log, (&server.Server{Riot: riot.New(key), Relay: hub, AgentToken: agentToken}).Handler()),
		ReadHeaderTimeout: 5 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				hub.Sweep()
			}
		}
	}()
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(c)
	}()
	log.Info("API démarrée", "listen", listen)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("arrêt", "err", err)
		os.Exit(1)
	}
}

// loadDotEnv sets KEY=VALUE pairs from path without overriding the environment.
func loadDotEnv(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(strings.TrimPrefix(line, "export "), "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.Trim(strings.TrimSpace(v), `"'`)
		if _, set := os.LookupEnv(k); !set {
			_ = os.Setenv(k, v)
		}
	}
	return true
}

type statusWriter struct {
	http.ResponseWriter
	code int
}

func (w *statusWriter) WriteHeader(c int) { w.code = c; w.ResponseWriter.WriteHeader(c) }

func logRequests(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, code: 200}
		next.ServeHTTP(sw, r)
		// Agents poll and report all the time: log only their failures.
		quiet := r.URL.Path == "/healthz" || strings.HasPrefix(r.URL.Path, "/api/agent/") && sw.code < 400
		if !quiet {
			log.Info("http", "method", r.Method, "path", r.URL.Path, "status", sw.code, "ms", time.Since(start).Milliseconds())
		}
	})
}
