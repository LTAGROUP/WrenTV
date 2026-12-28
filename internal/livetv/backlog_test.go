package livetv

import (
	"testing"
	"time"
)

// clocked is a packet whose clock reads at, then n packets without one.
func clocked(pid int, at time.Duration, n int) []byte {
	p := packets(0, 1+n)
	for i := 0; i < len(p); i += tsPacket {
		p[i+1], p[i+2], p[i+3] = byte(pid>>8), byte(pid), 0x10
	}
	t := int64(at/time.Millisecond) * 90 % pcrWrap
	p[3], p[4], p[5] = 0x30, 7, 0x10
	p[6], p[7], p[8], p[9], p[10] = byte(t>>25), byte(t>>17), byte(t>>9), byte(t>>1), byte(t<<7)
	return p
}

func TestBacklogIsTimeNotArrival(t *testing.T) {
	var l backlog
	for i := range 360 { // 36 seconds at once
		l.add(clocked(256, time.Duration(i)*100*time.Millisecond, 9))
	}
	if d := l.clock.now - l.chunks[0].at; d != backlogFor {
		t.Errorf("kept %s", d)
	}
	n := 0
	for _, c := range l.chunks {
		n += len(c.b)
	}
	if n != l.bytes || len(l.chunks) != 201 {
		t.Errorf("%d chunks, %d bytes counted as %d", len(l.chunks), n, l.bytes)
	}
}

func TestBacklogWithoutAClockIsBounded(t *testing.T) {
	var l backlog
	for range 100 {
		l.add(packets(0, 300))
	}
	if l.bytes > backlogUnclocked {
		t.Errorf("kept %d bytes", l.bytes)
	}
}

func TestClock(t *testing.T) {
	const s = time.Second
	wrap := time.Duration(pcrWrap/90) * time.Millisecond
	for name, c := range map[string]struct {
		in   []byte
		want time.Duration
	}{
		"wraps around":             {append(clocked(1, wrap-s, 0), clocked(1, wrap+s, 0)...), 2 * s},
		"starts over":              {append(append(clocked(1, 50*s, 0), clocked(1, 20*s, 0)...), clocked(1, 21*s, 0)...), s},
		"ignores other programmes": {append(append(clocked(1, 5*s, 0), clocked(2, 900*s, 0)...), clocked(1, 6*s, 0)...), s},
		"not a transport stream":   {make([]byte, 1000), 0},
	} {
		var k tsClock
		k.read(c.in)
		if d := k.now - c.want; d < -time.Millisecond || d > time.Millisecond {
			t.Errorf("%s: %s, want %s", name, k.now, c.want)
		}
	}
	var k tsClock
	k.read(clocked(1, s, 0))
	k.read(packets(0, pcrLost/tsPacket+1))
	k.read(append(clocked(2, 5*s, 0), clocked(2, 7*s, 0)...))
	if k.now != 2*s {
		t.Errorf("after moving to another pid: %s", k.now)
	}
}

func TestQueueLosesTheOldestAndEndsAfterTheRest(t *testing.T) {
	q := newQueue()
	chunk := make([]byte, queueMax/4)
	for i := range 6 {
		q.push(append([]byte{byte(i)}, chunk[1:]...))
	}
	q.close()
	var got []byte
	for {
		b, ok := q.next(nil)
		if !ok {
			break
		}
		got = append(got, b[0])
	}
	if string(got) != string([]byte{2, 3, 4, 5}) || q.bytes != 0 {
		t.Errorf("got %v, %d bytes left", got, q.bytes)
	}
	stop := make(chan struct{})
	close(stop)
	if _, ok := newQueue().next(stop); ok {
		t.Error("a stopped wait returned something")
	}
}
