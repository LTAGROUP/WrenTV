package livetv

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPlaylistKeepsPlayersBehindTheNewestVideo(t *testing.T) {
	for _, c := range []struct{ target, back string }{{"2", "20"}, {"4", "20"}, {"10", "30"}} {
		in := "#EXTM3U\n#EXT-X-VERSION:6\n#EXT-X-TARGETDURATION:" + c.target + "\n#EXTINF:2.0,\nseg00000.ts\n"
		want := "#EXTM3U\n#EXT-X-SERVER-CONTROL:HOLD-BACK=" + c.back + ".0\n#EXT-X-START:TIME-OFFSET=-" + c.back + ".0\n" + strings.TrimPrefix(in, "#EXTM3U\n")
		if got := string(cushioned([]byte(in))); got != want {
			t.Errorf("target %s:\n%s", c.target, got)
		}
	}
	if got := string(cushioned([]byte("half"))); got != "half" {
		t.Errorf("not a playlist: %q", got)
	}
}

func TestPlaylistDoesNotOpenWithDiscontinuities(t *testing.T) {
	const brk = "#EXT-X-DISCONTINUITY\n"
	head := func(seq string) string {
		return "#EXTM3U\n#EXT-X-VERSION:6\n#EXT-X-TARGETDURATION:2\n#EXT-X-MEDIA-SEQUENCE:" + seq + "\n"
	}
	const ind = "#EXT-X-INDEPENDENT-SEGMENTS\n"
	seg := func(n string) string { return "#EXTINF:2.000000,\nseg0000" + n + ".ts\n" }
	for _, c := range []struct{ name, in, want string }{
		// What ffmpeg writes for discont_start with append_list.
		{"start", head("0") + brk + ind + brk + seg("0") + seg("1"), head("0") + ind + seg("0") + seg("1")},
		{"restart between segments", head("0") + brk + ind + brk + seg("0") + brk + seg("1"), head("0") + ind + seg("0") + brk + seg("1")},
		{"restart moved to the front", head("4") + ind + brk + seg("4"), head("4") + ind + brk + seg("4")},
		{"two moved to the front", head("4") + brk + ind + brk + seg("4"), head("4") + ind + brk + seg("4")},
		{"numbered", head("0") + "#EXT-X-DISCONTINUITY-SEQUENCE:0\n" + brk + ind + brk + seg("0"), head("0") + "#EXT-X-DISCONTINUITY-SEQUENCE:2\n" + ind + seg("0")},
		{"none", head("0") + ind + seg("0"), head("0") + ind + seg("0")},
		{"no segments", "#EXTM3U\n", "#EXTM3U\n"},
	} {
		if got := string(withoutLeadingBreaks([]byte(c.in))); got != c.want {
			t.Errorf("%s:\n%s", c.name, got)
		}
	}
}

// A served channel, with a stand-in for ffmpeg that writes the playlist the
// real one does.
func TestServedPlaylistDoesNotOpenWithDiscontinuities(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell")
	}
	dir := t.TempDir()
	ffmpeg := filepath.Join(dir, "ffmpeg")
	script := `#!/bin/sh
for last; do :; done
printf '#EXTM3U\n#EXT-X-TARGETDURATION:2\n#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-DISCONTINUITY\n#EXT-X-INDEPENDENT-SEGMENTS\n#EXT-X-DISCONTINUITY\n#EXTINF:2.0,\nseg00000.ts\n' > "$last.new"
mv "$last.new" "$last"
cat >/dev/null
`
	if err := os.WriteFile(ffmpeg, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(append(tablePackets(0x1b, 0x0f), packets(1, 4)...))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer up.Close()
	s := testService(&Channel{ID: "c", Name: "One", URL: up.URL + "/one.ts", Source: "a"})
	s.FFmpeg, s.dir = ffmpeg, dir
	x, err := s.Play(context.Background(), Viewer{UserID: "u"}, "c", true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	w := httptest.NewRecorder()
	x.ServeHTTP(w, httptest.NewRequest("GET", "/", nil), "hls/index.m3u8")
	if got := w.Body.String(); w.Code != 200 || !strings.Contains(got, "seg00000.ts") || strings.Contains(got, discontinuity) {
		t.Errorf("status %d:\n%s", w.Code, got)
	}
}

// syncBuffer is a log that can be read while it's written.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func captureLog(t *testing.T) *syncBuffer {
	t.Helper()
	out, old := &syncBuffer{}, slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(out, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	return out
}

func TestLogSaysWhyTheProviderRefusedWithoutTheLogin(t *testing.T) {
	out := captureLog(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "30")
		http.Error(w, "max connections reached for annsmith / hunter2secret", http.StatusForbidden)
	}))
	defer up.Close()
	s := testService(&Channel{ID: "c", Name: "One", URL: up.URL + "/annsmith/hunter2secret/55.ts", Source: "a"})
	resp := watch(t, play(t, s, "u", "c"))
	body, _ := io.ReadAll(resp.Body)
	got := out.String()
	for _, want := range []string{"403 Forbidden", "retry after 30", "max connections reached", "open_channels=1"} {
		if !strings.Contains(got, want) {
			t.Errorf("the log lacks %q: %s", want, got)
		}
	}
	for _, secret := range []string{"annsmith", "hunter2secret"} {
		if strings.Contains(got+string(body), secret) {
			t.Errorf("%q leaked: %s %s", secret, got, body)
		}
	}
	if n := strings.Count(got, "live TV connection lost"); n != 1 {
		t.Errorf("the same refusal was logged %d times", n)
	}
}

func TestLogSaysWhyAConnectionFailedWithoutTheLogin(t *testing.T) {
	out := captureLog(t)
	up := httptest.NewServer(http.NotFoundHandler())
	addr := up.URL
	up.Close() // nobody listens there now
	s := testService(&Channel{ID: "c", Name: "One", URL: addr + "/annsmith/hunter2secret/55.ts", Source: "a"})
	watch(t, play(t, s, "u", "c"))
	if got := out.String(); !strings.Contains(got, "refused") || strings.Contains(got, "hunter2secret") {
		t.Errorf("log: %s", got)
	}
}

func TestLogSaysWhenAProviderGoesSilent(t *testing.T) {
	old := stallAfter
	stallAfter = 50 * time.Millisecond
	defer func() { stallAfter = old }()
	out := captureLog(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(packets(1, 4))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer up.Close()
	s := testService(&Channel{ID: "c", Name: "One", URL: up.URL + "/one.ts", Source: "a"})
	ctx, cancel := context.WithCancel(context.Background())
	f := &feed{s: s, key: "c", ctx: ctx, cancel: cancel, subs: map[*subscriber]struct{}{}}
	defer cancel()
	_, err := f.pull(s.candidates(s.byID["c"], "", "")[0])
	if err == nil || reason(err) != "nothing arrived for 50ms" || err.Error() != "the channel stopped" {
		t.Errorf("reason %q, told %q (log %s)", reason(err), err, out)
	}
}

func TestLogSaysWhyAnHLSPlaylistWasMissed(t *testing.T) {
	out := captureLog(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "too many streams", http.StatusTooManyRequests)
	}))
	defer up.Close()
	s := testService(&Channel{ID: "c", Name: "One", URL: up.URL + "/annsmith/hunter2secret/one.m3u8", Source: "a"})
	x := play(t, s, "u", "c")
	for range 3 {
		x.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil), "index.m3u8")
	}
	got := out.String()
	if strings.Count(got, "live TV playlist missed") != 1 || !strings.Contains(got, "too many streams") || strings.Contains(got, "hunter2secret") {
		t.Errorf("log: %s", got)
	}
}
