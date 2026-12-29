package livetv

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// faster shortens the waits for one test.
func faster(t *testing.T, fill, hold time.Duration) {
	f, h := fillAfter, holdFor
	fillAfter, holdFor = fill, hold
	t.Cleanup(func() { fillAfter, holdFor = f, h })
}

// quietChannel answers every connection with first, then says nothing.
// dials counts connections and open those not closed yet.
func quietChannel(t *testing.T, first []byte) (url string, dials, open *atomic.Int32) {
	dials, open = new(atomic.Int32), new(atomic.Int32)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dials.Add(1)
		open.Add(1)
		defer open.Add(-1)
		w.Write(first)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	t.Cleanup(up.Close)
	return up.URL, dials, open
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); !ok(); time.Sleep(2 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal(what)
		}
	}
}

func TestSilenceIsFilled(t *testing.T) {
	faster(t, 10*time.Millisecond, time.Minute)
	url, _, _ := quietChannel(t, packets(1, 4))
	s := testService(&Channel{ID: "c", URL: url + "/c.ts", Source: "a"})
	resp := watch(t, play(t, s, "u", "c"))
	got := make([]byte, 7*tsPacket)
	if _, err := io.ReadFull(resp.Body, got); err != nil {
		t.Fatal(err)
	}
	if want := append(packets(1, 4), bytes.Repeat(filler, 3)...); !bytes.Equal(got, want) {
		t.Error("the silence wasn't filled with null packets after the video")
	}
}

func TestOnlyWholePacketsAreFollowedByFiller(t *testing.T) {
	for name, c := range map[string]struct {
		in   []byte
		want bool
	}{
		"packets":                {packets(1, 3), true},
		"part of one":            {packets(1, 3)[:500], false},
		"not a transport stream": {make([]byte, 3*tsPacket), false},
		"nothing":                {nil, false},
	} {
		if got := fillable(c.in); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// A dead channel still has to be an error, not a stream of filler.
func TestNoFillerBeforeTheChannelAnswers(t *testing.T) {
	faster(t, time.Millisecond, time.Minute)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(20 * time.Millisecond)
		http.NotFound(w, r)
	}))
	defer up.Close()
	s := testService(&Channel{ID: "c", URL: up.URL + "/c.ts", Source: "a"})
	if resp := watch(t, play(t, s, "u", "c")); resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status %d", resp.StatusCode)
	}
}

func TestDroppedViewerComesBackToTheSameUpstream(t *testing.T) {
	faster(t, time.Minute, time.Minute)
	url, dials, open := quietChannel(t, packets(1, 4))
	s := testService(&Channel{ID: "c", URL: url + "/c.ts", Source: "a"})
	x := play(t, s, "u", "c")
	for range 3 {
		resp := watch(t, x)
		if _, err := io.ReadFull(resp.Body, make([]byte, 4*tsPacket)); err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		eventually(t, "the upstream wasn't held", func() bool {
			s.feeds.mu.Lock()
			defer s.feeds.mu.Unlock()
			f := s.feeds.m["c"]
			return f != nil && f.hold != nil
		})
	}
	if n := dials.Load(); n != 1 {
		t.Errorf("upstream connections: %d", n)
	}
	s.Stop(x.ID, "u", false)
	eventually(t, "the upstream outlived the session", func() bool { return open.Load() == 0 })
}

func TestHeldUpstreamCloses(t *testing.T) {
	for name, c := range map[string]struct {
		hold time.Duration
		then func(s *Service)
	}{
		"when nobody comes back": {20 * time.Millisecond, func(*Service) {}},
		"for another channel":    {time.Minute, func(s *Service) { s.subscribe("d", s.candidates(s.byID["d"], "", "")) }},
	} {
		t.Run(name, func(t *testing.T) {
			faster(t, time.Minute, c.hold)
			url, _, open := quietChannel(t, packets(1, 4))
			other, _, _ := quietChannel(t, packets(2, 4))
			s := testService(&Channel{ID: "c", URL: url + "/c.ts", Source: "a"}, &Channel{ID: "d", URL: other + "/d.ts", Source: "a"})
			x := play(t, s, "u", "c")
			sub := s.subscribe("c", x.cands)
			sub.next(context.Background().Done())
			sub.drop(x.ctx)
			c.then(s)
			eventually(t, "still open", func() bool { return open.Load() == 0 })
			s.feeds.mu.Lock()
			defer s.feeds.mu.Unlock()
			for _, f := range s.feeds.m {
				f.closeLocked()
			}
		})
	}
}

// One viewer leaving doesn't touch a channel others are watching.
func TestDropLeavesOthersWatching(t *testing.T) {
	faster(t, time.Minute, time.Millisecond)
	url, _, open := quietChannel(t, packets(1, 4))
	s := testService(&Channel{ID: "c", URL: url + "/c.ts", Source: "a"})
	x := play(t, s, "u", "c")
	stays, goes := s.subscribe("c", x.cands), s.subscribe("c", x.cands)
	defer stays.leave()
	stays.next(nil)
	goes.drop(x.ctx)
	time.Sleep(30 * time.Millisecond)
	if open.Load() != 1 {
		t.Error("the upstream closed under a viewer")
	}
}
