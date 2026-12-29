package livetv

import (
	"sync"
	"time"
)

const (
	// What someone joining a channel is given to start on: enough to last
	// until the next burst of a provider that sends in bursts.
	backlogFor = 20 * time.Second
	// The most kept for that, whatever the channel's bitrate.
	backlogMax = 64 << 20
	// What's kept of a stream whose clock can't be read.
	backlogUnclocked = 1 << 20
	// How far a viewer may fall behind before skipping ahead. An opening burst
	// of half a minute has to fit: players read only so far ahead.
	queueMax = 64 << 20
)

// queue is what a viewer has still to be sent. Past queueMax it loses the
// oldest, so nobody waits for a viewer who can't keep up.
type queue struct {
	mu     sync.Mutex
	chunks [][]byte
	bytes  int
	closed bool
	wake   chan struct{}
}

func newQueue() *queue { return &queue{wake: make(chan struct{}, 1)} }

func (q *queue) signal() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *queue) push(b []byte) {
	q.mu.Lock()
	q.chunks, q.bytes = append(q.chunks, b), q.bytes+len(b)
	for q.bytes > queueMax && len(q.chunks) > 1 {
		q.popLocked()
	}
	q.mu.Unlock()
	q.signal()
}

func (q *queue) popLocked() []byte {
	b := q.chunks[0]
	q.chunks[0] = nil // the array outlives the slice
	q.chunks, q.bytes = q.chunks[1:], q.bytes-len(b)
	return b
}

// close ends the queue once what's in it has been taken.
func (q *queue) close() {
	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()
	q.signal()
}

// next waits for the next chunk. It's false once the queue has ended or stop
// is closed.
func (q *queue) next(stop <-chan struct{}) ([]byte, bool) { return q.nextOr(stop, nil) }

// nextOr is next, but gives up waiting when quiet fires: true with no chunk.
func (q *queue) nextOr(stop <-chan struct{}, quiet <-chan time.Time) ([]byte, bool) {
	for {
		select {
		case <-stop:
			return nil, false
		default:
		}
		q.mu.Lock()
		if len(q.chunks) > 0 {
			b := q.popLocked()
			q.mu.Unlock()
			return b, true
		}
		closed := q.closed
		q.mu.Unlock()
		if closed {
			return nil, false
		}
		select {
		case <-q.wake:
		case <-quiet:
			return nil, true
		case <-stop:
			return nil, false
		}
	}
}

// backlog is the last backlogFor of a channel.
type backlog struct {
	clock  tsClock
	chunks []stamped
	bytes  int
}

type stamped struct {
	b  []byte
	at time.Duration
}

func (l *backlog) add(b []byte) {
	l.clock.read(b)
	now := l.clock.now
	l.chunks, l.bytes = append(l.chunks, stamped{b, now}), l.bytes+len(b)
	limit := backlogMax
	if now == 0 {
		limit = backlogUnclocked
	}
	for len(l.chunks) > 1 && (l.bytes > limit || now-l.chunks[0].at > backlogFor) {
		l.bytes -= len(l.chunks[0].b)
		l.chunks[0] = stamped{}
		l.chunks = l.chunks[1:]
	}
}

// tsClock counts how much of a transport stream has gone by, from the clock
// in its packets (PCR). When it arrived says nothing: a burst holds many
// seconds.
type tsClock struct {
	now   time.Duration
	pid   int
	last  int64 // in 90 kHz ticks
	known bool
	quiet int // bytes since pid was last heard from
}

const (
	pcrWrap = 1 << 33
	// A larger step is a new connection or an edited stream, not time passing.
	pcrJump = 10 * 90000
	// A clock not heard from for this long has moved to another pid.
	pcrLost = 4 << 20
)

// pcrOf is the clock in a packet, for those with one.
func pcrOf(p []byte) (pid int, pcr int64, ok bool) {
	// An adaptation field that's long enough and says it has a clock.
	if p[3]&0x20 == 0 || p[4] < 7 || p[5]&0x10 == 0 {
		return 0, 0, false
	}
	return int(p[1]&0x1f)<<8 | int(p[2]),
		int64(p[6])<<25 | int64(p[7])<<17 | int64(p[8])<<9 | int64(p[9])<<1 | int64(p[10])>>7, true
}

func (c *tsClock) read(b []byte) {
	for ; len(b) >= tsPacket && b[0] == 0x47; b = b[tsPacket:] {
		c.quiet += tsPacket
		pid, pcr, ok := pcrOf(b)
		if !ok {
			continue
		}
		if c.known && pid != c.pid && c.quiet < pcrLost {
			continue // another programme's
		}
		if c.known && pid == c.pid {
			if d := (pcr - c.last + pcrWrap) % pcrWrap; d < pcrJump {
				c.now += time.Duration(d) * time.Second / 90000
			}
		}
		c.known, c.pid, c.last, c.quiet = true, pid, pcr, 0
	}
}
