// Package agent holds the agent's state machine: availability of LoL and OBS,
// the global on/off switch, and the watch session (spectate + stream).
package agent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/kluthen/lol-mobile-watch/agent/internal/obs"
	"github.com/kluthen/lol-mobile-watch/agent/internal/replay"
)

// Camera points the spectator camera at a player (real: replay.Client).
type Camera interface {
	Follow(ctx context.Context, t replay.Target) (string, error)
}

// LoL is the local League client (real: lcu.Client).
type LoL interface {
	Phase(ctx context.Context) (string, error)
	Launch(ctx context.Context, gameID int64) error
	Restart(ctx context.Context) error
}

// OBS is the local OBS (real: obs.Client).
type OBS interface {
	Status(ctx context.Context) (obs.Status, error)
	ConfigureWHIP(ctx context.Context, server, bearer string) error
	EnsureScene(ctx context.Context, name string) error
	SetScene(ctx context.Context, name string) error
	StartStream(ctx context.Context) error
	StopStream(ctx context.Context) error
	WaitStreaming(ctx context.Context, want bool) error
}

type Options struct {
	MediaMTXURL       string // publish (WHIP)
	MediaMTXPublicURL string // read (WHEP), shown to users; empty = MediaMTXURL
	MediaMTXBearer    string
	DefaultPath       string
	OBSScene          string
	KillGame          func() error
	SaveEnabled       func(bool) error
	PollInterval      time.Duration

	// Watching the launched game (nil: not checked). GameFailure gives why the game launched at
	// or after a time gave up ("" while it has not); GameRunning whether its process exists.
	GameFailure func(since time.Time) string
	GameRunning func() bool
	// How long after the launch a missing game process counts as closed (default 30 s).
	GameGrace time.Duration

	// Camera control (nil: follow requests fail). PrepareLaunch runs before each launch, to turn
	// the game's Replay API on; its failure is only logged.
	Camera        Camera
	PrepareLaunch func() error
}

// Errors mapped to HTTP statuses by the web layer.
var (
	ErrDisabled    = errors.New("agent désactivé")
	ErrBusy        = errors.New("une session est déjà en cours")
	ErrUnavailable = errors.New("client League ou OBS indisponible")
	ErrInvalid     = errors.New("requête invalide")
	ErrNoSession   = errors.New("aucune session en cours")
)

type WatchRequest struct {
	Platform      string `json:"platform"`       // EUW1, NA1, KR…
	GameID        int64  `json:"game_id"`        // spectator-v5 gameId
	EncryptionKey string `json:"encryption_key"` // spectator-v5 observers.encryptionKey
	StreamPath    string `json:"stream_path,omitempty"`
	// Relay chosen by the central API for this session, instead of the configured one. Never
	// read from a request body: the publish password goes to it.
	MediaMTXURL string `json:"-"`
	// Player the camera follows once the game has loaded (optional).
	Follow *replay.Target `json:"follow,omitempty"`
}

var (
	rePlatform = regexp.MustCompile(`^[A-Za-z]{2,4}[0-9]?$`)
	reKey      = regexp.MustCompile(`^[A-Za-z0-9+/=]{8,256}$`)
	rePath     = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	reChampion = regexp.MustCompile(`^[A-Za-z0-9]{1,32}$`)
)

// ValidTarget rejects empty or odd targets (they only ever reach the Replay API as JSON).
func ValidTarget(t replay.Target) error {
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

// Validate rejects anything that could inject into the spectator command line.
func (r WatchRequest) Validate() error {
	switch {
	case !rePlatform.MatchString(r.Platform):
		return fmt.Errorf("%w: platform %q", ErrInvalid, r.Platform)
	case r.GameID <= 0:
		return fmt.Errorf("%w: game_id", ErrInvalid)
	case !reKey.MatchString(r.EncryptionKey):
		return fmt.Errorf("%w: encryption_key", ErrInvalid)
	case r.StreamPath != "" && !rePath.MatchString(r.StreamPath):
		return fmt.Errorf("%w: stream_path %q", ErrInvalid, r.StreamPath)
	case r.Follow != nil:
		return ValidTarget(*r.Follow)
	}
	return nil
}

type Session struct {
	Platform   string    `json:"platform"`
	GameID     int64     `json:"game_id"`
	StreamPath string    `json:"stream_path"`
	WHIPURL    string    `json:"whip_url"`
	WHEPURL    string    `json:"whep_url"`
	State      string    `json:"state"` // starting | streaming | error
	Error      string    `json:"error,omitempty"`
	StartedAt  time.Time `json:"started_at"`

	Follow      *replay.Target `json:"follow,omitempty"`       // player asked for
	Following   string         `json:"following,omitempty"`    // selection the game took ("" = pending)
	FollowError string         `json:"follow_error,omitempty"` // why it could not
}

type LoLStatus struct {
	Available bool   `json:"available"`
	Phase     string `json:"phase,omitempty"`
	Error     string `json:"error,omitempty"`
}

type OBSStatus struct {
	Available bool `json:"available"`
	obs.Status
	Error string `json:"error,omitempty"`
}

type Status struct {
	Enabled   bool      `json:"enabled"`
	Ready     bool      `json:"ready"` // enabled + LoL + OBS + no session
	LoL       LoLStatus `json:"lol"`
	OBS       OBSStatus `json:"obs"`
	Session   *Session  `json:"session"`
	CheckedAt time.Time `json:"checked_at"`
}

type Agent struct {
	lol  LoL
	obs  OBS
	opts Options
	log  *slog.Logger

	mu      sync.Mutex
	enabled bool
	lolSt   LoLStatus
	obsSt   OBSStatus
	session *Session
	checked time.Time
	// The agent launched a spectator game and the client has not been seen idle since. Only
	// then may it be restarted: "Reconnect" otherwise means the owner's own game.
	spectated bool
	opMu      sync.Mutex // serializes Watch/Stop
	camMu     sync.Mutex // serializes camera changes
}

func New(lol LoL, o OBS, enabled bool, opts Options, log *slog.Logger) *Agent {
	if opts.PollInterval == 0 {
		opts.PollInterval = 3 * time.Second
	}
	if opts.GameGrace == 0 {
		opts.GameGrace = 30 * time.Second
	}
	if opts.KillGame == nil {
		opts.KillGame = func() error { return nil }
	}
	if opts.SaveEnabled == nil {
		opts.SaveEnabled = func(bool) error { return nil }
	}
	return &Agent{lol: lol, obs: o, opts: opts, log: log, enabled: enabled}
}

// Run polls LoL and OBS availability until ctx is done.
func (a *Agent) Run(ctx context.Context) {
	t := time.NewTicker(a.opts.PollInterval)
	defer t.Stop()
	for {
		a.Refresh(ctx)
		a.applyFollow(ctx)
		a.recoverClient(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (a *Agent) Refresh(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	var ls LoLStatus
	if phase, err := a.lol.Phase(ctx); err != nil {
		ls.Error = err.Error()
	} else {
		ls.Available, ls.Phase = true, phase
	}
	var ob OBSStatus
	if st, err := a.obs.Status(ctx); err != nil {
		ob.Error = err.Error()
	} else {
		ob.Available, ob.Status = true, st
	}

	s, started := a.update(ls, ob)
	// The spectator game gave up or closed: without it, OBS would stream whatever is on screen.
	if s != nil {
		if reason := a.gameGone(started); reason != "" {
			a.abort(ctx, s, reason)
		}
	}
}

// update stores the polled statuses and returns the session if it is starting or streaming.
func (a *Agent) update(ls LoLStatus, ob OBSStatus) (*Session, time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if ls.Available != a.lolSt.Available || ob.Available != a.obsSt.Available {
		a.log.Info("disponibilité", "lol", ls.Available, "obs", ob.Available)
	}
	a.lolSt, a.obsSt, a.checked = ls, ob, time.Now()
	s := a.session
	// The stream died on its own (OBS stopped, network…): flag the session.
	if s != nil && s.State == "streaming" && ob.Available && !ob.Streaming {
		s.State, s.Error = "error", "le stream OBS s'est arrêté"
	}
	if s == nil || (s.State != "starting" && s.State != "streaming") {
		return nil, time.Time{}
	}
	return s, s.StartedAt
}

func (a *Agent) gameGone(started time.Time) string {
	if a.opts.GameFailure != nil {
		if r := a.opts.GameFailure(started); r != "" {
			return r
		}
	}
	if a.opts.GameRunning != nil && time.Since(started) > a.opts.GameGrace && !a.opts.GameRunning() {
		return "le jeu spectateur s'est fermé"
	}
	return ""
}

// abort fails session s (if still current), stops the stream and closes the game (and its
// error box). The session stays, in error, until Stop.
func (a *Agent) abort(ctx context.Context, s *Session, reason string) {
	a.mu.Lock()
	if a.session != s || s.State == "error" {
		a.mu.Unlock()
		return
	}
	s.State, s.Error = "error", reason
	a.mu.Unlock()
	a.log.Warn("session interrompue", "game", s.GameID, "path", s.StreamPath, "reason", reason)

	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	if st, err := a.obs.Status(ctx); err == nil && st.Streaming {
		if err := a.obs.StopStream(ctx); err != nil {
			a.log.Warn("arrêt du stream", "err", err)
		}
	}
	if err := a.opts.KillGame(); err != nil {
		a.log.Warn("fermeture du jeu", "err", err)
	}
}

// recoverClient restarts the League client when a spectator game the agent closed left it in
// "Reconnect", where it refuses any other game.
func (a *Agent) recoverClient(ctx context.Context) {
	if !a.opMu.TryLock() {
		return
	}
	defer a.opMu.Unlock()

	a.mu.Lock()
	idle := a.session == nil || a.session.State == "error"
	if idle && a.lolSt.Phase == "None" {
		a.spectated = false
	}
	stuck := idle && a.spectated && a.lolSt.Phase == "Reconnect"
	a.mu.Unlock()
	if !stuck {
		return
	}
	a.log.Info("client League bloqué après le spectateur: redémarrage")
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	if err := a.lol.Restart(ctx); err != nil {
		a.log.Warn("redémarrage du client League", "err", err)
	}
}

func (a *Agent) Status() Status {
	a.mu.Lock()
	defer a.mu.Unlock()
	st := Status{Enabled: a.enabled, LoL: a.lolSt, OBS: a.obsSt, CheckedAt: a.checked}
	if a.session != nil {
		s := *a.session
		st.Session = &s
	}
	st.Ready = st.Enabled && st.LoL.Available && st.LoL.Phase != "Reconnect" && st.OBS.Available && st.Session == nil
	return st
}

func (a *Agent) SetEnabled(ctx context.Context, on bool) error {
	if !on {
		if err := a.Stop(ctx); err != nil {
			a.log.Warn("arrêt de session à la désactivation", "err", err)
		}
	}
	a.mu.Lock()
	a.enabled = on
	a.mu.Unlock()
	a.log.Info("agent", "enabled", on)
	return a.opts.SaveEnabled(on)
}

func (a *Agent) streamURLs(relay, path string) (whip, whep string) {
	in, pub := a.opts.MediaMTXURL, a.opts.MediaMTXPublicURL
	if pub == "" {
		pub = in
	}
	if relay != "" { // the relay is published to and read from at the same address
		in, pub = relay, relay
	}
	return strings.TrimRight(in, "/") + "/" + path + "/whip",
		strings.TrimRight(pub, "/") + "/" + path + "/whep"
}

// Watch launches the spectator for the given game and streams it to MediaMTX.
func (a *Agent) Watch(ctx context.Context, r WatchRequest) (*Session, error) {
	if err := r.Validate(); err != nil {
		return nil, err
	}
	a.opMu.Lock()
	defer a.opMu.Unlock()

	a.Refresh(ctx)
	st := a.Status()
	switch {
	case !st.Enabled:
		return nil, ErrDisabled
	case st.Session != nil && st.Session.State != "error":
		return nil, ErrBusy
	case !st.LoL.Available || !st.OBS.Available:
		return nil, fmt.Errorf("%w: lol=%v obs=%v", ErrUnavailable, st.LoL.Available, st.OBS.Available)
	}

	path := r.StreamPath
	if path == "" {
		path = a.opts.DefaultPath
	}
	whip, whep := a.streamURLs(r.MediaMTXURL, path)
	s := &Session{
		Platform: strings.ToUpper(r.Platform), GameID: r.GameID, StreamPath: path,
		WHIPURL: whip, WHEPURL: whep, State: "starting", StartedAt: time.Now(), Follow: r.Follow,
	}
	a.setSession(s)
	a.log.Info("watch", "platform", s.Platform, "game", s.GameID, "path", path)

	fail := func(step string, err error) (*Session, error) {
		err = fmt.Errorf("%s: %w", step, err)
		a.log.Error("watch échoué", "err", err)
		a.mu.Lock()
		s.State, s.Error = "error", err.Error()
		a.mu.Unlock()
		cp := *s
		return &cp, err
	}

	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	if st.OBS.Streaming { // leftover stream: restart it on the new path
		_ = a.obs.StopStream(ctx)
		_ = a.obs.WaitStreaming(ctx, false)
	}
	if err := a.obs.ConfigureWHIP(ctx, whip, a.opts.MediaMTXBearer); err != nil {
		return fail("configuration WHIP d'OBS", err)
	}
	if a.opts.OBSScene != "" {
		// A scene that cannot be built (no game capture outside Windows…) may still exist as
		// set up by hand: only SetScene decides.
		if err := a.obs.EnsureScene(ctx, a.opts.OBSScene); err != nil {
			a.log.Warn("construction de la scène OBS", "scene", a.opts.OBSScene, "err", err)
		}
		if err := a.obs.SetScene(ctx, a.opts.OBSScene); err != nil {
			return fail("scène OBS", err)
		}
	}
	if a.opts.PrepareLaunch != nil {
		if err := a.opts.PrepareLaunch(); err != nil {
			a.log.Warn("préparation du lancement (Replay API)", "err", err)
		}
	}
	if err := a.lol.Launch(ctx, r.GameID); err != nil {
		return fail("lancement du spectateur", err)
	}
	a.mu.Lock()
	a.spectated = true
	a.mu.Unlock()
	if err := a.obs.StartStream(ctx); err != nil {
		return fail("démarrage du stream", err)
	}
	if err := a.obs.WaitStreaming(ctx, true); err != nil {
		return fail("démarrage du stream", err)
	}

	a.mu.Lock()
	s.State = "streaming"
	cp := *s
	a.mu.Unlock()
	return &cp, nil
}

// Stop ends the stream and closes the spectator game. No-op without a session.
func (a *Agent) Stop(ctx context.Context) error {
	a.opMu.Lock()
	defer a.opMu.Unlock()
	a.mu.Lock()
	s := a.session
	a.mu.Unlock()
	if s == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	var errs []error
	if st, err := a.obs.Status(ctx); err == nil && st.Streaming {
		if err := a.obs.StopStream(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	if err := a.opts.KillGame(); err != nil {
		errs = append(errs, fmt.Errorf("fermeture du jeu: %w", err))
	}
	a.setSession(nil)
	a.log.Info("stop", "game", s.GameID)
	return errors.Join(errs...)
}

// Follow asks the camera to follow t in the current session. It is applied by the next
// applyFollow (right away here, then every poll while the game loads).
func (a *Agent) Follow(ctx context.Context, t replay.Target) error {
	if err := ValidTarget(t); err != nil {
		return err
	}
	a.mu.Lock()
	s := a.session
	if s == nil || (s.State != "starting" && s.State != "streaming") {
		a.mu.Unlock()
		return ErrNoSession
	}
	s.Follow, s.Following, s.FollowError = &t, "", ""
	a.mu.Unlock()
	a.log.Info("suivre", "joueur", t.String(), "game", s.GameID)
	go a.applyFollow(context.WithoutCancel(ctx))
	return nil
}

// applyFollow points the camera at the requested player if it is not done yet. While the game
// loads it waits for the next call; other failures are reported in the session.
func (a *Agent) applyFollow(ctx context.Context) {
	if a.opts.Camera == nil {
		return
	}
	a.camMu.Lock()
	defer a.camMu.Unlock()

	a.mu.Lock()
	s := a.session
	if s == nil || (s.State != "starting" && s.State != "streaming") || s.Follow == nil || s.Following != "" || s.FollowError != "" {
		a.mu.Unlock()
		return
	}
	t := *s.Follow
	a.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	name, err := a.opts.Camera.Follow(ctx, t)
	if errors.Is(err, replay.ErrNotReady) {
		return
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if a.session != s || s.Follow == nil || *s.Follow != t { // changed meanwhile: next call
		return
	}
	if err != nil {
		s.FollowError = err.Error()
		a.log.Warn("caméra", "joueur", t.String(), "err", err)
		return
	}
	s.Following = name
	a.log.Info("caméra sur le joueur", "joueur", t.String(), "selection", name)
}

func (a *Agent) setSession(s *Session) {
	a.mu.Lock()
	a.session = s
	a.mu.Unlock()
}
