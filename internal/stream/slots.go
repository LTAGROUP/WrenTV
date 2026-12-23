package stream

import (
	"context"
	"errors"
	"math"
	"runtime"
	"slices"
	"sync"
	"time"
)

// ---------- transcode slots ----------
//
// Every running encode holds units in proportion to what it costs: a 1080p
// source is 2, 720p or less 1, 4K 8, and 10-bit half as much again. What
// doesn't fit waits its turn, viewers before background work.

var (
	slotWait    = 5 * time.Second  // how long a viewer queues before being told
	reclaimIdle = 60 * time.Second // a session this quiet gives its encoder up
)

// ErrTranscodeBusy means every transcode slot stayed taken.
var ErrTranscodeBusy = errors.New("the server is converting as much video as it can right now, try again in a moment")

// SlotUse is how busy the transcoder is, in units.
type SlotUse struct {
	Used     int `json:"used"`
	Capacity int `json:"capacity"`
	Running  int `json:"running"` // encodes holding units
	Waiting  int `json:"waiting"` // encodes queued
}

type slots struct {
	capacity func() int
	reclaim  func(except *Session)

	mu      sync.Mutex
	used    int
	running int
	queue   []*waiter
}

type waiter struct {
	units      int
	background bool
	granted    chan struct{}
}

type lease struct {
	q     *slots
	units int
	once  sync.Once
}

func newSlots(capacity func() int, reclaim func(*Session)) *slots {
	return &slots{capacity: capacity, reclaim: reclaim}
}

func (l *lease) release() {
	l.once.Do(func() {
		l.q.mu.Lock()
		defer l.q.mu.Unlock()
		l.q.used -= l.units
		l.q.running--
		l.q.grant()
	})
}

// fits is called with q.mu held. Something costlier than the whole capacity
// may still run, alone.
func (q *slots) fits(units int) bool { return q.used == 0 || q.used+units <= q.capacity() }

// grant starts whoever can start, viewers first and in the order they came.
func (q *slots) grant() {
	for _, background := range []bool{false, true} {
		for i := 0; i < len(q.queue); {
			w := q.queue[i]
			if w.background != background {
				i++
				continue
			}
			if !q.fits(w.units) {
				return // nobody overtakes the one at the front
			}
			q.used += w.units
			q.running++
			q.queue = slices.Delete(q.queue, i, i+1)
			close(w.granted)
		}
	}
}

// try takes units only if nothing has to wait for them.
func (q *slots) try(_ *Session, units int) *lease {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.queue) > 0 || !q.fits(units) {
		return nil
	}
	q.used += units
	q.running++
	return &lease{q: q, units: units}
}

// acquire waits for units: viewers at most for wait, background work (wait 0)
// for as long as ctx lasts.
func (q *slots) acquire(ctx context.Context, s *Session, units int, background bool, wait time.Duration) (*lease, error) {
	q.mu.Lock()
	full := len(q.queue) > 0 || !q.fits(units)
	q.mu.Unlock()
	if full && !background && q.reclaim != nil {
		q.reclaim(s)
	}
	w := &waiter{units: units, background: background, granted: make(chan struct{})}
	q.mu.Lock()
	q.queue = append(q.queue, w)
	q.grant()
	q.mu.Unlock()
	var expired <-chan time.Time
	if wait > 0 {
		t := time.NewTimer(wait)
		defer t.Stop()
		expired = t.C
	}
	var err error
	select {
	case <-w.granted:
	case <-ctx.Done():
		err = ctx.Err()
	case <-expired:
		err = ErrTranscodeBusy
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if i := slices.Index(q.queue, w); i >= 0 {
		q.queue = slices.Delete(q.queue, i, i+1)
		q.grant() // those behind may fit where this one didn't
		return nil, err
	}
	l := &lease{q: q, units: units}
	if err != nil {
		// Granted just as it gave up.
		q.used -= units
		q.running--
		q.grant()
		return nil, err
	}
	return l, nil
}

// Slots reports how busy the transcoder is.
func (m *Manager) Slots() SlotUse {
	q := m.slots
	q.mu.Lock()
	defer q.mu.Unlock()
	return SlotUse{Used: q.used, Capacity: q.capacity(), Running: q.running, Waiting: len(q.queue)}
}

// AcquireSlot queues background video work behind the viewers. Call release
// when done.
func (m *Manager) AcquireSlot(ctx context.Context, width, height, bitDepth int) (release func(), err error) {
	l, err := m.slots.acquire(ctx, nil, slotUnits(width, height, bitDepth), true, 0)
	if err != nil {
		return nil, err
	}
	return l.release, nil
}

// capacity is how many units the hardware is trusted with.
func (m *Manager) capacity() int {
	if n := m.limits().MaxTranscodes; n > 0 {
		return n * 2
	}
	switch m.HW().Kind {
	case "nvenc", "amf":
		return 16
	case "qsv", "vaapi", "videotoolbox":
		return 8
	}
	return max(2, runtime.NumCPU()/2)
}

// slotUnits is what encoding from a source of this size costs.
func slotUnits(width, height, bitDepth int) int {
	units := 1
	switch {
	case width > 2560 || height > 1440:
		units = 8
	case width > 1280 || height > 720:
		units = 2
	}
	if bitDepth > 8 {
		units = int(math.Round(float64(units) * 1.5))
	}
	return units
}

func (s *Session) units() int {
	_, info, _ := s.Current()
	if v := info.PrimaryVideo(); v != nil {
		return slotUnits(v.Width, v.Height, v.BitDepth)
	}
	return 1
}

// reclaim takes the encoders of sessions nobody has asked anything of for a
// while, to make room for one that is being watched.
func (m *Manager) reclaim(except *Session) {
	for _, s := range m.List() {
		if s != except && s.tx != nil && s.Idle() > reclaimIdle && !s.busy() {
			s.tx.rest(whyReclaimed)
		}
	}
}
