// Package web serves the agent's local control page and JSON API.
package web

import (
	"context"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"strings"

	"github.com/kluthen/lol-mobile-watch/agent/internal/agent"
)

//go:embed static
var static embed.FS

type Server struct {
	Agent *agent.Agent
	// Token required for requests not coming from loopback. Empty = loopback only.
	Token string
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	sub, _ := fs.Sub(static, "static")
	mux.Handle("GET /", http.FileServerFS(sub))
	mux.HandleFunc("GET /api/status", s.status)
	mux.HandleFunc("POST /api/enabled", s.setEnabled)
	mux.HandleFunc("POST /api/watch", s.watch)
	mux.HandleFunc("POST /api/stop", s.stop)
	return s.auth(mux)
}

func isLoopback(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isLoopback(r) {
			got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			if s.Token == "" || subtle.ConstantTimeCompare([]byte(got), []byte(s.Token)) != 1 {
				writeErr(w, http.StatusUnauthorized, errors.New("accès distant: jeton requis"))
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Agent.Status())
}

func (s *Server) setEnabled(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if err := decode(r, &body); err != nil || body.Enabled == nil {
		writeErr(w, http.StatusBadRequest, errors.New(`attendu: {"enabled": true|false}`))
		return
	}
	if err := s.Agent.SetEnabled(r.Context(), *body.Enabled); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, s.Agent.Status())
}

func (s *Server) watch(w http.ResponseWriter, r *http.Request) {
	var req agent.WatchRequest
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	// Detach from the HTTP request: a closed tab must not abort a launch midway.
	sess, err := s.Agent.Watch(context.WithoutCancel(r.Context()), req)
	if err != nil {
		writeJSON(w, statusFor(err), map[string]any{"error": err.Error(), "session": sess})
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

func (s *Server) stop(w http.ResponseWriter, r *http.Request) {
	if err := s.Agent.Stop(context.WithoutCancel(r.Context())); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, s.Agent.Status())
}

func statusFor(err error) int {
	switch {
	case errors.Is(err, agent.ErrInvalid):
		return http.StatusBadRequest
	case errors.Is(err, agent.ErrDisabled), errors.Is(err, agent.ErrBusy):
		return http.StatusConflict
	case errors.Is(err, agent.ErrUnavailable):
		return http.StatusServiceUnavailable
	default:
		return http.StatusBadGateway
	}
}

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]string{"error": err.Error()})
}
