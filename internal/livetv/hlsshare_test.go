package livetv

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// hits counts requests by path.
type hits struct {
	mu sync.Mutex
	m  map[string]int
}

func (h *hits) add(p string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.m == nil {
		h.m = map[string]int{}
	}
	h.m[p]++
}

func (h *hits) of(p string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.m[p]
}

// ask requests a file of a session, as its player would.
func ask(x *Session, link string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", "/"+link, nil)
	w := httptest.NewRecorder()
	x.ServeHTTP(w, r, strings.TrimPrefix(r.URL.Path, "/"))
	return w
}

// lastLink is the last address in a playlist.
func lastLink(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	if w.Code != 200 {
		t.Fatalf("playlist: %d %s", w.Code, w.Body)
	}
	lines := strings.Split(strings.TrimSpace(w.Body.String()), "\n")
	return lines[len(lines)-1]
}

// hlsProvider gives every asker of the main playlist its own addresses.
func hlsProvider(t *testing.T, h *hits, seg http.HandlerFunc) string {
	var token atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.add(r.URL.Path)
		switch r.URL.Path {
		case "/main.m3u8":
			fmt.Fprintf(w, "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1\nlist.m3u8?t=%d\n", token.Add(1))
		case "/list.m3u8":
			fmt.Fprintf(w, "#EXTM3U\n#EXT-X-TARGETDURATION:6\n#EXTINF:6,\nseg.ts?t=%s\n", r.URL.Query().Get("t"))
		default:
			seg(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestHLSViewersShareTheProvidersFiles(t *testing.T) {
	var h hits
	want := bytes.Repeat([]byte("video"), 100_000)
	up := hlsProvider(t, &h, func(w http.ResponseWriter, r *http.Request) { w.Write(want) })
	s := testService(&Channel{ID: "c", URL: up + "/main.m3u8", Source: "a"})
	viewers := []*Session{play(t, s, "ann", "c"), play(t, s, "bob", "c"), play(t, s, "cat", "c")}
	for _, x := range viewers {
		seg := ask(x, lastLink(t, ask(x, lastLink(t, ask(x, "index.m3u8")))))
		if seg.Code != 200 || !bytes.Equal(seg.Body.Bytes(), want) {
			t.Fatalf("segment: %d, %d bytes", seg.Code, seg.Body.Len())
		}
	}
	for _, p := range []string{"/main.m3u8", "/list.m3u8", "/seg.ts"} {
		if n := h.of(p); n != 1 {
			t.Errorf("%s was asked for %d times", p, n)
		}
	}
}

func TestALoneHLSViewerAlwaysAsksTheProvider(t *testing.T) {
	var h hits
	up := hlsProvider(t, &h, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("v")) })
	s := testService(&Channel{ID: "c", URL: up + "/main.m3u8", Source: "a"})
	x := play(t, s, "ann", "c")
	for range 2 {
		ask(x, lastLink(t, ask(x, lastLink(t, ask(x, "index.m3u8")))))
	}
	for _, p := range []string{"/main.m3u8", "/list.m3u8", "/seg.ts"} {
		if n := h.of(p); n != 2 {
			t.Errorf("%s was asked for %d times", p, n)
		}
	}
	s.downloads.mu.Lock()
	defer s.downloads.mu.Unlock()
	for _, d := range s.downloads.m {
		if !d.playlist {
			t.Error("a segment was kept for nobody")
		}
	}
}

func TestLeavingDoesNotEndASharedSegment(t *testing.T) {
	var h hits
	more, gone := make(chan struct{}), make(chan struct{})
	up := hlsProvider(t, &h, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("one"))
		w.(http.Flusher).Flush()
		select {
		case <-more:
			w.Write([]byte("two"))
		case <-r.Context().Done():
			close(gone)
		}
	})
	s := testService(&Channel{ID: "c", URL: up + "/list.m3u8", Source: "a"})
	ann, bob := play(t, s, "ann", "c"), play(t, s, "bob", "c")
	target := up + "/seg.ts"
	a := s.downloads.open(ann, target, false)
	b := s.downloads.open(bob, target, false)
	ctx := context.Background()
	for _, r := range []*reader{a, b} {
		if got, err := r.next(ctx); err != nil || string(got) != "one" {
			t.Fatalf("not passed on as it arrives: %q %v", got, err)
		}
	}
	a.close()
	more <- struct{}{}
	if got, err := b.all(ctx); err != nil || string(got) != "onetwo" {
		t.Fatalf("the other viewer got %q %v", got, err)
	}
	b.close()

	// With nobody left, the provider is hung up on.
	c := s.downloads.open(ann, target+"?2", false)
	if _, err := c.next(ctx); err != nil {
		t.Fatal(err)
	}
	c.close()
	select {
	case <-gone:
	case <-time.After(5 * time.Second):
		t.Fatal("the download went on for nobody")
	}
}

func TestAFailedAnswerIsNotShared(t *testing.T) {
	var h hits
	var broken atomic.Bool
	broken.Store(true)
	up := hlsProvider(t, &h, func(w http.ResponseWriter, r *http.Request) {
		if broken.Load() {
			http.Error(w, "no", http.StatusForbidden)
			return
		}
		w.Write([]byte("v"))
	})
	s := testService(&Channel{ID: "c", URL: up + "/main.m3u8", Source: "a"})
	ann, bob := play(t, s, "ann", "c"), play(t, s, "bob", "c")
	link := lastLink(t, ask(ann, lastLink(t, ask(ann, "index.m3u8"))))
	if w := ask(ann, link); w.Code != http.StatusBadGateway {
		t.Fatalf("status %d", w.Code)
	}
	bobs := lastLink(t, ask(bob, lastLink(t, ask(bob, "index.m3u8"))))
	if n := h.of("/main.m3u8"); n != 2 {
		t.Errorf("a failing viewer's addresses were handed on (%d)", n)
	}
	broken.Store(false)
	for x, l := range map[*Session]string{ann: link, bob: bobs} {
		if w := ask(x, l); w.Code != 200 {
			t.Errorf("still failing: %d", w.Code)
		}
	}
}

func TestAnEndlessHLSFileIsNotKeptInMemory(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b := make([]byte, 1<<20)
		for r.Context().Err() == nil {
			if _, err := w.Write(b); err != nil {
				return
			}
		}
	}))
	defer up.Close()
	s := testService(&Channel{ID: "c", URL: up.URL + "/list.m3u8", Source: "a"})
	r := s.downloads.open(play(t, s, "ann", "c"), up.URL+"/endless", false)
	defer r.close()
	for got := 0; got < 4*maxSegment; {
		b, err := r.next(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if len(b) > maxSegment+(1<<20) {
			t.Fatalf("%d bytes are held", len(b))
		}
		got += len(b)
		r.took(len(b))
	}
}

func TestManyHLSViewersAtOnce(t *testing.T) {
	var h hits
	want := bytes.Repeat([]byte("0123456789"), 200_000)
	up := hlsProvider(t, &h, func(w http.ResponseWriter, r *http.Request) {
		for i := 0; i < len(want); i += 100_000 {
			w.Write(want[i : i+100_000])
			time.Sleep(time.Millisecond)
		}
	})
	s := testService(&Channel{ID: "c", URL: up + "/list.m3u8", Source: "a"})
	var wg sync.WaitGroup
	for i := range 20 {
		x := play(t, s, fmt.Sprint("u", i), "c")
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := s.downloads.open(x, up+"/seg.ts", false)
			defer r.close()
			got, err := r.all(context.Background())
			if err != nil || !bytes.Equal(got, want) {
				t.Errorf("got %d bytes, %v", len(got), err)
			}
		}()
	}
	wg.Wait()
	if n := h.of("/seg.ts"); n != 1 {
		t.Errorf("asked for %d times", n)
	}
}

// Everyone can watch what somebody already is, as that takes no connection.
func TestAnyoneCanJoinAChannelWhenAllConnectionsAreInUse(t *testing.T) {
	var dials atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dials.Add(1)
		for r.Context().Err() == nil {
			if _, err := w.Write(packets(1, 100)); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			time.Sleep(time.Millisecond)
		}
	}))
	defer up.Close()
	s := testService(
		&Channel{ID: "event", URL: up.URL + "/event.ts", Source: "a"},
		&Channel{ID: "other", URL: up.URL + "/other.ts", Source: "a"},
		&Channel{ID: "third", URL: up.URL + "/third.ts", Source: "a"})
	s.cfg.LiveTV.MaxStreams = 2
	s.cfg.LiveTV.Priority = map[string]int{"vip": 2}
	t.Cleanup(s.Close)
	start := func(user, channel string) *Session {
		t.Helper()
		x, err := s.Play(context.Background(), on(user, user+channel), channel, false)
		if err != nil {
			t.Fatalf("%s on %s: %v", user, channel, err)
		}
		return x
	}
	all := []*Session{start("vip", "event"), start("vip", "other")}
	for i := range 10 {
		all = append(all, start(fmt.Sprint("guest", i), "event"))
	}
	for _, x := range all {
		if s.Get(x.ID) == nil {
			t.Fatalf("%s was stopped", x.UserID)
		}
		if _, err := io.ReadFull(watch(t, x).Body, make([]byte, tsPacket)); err != nil {
			t.Fatalf("%s has no picture: %v", x.UserID, err)
		}
	}
	if n := dials.Load(); n != 2 {
		t.Errorf("provider connections: %d", n)
	}
	if _, err := s.Play(context.Background(), on("guest0", "x"), "third", false); err == nil {
		t.Error("a third connection was opened")
	}
}
