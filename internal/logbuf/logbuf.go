// Package logbuf keeps the server's latest log records in memory, with
// secrets removed, so the owner can read them in the console without a shell.
package logbuf

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
)

// Size is how many records are kept.
const Size = 5000

// Longest a message or value is kept: a crash's stack shouldn't crowd out
// everything else.
const maxText = 4000

// Entry is one log record.
type Entry struct {
	ID      int64             `json:"id"`
	Time    int64             `json:"time"` // milliseconds
	Level   string            `json:"level"`
	Message string            `json:"message"`
	Attrs   map[string]string `json:"attrs,omitempty"`
}

// Buffer is a ring of the latest entries.
type Buffer struct {
	// Level is what both the buffer and the wrapped handler record.
	Level *slog.LevelVar
	base  slog.Level

	mu   sync.Mutex
	ring []Entry
	next int
	id   int64
}

// New makes a buffer. level is the one the handler underneath was built
// with, so turning debug on reaches both.
func New(level *slog.LevelVar) *Buffer {
	if level == nil {
		level = &slog.LevelVar{}
	}
	return &Buffer{Level: level, base: level.Level()}
}

// SetDebug turns debug logging on, or back to how the server was started.
func (b *Buffer) SetDebug(on bool) {
	if on {
		b.Level.Set(slog.LevelDebug)
	} else {
		b.Level.Set(b.base)
	}
}

func (b *Buffer) Debug() bool { return b.Level.Level() <= slog.LevelDebug }

func (b *Buffer) add(e Entry) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.id++
	e.ID = b.id
	if len(b.ring) < Size {
		b.ring = append(b.ring, e)
		return
	}
	b.ring[b.next] = e
	b.next = (b.next + 1) % Size
}

// Query filters Entries; zero fields don't.
type Query struct {
	Level  string // this level and above
	Search string
	Limit  int
	Before int64 // entry id, for paging
}

var ranks = map[string]int{"debug": 0, "info": 1, "warn": 2, "error": 3}

// Entries returns matching records, the latest first.
func (b *Buffer) Entries(q Query) []Entry {
	if q.Limit <= 0 || q.Limit > Size {
		q.Limit = 200
	}
	min, want := ranks[strings.ToLower(q.Level)], strings.ToLower(q.Search)
	b.mu.Lock()
	defer b.mu.Unlock()
	out := []Entry{}
	n := len(b.ring)
	for i := n - 1; i >= 0 && len(out) < q.Limit; i-- {
		e := b.ring[(b.next+i)%n]
		if (q.Before > 0 && e.ID >= q.Before) || ranks[e.Level] < min || (want != "" && !strings.Contains(strings.ToLower(e.line()), want)) {
			continue
		}
		out = append(out, e)
	}
	return out
}

func (e Entry) line() string {
	keys := make([]string, 0, len(e.Attrs))
	for k := range e.Attrs {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var s strings.Builder
	s.WriteString(e.Message)
	for _, k := range keys {
		fmt.Fprintf(&s, " %s=%q", k, e.Attrs[k])
	}
	return s.String()
}

// Text writes entries as a log file, oldest first.
func Text(entries []Entry) string {
	var s strings.Builder
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		fmt.Fprintf(&s, "%s %-5s %s\n", time.UnixMilli(e.Time).Format(time.RFC3339), strings.ToUpper(e.Level), e.line())
	}
	return s.String()
}

// Handler passes records to next and keeps a redacted copy in b.
func (b *Buffer) Handler(next slog.Handler) slog.Handler { return &handler{b: b, next: next} }

type handler struct {
	b      *Buffer
	next   slog.Handler
	attrs  []slog.Attr // with their group prefix already applied
	prefix string
}

func (h *handler) Enabled(ctx context.Context, l slog.Level) bool {
	return l >= h.b.Level.Level() || h.next.Enabled(ctx, l)
}

func (h *handler) Handle(ctx context.Context, r slog.Record) error {
	if r.Level >= h.b.Level.Level() {
		e := Entry{Time: r.Time.UnixMilli(), Level: levelName(r.Level), Message: clip(Redact(r.Message)), Attrs: map[string]string{}}
		for _, a := range h.attrs {
			keep(e.Attrs, "", a)
		}
		r.Attrs(func(a slog.Attr) bool { keep(e.Attrs, h.prefix, a); return true })
		h.b.add(e)
	}
	if !h.next.Enabled(ctx, r.Level) {
		return nil
	}
	return h.next.Handle(ctx, r)
}

func keep(into map[string]string, prefix string, a slog.Attr) {
	v := a.Value.Resolve()
	if v.Kind() == slog.KindGroup {
		for _, g := range v.Group() {
			keep(into, prefix+a.Key+".", g)
		}
		return
	}
	name := prefix + a.Key
	text := v.String()
	if secretName.MatchString(a.Key) && text != "" {
		into[name] = hidden
		return
	}
	into[name] = clip(Redact(text))
}

func clip(s string) string {
	if len(s) > maxText {
		return strings.ToValidUTF8(s[:maxText], "") + "…"
	}
	return s
}

func levelName(l slog.Level) string {
	switch {
	case l >= slog.LevelError:
		return "error"
	case l >= slog.LevelWarn:
		return "warn"
	case l >= slog.LevelInfo:
		return "info"
	}
	return "debug"
}

func (h *handler) WithAttrs(as []slog.Attr) slog.Handler {
	c := *h
	c.next = h.next.WithAttrs(as)
	c.attrs = slices.Clone(h.attrs)
	for _, a := range as {
		a.Key = h.prefix + a.Key
		c.attrs = append(c.attrs, a)
	}
	return &c
}

func (h *handler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	c := *h
	c.next = h.next.WithGroup(name)
	c.prefix = h.prefix + name + "."
	return &c
}
