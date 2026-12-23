// Package ops is the server's record of what happens to it: sources going
// down, streams breaking, tasks failing. Any package may Record an event;
// they're stored in batches, grouped into problems, and handed to whoever
// subscribes (notifications).
package ops

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/safe"
)

// Levels.
const (
	Info  = "info"
	Warn  = "warn"
	Error = "error"
)

// Areas.
const (
	Playback    = "playback"
	Transcode   = "transcode"
	Sources     = "sources"
	Usenet      = "usenet"
	LiveTV      = "livetv"
	Library     = "library"
	Storage     = "storage"
	Database    = "database"
	Server      = "server"
	Backup      = "backup"
	Maintenance = "maintenance"
	Security    = "security"
)

// Kinds that notifications can be sent for. Others may be recorded freely.
const (
	SourceDown     = "source.down"
	SourceUp       = "source.up"
	PlayFailed     = "play.failed"
	PlayRecovered  = "play.recovered"
	StreamSwitched = "stream.switched"
	ReleaseBad     = "release.bad"
	EncoderFailed  = "encoder.failed"
	DiskLow        = "disk.low"
	DiskOK         = "disk.ok"
	BackupFailed   = "backup.failed"
	BackupDone     = "backup.done"
	TaskFailed     = "task.failed"
	Crash          = "server.crash"
	UncleanStop    = "server.unclean_stop"
	Started        = "server.started"
	SignIn         = "signin.new_device"
	SignInFailed   = "signin.failed"
)

// Event is one thing that happened. Message is a plain sentence for the
// owner and never holds a key, token or link.
type Event = db.ServerEvent

const (
	queueLen   = 2048
	flushEvery = 2 * time.Second
)

// Log stores events and passes them on.
type Log struct {
	db    *db.DB
	queue chan Event

	mu   sync.Mutex
	subs map[int]func(Event)
	next int
	done chan struct{}
}

// New makes a log; Run stores what it's given. A nil *Log drops everything,
// so packages can hold one without checking.
func New(d *db.DB) *Log {
	return &Log{db: d, queue: make(chan Event, queueLen), subs: map[int]func(Event){}, done: make(chan struct{})}
}

// Record notes an event. It never blocks: when the queue is full the event
// goes to the log file only.
func (l *Log) Record(e Event) {
	if l == nil {
		return
	}
	if e.At == 0 {
		e.At = db.Now()
	}
	if e.Level == "" {
		e.Level = Info
	}
	select {
	case l.queue <- e:
	default:
		slog.Warn("event queue is full", "kind", e.Kind, "message", e.Message)
	}
}

// Subscribe calls fn for each event, one at a time, once it's stored. fn
// must not block. The returned function stops it.
func (l *Log) Subscribe(fn func(Event)) func() {
	if l == nil {
		return func() {}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	id := l.next
	l.next++
	l.subs[id] = fn
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		delete(l.subs, id)
	}
}

// Run stores events until ctx ends, then writes what is left.
func (l *Log) Run(ctx context.Context) {
	defer close(l.done)
	t := time.NewTicker(flushEvery)
	defer t.Stop()
	var batch []Event
	flush := func() {
		if len(batch) == 0 {
			return
		}
		wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
		defer cancel()
		if err := l.db.AddEvents(wctx, batch); err != nil {
			slog.Warn("couldn't store events", "count", len(batch), "err", err)
		}
		l.mu.Lock()
		subs := make([]func(Event), 0, len(l.subs))
		for _, fn := range l.subs {
			subs = append(subs, fn)
		}
		l.mu.Unlock()
		for _, e := range batch {
			for _, fn := range subs {
				_ = safe.Call("event subscriber", func() error { fn(e); return nil })
			}
		}
		batch = batch[:0]
	}
	for {
		select {
		case e := <-l.queue:
			if batch = append(batch, e); len(batch) >= 200 {
				flush()
			}
		case <-t.C:
			flush()
		case <-ctx.Done():
			for {
				select {
				case e := <-l.queue:
					batch = append(batch, e)
					continue
				default:
				}
				break
			}
			flush()
			return
		}
	}
}

// Wait returns once Run has written everything, or after d.
func (l *Log) Wait(d time.Duration) {
	select {
	case <-l.done:
	case <-time.After(d):
	}
}
