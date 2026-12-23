// Package breaker stops the server hammering a source that is failing. Every
// source (debrid service, addon, indexer, news server) has one: after a few
// failures in a row it is left alone for a while, then asked once to see
// whether it's back.
package breaker

import (
	"sync"
	"time"
)

const (
	// threshold is how many failures in a row open a breaker: one or two are
	// an ordinary bad moment.
	threshold = 3
	baseWait  = 30 * time.Second
	maxWait   = 30 * time.Minute
	// A refused key won't fix itself, so it's asked about far less often.
	authWait    = 15 * time.Minute
	maxAuthWait = 6 * time.Hour
	// maxRetryAfter bounds what a source may ask us to wait.
	maxRetryAfter = 24 * time.Hour
	// probeFor is how long one trial request holds the others off. One whose
	// outcome is never reported mustn't shut the source for good.
	probeFor = time.Minute
)

// States a source can be in.
const (
	OK       = "ok"
	Degraded = "degraded" // failing, or waiting to be tried again
	Down     = "down"
)

// Failure is one request that went wrong because of the source.
type Failure struct {
	// Message is shown to the owner; it must hold no key or address with one.
	Message string
	// RetryAfter is how long the source asked to be left alone, if it did.
	RetryAfter time.Duration
	// Auth means the key or login was refused.
	Auth bool
}

// Snapshot is a breaker's state, as saved and shown.
type Snapshot struct {
	Failures int       `json:"failures"`
	Trips    int       `json:"trips"` // times opened since it last worked
	Until    time.Time `json:"until"`
	Auth     bool      `json:"auth"`
	Error    string    `json:"error"`
	LastOK   time.Time `json:"lastOk"`
	LastFail time.Time `json:"lastFail"`
}

// State says how the source is doing.
func (s Snapshot) State() string {
	switch {
	case s.Trips > 0 && time.Now().Before(s.Until):
		return Down
	case s.Trips > 0 || s.Failures > 0:
		return Degraded
	}
	return OK
}

// Change describes what a result did to a breaker.
type Change struct {
	// Opened is set when a working source was just put aside, and Closed when
	// one that had been put aside answered again.
	Opened, Closed bool
	Now            Snapshot
}

// Breaker tracks one source.
type Breaker struct {
	mu    sync.Mutex
	s     Snapshot
	probe time.Time // when the trial request under way began
	// saved is when a success was last passed on: every one would be a
	// write per request.
	saved    time.Time
	onChange func(Change)
	now      func() time.Time
}

// New makes a breaker; onChange, which may be nil, is told (outside any
// lock) when the state worth saving changes.
func New(onChange func(Change)) *Breaker {
	return &Breaker{onChange: onChange, now: time.Now}
}

// Restore puts back a saved state, such as after a restart.
func (b *Breaker) Restore(s Snapshot) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.s = s
}

// Snapshot is the state right now.
func (b *Breaker) Snapshot() Snapshot {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.s
}

// Ready reports whether Allow would let a request through, without taking
// the trial request.
func (b *Breaker) Ready() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.ready()
}

func (b *Breaker) ready() bool {
	now := b.now()
	if now.Before(b.s.Until) {
		return false
	}
	return b.s.Trips == 0 || now.Sub(b.probe) >= probeFor
}

// Allow reports whether the source may be asked. Once an open breaker's wait
// is over one request is let through as a trial; the rest wait for its
// outcome (Success, Fail or Cancel).
func (b *Breaker) Allow() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.ready() {
		return false
	}
	if b.s.Trips > 0 {
		b.probe = b.now()
	}
	return true
}

// Cancel gives a trial request back without a verdict: the caller gave up,
// which says nothing about the source.
func (b *Breaker) Cancel() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.probe = time.Time{}
}

// Success closes the breaker.
func (b *Breaker) Success() {
	b.mu.Lock()
	now := b.now()
	closed := b.s.Trips > 0
	changed := closed || b.s.Failures > 0 || now.Sub(b.saved) >= time.Minute
	b.s = Snapshot{LastOK: now, LastFail: b.s.LastFail}
	b.probe = time.Time{}
	if changed {
		b.saved = now
	}
	c := Change{Closed: closed, Now: b.s}
	b.mu.Unlock()
	if changed && b.onChange != nil {
		b.onChange(c)
	}
}

// Fail counts a failure.
func (b *Breaker) Fail(f Failure) {
	b.mu.Lock()
	now := b.now()
	// Requests already under way when it opened fail too; they're the same
	// outage and mustn't double the wait.
	sameOutage := b.s.Trips > 0 && now.Before(b.s.Until) && b.probe.IsZero()
	wasOpen := b.s.Trips > 0
	b.s.Failures++
	b.s.Error, b.s.LastFail, b.s.Auth = f.Message, now, f.Auth
	b.probe = time.Time{}
	if !sameOutage && (f.Auth || wasOpen || b.s.Failures >= threshold) {
		base, most := baseWait, maxWait
		if f.Auth {
			base, most = authWait, maxAuthWait
		}
		b.s.Trips++
		wait := base
		for i := 1; i < b.s.Trips && wait < most; i++ {
			wait *= 2
		}
		b.s.Until = now.Add(min(wait, most))
	}
	if ra := min(f.RetryAfter, maxRetryAfter); ra > 0 {
		if until := now.Add(ra); until.After(b.s.Until) {
			b.s.Until = until
		}
	}
	c := Change{Opened: !wasOpen && b.s.Trips > 0, Now: b.s}
	b.mu.Unlock()
	if b.onChange != nil {
		b.onChange(c)
	}
}

// Reset is the owner saying to try again now.
func (b *Breaker) Reset() {
	b.mu.Lock()
	closed := b.s.Trips > 0
	b.s = Snapshot{LastOK: b.s.LastOK, LastFail: b.s.LastFail}
	b.probe = time.Time{}
	c := Change{Closed: closed, Now: b.s}
	b.mu.Unlock()
	if b.onChange != nil {
		b.onChange(c)
	}
}
