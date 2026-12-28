package livetv

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// broadcast is secs of a channel, ten clocks a second and every packet
// different, starting at start on its clock.
func broadcast(start time.Duration, secs int) []byte {
	var out []byte
	for i := range secs * 10 {
		b := clocked(256, start+time.Duration(i)*100*time.Millisecond, 9)
		for j := 0; j < 10; j++ {
			copy(b[j*tsPacket+20:], []byte{byte(i >> 8), byte(i), byte(j)})
		}
		out = append(out, b...)
	}
	return out
}

const second = 100 * tsPacket // of a broadcast

func TestReconnectCarriesOnWhereItStopped(t *testing.T) {
	wrap := time.Duration(pcrWrap/90) * time.Millisecond
	for name, start := range map[string]time.Duration{"plain": time.Hour, "clock wraps in the repeat": wrap - 20*time.Second} {
		all := broadcast(start, 60)
		for _, cut := range []int{40 * second, 40*second + tsPacket, 40*second + 7*tsPacket, 41*second - tsPacket} {
			var c tsClock
			c.read(all[:cut])
			s := newSplice(c)
			got := append([]byte(nil), all[:cut]...)
			for again := all[10*second+3*tsPacket:]; len(again) > 0; { // in uneven reads
				n := min(len(again), 37*tsPacket)
				got = append(got, s.next(again[:n:n])...)
				again = again[n:]
			}
			if !bytes.Equal(got, all) {
				t.Errorf("%s, cut at packet %d: %d bytes, want %d", name, cut/tsPacket, len(got), len(all))
			}
			if s.skipped < 29*time.Second || s.skipped > 31*time.Second {
				t.Errorf("%s: skipped %s", name, s.skipped)
			}
		}
	}
}

func TestReconnectPassesOnWhatItCannotPlace(t *testing.T) {
	var c tsClock
	c.read(broadcast(time.Hour, 5))
	for name, in := range map[string][]byte{
		"carries straight on":    broadcast(time.Hour+5*time.Second, 5),
		"clock started over":     broadcast(0, 5),
		"no clock":               packets(3, spliceHold/tsPacket+50),
		"not a transport stream": bytes.Repeat([]byte("x"), 50*tsPacket),
	} {
		if got := newSplice(c).next(bytes.Clone(in)); !bytes.Equal(got, in) {
			t.Errorf("%s: %d bytes of %d", name, len(got), len(in))
		}
	}
	if got := newSplice(tsClock{}).next(packets(1, 3)); len(got) != 3*tsPacket {
		t.Error("nothing sent before, yet something was dropped")
	}
	// The last clock sent never comes by exactly: go on from the next.
	s, in := newSplice(c), broadcast(time.Hour-10*time.Second+50*time.Millisecond, 20)
	if got := s.next(in); len(got) == 0 || len(got) > 6*second {
		t.Errorf("other clock values: %d bytes sent", len(got))
	}
}

func TestViewersSeeNoRepeatAfterSeveralCuts(t *testing.T) {
	all := broadcast(time.Hour, 60)
	var dials atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := int(dials.Add(1))
		if n%2 == 0 {
			w.WriteHeader(466)
			return
		}
		end := min((20+5*n)*second+n*tsPacket, len(all)) // each gets a bit further
		w.Write(all[max(0, end-30*second):end])
	}))
	defer up.Close()
	s := testService(&Channel{ID: "c", Name: "One", URL: up.URL + "/one.ts", Source: "a"})
	resp := watch(t, play(t, s, "u", "c"))
	got := make([]byte, 50*second)
	if _, err := io.ReadFull(resp.Body, got); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, all[:len(got)]) {
		t.Error("the stream repeats or misses something")
	}
}
