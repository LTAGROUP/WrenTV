// Package maintenance runs the server's upkeep: what runs how often, when
// the heavy jobs may run, and how each one went.
package maintenance

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/idle"
	"github.com/LTAGROUP/wrentv/internal/ops"
	"github.com/LTAGROUP/wrentv/internal/safe"
)

var (
	ErrNotFound = errors.New("no such task")
	ErrRunning  = errors.New("that task is already running")
	ErrListed   = errors.New("that task runs on its own")
)

// Task is one upkeep job.
type Task struct {
	Name        string
	Label       string
	Description string
	Every       time.Duration
	// Heavy tasks wait for the quiet window and for nobody to be watching.
	Heavy bool
	// Overdue runs the task whatever the hour once its last success is this
	// old, so a server that sleeps through the window isn't left without.
	Overdue time.Duration
	// Run does the work and says in a few words what it did. A nil Run is a
	// job that happens elsewhere and is only listed.
	Run func(ctx context.Context) (string, error)
}

// Store keeps each task's last run.
type Store interface {
	MaintenanceRuns(ctx context.Context) (map[string]db.MaintenanceRun, error)
	SaveMaintenanceRun(ctx context.Context, r db.MaintenanceRun) error
}

// Status is a task and how it last went.
type Status struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	Description string `json:"description"`
	EverySec    int64  `json:"everySec"`
	Heavy       bool   `json:"heavy"`
	CanRun      bool   `json:"canRun"`
	Running     bool   `json:"running"`
	LastStarted int64  `json:"lastStarted,omitempty"`
	LastEnded   int64  `json:"lastEnded,omitempty"`
	OK          bool   `json:"ok"`
	Message     string `json:"message,omitempty"`
	NextDue     int64  `json:"nextDue,omitempty"` // earliest; heavy ones then wait for the window
}

// Registry holds the tasks.
type Registry struct {
	Store  Store
	Window func() (start, end int) // hours, in the server's time
	Idle   *idle.Gate
	Events *ops.Log

	mu      sync.Mutex
	tasks   []Task
	running map[string]bool
	tried   map[string]time.Time // when each last started here
	now     func() time.Time
}

// How long after start the first tasks wait, so startup's scan and probing
// get going; and how often the registry looks for due work.
const (
	startDelay = 10 * time.Minute
	tick       = time.Minute
	// A failed task is left this long before it's tried again.
	retryAfter = time.Hour
)

// Add registers a task.
func (r *Registry) Add(t Task) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tasks = append(r.tasks, t)
}

func (r *Registry) time() time.Time {
	if r.now != nil {
		return r.now()
	}
	return time.Now()
}

// InWindow says whether an hour falls in [start, end), which may run past
// midnight. Equal hours mean any time.
func InWindow(hour, start, end int) bool {
	switch {
	case start == end:
		return true
	case start < end:
		return hour >= start && hour < end
	}
	return hour >= start || hour < end
}

// due says whether a task should start now.
func (r *Registry) due(t Task, last db.MaintenanceRun, ran bool) bool {
	if t.Run == nil {
		return false
	}
	now := r.time()
	since := now.Sub(time.Unix(last.StartedAt, 0))
	if ran && !last.OK && since < retryAfter {
		return false
	}
	if t.Overdue > 0 && (!ran || since > t.Overdue) {
		return true
	}
	// A little early, or a daily job would creep later each day until it
	// missed its window.
	if ran && last.OK && since < t.Every-t.Every/6 {
		return false
	}
	if !t.Heavy {
		return true
	}
	start, end := 0, 0
	if r.Window != nil {
		start, end = r.Window()
	}
	return InWindow(now.Hour(), start, end) && !r.Idle.Busy()
}

// Tick runs every task that is due, one after another.
func (r *Registry) Tick(ctx context.Context) {
	r.mu.Lock()
	tasks := append([]Task(nil), r.tasks...)
	r.mu.Unlock()
	for _, t := range tasks {
		if ctx.Err() != nil {
			return
		}
		// Read each time: someone may have run it by hand meanwhile.
		runs, err := r.Store.MaintenanceRuns(ctx)
		if err != nil {
			slog.Warn("maintenance: couldn't read the last runs", "err", err)
			return
		}
		last, ran := runs[t.Name]
		if r.due(t, last, ran) && r.claim(t.Name) {
			r.run(ctx, t)
		}
	}
}

// Run looks for due tasks until ctx ends.
func (r *Registry) Run(ctx context.Context) {
	wait := time.NewTimer(startDelay)
	defer wait.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-wait.C:
		}
		r.Tick(ctx)
		wait.Reset(tick)
	}
}

func (r *Registry) claim(name string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.running[name] {
		return false
	}
	if r.running == nil {
		r.running = map[string]bool{}
	}
	r.running[name] = true
	return true
}

func (r *Registry) run(ctx context.Context, t Task) {
	defer func() {
		r.mu.Lock()
		delete(r.running, t.Name)
		r.mu.Unlock()
	}()
	rec := db.MaintenanceRun{Task: t.Name, StartedAt: r.time().Unix(), OK: true}
	var msg string
	err := safe.Call("maintenance "+t.Name, func() (e error) { msg, e = t.Run(ctx); return e })
	rec.EndedAt, rec.Message = r.time().Unix(), msg
	if err != nil {
		// Cut off by shutdown is not a failure: it runs again next time.
		if ctx.Err() != nil {
			return
		}
		rec.OK, rec.Message = false, err.Error()
		slog.Warn("maintenance task failed", "task", t.Name, "err", err)
		r.Events.Record(ops.Event{Level: ops.Error, Area: ops.Maintenance, Kind: ops.TaskFailed, Key: t.Name,
			Message: t.Label + " failed: " + err.Error(), Fix: "Open Maintenance and run it again.", Link: "/maintenance"})
	} else {
		r.Events.Record(ops.Event{Area: ops.Maintenance, Kind: "task.done", Key: t.Name, Resolves: ops.TaskFailed, Message: t.Label + " finished."})
	}
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer cancel()
	if err := r.Store.SaveMaintenanceRun(save, rec); err != nil {
		slog.Warn("maintenance: couldn't save a run", "task", t.Name, "err", err)
	}
}

// RunNow starts a task in the background, whatever the hour.
func (r *Registry) RunNow(ctx context.Context, name string) error {
	r.mu.Lock()
	var task *Task
	for i := range r.tasks {
		if r.tasks[i].Name == name {
			t := r.tasks[i]
			task = &t
		}
	}
	r.mu.Unlock()
	switch {
	case task == nil:
		return ErrNotFound
	case task.Run == nil:
		return ErrListed
	case !r.claim(name):
		return ErrRunning
	}
	safe.Go("maintenance "+name, func() { r.run(context.WithoutCancel(ctx), *task) })
	return nil
}

// List is every task in the order added.
func (r *Registry) List(ctx context.Context) ([]Status, error) {
	runs, err := r.Store.MaintenanceRuns(ctx)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []Status{}
	for _, t := range r.tasks {
		last, ran := runs[t.Name]
		s := Status{Name: t.Name, Label: t.Label, Description: t.Description, EverySec: int64(t.Every / time.Second), Heavy: t.Heavy,
			CanRun: t.Run != nil, Running: r.running[t.Name], LastStarted: last.StartedAt, LastEnded: last.EndedAt, OK: !ran || last.OK, Message: last.Message}
		if ran && t.Run != nil {
			s.NextDue = last.StartedAt + s.EverySec
		}
		out = append(out, s)
	}
	return out, nil
}
