package relay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Store holds the relay state shared by the API replicas. Update runs fn on the current
// state (nil when empty) with exclusive access across replicas, and saves what fn returns;
// nil means nothing changed.
type Store interface {
	Update(ctx context.Context, fn func(state []byte) ([]byte, error)) error
}

// ErrStore means the shared state could not be read or written.
var ErrStore = errors.New("service momentanément indisponible")

const storeTimeout = 5 * time.Second

type savedState struct {
	Agents   map[string]savedAgent   `json:"agents"`
	Sessions map[string]savedSession `json:"sessions"`
	ByGame   map[string]string       `json:"by_game"`
}

type savedAgent struct {
	Status  AgentStatus `json:"status"`
	Seen    time.Time   `json:"seen"`
	Queue   []Command   `json:"queue,omitempty"`
	Session string      `json:"session,omitempty"`
	Orphan  string      `json:"orphan,omitempty"`
}

type savedSession struct {
	Session
	AgentID     string    `json:"agent_id"`
	Key         string    `json:"key"`
	PickedAt    time.Time `json:"picked_at"`
	ViewedAt    time.Time `json:"viewed_at"`
	EndedAt     time.Time `json:"ended_at"`
	StreamingAt time.Time `json:"streaming_at"`
}

// do runs fn with exclusive access to the state. Without a Store the Hub's maps are the
// state; with one they are a working copy, reloaded each time.
func (h *Hub) do(fn func()) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.cfg.Store == nil {
		fn()
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), storeTimeout)
	defer cancel()
	err := h.cfg.Store.Update(ctx, func(state []byte) ([]byte, error) {
		if err := h.load(state); err != nil {
			return nil, err
		}
		before, err := h.save()
		if err != nil {
			return nil, err
		}
		fn()
		after, err := h.save()
		if err != nil || bytes.Equal(before, after) {
			return nil, err
		}
		return after, nil
	})
	if err != nil {
		h.log.Error("état partagé", "err", err)
		return fmt.Errorf("%w", ErrStore)
	}
	return nil
}

func (h *Hub) load(state []byte) error {
	var st savedState
	if len(state) > 0 {
		if err := json.Unmarshal(state, &st); err != nil {
			return fmt.Errorf("état illisible: %w", err)
		}
	}
	h.agents = make(map[string]*agentEntry, len(st.Agents))
	for id, a := range st.Agents {
		h.agents[id] = &agentEntry{status: a.Status, seen: a.Seen, queue: a.Queue,
			session: a.Session, orphan: a.Orphan, wake: make(chan struct{})}
	}
	h.sessions = make(map[string]*Session, len(st.Sessions))
	for id, s := range st.Sessions {
		v := s.Session
		v.agentID, v.key = s.AgentID, s.Key
		v.pickedAt, v.viewedAt, v.endedAt, v.streaming = s.PickedAt, s.ViewedAt, s.EndedAt, s.StreamingAt
		h.sessions[id] = &v
	}
	h.byGame = st.ByGame
	if h.byGame == nil {
		h.byGame = map[string]string{}
	}
	return nil
}

func (h *Hub) save() ([]byte, error) {
	st := savedState{
		Agents:   make(map[string]savedAgent, len(h.agents)),
		Sessions: make(map[string]savedSession, len(h.sessions)),
		ByGame:   h.byGame,
	}
	for id, a := range h.agents {
		st.Agents[id] = savedAgent{Status: a.status, Seen: a.seen, Queue: a.queue, Session: a.session, Orphan: a.orphan}
	}
	for id, s := range h.sessions {
		st.Sessions[id] = savedSession{Session: *s, AgentID: s.agentID, Key: s.key,
			PickedAt: s.pickedAt, ViewedAt: s.viewedAt, EndedAt: s.endedAt, StreamingAt: s.streaming}
	}
	return json.Marshal(st)
}
