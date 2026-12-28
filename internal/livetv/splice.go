package livetv

import "time"

// replayMax is how far back a new connection may start and still count as a
// repeat of what was sent.
const replayMax = 90 * 90000 // in 90 kHz ticks

// spliceHold is how much of a new connection is looked at for a clock.
const spliceHold = 4 << 20

// splice joins a reopened connection to what was sent before it. Providers
// start each one with their last half minute. Sent again it would be added as
// new video, leaving every viewer that much further behind at each reconnect,
// until what they ask for is no longer kept.
type splice struct {
	pid   int
	last  int64 // the last clock sent
	after int   // packets sent since

	state   int
	held    []byte
	quiet   int   // bytes dropped since the last clock
	from    int64 // the first clock of the repeat
	skipped time.Duration
}

const (
	spliceLook  = iota // for the first clock
	spliceDrop         // until the last clock sent comes by
	spliceCount        // the packets that were sent after it
	spliceDone
)

// newSplice continues from where a clock is. With no clock there's nothing to
// go by, and everything is passed on.
func newSplice(c tsClock) *splice {
	if !c.known {
		return &splice{state: spliceDone}
	}
	return &splice{pid: c.pid, last: c.last, after: c.quiet / tsPacket}
}

func ticks(from, to int64) int64 { return (to - from + pcrWrap) % pcrWrap }

// next takes whole packets and returns those not sent before.
func (s *splice) next(b []byte) []byte {
	if s.state == spliceDone {
		return b
	}
	if b[0] != 0x47 {
		return s.done(b)
	}
	for i := 0; i+tsPacket <= len(b); i += tsPacket {
		p := b[i : i+tsPacket]
		pid, pcr, ok := pcrOf(p)
		ok = ok && pid == s.pid
		if s.state == spliceLook {
			if !ok {
				if s.held = append(s.held, p...); len(s.held) > spliceHold {
					return s.done(b[i+tsPacket:])
				}
				continue
			}
			if ticks(pcr, s.last) > replayMax {
				return s.done(b[i:]) // it carries on, or is another clock
			}
			s.state, s.held, s.from = spliceDrop, nil, pcr
		}
		if s.quiet += tsPacket; ok {
			s.quiet = 0
		}
		switch {
		case s.state == spliceCount && (ok || s.after == 0):
			return s.done(b[i:])
		case s.state == spliceCount:
			s.after--
		case ok && pcr == s.last:
			s.state, s.skipped = spliceCount, time.Duration(ticks(s.from, pcr))*time.Second/90000
		case ok && ticks(pcr, s.last) > replayMax, s.quiet > spliceHold:
			// Past it, or the clock changed.
			if d := ticks(s.from, s.last); d <= replayMax {
				s.skipped = time.Duration(d) * time.Second / 90000
			}
			return s.done(b[i:])
		}
	}
	return nil
}

func (s *splice) done(b []byte) []byte {
	out := b
	if len(s.held) > 0 {
		out = append(s.held, b...)
	}
	s.state, s.held = spliceDone, nil
	return out
}
