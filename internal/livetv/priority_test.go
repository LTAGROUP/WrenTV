package livetv

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/rand"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// priorityService has channels a to h, with a limit and promises.
func priorityService(t *testing.T, limit int, priority map[string]int) *Service {
	t.Helper()
	var chans []*Channel
	for _, id := range strings.Split("abcdefgh", "") {
		chans = append(chans, &Channel{ID: id, URL: "http://x.test/" + id + ".ts", Source: "p"})
	}
	s := testService(chans...)
	s.cfg.LiveTV.MaxStreams, s.cfg.LiveTV.Priority = limit, priority
	t.Cleanup(s.Close)
	return s
}

func on(user, device string) Viewer { return Viewer{UserID: user, Device: device} }

func tune(t *testing.T, s *Service, v Viewer, channel string) *Session {
	t.Helper()
	x, err := s.Play(context.Background(), v, channel, false)
	if err != nil {
		t.Fatalf("%s on %s: %v", v.UserID, channel, err)
	}
	return x
}

func refused(t *testing.T, s *Service, v Viewer, channel string) error {
	t.Helper()
	_, err := s.Play(context.Background(), v, channel, false)
	if !errors.Is(err, ErrBusy) {
		t.Fatalf("%s on %s: want busy, got %v", v.UserID, channel, err)
	}
	return err
}

// watching is "user:channel" for every session.
func watching(s *Service) string {
	var out []string
	for _, x := range s.Sessions() {
		out = append(out, x.UserID+":"+x.ChannelID)
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

func wantWatching(t *testing.T, s *Service, want string) {
	t.Helper()
	if got := watching(s); got != want {
		t.Fatalf("watching %q, want %q", got, want)
	}
}

func TestPriorityTakesAConnectionFromSomeoneWithout(t *testing.T) {
	s := priorityService(t, 2, map[string]int{"ann": 1})
	tune(t, s, on("bob", "1"), "a")
	last := tune(t, s, on("cat", "2"), "b") // both borrow while ann isn't watching
	tune(t, s, on("ann", "3"), "c")
	wantWatching(t, s, "ann:c bob:a")
	if !s.WasBumped(last.ID) {
		t.Error("cat isn't told why")
	}
	if err := refused(t, s, on("cat", "2"), "b"); err.Error() != Bumped {
		t.Errorf("cat trying again is told %q", err)
	}
	refused(t, s, on("dan", "4"), "d")
	wantWatching(t, s, "ann:c bob:a")
}

func TestPriorityStopsAtTheNumber(t *testing.T) {
	s := priorityService(t, 3, map[string]int{"ann": 2})
	tune(t, s, on("bob", "1"), "a")
	tune(t, s, on("cat", "2"), "b")
	tune(t, s, on("ann", "3"), "c")
	tune(t, s, on("ann", "4"), "d")
	wantWatching(t, s, "ann:c ann:d bob:a")
	// A third is like anyone's, and doesn't cost her the two she has.
	refused(t, s, on("ann", "5"), "e")
	wantWatching(t, s, "ann:c ann:d bob:a")
}

func TestExtraStreamOfAPriorityViewerCanBeTaken(t *testing.T) {
	s := priorityService(t, 2, map[string]int{"ann": 1, "bob": 1})
	tune(t, s, on("ann", "1"), "a")
	tune(t, s, on("ann", "2"), "b") // borrowed from bob
	tune(t, s, on("bob", "3"), "c")
	wantWatching(t, s, "ann:a bob:c")
}

func TestPriorityChangingChannelTakesNobodysPlace(t *testing.T) {
	s := priorityService(t, 3, map[string]int{"ann": 2})
	tune(t, s, on("bob", "1"), "a")
	tune(t, s, on("cat", "2"), "b")
	tune(t, s, on("ann", "3"), "c")
	tune(t, s, on("ann", "3"), "d") // the app hasn't closed c yet
	wantWatching(t, s, "ann:d bob:a cat:b")
}

// A player that doesn't name its device gets a moment to close its channel.
func TestUnnamedDeviceChangingChannel(t *testing.T) {
	s := priorityService(t, 2, map[string]int{"ann": 2})
	v := Viewer{UserID: "ann", Client: "Chrome 10.0.0.1"}
	tune(t, s, on("bob", "1"), "a")
	old := tune(t, s, v, "b")
	time.AfterFunc(50*time.Millisecond, func() { s.Stop(old.ID, "ann", false) })
	tune(t, s, v, "c")
	wantWatching(t, s, "ann:c bob:a")
	// One that keeps it open is a second screen, and she has a second stream.
	tune(t, s, v, "d")
	wantWatching(t, s, "ann:c ann:d")
}

func TestChannelSharedWithPriorityStays(t *testing.T) {
	s := priorityService(t, 2, map[string]int{"ann": 1, "bob": 1})
	tune(t, s, on("cat", "1"), "a")
	tune(t, s, on("ann", "2"), "a")
	tune(t, s, on("dan", "3"), "b")
	tune(t, s, on("bob", "4"), "c")
	wantWatching(t, s, "ann:a bob:c cat:a")
}

func TestPreviewsGiveWayAndTakeNothing(t *testing.T) {
	s := priorityService(t, 2, map[string]int{"ann": 1})
	preview := func(user, device string) Viewer { return Viewer{UserID: user, Device: device, Preview: true} }
	tune(t, s, preview("bob", "1"), "a")
	tune(t, s, on("cat", "2"), "b")
	refused(t, s, preview("ann", "3"), "c") // skimming the guide disconnects nobody
	tune(t, s, on("ann", "3"), "c")
	wantWatching(t, s, "ann:c cat:b")
	refused(t, s, preview("cat", "4"), "d") // nor another screen of one's own
	wantWatching(t, s, "ann:c cat:b")
}

func TestProfilesShareTheirAccountsPriority(t *testing.T) {
	s := priorityService(t, 2, map[string]int{"home": 1})
	mum := Viewer{UserID: "mum", Account: "home", Device: "1"}
	kid := Viewer{UserID: "kid", Account: "home", Device: "2"}
	tune(t, s, on("bob", "3"), "a")
	tune(t, s, on("cat", "4"), "b")
	tune(t, s, mum, "c")
	refused(t, s, kid, "d")
	wantWatching(t, s, "bob:a mum:c")
}

// Without priorities nothing changes: one's own other screen makes room.
func TestOwnScreensMakeRoomWithoutPriority(t *testing.T) {
	s := priorityService(t, 2, nil)
	tune(t, s, on("ann", "1"), "a")
	tune(t, s, on("bob", "2"), "b")
	tune(t, s, on("ann", "3"), "c")
	wantWatching(t, s, "ann:c bob:b")
}

// Two screens of someone whose channel was taken mustn't take it in turns.
func TestBumpedScreenLeavesTheOtherAlone(t *testing.T) {
	s := priorityService(t, 2, map[string]int{"ann": 1})
	tune(t, s, on("bob", "1"), "a")
	tune(t, s, on("bob", "2"), "b")
	tune(t, s, on("ann", "3"), "c")
	refused(t, s, on("bob", "2"), "b")
	wantWatching(t, s, "ann:c bob:a")
}

// countedConn is a provider connection that is counted while it's open.
type countedConn struct {
	net.Conn
	once sync.Once
	open *atomic.Int32
}

func (c *countedConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(func() { c.open.Add(-1) })
	return err
}

// Providers refuse or cut connections over their limit, so the one being taken
// is closed before the next is opened. That's counted where connections are
// made: a provider itself notices a closed one a moment later.
func TestTakenConnectionIsClosedBeforeTheNextOpens(t *testing.T) {
	var open, over atomic.Int32
	real := streamClient
	t.Cleanup(func() { streamClient = real })
	streamClient = &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		if open.Add(1) > 2 {
			over.Add(1)
		}
		c, err := (&net.Dialer{}).DialContext(ctx, network, addr)
		if err != nil {
			open.Add(-1)
			return nil, err
		}
		return &countedConn{Conn: c, open: &open}, nil
	}}}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for r.Context().Err() == nil {
			if _, err := w.Write(packets(1, 20)); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			time.Sleep(2 * time.Millisecond)
		}
	}))
	t.Cleanup(up.Close) // after the streams, which it would wait for
	s := priorityService(t, 2, map[string]int{"ann": 1})
	for _, c := range s.visible {
		c.URL = up.URL + "/" + c.ID + ".ts"
	}
	read := func(resp *http.Response) {
		t.Helper()
		if _, err := io.CopyN(io.Discard, resp.Body, 100*tsPacket); err != nil {
			t.Fatal(err)
		}
	}
	kept := watch(t, tune(t, s, on("ann", "1"), "a"))
	read(kept)
	s.cfg.LiveTV.Priority = map[string]int{"ann": 1, "bob": 1}
	taken := watch(t, tune(t, s, on("cat", "2"), "b"))
	read(taken)
	began := time.Now()
	read(watch(t, tune(t, s, on("bob", "3"), "c")))
	if d := time.Since(began); d > time.Second {
		t.Errorf("bob waited %s", d)
	}
	if _, err := io.Copy(io.Discard, taken.Body); err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("cat's stream: %v", err)
	}
	read(kept)
	if n := over.Load(); n > 0 {
		t.Errorf("went over the provider's limit %d times", n)
	}
}

// A viewer whose connection drops for a moment keeps their channel open, with
// somebody else opening one meanwhile.
func TestHeldChannelIsNotClosedForSomeoneElse(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(packets(1, 20))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer up.Close()
	s := priorityService(t, 2, map[string]int{"ann": 1})
	for _, c := range s.visible {
		c.URL = up.URL + "/" + c.ID + ".ts"
	}
	ann := tune(t, s, on("ann", "1"), "a")
	s.subscribe("a", ann.cands).drop(ann.ctx)
	bob := tune(t, s, on("bob", "2"), "b")
	defer s.subscribe("b", bob.cands).leave()
	s.feeds.mu.Lock()
	defer s.feeds.mu.Unlock()
	if s.feeds.m["a"] == nil {
		t.Error("ann's channel was closed")
	}
}

// Looking a channel up takes a while. Its place is held meanwhile, and can be
// taken like any other.
func TestPlaceIsHeldDuringLookup(t *testing.T) {
	asked := make(chan struct{}, 1)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked <- struct{}{}
		<-r.Context().Done()
	}))
	defer up.Close()
	s := priorityService(t, 1, map[string]int{"ann": 1})
	s.byID["a"].URL = up.URL + "/a" // no extension: the server has to look
	done := make(chan error, 1)
	go func() {
		_, err := s.Play(context.Background(), on("bob", "1"), "a", false)
		done <- err
	}()
	<-asked
	refused(t, s, on("cat", "2"), "b")
	tune(t, s, on("ann", "3"), "c")
	select {
	case err := <-done:
		if err == nil || err.Error() != Bumped {
			t.Errorf("bob was told %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("bob's lookup went on")
	}
	wantWatching(t, s, "ann:c")
}

// Whatever people do, a priority viewer under their number always gets a
// channel, nobody else's doing stops one, and the limit holds.
func TestPromisesAreAlwaysKept(t *testing.T) {
	for seed := range int64(300) {
		rnd := rand.New(rand.NewSource(seed))
		limit := 1 + rnd.Intn(5)
		priority := map[string]int{}
		for left, i := limit, 0; left > 0 && i < 3; i++ {
			n := rnd.Intn(left + 1)
			priority[fmt.Sprint("p", i)] = n
			left -= n
		}
		users := []string{"p0", "p1", "p2", "x", "y", "z"}
		s := priorityService(t, limit, priority)
		for range 150 {
			before := maps.Clone(s.sessions.byID)
			if rnd.Intn(4) == 0 {
				for id, x := range before {
					s.Stop(id, x.UserID, false)
					break
				}
				continue
			}
			u := users[rnd.Intn(len(users))]
			v := Viewer{UserID: u, Device: fmt.Sprint(u, rnd.Intn(4)), Preview: rnd.Intn(5) == 0}
			_, used := promised(before, priority)
			_, err := s.Play(context.Background(), v, string("abcdefgh"[rnd.Intn(8)]), false)
			if err != nil && !v.Preview && used[u] < priority[u] {
				t.Fatalf("seed %d: %s has %d of %d and was refused: %v", seed, u, used[u], priority[u], err)
			}
			for id, x := range before {
				// Its own promise, not one of somebody else on the channel.
				keep, _ := promised(before, map[string]int{x.UserID: priority[x.UserID]})
				if keep[x.ChannelID] && !x.viewer.Preview && x.UserID != u && s.Get(id) == nil {
					t.Fatalf("seed %d: %s lost %s to %s", seed, x.UserID, x.ChannelID, u)
				}
			}
			if n := len(channelsOf(s.sessions.byID)); n > limit {
				t.Fatalf("seed %d: %d channels, limit %d", seed, n, limit)
			}
		}
	}
}

// Everyone at once, for the race detector and the limit.
func TestPriorityAllAtOnce(t *testing.T) {
	s := priorityService(t, 3, map[string]int{"p": 2})
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			u := []string{"p", "x", "y", "z"}[i%4]
			_, _ = s.Play(context.Background(), on(u, fmt.Sprint(u, i%8)), string("abcdefgh"[i%8]), false)
			_ = s.Sessions()
		}()
	}
	wg.Wait()
	s.sessions.mu.Lock()
	defer s.sessions.mu.Unlock()
	if n := len(channelsOf(s.sessions.byID)); n > 3 {
		t.Errorf("%d channels open, limit 3", n)
	}
}
