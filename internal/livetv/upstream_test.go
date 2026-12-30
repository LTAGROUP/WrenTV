package livetv

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LTAGROUP/wrentv/internal/config"
)

func init() {
	retryDelays = []time.Duration{0, 5 * time.Millisecond, 5 * time.Millisecond, 5 * time.Millisecond, 5 * time.Millisecond}
	healthyAfter = 0
}

// packets is n transport stream packets carrying tag.
func packets(tag byte, n int) []byte {
	p := append([]byte{0x47}, bytes.Repeat([]byte{tag}, tsPacket-1)...)
	return bytes.Repeat(p, n)
}

func testService(chans ...*Channel) *Service {
	s := &Service{cfg: &config.Config{}, byID: map[string]*Channel{}, visible: chans}
	for _, c := range chans {
		s.byID[c.ID] = c
	}
	return s
}

// watch plays a session and returns the response as it arrives.
func watch(t *testing.T, x *Session) *http.Response {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { x.ServeHTTP(w, r, "stream.ts") }))
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func play(t *testing.T, s *Service, user, channel string) *Session {
	t.Helper()
	x, err := s.Play(context.Background(), Viewer{UserID: user}, channel, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return x
}

func TestDroppedUpstreamIsReopenedUnderTheSameResponse(t *testing.T) {
	var dials atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := dials.Add(1)
		if n%2 == 0 {
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		w.Write(packets(byte(n), 4))
	}))
	defer up.Close()
	s := testService(&Channel{ID: "c", Name: "One", URL: up.URL + "/one.ts", Source: "a"})
	resp := watch(t, play(t, s, "u", "c"))
	got := make([]byte, 3*4*tsPacket)
	if _, err := io.ReadFull(resp.Body, got); err != nil {
		t.Fatalf("the stream ended when the upstream dropped: %v", err)
	}
	if dials.Load() < 3 {
		t.Errorf("dials: %d", dials.Load())
	}
}

func TestViewersShareOneUpstreamAndASlowOneHoldsNobody(t *testing.T) {
	var dials atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dials.Add(1)
		for r.Context().Err() == nil {
			if _, err := w.Write(packets(1, 300)); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			time.Sleep(time.Millisecond)
		}
	}))
	defer up.Close()
	s := testService(&Channel{ID: "c", Name: "One", URL: up.URL + "/one.ts", Source: "a"})
	s.cfg.LiveTV.MaxStreams = 1
	slow := s.subscribe("c", play(t, s, "slow", "c").cands) // never reads
	defer slow.leave()
	resp := watch(t, play(t, s, "fast", "c")) // the limit counts connections
	if _, err := io.CopyN(io.Discard, resp.Body, 24<<20); err != nil {
		t.Fatalf("the other viewer was held up: %v", err)
	}
	if n := dials.Load(); n != 1 {
		t.Errorf("upstream connections: %d", n)
	}
}

func TestLimitCountsChannels(t *testing.T) {
	s := testService(&Channel{ID: "a", URL: "http://x.test/a.ts"}, &Channel{ID: "b", URL: "http://x.test/b.ts"})
	s.cfg.LiveTV.MaxStreams = 1
	play(t, s, "ann", "a")
	play(t, s, "bob", "a")
	if _, err := s.Play(context.Background(), Viewer{UserID: "cat"}, "b", false); err == nil {
		t.Fatal("a second connection was opened past the limit")
	}
}

func TestDeadChannelFallsBackToAnotherProvider(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/dead") {
			http.Error(w, "no", http.StatusNotFound)
			return
		}
		w.Write(packets(7, 4))
	}))
	defer up.Close()
	s := testService(
		&Channel{ID: "c", Name: "News HD", URL: up.URL + "/dead.ts", Source: "a"},
		&Channel{ID: "d", Name: "NEWS", URL: up.URL + "/live.ts", Source: "b"})
	resp := watch(t, play(t, s, "u", "c"))
	got := make([]byte, tsPacket)
	if _, err := io.ReadFull(resp.Body, got); err != nil || got[1] != 7 {
		t.Fatalf("no picture from the other provider: %v %v", resp.Status, err)
	}
	s.healthMu.Lock()
	defer s.healthMu.Unlock()
	if !s.down["a"] || s.down["b"] {
		t.Errorf("health: %v", s.down)
	}
}

func TestChannelNobodyAnswersIsAnError(t *testing.T) {
	up := httptest.NewServer(http.NotFoundHandler())
	defer up.Close()
	s := testService(&Channel{ID: "c", Name: "One", URL: up.URL + "/one.ts", Source: "a"})
	if resp := watch(t, play(t, s, "u", "c")); resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status %d", resp.StatusCode)
	}
}

func TestRemuxIsRestartedAfterItExits(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell")
	}
	dir := t.TempDir()
	runs := filepath.Join(dir, "runs")
	ffmpeg := filepath.Join(dir, "ffmpeg")
	script := "#!/bin/sh\nfor last; do :; done\necho run >> '" + runs + "'\nhead -c 188 >/dev/null\necho '#EXTM3U' > \"$last\"\nexit 1\n"
	if err := os.WriteFile(ffmpeg, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(packets(1, 4)) }))
	defer up.Close()
	s := testService(&Channel{ID: "c", Name: "One", URL: up.URL + "/one.ts", Source: "a"})
	s.FFmpeg, s.dir = ffmpeg, dir
	x, err := s.Play(context.Background(), Viewer{UserID: "u"}, "c", true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	x.remux.start(x)
	deadline := time.Now().Add(10 * time.Second)
	for {
		b, _ := os.ReadFile(runs)
		if strings.Count(string(b), "run") >= 2 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("ffmpeg ran %q", b)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
