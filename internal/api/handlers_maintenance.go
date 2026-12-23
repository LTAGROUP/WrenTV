package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/LTAGROUP/wrentv/internal/arr"
	"github.com/LTAGROUP/wrentv/internal/backup"
	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/diskspace"
	"github.com/LTAGROUP/wrentv/internal/health"
	"github.com/LTAGROUP/wrentv/internal/maintenance"
	"github.com/LTAGROUP/wrentv/internal/notify"
	"github.com/LTAGROUP/wrentv/internal/ops"
	"github.com/LTAGROUP/wrentv/internal/safe"
)

// ops builds the console's services from the server's parts, once.
func (s *Server) ops() *Console {
	c := &s.Console
	c.once.Do(func() {
		c.backups = &backup.Service{DataDir: s.Cfg.DataDir, Version: s.Version, DB: s.DB, Events: s.Ops,
			Cfg:  func() config.BackupConfig { return s.Cfg.Snapshot().Backup },
			Room: func(dir string, size int64) bool { return diskspace.Room(s.Cfg.Snapshot().Storage, dir, size) }}
		c.arr = arr.New(func() []config.ArrConfig { return s.Cfg.Snapshot().Arr })
		c.notify = notify.New(s.DB, func() string { return s.Cfg.Snapshot().ServerName })
		c.health = s.healthMonitor(c.backups)
		c.tasks = s.maintenanceTasks(c.backups)
	})
	return c
}

func (s *Server) healthMonitor(backups *backup.Service) *health.Monitor {
	m := &health.Monitor{DB: s.DB, Cfg: s.Cfg, Events: s.Ops, LastBackup: backups.Last, Sources: s.sourcesSummary}
	if s.Streams != nil {
		m.Encoder = func() string { return s.Streams.HW().Kind }
	}
	if s.Direct != nil {
		m.Remote = func() (bool, bool, string) {
			st := s.Direct.Status()
			return s.Cfg.Snapshot().RemoteAccess.Enabled, st.Reachable, st.Problem
		}
	}
	if s.Sys != nil {
		m.Memory = func() (uint64, uint64) {
			info := s.Sys.Info()
			x, ok := s.Sys.Latest()
			if !ok {
				return 0, 0
			}
			if info.MemLimit > 0 {
				return x.ProcMem, info.MemLimit
			}
			return x.Mem, info.MemTotal
		}
	}
	return m
}

func (s *Server) sourcesSummary(ctx context.Context) (string, string) {
	total, bad, err := s.DB.SourceHealthSummary(ctx)
	switch {
	case err != nil:
		return health.Unknown, ""
	case total == 0:
		return health.Off, "No source has been used yet."
	case len(bad) == 0:
		return health.OK, fmt.Sprintf("All %d are working.", total)
	}
	state := health.Degraded
	if len(bad) == total {
		state = health.Down
	}
	detail := fmt.Sprintf("%d of %d aren't working: %s", len(bad), total, bad[0])
	if len(bad) > 1 {
		detail += fmt.Sprintf(" and %d more", len(bad)-1)
	}
	return state, detail
}

// imageCapGB is the artwork cache's limit. The environment wins, and 0 there
// turns the limit off.
func (s *Server) imageCapGB() float64 {
	if v, err := strconv.ParseFloat(config.Getenv("IMAGE_CACHE_GB"), 64); err == nil && v >= 0 {
		return v
	}
	if v := s.Cfg.Snapshot().Storage.ImageMaxGB; v > 0 {
		return v
	}
	return 20
}

// thumbCapGB is the seek thumbnails' limit.
func (s *Server) thumbCapGB() float64 {
	if v := s.Cfg.Snapshot().Storage.ThumbMaxGB; v > 0 {
		return v
	}
	return 5
}

const daily = 24 * time.Hour

func (s *Server) maintenanceTasks(backups *backup.Service) *maintenance.Registry {
	r := &maintenance.Registry{Store: s.DB, Idle: s.Idle, Events: s.Ops, Window: func() (int, int) {
		m := s.Cfg.Snapshot().Maintenance
		return m.StartHour, m.EndHour
	}}
	r.Add(maintenance.Task{Name: "backup", Label: "Backup", Description: "Copies the database and settings, and checks the copy.",
		Every: daily, Heavy: true, Overdue: 30 * time.Hour, Run: func(ctx context.Context) (string, error) {
			if !s.Cfg.Snapshot().Backup.Enabled {
				return "Nightly backups are turned off.", nil
			}
			info, err := backups.Create(ctx)
			if err != nil {
				return "", err
			}
			return "Saved " + info.Name, nil
		}})
	r.Add(maintenance.Task{Name: "metadata-cache", Label: "Metadata cache", Description: "Drops cached answers nothing reads any more.",
		Every: daily, Heavy: true, Run: func(ctx context.Context) (string, error) {
			n, err := s.DB.PruneCache(ctx, 180*24*3600)
			return fmt.Sprintf("Removed %d old entries.", n), err
		}})
	r.Add(maintenance.Task{Name: "thumbnails", Label: "Seek thumbnails", Description: "Removes thumbnails of files that are gone, and keeps the rest under their limit.",
		Every: daily, Heavy: true, Run: func(ctx context.Context) (string, error) {
			if s.Thumbs == nil {
				return "", nil
			}
			keep, err := s.DB.FileIDs(ctx)
			if err != nil {
				return "", err
			}
			gone := s.Thumbs.Sweep(keep)
			freed := s.Thumbs.Trim(int64(s.thumbCapGB() * (1 << 30)))
			return fmt.Sprintf("Removed %d sets, freed %d MB.", gone, freed>>20), nil
		}})
	r.Add(maintenance.Task{Name: "artwork", Label: "Artwork cache", Description: "Keeps cached artwork under its limit.",
		Every: daily, Heavy: true, Run: func(context.Context) (string, error) {
			if s.Images == nil {
				return "", nil
			}
			return fmt.Sprintf("Freed %d MB.", s.Images.Trim(int64(s.imageCapGB()*(1<<30)))>>20), nil
		}})
	// Streaming offers this once it can tell which downloads nothing uses.
	if p, ok := any(s.Streaming).(interface {
		PruneNZBs(context.Context) (int64, int, error)
	}); ok && s.Streaming != nil {
		r.Add(maintenance.Task{Name: "nzb", Label: "Usenet downloads", Description: "Removes NZB files no saved stream uses.",
			Every: daily, Heavy: true, Run: func(ctx context.Context) (string, error) {
				freed, n, err := p.PruneNZBs(ctx)
				return fmt.Sprintf("Removed %d files, %d MB.", n, freed>>20), err
			}})
	}
	r.Add(maintenance.Task{Name: "history", Label: "Old history", Description: "Drops events and play attempts past how long they're kept.",
		Every: daily, Run: func(ctx context.Context) (string, error) {
			days := s.Cfg.Snapshot().Storage.HistoryDays
			if days <= 0 {
				days = 90
			}
			return fmt.Sprintf("Kept the last %d days.", days), s.DB.PruneOps(ctx, days)
		}})
	r.Add(maintenance.Task{Name: "optimize", Label: "Database tidy-up", Description: "Keeps the database quick and its log small.",
		Every: daily, Heavy: true, Run: func(ctx context.Context) (string, error) { return "Done.", s.DB.Optimize(ctx) }})
	r.Add(maintenance.Task{Name: "integrity", Label: "Database check", Description: "Looks for damage in the database.",
		Every: 7 * daily, Heavy: true, Run: func(ctx context.Context) (string, error) {
			if err := s.DB.QuickCheck(ctx); err != nil {
				return "", err
			}
			return "No damage found.", nil
		}})
	r.Add(maintenance.Task{Name: "library-scans", Label: "Library scans",
		Description: "Folders are watched and rescanned on their own; scan one from Libraries.",
		Every:       time.Duration(s.Cfg.Scanner.IntervalMin) * time.Minute})
	return r
}

// RunMaintenance runs the server's upkeep until ctx ends.
func (s *Server) RunMaintenance(ctx context.Context) { s.ops().tasks.Run(ctx) }

// StartOps notes how the last run ended and starts health checks,
// notifications and the uptime heartbeat. The returned function records a
// clean stop.
func (s *Server) StartOps(ctx context.Context) (stop func()) {
	c := s.ops()
	unclean, err := health.MarkRunning(s.Cfg.DataDir)
	if err != nil {
		s.Ops.Record(ops.Event{Level: ops.Warn, Area: ops.Storage, Kind: "storage.unwritable", Message: "The data folder can't be written to."})
	}
	s.Ops.Subscribe(c.notify.Handle)
	safe.Loop(ctx, "notifications", c.notify.Run)
	if unclean {
		n, _ := s.DB.CloseOpenAttempts(ctx, "The server stopped unexpectedly")
		s.Ops.Record(ops.Event{Level: ops.Warn, Area: ops.Server, Kind: ops.UncleanStop,
			Message: "The server didn't stop cleanly last time (a crash, a forced stop or lost power).",
			Fix:     "Check the logs and the machine's power if this keeps happening.", Link: "/problems/logs",
			Detail: map[string]any{"interruptedPlays": n}})
	}
	s.Ops.Record(ops.Event{Area: ops.Server, Kind: ops.Started, Message: "The server started (version " + s.Version + ")."})
	safe.Loop(ctx, "health checks", c.health.Run)
	safe.Loop(ctx, "uptime heartbeat", func(ctx context.Context) {
		health.Heartbeat(ctx, func() string { return s.Cfg.Snapshot().HeartbeatURL })
	})
	s.ArrCalendar = s.arrCalendar
	return func() { health.MarkStopped(s.Cfg.DataDir) }
}

// ---------- maintenance routes ----------

func (s *Server) writeMaintenance(w http.ResponseWriter, r *http.Request) {
	tasks, err := s.ops().tasks.List(r.Context())
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	m := s.Cfg.Snapshot().Maintenance
	writeJSON(w, 200, map[string]any{"tasks": tasks, "busy": s.Idle.Busy(),
		"window": map[string]any{"startHour": m.StartHour, "endHour": m.EndHour, "waitForIdle": m.WaitForIdle}})
}

func (s *Server) handleMaintenance(w http.ResponseWriter, r *http.Request) { s.writeMaintenance(w, r) }

func (s *Server) handlePatchMaintenance(w http.ResponseWriter, r *http.Request) {
	var p maintenancePatch
	if err := decode(r, &p); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if err := s.Cfg.Update(func(c *config.Config) error { return p.apply(&c.Maintenance) }); err != nil {
		writeSettingsErr(w, err)
		return
	}
	s.writeMaintenance(w, r)
}

func (s *Server) handleRunTask(w http.ResponseWriter, r *http.Request) {
	if byKey(r) && chi.URLParam(r, "task") == "backup" {
		writeErr(w, http.StatusForbidden, "API keys can't make backups")
		return
	}
	switch err := s.ops().tasks.RunNow(r.Context(), chi.URLParam(r, "task")); {
	case errors.Is(err, maintenance.ErrNotFound):
		writeErr(w, 404, err.Error())
	case errors.Is(err, maintenance.ErrRunning), errors.Is(err, maintenance.ErrListed):
		writeErr(w, 409, err.Error())
	case err != nil:
		writeErr(w, 500, err.Error())
	default:
		writeJSON(w, http.StatusAccepted, map[string]bool{"started": true})
	}
}

// ---------- restart ----------

// How long "restart when idle" waits before going ahead anyway.
const restartPatience = 6 * time.Hour

func (s *Server) restartState() map[string]bool {
	c := &s.Console
	c.restartMu.Lock()
	defer c.restartMu.Unlock()
	return map[string]bool{"canRestart": c.Restart != nil, "waiting": c.restartCancel != nil}
}

func (s *Server) handleRestartStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, s.restartState())
}

func (s *Server) watching() bool {
	return s.Idle != nil && s.Idle.Watching != nil && s.Idle.Watching()
}

func (s *Server) handleRestart(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WhenIdle bool `json:"whenIdle"`
	}
	if r.ContentLength != 0 {
		if err := decode(r, &req); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
	}
	c := &s.Console
	if c.Restart == nil {
		writeErr(w, 409, "this server can't restart itself: stop and start it where it runs")
		return
	}
	c.restartMu.Lock()
	if c.restartCancel != nil {
		c.restartCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.restartCancel = cancel
	c.restartMu.Unlock()
	waiting := req.WhenIdle && s.watching()
	safe.Go("restart", func() {
		// Let the answer reach the console first.
		wait := time.NewTimer(time.Second)
		defer wait.Stop()
		limit := time.Now().Add(restartPatience)
		for {
			select {
			case <-ctx.Done():
				return
			case <-wait.C:
			}
			if !req.WhenIdle || !s.watching() || time.Now().After(limit) {
				break
			}
			wait.Reset(5 * time.Second)
		}
		c.Restart()
	})
	writeJSON(w, http.StatusAccepted, map[string]bool{"restarting": true, "waiting": waiting})
}

func (s *Server) handleCancelRestart(w http.ResponseWriter, r *http.Request) {
	c := &s.Console
	c.restartMu.Lock()
	if c.restartCancel != nil {
		c.restartCancel()
		c.restartCancel = nil
	}
	c.restartMu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}
