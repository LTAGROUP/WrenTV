package streaming

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/LTAGROUP/wrentv/internal/breaker"
	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/ops"
	"github.com/LTAGROUP/wrentv/internal/safe"
)

// Every source the server plays from (debrid services, addons, indexers,
// news servers) has a breaker, a pause switch and usage counts, all kept
// under an id "kind:name".

// Source kinds.
const (
	KindDebrid  = "debrid"
	KindUsenet  = "usenet"
	KindIndexer = "indexer"
	KindAddon   = "addon"
	KindLiveTV  = "livetv"
)

// What a request to a source was for.
const (
	PurposePlay       = "play"
	PurposeOpen       = "open" // a lookup someone is waiting on
	PurposePrefetch   = "prefetch"
	PurposeBackground = "background"
	PurposeCheck      = "check"
)

var errSourceDown = errors.New("the source isn't being asked for now")

type purposeKey struct{}

func withPurpose(ctx context.Context, p string) context.Context {
	return context.WithValue(ctx, purposeKey{}, p)
}

func purposeOf(ctx context.Context) string {
	if p, ok := ctx.Value(purposeKey{}).(string); ok {
		return p
	}
	return PurposeBackground
}

// userWaiting reports whether a viewer is waiting on this: only then is a
// source that has been put aside still tried, when there is nothing else.
func userWaiting(ctx context.Context) bool {
	p := purposeOf(ctx)
	return p == PurposePlay || p == PurposeOpen
}

// SourceID names a source. A news server goes by its host, the rest by the
// name the owner gave them.
func SourceID(kind, name string) string {
	slug := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			return r
		}
		return '-'
	}, strings.ToLower(strings.TrimSpace(name)))
	return kind + ":" + slug
}

type usageKey struct{ day, source, purpose string }

// health is the state of every source.
type health struct {
	mu       sync.Mutex
	db       *db.DB
	ops      *ops.Log
	loaded   bool
	breakers map[string]*breaker.Breaker
	saved    map[string]db.SourceHealth // as loaded, until a breaker is made
	paused   map[string]bool
	usage    map[usageKey]*db.SourceUsage
}

// load reads what was saved before the restart; h.mu is held.
func (h *health) load() {
	if h.loaded {
		return
	}
	h.loaded = true
	h.breakers, h.saved, h.paused = map[string]*breaker.Breaker{}, map[string]db.SourceHealth{}, map[string]bool{}
	if h.db == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	rows, err := h.db.SourceHealths(ctx)
	if err != nil {
		slog.Warn("source health", "err", err)
		return
	}
	for _, r := range rows {
		h.saved[r.Source] = r
		h.paused[r.Source] = r.Paused
	}
}

func unixOrZero(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

func timeOrZero(n int64) time.Time {
	if n == 0 {
		return time.Time{}
	}
	return time.Unix(n, 0)
}

// breaker returns a source's breaker, named name for the owner.
func (h *health) breaker(id, name string) *breaker.Breaker {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.load()
	if b := h.breakers[id]; b != nil {
		return b
	}
	kind, _, _ := strings.Cut(id, ":")
	b := breaker.New(func(c breaker.Change) { h.changed(id, kind, name, c) })
	if r, ok := h.saved[id]; ok {
		trips := 0
		if r.State == breaker.Down || r.State == breaker.Degraded && r.Until > 0 && r.Failures >= 3 {
			trips = 1
		}
		b.Restore(breaker.Snapshot{Failures: r.Failures, Trips: trips, Until: timeOrZero(r.Until), Error: r.LastError,
			LastOK: timeOrZero(r.LastOK), LastFail: timeOrZero(r.LastFail)})
	}
	h.breakers[id] = b
	return b
}

// changed saves a breaker and tells the owner when a source goes or comes back.
func (h *health) changed(id, kind, name string, c breaker.Change) {
	n := c.Now
	if h.db != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := h.db.PutSourceHealth(ctx, db.SourceHealth{Source: id, Kind: kind, Name: name, State: n.State(), Failures: n.Failures,
			Until: unixOrZero(n.Until), LastError: n.Error, LastOK: unixOrZero(n.LastOK), LastFail: unixOrZero(n.LastFail)}); err != nil {
			slog.Debug("source health", "source", id, "err", err)
		}
	}
	switch {
	case c.Opened:
		e := ops.Event{Level: ops.Warn, Area: ops.Sources, Kind: ops.SourceDown, Key: id, Link: "/sources",
			Message: name + " keeps failing, so it's left alone for a while.",
			Fix:     "Check that it's up and your plan is active, then test it in Sources.",
			Detail:  map[string]any{"error": n.Error}}
		if n.Auth {
			e.Level = ops.Error
			e.Message, e.Fix = name+" refused your key or login.", "Check the key or password for "+name+" in Sources."
		}
		h.ops.Record(e)
	case c.Closed:
		h.ops.Record(ops.Event{Level: ops.Info, Area: ops.Sources, Kind: ops.SourceUp, Key: id, Link: "/sources",
			Message: name + " is working again.", Resolves: ops.SourceDown})
	}
}

func (h *health) isPaused(id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.load()
	return h.paused[id]
}

func (h *health) setPaused(ctx context.Context, id, name string, on bool) error {
	kind, _, _ := strings.Cut(id, ":")
	if h.db != nil {
		if err := h.db.SetSourcePaused(ctx, id, kind, name, on); err != nil {
			return err
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.load()
	h.paused[id] = on
	return nil
}

// forget drops what is held for a source that was removed or renamed.
func (h *health) forget(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.load()
	delete(h.breakers, id)
	delete(h.saved, id)
	delete(h.paused, id)
}

// count adds one request (and its bytes) to the day's usage.
func (h *health) count(id, purpose string, ok, failed int64, took time.Duration, bytes int64) {
	k := usageKey{time.Now().UTC().Format("2006-01-02"), id, purpose}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.usage == nil {
		h.usage = map[usageKey]*db.SourceUsage{}
	}
	u := h.usage[k]
	if u == nil {
		u = &db.SourceUsage{Day: k.day, Source: id, Purpose: purpose}
		h.usage[k] = u
	}
	u.OK += ok
	u.Failed += failed
	u.MS += took.Milliseconds()
	u.Bytes += bytes
}

// flush writes the counts gathered since the last time.
func (h *health) flush() {
	h.mu.Lock()
	batch := h.usage
	h.usage = nil
	h.mu.Unlock()
	if len(batch) == 0 || h.db == nil {
		return
	}
	rows := make([]db.SourceUsage, 0, len(batch))
	for _, u := range batch {
		rows = append(rows, *u)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := h.db.AddSourceUsage(ctx, rows); err != nil {
		slog.Warn("source usage", "err", err)
	}
}

const usageFlushEvery = 30 * time.Second

func (h *health) run(ctx context.Context) {
	t := time.NewTicker(usageFlushEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			h.flush()
			return
		case <-t.C:
			safe.Call("source usage", func() error { h.flush(); return nil })
		}
	}
}

// hungAfter is how long a request must have gone unanswered for its deadline
// running out to be held against the source.
var hungAfter = 15 * time.Second

// report records how one request to a source went. f is nil when the source
// answered, whatever it answered. A request the caller gave up on says
// nothing about the source.
func (s *Service) report(ctx context.Context, id, name string, f *breaker.Failure, began time.Time) {
	b := s.health.breaker(id, name)
	if err := ctx.Err(); err != nil {
		hung := errors.Is(err, context.DeadlineExceeded) && f != nil && !began.IsZero() && time.Since(began) >= hungAfter
		if !hung {
			b.Cancel()
			return
		}
	}
	var took time.Duration
	if !began.IsZero() {
		took = time.Since(began)
	}
	if f == nil {
		b.Success()
		s.health.count(id, purposeOf(ctx), 1, 0, took, 0)
		return
	}
	b.Fail(*f)
	s.health.count(id, purposeOf(ctx), 0, 1, took, 0)
}

// networkFailure is a request that never got an answer.
func networkFailure(err error) *breaker.Failure {
	var ne net.Error
	var ue *url.Error
	if errors.As(err, &ne) || errors.As(err, &ue) {
		return &breaker.Failure{Message: redactURL(err).Error()}
	}
	return nil
}

// ---------- debrid services ----------

var errKeyRejected = errors.New("the API key was rejected")

// outageError is a debrid service answering with a server error.
type outageError struct{ error }

func (e outageError) Unwrap() error { return e.error }

// debridFailure says whether an error is the service's fault. "Not cached",
// "no such torrent" and the like are answers.
func debridFailure(err error) *breaker.Failure {
	var cd *CooldownError
	var out outageError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &cd):
		return &breaker.Failure{Message: "asked too often", RetryAfter: cd.RetryAfter}
	case errors.Is(err, errKeyRejected):
		return &breaker.Failure{Message: errKeyRejected.Error(), Auth: true}
	case errors.As(err, &out):
		return &breaker.Failure{Message: redactURL(out.error).Error()}
	}
	return networkFailure(err)
}

// watched is a debrid service behind its breaker.
type watched struct {
	Provider
	s *Service
}

type watchedUsenet struct {
	watched
	u UsenetProvider
}

func (s *Service) watch(p Provider) Provider {
	w := watched{p, s}
	if u, ok := p.(UsenetProvider); ok {
		return &watchedUsenet{w, u}
	}
	return &w
}

// otherDebridReady reports whether another configured service could be asked
// instead of name.
func (s *Service) otherDebridReady(name string) bool {
	for _, p := range s.rawProviders() {
		id := SourceID(KindDebrid, p.Name())
		if p.Name() != name && !s.health.isPaused(id) && s.health.breaker(id, p.Name()).Ready() {
			return true
		}
	}
	return false
}

// call runs one request to the service if it may be asked, and records how
// it went.
func (w *watched) call(ctx context.Context, fn func() (answered bool, err error)) error {
	id, name := SourceID(KindDebrid, w.Name()), w.Name()
	if w.s.health.isPaused(id) {
		return fmt.Errorf("%s is paused: %w", name, errSourceDown)
	}
	b := w.s.health.breaker(id, name)
	if !b.Allow() && !(userWaiting(ctx) && !w.s.otherDebridReady(name)) {
		return fmt.Errorf("%s: %w", name, errSourceDown)
	}
	began := time.Now()
	answered, err := fn()
	var cd *CooldownError
	switch {
	case errors.As(err, &cd) && cd.Waiting:
		b.Cancel() // nothing was sent
	case !answered && err == nil:
		b.Cancel()
	default:
		w.s.report(ctx, id, name, debridFailure(err), began)
	}
	return err
}

func (w *watched) Check(ctx context.Context, hashes []string) (cached map[string]bool, known bool, err error) {
	err = w.call(ctx, func() (bool, error) {
		var e error
		cached, known, e = w.Provider.Check(ctx, hashes)
		return known, e
	})
	return cached, known, err
}

func (w *watched) Add(ctx context.Context, hash, magnet string) (tor *Torrent, err error) {
	err = w.call(ctx, func() (bool, error) {
		var e error
		tor, e = w.Provider.Add(ctx, hash, magnet)
		return true, e
	})
	return tor, err
}

func (w *watched) Link(ctx context.Context, ref, file string) (link string, err error) {
	err = w.call(ctx, func() (bool, error) {
		var e error
		link, e = w.Provider.Link(ctx, ref, file)
		return true, e
	})
	return link, err
}

func (w *watchedUsenet) AddUsenet(ctx context.Context, hash, nzb, name string) (tor *Torrent, err error) {
	err = w.call(ctx, func() (bool, error) {
		var e error
		tor, e = w.u.AddUsenet(ctx, hash, nzb, name)
		return true, e
	})
	return tor, err
}

func (w *watchedUsenet) LinkUsenet(ctx context.Context, ref, file string) (link string, err error) {
	err = w.call(ctx, func() (bool, error) {
		var e error
		link, e = w.u.LinkUsenet(ctx, ref, file)
		return true, e
	})
	return link, err
}
