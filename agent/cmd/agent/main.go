// Command agent is the Windows spectator agent: it launches the LoL spectator
// through the local League client and streams it with OBS (WHIP) to MediaMTX.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/kluthen/lol-mobile-watch/agent/internal/agent"
	"github.com/kluthen/lol-mobile-watch/agent/internal/central"
	"github.com/kluthen/lol-mobile-watch/agent/internal/config"
	"github.com/kluthen/lol-mobile-watch/agent/internal/gamelog"
	"github.com/kluthen/lol-mobile-watch/agent/internal/lcu"
	"github.com/kluthen/lol-mobile-watch/agent/internal/obs"
	"github.com/kluthen/lol-mobile-watch/agent/internal/proc"
	"github.com/kluthen/lol-mobile-watch/agent/internal/replay"
	"github.com/kluthen/lol-mobile-watch/agent/internal/web"
)

var version = "dev"

func main() {
	cfgPath := flag.String("config", config.DefaultPath(), "fichier de configuration (créé avec les valeurs par défaut s'il manque)")
	showVersion := flag.Bool("version", false, "affiche la version")
	setupOBS := flag.Bool("setup-obs", false, "construit la scène OBS (obs_scene) puis quitte")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if *setupOBS {
		if err := setupScene(*cfgPath); err != nil {
			log.Error("scène OBS", "err", err)
			os.Exit(1)
		}
		return
	}
	if err := run(*cfgPath, log); err != nil {
		log.Error("arrêt", "err", err)
		os.Exit(1)
	}
}

// setupScene builds the agent's OBS scene (what each watch also does), to check OBS at install.
func setupScene(cfgPath string) error {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return err
	}
	if cfg.OBSScene == "" {
		return errors.New("obs_scene est vide")
	}
	o := obs.New(cfg.OBSURL, cfg.OBSPassword)
	defer o.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := o.EnsureScene(ctx, cfg.OBSScene); err != nil {
		return err
	}
	fmt.Printf("scène %q prête (capture %q)\n", cfg.OBSScene, obs.GameInput)
	return nil
}

func run(cfgPath string, log *slog.Logger) error {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return err
	}
	if host, _, err := net.SplitHostPort(cfg.Listen); err == nil {
		if ip := net.ParseIP(host); (ip == nil || !ip.IsLoopback()) && cfg.APIToken == "" {
			log.Warn("écoute hors loopback sans api_token: seules les requêtes locales seront acceptées", "listen", cfg.Listen)
		}
	}
	state := config.LoadState(cfg.Path())

	lol := lcu.New(cfg.LoLDir)
	o := obs.New(cfg.OBSURL, cfg.OBSPassword)
	defer o.Close()

	// Watch the spectator game itself (Windows only: on Linux there is no game to watch).
	var gameFailure func(time.Time) string
	var gameRunning func() bool
	var prepare func() error
	if runtime.GOOS == "windows" {
		gameFailure = func(since time.Time) string { return gamelog.Failure(lol.Dir, since) }
		gameRunning = proc.GameRunning
		prepare = func() error { return replay.Enable(lol.Dir) } // camera control at next launch
	}

	a := agent.New(lol, o, state.Enabled, agent.Options{
		MediaMTXURL:       cfg.MediaMTXURL,
		MediaMTXPublicURL: cfg.MediaMTXPublicURL,
		MediaMTXBearer:    cfg.MediaMTXBearer,
		DefaultPath:       cfg.StreamPath,
		OBSScene:          cfg.OBSScene,
		KillGame:          proc.KillGame,
		GameFailure:       gameFailure,
		GameRunning:       gameRunning,
		Camera:            replay.New(),
		PrepareLaunch:     prepare,
		SaveEnabled: func(on bool) error {
			return config.SaveState(cfg.Path(), config.State{Enabled: on})
		},
	}, log)

	log.Info("agent démarré", "version", version, "config", cfg.Path(), "agent_id", cfg.AgentID,
		"lol_dir", lol.Dir, "obs", cfg.OBSURL, "mediamtx", cfg.MediaMTXURL, "enabled", state.Enabled)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go a.Run(ctx)
	go central.Run(ctx, central.Config{URL: cfg.CentralURL, Token: cfg.CentralToken, AgentID: cfg.AgentID}, a, log)

	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           (&web.Server{Agent: a, Token: cfg.APIToken}).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	log.Info("interface web", "url", "http://"+cfg.Listen)

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
