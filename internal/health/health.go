// Package health checks that the parts the server depends on are working,
// so the owner sees what is broken and how to fix it.
package health

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/diskspace"
	"github.com/LTAGROUP/wrentv/internal/ops"
	"github.com/LTAGROUP/wrentv/internal/safe"
)

// States.
const (
	OK       = "ok"
	Degraded = "degraded"
	Down     = "down"
	Off      = "off"
	Unknown  = "unknown"
)

// Check is one thing that was looked at.
type Check struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	State  string `json:"state"`
	Detail string `json:"detail,omitempty"`
	Fix    string `json:"fix,omitempty"`
	Link   string `json:"link,omitempty"`
}

// Report is every check at one moment. State is the worst of them.
type Report struct {
	State     string  `json:"state"`
	CheckedAt int64   `json:"checkedAt"`
	Checks    []Check `json:"checks"`
}

// Monitor runs the checks. The funcs are optional: a check whose func is
// nil is left out.
type Monitor struct {
	DB     *db.DB
	Cfg    *config.Config
	Events *ops.Log

	Encoder    func() string // the encoder chosen at start: "nvenc", "software", ...
	Sources    func(ctx context.Context) (state, detail string)
	Remote     func() (enabled, reachable bool, problem string)
	LastBackup func() (time.Time, bool)
	Memory     func() (used, total uint64)
	Free       func(path string) (free, total int64, ok bool)

	mu      sync.Mutex // one refresh at a time
	last    Report
	low     map[string]bool // disks reported low, so each change is told once
	quickMu sync.Mutex
	quickAt time.Time
	quickOK bool
}

const cacheFor = time.Minute

// Run refreshes the report every minute until ctx ends.
func (m *Monitor) Run(ctx context.Context) {
	t := time.NewTicker(cacheFor)
	defer t.Stop()
	// Startup is busy and nothing has settled yet.
	select {
	case <-ctx.Done():
		return
	case <-time.After(10 * time.Second):
	}
	for {
		m.Refresh(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Report is the latest checks, run again when they are over a minute old.
func (m *Monitor) Report(ctx context.Context) Report {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.last.CheckedAt != 0 && time.Since(time.Unix(m.last.CheckedAt, 0)) < cacheFor {
		return m.last
	}
	return m.refresh(ctx)
}

// Refresh runs every check now.
func (m *Monitor) Refresh(ctx context.Context) Report {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.refresh(ctx)
}

func (m *Monitor) refresh(ctx context.Context) Report {
	// A caller that hangs up shouldn't leave half a report cached.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	checks := []Check{}
	one := func(id, label string, fn func() Check) {
		c := Check{State: Unknown, Detail: "This check failed to run."}
		_ = safe.Call("health check "+id, func() error { c = fn(); return nil })
		c.ID, c.Label = id, label
		checks = append(checks, c)
	}
	one("database", "Database", func() Check { return m.database(ctx) })
	m.disks(ctx, one)
	snap := m.Cfg.Snapshot()
	one("ffmpeg", "FFmpeg", func() Check { return binary(ctx, "ffmpeg", snap.Transcode.FFmpegPath) })
	one("ffprobe", "FFprobe", func() Check { return binary(ctx, "ffprobe", snap.Transcode.FFprobePath) })
	if m.Encoder != nil {
		one("encoder", "Video encoder", func() Check { return encoder(m.Encoder(), snap.Transcode.HWAccel) })
	}
	if m.Sources != nil {
		one("sources", "Sources", func() Check {
			state, detail := m.Sources(ctx)
			c := Check{State: state, Detail: detail, Link: "/sources"}
			if state == Down || state == Degraded {
				c.Fix = "Open Sources to see which one is failing and test it."
			}
			return c
		})
	}
	if m.LastBackup != nil {
		one("backup", "Backups", func() Check { return m.backups(snap.Backup.Enabled) })
	}
	if m.Remote != nil {
		one("remote", "Remote access", func() Check { return remote(m.Remote()) })
	}
	if m.Memory != nil {
		one("memory", "Memory", func() Check { return memory(m.Memory()) })
	}
	m.last = Report{State: worst(checks), CheckedAt: time.Now().Unix(), Checks: checks}
	return m.last
}

func worst(checks []Check) string {
	state := OK
	for _, c := range checks {
		switch c.State {
		case Down:
			return Down
		case Degraded:
			state = Degraded
		}
	}
	return state
}

// Usable is the quick answer Docker's health check needs: false only when
// the database can't be used. A busy database is slow, not broken.
func (m *Monitor) Usable(ctx context.Context) bool {
	m.quickMu.Lock()
	defer m.quickMu.Unlock()
	if !m.quickAt.IsZero() && time.Since(m.quickAt) < 10*time.Second {
		return m.quickOK
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	m.quickOK = m.database(ctx).State != Down
	m.quickAt = time.Now()
	return m.quickOK
}

// database reads and writes a row, which finds a corrupt file, a read-only
// or full disk, and a database that can't be opened.
func (m *Monitor) database(ctx context.Context) Check {
	began := time.Now()
	var v string
	err := m.DB.QueryRowContext(ctx, `SELECT value FROM server_state WHERE key='health'`).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	if err == nil {
		_, err = m.DB.ExecContext(ctx, `INSERT INTO server_state (key, value) VALUES ('health', ?)
			ON CONFLICT(key) DO UPDATE SET value=excluded.value`, time.Now().Format(time.RFC3339))
	}
	took := time.Since(began).Round(time.Millisecond)
	switch {
	case err == nil && took < time.Second:
		return Check{State: OK, Detail: fmt.Sprintf("Read and write took %s.", took)}
	case err == nil:
		return Check{State: Degraded, Detail: fmt.Sprintf("Slow: read and write took %s.", took),
			Fix: "Check that the data folder is on a local disk that isn't overloaded."}
	case ctx.Err() != nil || strings.Contains(err.Error(), "SQLITE_BUSY") || strings.Contains(err.Error(), "database is locked"):
		return Check{State: Degraded, Detail: "The database is busy and didn't answer in time.",
			Fix: "This usually passes. If it doesn't, restart the server."}
	}
	return Check{State: Down, Detail: "The database can't be used: " + err.Error(),
		Fix: "Check the disk holding the data folder, then restore a backup if the file is damaged.", Link: "/maintenance"}
}

func (m *Monitor) disks(ctx context.Context, one func(id, label string, fn func() Check)) {
	snap := m.Cfg.Snapshot()
	free := m.Free
	if free == nil {
		free = diskspace.Free
	}
	check := func(id, label, path string, library bool) {
		var c Check
		one(id, label, func() Check {
			c = diskCheck(snap.Storage, free, path, library)
			return c
		})
		m.tell(id, label, c)
	}
	check("disk:data", "Data folder disk", m.Cfg.DataDir, false)
	if dir := snap.Transcode.ScratchDir; dir != "" {
		check("disk:scratch", "Transcode disk", dir, false)
	}
	libs, err := m.DB.ListLibraries(ctx)
	if err != nil {
		return
	}
	for _, l := range libs {
		if l.Source == "stream" {
			continue
		}
		for i, p := range l.Paths {
			label := "Library " + l.Name
			if len(l.Paths) > 1 {
				label = fmt.Sprintf("%s (folder %d)", label, i+1)
			}
			check(fmt.Sprintf("disk:library:%s:%d", l.ID, i), label, p, true)
		}
	}
}

func gb(n int64) string { return fmt.Sprintf("%.1f GB", float64(n)/(1<<30)) }

// diskCheck holds the server's own folders to the free-space floor. A media
// disk is often nearly full on purpose, so only a truly full one counts.
func diskCheck(storage config.StorageConfig, free func(string) (int64, int64, bool), path string, library bool) Check {
	if library {
		if _, err := os.Stat(path); err != nil {
			return Check{State: Down, Detail: "The folder " + path + " can't be read.",
				Fix: "Check that the drive or share is mounted.", Link: "/libraries"}
		}
	}
	avail, total, ok := free(path)
	if !ok {
		return Check{State: Unknown, Detail: "Free space can't be read for " + path + "."}
	}
	floor := diskspace.Floor(storage, total)
	if library {
		floor = min(floor, 1<<30)
	}
	detail := fmt.Sprintf("%s free of %s at %s", gb(avail), gb(total), path)
	if avail >= floor {
		return Check{State: OK, Detail: detail}
	}
	state := Degraded
	if avail < floor/10 {
		state = Down
	}
	return Check{State: state, Detail: detail, Fix: "Free up space on this disk, or lower the cache limits in Settings.", Link: "/settings/storage"}
}

// tell records when a disk runs low and when it recovers.
func (m *Monitor) tell(id, label string, c Check) {
	if m.low == nil {
		m.low = map[string]bool{}
	}
	low := c.State == Degraded || (c.State == Down && !strings.Contains(c.Detail, "can't be read"))
	was, seen := m.low[id]
	if c.State == Unknown || (c.State == Down && !low) {
		return
	}
	m.low[id] = low
	switch {
	case low && !was:
		m.Events.Record(ops.Event{Level: ops.Warn, Area: ops.Storage, Kind: ops.DiskLow, Key: id,
			Message: label + " is nearly full: " + c.Detail, Fix: c.Fix, Link: c.Link})
	// The first look also closes a problem left from before a restart.
	case !low && (was || !seen):
		m.Events.Record(ops.Event{Area: ops.Storage, Kind: ops.DiskOK, Key: id, Resolves: ops.DiskLow, IfOpen: !was, Message: label + " has room again."})
	}
}

func binary(ctx context.Context, name, path string) Check {
	if path == "" {
		path = name
	}
	found, err := exec.LookPath(path)
	if err != nil {
		return Check{State: Down, Detail: name + " was not found.",
			Fix: "Install FFmpeg, or set its path in wrentv.yaml, then restart.", Link: "/settings"}
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, found, "-version").Output()
	if err != nil {
		return Check{State: Down, Detail: name + " was found but doesn't run.", Fix: "Reinstall FFmpeg.", Link: "/settings"}
	}
	line, _, _ := strings.Cut(string(out), "\n")
	line, _, _ = strings.Cut(line, " Copyright")
	return Check{State: OK, Detail: strings.TrimSpace(line)}
}

func encoder(kind, wanted string) Check {
	switch {
	case kind == "":
		return Check{State: Unknown}
	case kind != "software":
		return Check{State: OK, Detail: "Hardware encoding with " + kind + "."}
	case wanted == "none" || wanted == "software":
		return Check{State: OK, Detail: "Software encoding, as chosen."}
	case wanted != "" && wanted != "auto":
		return Check{State: Degraded, Detail: wanted + " isn't working, so encoding uses the processor.",
			Fix: "Check the graphics driver and device access, or choose Auto.", Link: "/playback"}
	}
	return Check{State: OK, Detail: "Software encoding (no usable graphics encoder found)."}
}

func (m *Monitor) backups(enabled bool) Check {
	c := Check{Link: "/maintenance"}
	at, ok := m.LastBackup()
	switch {
	case !enabled:
		c.State, c.Detail, c.Fix = Off, "Nightly backups are turned off.", "Turn them on in Settings."
		c.Link = "/settings/backup"
	case !ok:
		c.State, c.Detail = Unknown, "No backup has been made yet."
		c.Fix = "Make one now from the Maintenance page."
	case time.Since(at) > 48*time.Hour:
		c.State, c.Detail = Degraded, fmt.Sprintf("The last backup is %d days old.", int(time.Since(at).Hours()/24))
		c.Fix = "Check the Problems page for why backups fail, then run one now."
	default:
		c.State, c.Detail = OK, "Last backup "+at.Format("2 Jan 15:04")+"."
	}
	return c
}

func remote(enabled, reachable bool, problem string) Check {
	c := Check{Link: "/settings/remote"}
	switch {
	case !enabled:
		c.State, c.Detail = Off, "Remote access is turned off."
	case reachable:
		c.State, c.Detail = OK, "Reachable from the internet."
	case problem != "":
		c.State, c.Detail = Degraded, problem
		c.Fix = "Forward a port to this server on your router, or turn on automatic port mapping."
	default:
		c.State, c.Detail = Unknown, "Not checked yet."
	}
	return c
}

func memory(used, total uint64) Check {
	if total == 0 {
		var s runtime.MemStats
		runtime.ReadMemStats(&s)
		return Check{State: OK, Detail: fmt.Sprintf("The server is using %s.", gb(int64(s.Sys)))}
	}
	detail := fmt.Sprintf("%s of %s in use.", gb(int64(used)), gb(int64(total)))
	if float64(used) > 0.95*float64(total) {
		return Check{State: Degraded, Detail: detail, Fix: "Close other programs or give the server more memory."}
	}
	return Check{State: OK, Detail: detail}
}
