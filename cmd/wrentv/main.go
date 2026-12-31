// Command wrentv runs the Wren TV media server.
//
//	wrentv                run in the foreground
//	wrentv install        install as a system service (systemd / launchd / Windows service)
//	wrentv uninstall|start|stop|restart|status
//	wrentv version
//
// Flags: -data <dir> (default: platform data dir, or $WRENTV_DATA_DIR), -v (debug logs)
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
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
	"time"

	"github.com/kardianos/service"

	"github.com/LTAGROUP/wrentv/internal/api"
	"github.com/LTAGROUP/wrentv/internal/auth"
	"github.com/LTAGROUP/wrentv/internal/backup"
	"github.com/LTAGROUP/wrentv/internal/bingecat"
	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/direct"
	"github.com/LTAGROUP/wrentv/internal/idle"
	"github.com/LTAGROUP/wrentv/internal/images"
	"github.com/LTAGROUP/wrentv/internal/library"
	"github.com/LTAGROUP/wrentv/internal/livetv"
	"github.com/LTAGROUP/wrentv/internal/logbuf"
	"github.com/LTAGROUP/wrentv/internal/markers"
	"github.com/LTAGROUP/wrentv/internal/mdblist"
	"github.com/LTAGROUP/wrentv/internal/metadata/omdb"
	"github.com/LTAGROUP/wrentv/internal/metadata/tmdb"
	"github.com/LTAGROUP/wrentv/internal/onlinesubs"
	"github.com/LTAGROUP/wrentv/internal/ops"
	"github.com/LTAGROUP/wrentv/internal/safe"
	"github.com/LTAGROUP/wrentv/internal/simkl"
	"github.com/LTAGROUP/wrentv/internal/stream"
	"github.com/LTAGROUP/wrentv/internal/streaming"
	"github.com/LTAGROUP/wrentv/internal/sysstat"
	"github.com/LTAGROUP/wrentv/internal/thumbs"
	"github.com/LTAGROUP/wrentv/internal/tracking"
	"github.com/LTAGROUP/wrentv/internal/trakt"
	"github.com/LTAGROUP/wrentv/internal/webhook"
)

var version = "0.1.0-dev"

var logs *logbuf.Buffer

// errRestart ends the run so the service manager or Docker starts it again.
var errRestart = errors.New("restart requested")

func main() {
	dataDir := flag.String("data", config.DefaultDataDir(), "data directory")
	verbose := flag.Bool("v", false, "debug logging")
	flag.Parse()

	level := slog.LevelInfo
	if *verbose || config.Getenv("DEBUG") != "" {
		level = slog.LevelDebug
	}
	// The latest records are also kept, with secrets removed, for the console.
	var levelVar slog.LevelVar
	levelVar.Set(level)
	logs = logbuf.New(&levelVar)
	slog.SetDefault(slog.New(logs.Handler(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: &levelVar}))))

	prg := &program{dataDir: *dataDir}
	svcArgs := []string{"-data", *dataDir}
	svc, err := service.New(prg, &service.Config{
		Name:        "wrentv",
		DisplayName: "Wren TV Media Server",
		Description: "Wren TV personal media server",
		Arguments:   svcArgs,
		Option: service.KeyValue{
			"UserService": false,
			"Restart":     "on-failure",
			"OnFailure":   "restart", // Windows: start again after a crash
		},
	})
	if err != nil {
		slog.Error("service setup", "err", err)
		os.Exit(1)
	}

	if cmd := flag.Arg(0); cmd != "" {
		switch cmd {
		case "version":
			fmt.Println("Wren TV", version)
			return
		case "status":
			st, err := svc.Status()
			if err != nil {
				fmt.Println("status:", err)
				os.Exit(1)
			}
			fmt.Println(map[service.Status]string{service.StatusRunning: "running", service.StatusStopped: "stopped"}[st])
			return
		case "install", "uninstall", "start", "stop", "restart":
			if err := service.Control(svc, cmd); err != nil {
				fmt.Fprintf(os.Stderr, "%s failed: %v\n", cmd, err)
				os.Exit(1)
			}
			fmt.Printf("wrentv: %s ok\n", cmd)
			return
		default:
			fmt.Fprintf(os.Stderr, "unknown command %q\n", cmd)
			os.Exit(2)
		}
	}
	if err := svc.Run(); err != nil {
		slog.Error("Wren TV stopped", "err", err)
		os.Exit(1)
	}
}

type program struct {
	dataDir string
	cancel  context.CancelFunc
	done    chan struct{}
}

func (p *program) Start(s service.Service) error {
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	p.done = make(chan struct{})
	ready := make(chan error, 1)
	go func() {
		defer close(p.done)
		if err := run(ctx, p.dataDir, ready); errors.Is(err, errRestart) {
			// A failing exit is what brings a service or container back.
			os.Exit(3)
		} else if err != nil {
			slog.Error("server error", "err", err)
			if service.Interactive() {
				os.Exit(1)
			}
		}
	}()
	if service.Interactive() {
		go func() {
			sig := make(chan os.Signal, 1)
			signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
			<-sig
			slog.Info("shutting down")
			cancel()
			<-p.done
			os.Exit(0)
		}()
	}
	select {
	case err := <-ready:
		return err
	case <-time.After(30 * time.Second):
		return nil
	}
}

func (p *program) Stop(s service.Service) error {
	if p.cancel != nil {
		p.cancel()
		select {
		case <-p.done:
		case <-time.After(15 * time.Second):
		}
	}
	return nil
}

func run(ctx context.Context, dataDir string, ready chan<- error) error {
	// A restore chosen in the console is put in place before anything reads
	// the settings or opens the database.
	restored, err := backup.ApplyPending(dataDir)
	if err != nil {
		slog.Error("couldn't restore the backup", "err", err)
		ready <- err
		return err
	}
	if restored {
		slog.Info("restored from a backup")
	}
	cfg, err := config.Load(dataDir)
	if err != nil {
		ready <- err
		return err
	}
	slog.Info("starting Wren TV", "version", version, "data", dataDir, "listen", cfg.Listen)

	d, err := db.Open(dataDir)
	if err != nil {
		ready <- err
		return err
	}
	defer d.Close()

	events := ops.New(d)
	opsCtx, stopOps := context.WithCancel(context.Background())
	go events.Run(opsCtx)
	// Last out: what shutting down records is still written.
	defer func() { stopOps(); events.Wait(5 * time.Second) }()
	safe.OnPanic(func(task string, err error, _ string) {
		events.Record(ops.Event{Level: ops.Error, Area: ops.Server, Kind: ops.Crash, Key: task,
			Message: "A background task crashed and was restarted: " + task, Link: "/problems/logs", Detail: map[string]any{"error": err.Error()}})
	})

	tm := tmdb.New(cfg.Metadata.TMDBAPIKey, cfg.Metadata.Language, d)
	tm.AllowAdult = func() bool { return cfg.Snapshot().Metadata.AllowAdult }
	if !tm.Enabled() {
		slog.Warn("no TMDB API key configured: items will use names parsed from files (set metadata.tmdb_api_key)")
	}
	hub := library.NewHub()
	scanner := library.NewScanner(d, tm, hub, library.Options{
		FFprobe: cfg.Transcode.FFprobePath, MatchWorkers: cfg.Metadata.Workers, ProbeWorkers: cfg.Scanner.ProbeWorkers,
	})
	analyzer := markers.New(d, cfg.Transcode.FFmpegPath, func() bool { return cfg.Snapshot().Markers.Fingerprint })
	scanner.OnProbed = analyzer.Kick
	scanner.Start(ctx)

	watcher := library.NewWatcher(scanner, d, time.Duration(cfg.Scanner.PollSec)*time.Second)
	if cfg.Scanner.Watch {
		safe.Loop(ctx, "folder watcher", watcher.Run)
	}
	if cfg.Scanner.IntervalMin > 0 {
		safe.Loop(ctx, "library scans", func(ctx context.Context) {
			scanner.Periodic(ctx, time.Duration(cfg.Scanner.IntervalMin)*time.Minute)
		})
	}

	hw := stream.DetectHW(cfg.Transcode.FFmpegPath, cfg.Transcode.HWAccel, cfg.Transcode.VAAPIDevice)
	var srv *api.Server // set below; sessions only exist once it serves
	streams := stream.NewManager(stream.Config{
		OnEnd: func(s *stream.Session, why string) {
			if srv != nil {
				srv.SessionEnded(s, why)
			}
		},
		OnSourceFailed: func(s *stream.Session, err error) bool { return srv != nil && srv.SourceFailed(s, err) },
		FFmpeg:         cfg.Transcode.FFmpegPath, FFprobe: cfg.Transcode.FFprobePath, ScratchDir: cfg.Transcode.ScratchDir, HW: hw,
		SubtitleDir: filepath.Join(cfg.DataDir, "cache", "subtitles"),
		Ops:         events,
		Limits: func() stream.Limits {
			t := cfg.Snapshot().Transcode
			return stream.Limits{MaxTranscodes: t.MaxTranscodes, AheadSec: t.AheadSec, KeepBehindSec: t.KeepBehindSec}
		},
		Detect: func() stream.HW {
			t := cfg.Snapshot().Transcode
			return stream.DetectHW(t.FFmpegPath, t.HWAccel, t.VAAPIDevice)
		},
	})

	_, portStr, _ := net.SplitHostPort(cfg.Listen)
	port, _ := strconv.Atoi(portStr)
	serverInfo := func() webhook.Server {
		snap := cfg.Snapshot()
		url := snap.PublicURL
		if url == "" {
			if urls := api.LocalURLs(cfg); len(urls) > 0 {
				url = urls[0]
			}
		}
		return webhook.Server{ID: cfg.MachineID, Name: snap.ServerName, URL: url}
	}
	hooks := webhook.New(func() []config.WebhookConfig { return cfg.Snapshot().Webhooks })
	streamer := streaming.New(streaming.Deps{Cfg: cfg, DB: d, TMDB: tm, Scanner: scanner, Hub: hub, Hooks: hooks, Server: serverInfo, HTTPPort: port, Ops: events})
	streamer.Start(ctx)
	simklApp := simkl.New(func() string { return cfg.Snapshot().Simkl.ClientID }, version)
	simklApp.ClientSecret = func() string { return cfg.Snapshot().Simkl.ClientSecret }
	tracker := tracking.New(d, simklApp, hooks, serverInfo)
	tracker.Trakt = trakt.New(func() string { return cfg.Snapshot().Trakt.ClientID }, func() string { return cfg.Snapshot().Trakt.ClientSecret }, version)
	tracker.MDBList = mdblist.New(func() string { return cfg.Snapshot().MDBList.ClientID }, version)
	tracker.Bingecat = bingecat.New(func() string { return cfg.Snapshot().Bingecat.ClientID }, func() string { return cfg.Snapshot().Bingecat.ClientSecret }, version)
	tracker.AddTitle = func(ctx context.Context, userID, kind string, tmdbID int) (*db.Item, error) {
		if u, err := d.UserByID(ctx, userID); err != nil || !u.AllowStreaming || !streamer.Active() {
			return nil, err
		}
		return streamer.AddTitle(ctx, kind, tmdbID)
	}
	marksEvents, _ := hub.Subscribe()
	tracker.ApplyMarksOn(ctx, marksEvents)
	if cfg.Streaming.Enabled && !streamer.Active() {
		slog.Warn("streaming is enabled but needs a debrid API key and a TMDB key to work")
	}

	live := livetv.New(cfg, dataDir)
	live.FFmpeg = cfg.Transcode.FFmpegPath
	live.Ops = events
	live.Start(ctx)

	srv = &api.Server{
		Version: version, Cfg: cfg, DB: d, Scanner: scanner, Watcher: watcher, TMDB: tm, Streams: streams,
		OMDb: omdb.New(func() string { return cfg.Snapshot().Metadata.OMDbAPIKey }, d), Markers: analyzer,
		Community: markers.NewCommunity(d, func() bool { return cfg.Snapshot().Markers.Community }),
		Subtitles: onlinesubs.New(func() config.SubtitlesConfig { return cfg.Snapshot().Subtitles }, "WrenTV v"+version),
		Streaming: streamer, LiveTV: live, Hub: hub, Hooks: hooks, Tracking: tracker, Images: images.New(filepath.Join(dataDir, "images")),
		Thumbs: thumbs.New(filepath.Join(cfg.DataDir, "cache", "thumbs"), cfg.Transcode.FFmpegPath),
		Sys:    sysstat.Start(), Ops: events,
	}
	srv.ExpectPickUp() // background work waits for it
	srv.Idle = &idle.Gate{
		Watching: func() bool { return srv.PickingUp() || streams.Playing() > 0 || len(live.Sessions()) > 0 },
		Enabled:  func() bool { return cfg.Snapshot().Maintenance.WaitForIdle },
	}
	scanner.SetIdle(srv.Idle)
	analyzer.Gate, srv.Thumbs.Gate = srv.Idle, srv.Idle
	safe.Loop(ctx, "intro detection", analyzer.Run)
	streamer.SetIdle(srv.Idle)
	sysInfo := srv.Sys.Info()
	streaming.SetMemoryLimit(cfg.Snapshot().Storage.MemoryMB, sysInfo.MemTotal, sysInfo.MemLimit)
	srv.Console.Logs = logs
	restart := make(chan struct{}, 1)
	// Only where something starts the server again. Windows services
	// installed by earlier versions have no restart-on-failure set.
	if _, err := os.Stat("/.dockerenv"); err == nil || (!service.Interactive() && runtime.GOOS != "windows") {
		srv.Console.Restart = func() {
			select {
			case restart <- struct{}{}:
			default:
			}
		}
	}
	srv.Supa = auth.NewSupabase(d, cfg)
	// Local accounts work alongside Wren TV accounts: admins can add
	// username/password users who sign in by typing the server's address.
	srv.Local = auth.NewLocal(d, cfg.Auth.SigningKey)
	srv.Auth = auth.Either(srv.Local, srv.Supa)
	if !srv.Supa.Claimed() {
		if cfg.Snapshot().Auth.Supabase.ClaimCode == "" {
			if err := cfg.Update(func(c *config.Config) error {
				c.Auth.Supabase.ClaimCode = auth.NewClaimCode()
				return nil
			}); err != nil {
				slog.Warn("couldn't save the claim code", "err", err)
			}
		}
		slog.Warn("server is not claimed yet: open the web app, sign in and enter this claim code",
			"claim_code", cfg.Snapshot().Auth.Supabase.ClaimCode)
	}
	srv.Direct = direct.New(cfg, func() []string { return api.LocalURLs(cfg) }, func() { go srv.HeartbeatNow() })
	safe.Loop(ctx, "remote access", srv.Direct.Run)
	safe.Loop(ctx, "account heartbeat", srv.RunHeartbeat)
	safe.Loop(ctx, "subtitle search", srv.RunOnlineSubtitleSweep)
	safe.Loop(ctx, "maintenance", srv.RunMaintenance)
	safe.Loop(ctx, "playback records", srv.RunPlayback)
	safe.Loop(ctx, "collection refresh", srv.RunCollectionSync)
	// TVs and other devices linked by code or QR code from a signed-in device.
	srv.Devices = auth.NewDevices(d, cfg.Auth.SigningKey, srv.Local, srv.Supa)
	srv.Auth = auth.WithDevices(srv.Auth, srv.Devices)
	tracker.CanSee = srv.LibrariesOf
	tracker.Start(ctx)

	// Startup scan of every library (incremental: unchanged files are skipped).
	safe.Go("startup scan", func() {
		srv.AwaitPickUp(ctx, time.Minute)
		libs, _ := d.ListLibraries(ctx)
		for _, l := range libs {
			if _, err := scanner.ScanLibrary(ctx, l); err != nil {
				slog.Warn("startup scan", "library", l.Name, "err", err)
			}
		}
	})

	httpSrv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           srv.Router(),
		ReadHeaderTimeout: 15 * time.Second,
		// Only for connections sitting idle between requests; a stream or a
		// download in progress is never cut.
		IdleTimeout: 2 * time.Minute,
		ConnContext: api.KeepConn,
	}
	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		ready <- err
		return err
	}
	ready <- nil
	defer srv.StartOps(ctx)() // records the stop as a clean one
	srv.PickUp(ctx)           // before the first request is answered
	for _, u := range api.LocalURLs(cfg) {
		slog.Info("listening", "url", u)
	}
	errc := make(chan error, 2)
	var tlsSrv *http.Server
	if srv.Direct != nil {
		// HTTP and HTTPS share the port; HTTPS starts working once the
		// wrentv.net certificate arrives. HTTPS needs its own http.Server:
		// one server running both Serve and ServeTLS breaks HTTP/2.
		plain, secure := direct.Split(ln)
		tlsSrv = &http.Server{Handler: httpSrv.Handler, ReadHeaderTimeout: httpSrv.ReadHeaderTimeout, IdleTimeout: httpSrv.IdleTimeout, TLSConfig: srv.Direct.TLSConfig()}
		go func() { errc <- tlsSrv.ServeTLS(secure, "", "") }()
		ln = plain
	}
	go func() { errc <- httpSrv.Serve(ln) }()
	var ended error // nil, or errRestart
	select {
	case <-restart:
		ended = errRestart
	case <-ctx.Done():
	case err := <-errc:
		return err
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// Ending the playback sessions stops their ffmpeg runs (which would
	// otherwise outlive the server where nothing cleans up after it) and
	// lets the requests they hold finish.
	srv.PrepareShutdown(shutdown) // sessions carry on after the restart
	streams.Close()
	live.Close()
	tlsDone := make(chan struct{})
	go func() {
		defer close(tlsDone)
		if tlsSrv != nil {
			_ = tlsSrv.Shutdown(shutdown)
		}
	}()
	err = httpSrv.Shutdown(shutdown)
	<-tlsDone
	if errors.Is(err, context.DeadlineExceeded) {
		// A long transfer was still going: close it rather than fail.
		_ = httpSrv.Close()
		if tlsSrv != nil {
			_ = tlsSrv.Close()
		}
		return ended
	}
	if err != nil {
		return err
	}
	return ended
}
