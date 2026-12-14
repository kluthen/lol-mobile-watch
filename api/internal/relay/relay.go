// Package relay matches viewers' watch requests with the Windows agents.
//
// Agents sit behind home routers, so they come to us: they report their status
// (POST, every few seconds) and long-poll for commands (watch, stop). A viewer's
// watch request picks a ready agent, or joins the session already streaming that
// game. Viewers keep a session alive by asking for it; once nobody has for
// ViewerTimeout, the agent is told to stop.
//
// The state is in memory (one API replica), or shared by the replicas through Config.Store.
package relay

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Session states.
const (
	Pending   = "pending"   // queued for the agent, not picked up yet
	Starting  = "starting"  // the agent is launching the spectator and OBS
	Streaming = "streaming" // OBS publishes to MediaMTX
	Failed    = "error"
	Ended     = "ended"
)

var (
	ErrNoAgent = errors.New("aucun agent disponible pour le moment")
	ErrNoRelay = errors.New("tous les relais vidéo sont occupés, réessayez dans un instant")
	ErrInvalid = errors.New("requête invalide")
	ErrUnknown = errors.New("session inconnue")
	ErrEnded   = errors.New("session terminée")
)

// Timings; the zero Config uses the defaults below.
type Config struct {
	AgentTimeout  time.Duration // agent offline after this long without a status
	PickupTimeout time.Duration // a pending command not taken by then fails the session
	StartTimeout  time.Duration // starting without streaming by then fails the session
	ViewerTimeout time.Duration // no viewer asked for the session for this long: stop
	MaxDuration   time.Duration // hard stop
	Keep          time.Duration // ended/failed sessions stay readable this long
	PollWait      time.Duration // long-poll duration
	LostGrace     time.Duration // an agent may report no session this long after pickup
	PollEvery     time.Duration // with a Store: how often a long-poll looks for a command

	Store Store // nil: state in memory

	// Relays lists the URLs of the video relays that can take a stream. It is called with
	// the state locked, so it must answer from memory. nil: no choice, the agents and the
	// viewers use their own configuration.
	Relays        func() []string
	RelayCapacity int // streams per relay, default 1
}

func (c *Config) defaults() {
	def := func(d *time.Duration, v time.Duration) {
		if *d == 0 {
			*d = v
		}
	}
	def(&c.AgentTimeout, 20*time.Second)
	def(&c.PickupTimeout, 30*time.Second)
	def(&c.StartTimeout, 3*time.Minute)
	def(&c.ViewerTimeout, 60*time.Second)
	def(&c.MaxDuration, 2*time.Hour)
	def(&c.Keep, 10*time.Minute)
	def(&c.PollWait, 25*time.Second)
	def(&c.LostGrace, 15*time.Second)
	def(&c.PollEvery, 500*time.Millisecond)
	if c.RelayCapacity <= 0 {
		c.RelayCapacity = 1
	}
}

// AgentStatus is the part of the agent's GET /api/status the relay uses.
type AgentStatus struct {
	Enabled bool `json:"enabled"`
	Ready   bool `json:"ready"`
	LoL     struct {
		Available bool   `json:"available"`
		Phase     string `json:"phase,omitempty"`
	} `json:"lol"`
	OBS struct {
		Available bool `json:"available"`
		Streaming bool `json:"streaming"`
	} `json:"obs"`
	Session *AgentSession `json:"session"`
}

type AgentSession struct {
	GameID      int64  `json:"game_id"`
	StreamPath  string `json:"stream_path"`
	State       string `json:"state"`
	Error       string `json:"error,omitempty"`
	Following   string `json:"following,omitempty"`
	FollowError string `json:"follow_error,omitempty"`
}

// Target is a player for the spectator camera to follow (a participant of the game).
type Target struct {
	RiotID   string `json:"riot_id,omitempty"`  // "Name#TAG" (hidden players: what Riot's API gives)
	Champion string `json:"champion,omitempty"` // Data Dragon champion id ("MonkeyKing")
}

func (t Target) validate() error {
	switch {
	case t.RiotID == "" && t.Champion == "":
		return fmt.Errorf("%w: joueur à suivre vide", ErrInvalid)
	case len(t.RiotID) > 64 || strings.ContainsFunc(t.RiotID, func(r rune) bool { return r < 0x20 || r == 0x7f }):
		return fmt.Errorf("%w: riot_id", ErrInvalid)
	case t.Champion != "" && !reChampion.MatchString(t.Champion):
		return fmt.Errorf("%w: champion", ErrInvalid)
	}
	return nil
}

// WatchRequest is what a viewer sends (the game card's "watch" object, and optionally the
// player to follow).
type WatchRequest struct {
	Platform      string  `json:"platform"`
	GameID        int64   `json:"game_id"`
	EncryptionKey string  `json:"encryption_key"`
	Follow        *Target `json:"follow,omitempty"`
}

var (
	rePlatform = regexp.MustCompile(`^[A-Za-z]{2,4}[0-9]?$`)
	reKey      = regexp.MustCompile(`^[A-Za-z0-9+/=]{8,256}$`)
	reAgentID  = regexp.MustCompile(`^[a-z0-9_-]{1,64}$`)
	reChampion = regexp.MustCompile(`^[A-Za-z0-9]{1,32}$`)
)

func (r WatchRequest) validate() error {
	switch {
	case !rePlatform.MatchString(r.Platform):
		return fmt.Errorf("%w: platform", ErrInvalid)
	case r.GameID <= 0:
		return fmt.Errorf("%w: game_id", ErrInvalid)
	case !reKey.MatchString(r.EncryptionKey):
		return fmt.Errorf("%w: encryption_key", ErrInvalid)
	case r.Follow != nil:
		return r.Follow.validate()
	}
	return nil
}

func ValidAgentID(id string) bool { return reAgentID.MatchString(id) }

// Command is what an agent receives. Watch matches the agent's POST /api/watch body.
type Command struct {
	Type      string     `json:"type"` // watch | follow | stop
	SessionID string     `json:"session_id"`
	Watch     *WatchArgs `json:"watch,omitempty"`
	Follow    *Target    `json:"follow,omitempty"`
	// follow, stop: only if the agent's current session streams to this path.
	StreamPath string `json:"stream_path,omitempty"`
}

type WatchArgs struct {
	Platform      string  `json:"platform"`
	GameID        int64   `json:"game_id"`
	EncryptionKey string  `json:"encryption_key"`
	StreamPath    string  `json:"stream_path"`
	MediaMTXURL   string  `json:"mediamtx_url,omitempty"` // relay to publish to
	Follow        *Target `json:"follow,omitempty"`
}

// Session is what viewers see.
type Session struct {
	ID         string    `json:"id"`
	Platform   string    `json:"platform"`
	GameID     int64     `json:"game_id"`
	StreamPath string    `json:"stream_path"`
	RelayURL   string    `json:"relay_url,omitempty"` // where viewers read the stream
	State      string    `json:"state"`
	Error      string    `json:"error,omitempty"`
	CreatedAt  time.Time `json:"created_at"`

	// Camera: the player last asked for (any viewer: the last one wins) and what the game
	// actually follows ("" while pending), as the agent reports it.
	Follow      *Target `json:"follow,omitempty"`
	Following   string  `json:"following,omitempty"`
	FollowError string  `json:"follow_error,omitempty"`

	agentID   string
	key       string
	pickedAt  time.Time
	viewedAt  time.Time
	endedAt   time.Time
	streaming time.Time
}

func (s *Session) active() bool {
	return s.State == Pending || s.State == Starting || s.State == Streaming
}

type agentEntry struct {
	status  AgentStatus
	seen    time.Time
	queue   []Command
	wake    chan struct{} // closed and replaced when queue gets a command
	session string        // active session id, "" if none
	orphan  string        // stream path we already asked it to stop (unknown session)
}

// rePath matches the stream paths the relay hands out (platform-game).
var rePath = regexp.MustCompile(`^[a-z0-9]{2,5}-[0-9]+$`)

type Hub struct {
	cfg Config
	log *slog.Logger
	Now func() time.Time

	mu       sync.Mutex
	agents   map[string]*agentEntry
	sessions map[string]*Session
	byGame   map[string]string // platform/game -> active session id
}

func New(cfg Config, log *slog.Logger) *Hub {
	cfg.defaults()
	return &Hub{cfg: cfg, log: log, Now: time.Now,
		agents: map[string]*agentEntry{}, sessions: map[string]*Session{}, byGame: map[string]string{}}
}

func gameKey(platform string, id int64) string {
	return fmt.Sprintf("%s/%d", strings.ToLower(platform), id)
}

func newID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (h *Hub) agent(id string) *agentEntry {
	a := h.agents[id]
	if a == nil {
		a = &agentEntry{wake: make(chan struct{})}
		h.agents[id] = a
	}
	return a
}

func (h *Hub) push(a *agentEntry, c Command) {
	a.queue = append(a.queue, c)
	close(a.wake)
	a.wake = make(chan struct{})
}

func (h *Hub) online(a *agentEntry, now time.Time) bool { return now.Sub(a.seen) < h.cfg.AgentTimeout }

// end moves an active session to Failed or Ended and tells its agent to stop.
func (h *Hub) end(s *Session, state, msg string, now time.Time) {
	if !s.active() {
		return
	}
	s.State, s.Error, s.endedAt = state, msg, now
	delete(h.byGame, gameKey(s.Platform, s.GameID))
	if a := h.agents[s.agentID]; a != nil {
		if a.session == s.ID {
			a.session = ""
		}
		// Drop a watch still queued for it; otherwise ask the agent to stop it.
		kept := a.queue[:0]
		queued := false
		for _, c := range a.queue {
			if c.Type == "watch" && c.SessionID == s.ID {
				queued = true
				continue
			}
			kept = append(kept, c)
		}
		a.queue = kept
		if !queued {
			h.push(a, Command{Type: "stop", SessionID: s.ID, StreamPath: s.StreamPath})
		}
	}
	h.log.Info("session terminée", "session", s.ID, "agent", s.agentID, "state", state, "reason", msg)
}

// sweep applies the timeouts. Caller holds mu.
func (h *Hub) sweep(now time.Time) {
	for id, s := range h.sessions {
		if !s.active() {
			if now.Sub(s.endedAt) > h.cfg.Keep {
				delete(h.sessions, id)
			}
			continue
		}
		a := h.agents[s.agentID]
		switch {
		case a == nil || !h.online(a, now):
			h.end(s, Failed, "l'agent ne répond plus", now)
		case s.State == Pending && now.Sub(s.CreatedAt) > h.cfg.PickupTimeout:
			h.end(s, Failed, "l'agent n'a pas pris la demande", now)
		case s.State == Starting && now.Sub(s.pickedAt) > h.cfg.StartTimeout:
			h.end(s, Failed, "le lancement a pris trop de temps", now)
		case now.Sub(s.viewedAt) > h.cfg.ViewerTimeout:
			h.end(s, Ended, "plus aucun spectateur", now)
		case now.Sub(s.CreatedAt) > h.cfg.MaxDuration:
			h.end(s, Ended, "durée maximale atteinte", now)
		}
	}
}

// Sweep applies the timeouts; call it periodically.
func (h *Hub) Sweep() {
	_ = h.do(func() { h.sweep(h.Now()) }) // do logs the failure
}

// Report records an agent's status and follows its session.
func (h *Hub) Report(agentID string, st AgentStatus) error {
	return h.do(func() { h.report(agentID, st) })
}

func (h *Hub) report(agentID string, st AgentStatus) {
	now := h.Now()
	a := h.agent(agentID)
	if !h.online(a, now) {
		h.log.Info("agent en ligne", "agent", agentID, "ready", st.Ready)
	}
	a.status, a.seen = st, now

	s := h.sessions[a.session]
	if s == nil || !s.active() {
		// A relay stream we no longer know (API restarted): stop it once, nobody can find it.
		if as := st.Session; a.session == "" && as != nil && rePath.MatchString(as.StreamPath) && a.orphan != as.StreamPath {
			a.orphan = as.StreamPath
			h.push(a, Command{Type: "stop", StreamPath: as.StreamPath})
			h.log.Info("session orpheline arrêtée", "agent", agentID, "path", as.StreamPath)
		}
		h.sweep(now)
		return
	}
	if s.State == Pending {
		h.sweep(now)
		return
	}
	switch as := st.Session; {
	case as == nil || as.StreamPath != s.StreamPath:
		if now.Sub(s.pickedAt) > h.cfg.LostGrace {
			h.end(s, Failed, "la session s'est arrêtée sur l'agent", now)
		}
	case as.State == "error":
		h.end(s, Failed, as.Error, now)
	case as.State == "streaming":
		if s.State != Streaming {
			s.State, s.streaming = Streaming, now
			h.log.Info("session en direct", "session", s.ID, "agent", agentID, "path", s.StreamPath)
		}
	}
	if as := st.Session; as != nil && as.StreamPath == s.StreamPath {
		s.Following, s.FollowError = as.Following, as.FollowError
	}
	h.sweep(now)
}

// Poll waits for the agent's next command, up to the poll duration or ctx's end.
// nil, nil means nothing to do.
func (h *Hub) Poll(ctx context.Context, agentID string) (*Command, error) {
	ctx, cancel := context.WithTimeout(ctx, h.cfg.PollWait)
	defer cancel()
	// With a Store, the command may come from another replica: look again regularly.
	var again <-chan time.Time
	if h.cfg.Store != nil {
		t := time.NewTicker(h.cfg.PollEvery)
		defer t.Stop()
		again = t.C
	}
	for first := true; ; first = false {
		var cmd *Command
		var wake chan struct{}
		err := h.do(func() {
			now := h.Now()
			a := h.agent(agentID)
			// Later looks leave seen alone: nothing to write while nothing happens.
			if first || h.cfg.Store == nil {
				a.seen = now
			}
			wake = a.wake
			if len(a.queue) == 0 {
				return
			}
			c := a.queue[0]
			a.queue = a.queue[1:]
			if s := h.sessions[c.SessionID]; c.Type == "watch" && s != nil && s.State == Pending {
				s.State, s.pickedAt = Starting, now
			}
			cmd = &c
		})
		if err != nil || cmd != nil {
			return cmd, err
		}
		select {
		case <-wake:
		case <-again:
		case <-ctx.Done():
			return nil, nil
		}
	}
}

// Watch joins the active session for this game, or starts one on a ready agent.
func (h *Hub) Watch(r WatchRequest) (Session, error) {
	if err := r.validate(); err != nil {
		return Session{}, err
	}
	var out Session
	var err error
	if serr := h.do(func() { out, err = h.watch(r) }); serr != nil {
		return Session{}, serr
	}
	return out, err
}

func (h *Hub) watch(r WatchRequest) (Session, error) {
	now := h.Now()
	h.sweep(now)

	gk := gameKey(r.Platform, r.GameID)
	if s := h.sessions[h.byGame[gk]]; s != nil && s.active() {
		s.viewedAt = now
		if r.Follow != nil {
			h.follow(s, *r.Follow)
		}
		return *s, nil
	}

	// Ready agents, least recently used first would need history: sorted by id for now.
	var ids []string
	for id, a := range h.agents {
		if h.online(a, now) && a.status.Ready && a.session == "" && len(a.queue) == 0 {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return Session{}, ErrNoAgent
	}
	sort.Strings(ids)
	agentID := ids[0]
	relayURL, err := h.pickRelay()
	if err != nil {
		return Session{}, err
	}

	s := &Session{
		ID: newID(), Platform: strings.ToUpper(r.Platform), GameID: r.GameID,
		StreamPath: fmt.Sprintf("%s-%d", strings.ToLower(r.Platform), r.GameID),
		RelayURL:   relayURL,
		State:      Pending, CreatedAt: now, agentID: agentID, key: r.EncryptionKey, viewedAt: now,
		Follow: r.Follow,
	}
	h.sessions[s.ID], h.byGame[gk] = s, s.ID
	a := h.agents[agentID]
	a.session = s.ID
	h.push(a, Command{Type: "watch", SessionID: s.ID, Watch: &WatchArgs{
		Platform: s.Platform, GameID: s.GameID, EncryptionKey: r.EncryptionKey, StreamPath: s.StreamPath,
		MediaMTXURL: relayURL, Follow: r.Follow,
	}})
	h.log.Info("session créée", "session", s.ID, "agent", agentID, "game", gk, "path", s.StreamPath, "relay", relayURL)
	return *s, nil
}

// pickRelay returns the relay with the fewest streams among those with room. Caller holds mu.
func (h *Hub) pickRelay() (string, error) {
	if h.cfg.Relays == nil {
		return "", nil
	}
	load := map[string]int{}
	for _, s := range h.sessions {
		if s.active() {
			load[s.RelayURL]++
		}
	}
	best := ""
	for _, r := range h.cfg.Relays() {
		if load[r] < h.cfg.RelayCapacity && (best == "" || load[r] < load[best]) {
			best = r
		}
	}
	if best == "" {
		return "", ErrNoRelay
	}
	return best, nil
}

// Follow points the session's camera at t: whoever asks last wins.
func (h *Hub) Follow(id string, t Target) (Session, error) {
	if err := t.validate(); err != nil {
		return Session{}, err
	}
	var out Session
	var err error
	if serr := h.do(func() { out, err = h.followSession(id, t) }); serr != nil {
		return Session{}, serr
	}
	return out, err
}

func (h *Hub) followSession(id string, t Target) (Session, error) {
	now := h.Now()
	h.sweep(now)
	s := h.sessions[id]
	if s == nil {
		return Session{}, ErrUnknown
	}
	if !s.active() {
		return *s, ErrEnded
	}
	s.viewedAt = now
	h.follow(s, t)
	return *s, nil
}

// follow records t and gets it to the agent: in the watch still queued, or as a command.
// Caller holds mu.
func (h *Hub) follow(s *Session, t Target) {
	s.Follow, s.Following, s.FollowError = &t, "", ""
	a := h.agents[s.agentID]
	if a == nil {
		return
	}
	for i, c := range a.queue {
		if c.Type == "watch" && c.SessionID == s.ID {
			a.queue[i].Watch.Follow = &t
			return
		}
	}
	h.push(a, Command{Type: "follow", SessionID: s.ID, StreamPath: s.StreamPath, Follow: &t})
	h.log.Info("suivi demandé", "session", s.ID, "joueur", t.RiotID, "champion", t.Champion)
}

// Get returns a session and counts the call as a viewer being there.
func (h *Hub) Get(id string) (Session, error) {
	var out Session
	var err error
	if serr := h.do(func() { out, err = h.get(id) }); serr != nil {
		return Session{}, serr
	}
	return out, err
}

func (h *Hub) get(id string) (Session, error) {
	now := h.Now()
	h.sweep(now)
	s := h.sessions[id]
	if s == nil {
		return Session{}, ErrUnknown
	}
	if s.active() {
		s.viewedAt = now
	}
	return *s, nil
}

// Availability counts online agents and those ready for a new session.
type Availability struct {
	Online int `json:"online"`
	Ready  int `json:"ready"`
}

func (h *Hub) Available() (Availability, error) {
	var av Availability
	err := h.do(func() {
		now := h.Now()
		for _, a := range h.agents {
			if h.online(a, now) {
				av.Online++
				if a.status.Ready && a.session == "" && len(a.queue) == 0 {
					av.Ready++
				}
			}
		}
	})
	return av, err
}
