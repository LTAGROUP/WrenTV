package stream

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LTAGROUP/wrentv/internal/media"
)

// A slow "ffmpeg" that writes one cue, waits, then writes the rest, like a
// conversion reading a large file over a network mount.
const fakeFFmpeg = `#!/bin/sh
for out; do :; done
printf 'WEBVTT\n\n00:00:01.000 --> 00:00:02.000\nfirst\n\n' > "$out"
sleep 4
printf '00:10:00.000 --> 00:10:01.000\nlast\n\n' >> "$out"
`

func TestSubtitlesServedWhileConverting(t *testing.T) {
	tmp := t.TempDir()
	ff := filepath.Join(tmp, "ffmpeg")
	if err := os.WriteFile(ff, []byte(fakeFFmpeg), 0o755); err != nil {
		t.Fatal(err)
	}
	m := NewManager(Config{FFmpeg: ff, ScratchDir: filepath.Join(tmp, "scratch"), SubtitleDir: filepath.Join(tmp, "subs")})
	src, err := OpenFile(ff)
	if err != nil {
		t.Fatal(err)
	}
	info := &media.Info{Size: 42, Duration: 700, Subtitles: []media.Stream{{TypeIdx: 0, TextBased: true}}}
	s, err := m.Create(NewSessionOpts{FileID: "f1", Info: info, Src: src, Decision: media.Decision{Method: media.MethodDirect}})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Stop(s.ID)

	get := func(path string) (string, string) {
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, httptest.NewRequest("GET", "/"+path, nil), "subs/0.vtt")
		b, _ := io.ReadAll(rec.Body)
		return string(b), rec.Header().Get("X-Subtitle-Complete")
	}
	body, complete := get("subs/0.vtt?partial=1")
	if complete != "false" || !strings.Contains(body, "first") || strings.Contains(body, "last") {
		t.Fatalf("first fetch: complete=%s body=%q", complete, body)
	}
	time.Sleep(2 * time.Second)
	body, complete = get("subs/0.vtt?partial=1")
	if complete != "true" || !strings.Contains(body, "last") {
		t.Fatalf("second fetch: complete=%s body=%q", complete, body)
	}
}

// Players that load a subtitle file once get the whole track, even when the
// conversion is still running when they ask.
func TestSubtitleWaitsForConversion(t *testing.T) {
	tmp := t.TempDir()
	ff := filepath.Join(tmp, "ffmpeg")
	if err := os.WriteFile(ff, []byte(fakeFFmpeg), 0o755); err != nil {
		t.Fatal(err)
	}
	m := NewManager(Config{FFmpeg: ff, ScratchDir: filepath.Join(tmp, "scratch"), SubtitleDir: filepath.Join(tmp, "subs")})
	src, err := OpenFile(ff)
	if err != nil {
		t.Fatal(err)
	}
	info := &media.Info{Size: 43, Duration: 700, Subtitles: []media.Stream{{TypeIdx: 0, TextBased: true}}}
	s, err := m.Create(NewSessionOpts{FileID: "f3", Info: info, Src: src, Decision: media.Decision{Method: media.MethodDirect}})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Stop(s.ID)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest("GET", "/subs/0.vtt", nil), "subs/0.vtt")
	cues := parseVTT(rec.Body.String(), true)
	if len(cues) != 2 || cues[0].text != "first" || cues[1].text != "last" {
		t.Fatalf("body %q", rec.Body.String())
	}
}

func TestSubtitleSegments(t *testing.T) {
	tmp := t.TempDir()
	m := NewManager(Config{ScratchDir: filepath.Join(tmp, "scratch"), SubtitleDir: filepath.Join(tmp, "subs")})
	src, err := OpenFile(filepath.Join(tmp, "..", filepath.Base(tmp)))
	if err != nil {
		t.Fatal(err)
	}
	info := &media.Info{Size: 7, Duration: 75, Subtitles: []media.Stream{{TypeIdx: 0}, {TypeIdx: 1, Language: "eng", TextBased: true}}}
	s, err := m.Create(NewSessionOpts{FileID: "f2", Info: info, Src: src, Decision: media.Decision{Method: media.MethodDirect}})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Stop(s.ID)
	// Already converted.
	os.MkdirAll(filepath.Join(tmp, "subs"), 0o755)
	os.WriteFile(s.subtitleCache(1), []byte("WEBVTT\n\n00:00:05.000 --> 00:00:06.000\nfirst\n\n00:00:29.500 --> 00:00:31.000\nacross\n\n01:05.000 --> 01:06.000\nlast\n\n"), 0o644)

	get := func(p string) string {
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, httptest.NewRequest("GET", "/"+p, nil), p)
		return rec.Body.String()
	}
	var b strings.Builder
	if !s.subtitleRenditions(&b) || strings.Count(b.String(), "TYPE=SUBTITLES") != 1 || !strings.Contains(b.String(), `URI="subs/1.m3u8"`) {
		t.Fatalf("renditions: %s", b.String())
	}
	if pl := get("subs/1.m3u8"); strings.Count(pl, ".vtt") != 13 || !strings.Contains(pl, "#EXTINF:3.000,\n1/s12.vtt") {
		t.Fatalf("playlist: %s", pl)
	}
	seg0, seg1, seg2 := get("subs/1/0.vtt"), get("subs/1/1.vtt"), get("subs/1/2.vtt")
	if !strings.Contains(seg0, "X-TIMESTAMP-MAP=MPEGTS:900000,LOCAL:00:00:00.000") || !strings.Contains(seg0, "first") || !strings.Contains(seg0, "across") {
		t.Fatalf("segment 0: %s", seg0)
	}
	if !strings.Contains(seg1, "00:00:29.500 --> 00:00:31.000\nacross") || strings.Contains(seg1, "first") || strings.Contains(seg1, "last") {
		t.Fatalf("segment 1: %s", seg1)
	}
	if !strings.Contains(seg2, "00:01:05.000 --> 00:01:06.000\nlast") {
		t.Fatalf("segment 2: %s", seg2)
	}
	if s4, s5 := get("subs/1/s4.vtt"), get("subs/1/s5.vtt"); !strings.Contains(s4, "across") || !strings.Contains(s5, "across") || strings.Contains(s5, "last") {
		t.Fatalf("short segments: %s %s", s4, s5)
	}
}

// A segment the whole-track conversion hasn't reached is read from the file
// by seeking to its window, with real ffmpeg on a small MKV.
func TestSubtitleSegmentAheadOfConversion(t *testing.T) {
	real, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	tmp := t.TempDir()
	var srt strings.Builder
	for i := 0; i < 40; i++ {
		fmt.Fprintf(&srt, "%d\n00:%02d:%02d,000 --> 00:%02d:%02d,000\ncue at %d\n\n", i+1, i*5/60, i*5%60, (i*5+3)/60, (i*5+3)%60, i*5)
	}
	os.WriteFile(filepath.Join(tmp, "a.srt"), []byte(srt.String()), 0o644)
	mkv := filepath.Join(tmp, "t.mkv")
	if out, err := exec.Command(real, "-v", "error", "-f", "lavfi", "-t", "200", "-i", "testsrc=size=160x120:rate=10",
		"-i", filepath.Join(tmp, "a.srt"), "-map", "0", "-map", "1", "-c:v", "mpeg4", "-g", "10", "-c:s", "srt", mkv).CombinedOutput(); err != nil {
		t.Fatalf("make mkv: %v %s", err, out)
	}
	// The whole-track conversion (no -ss) never finishes; windows run for real.
	ff := filepath.Join(tmp, "ffmpeg")
	os.WriteFile(ff, []byte("#!/bin/sh\ncase \" $* \" in *\" -ss \"*) exec "+real+" \"$@\";; esac\nsleep 60\n"), 0o755)
	m := NewManager(Config{FFmpeg: ff, ScratchDir: filepath.Join(tmp, "scratch"), SubtitleDir: filepath.Join(tmp, "subs")})
	src, err := OpenFile(mkv)
	if err != nil {
		t.Fatal(err)
	}
	info := &media.Info{Size: 1, Duration: 200, Subtitles: []media.Stream{{TypeIdx: 0, Language: "eng", TextBased: true}}}
	s, err := m.Create(NewSessionOpts{FileID: "f3", Info: info, Src: src, Decision: media.Decision{Method: media.MethodDirect}})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Stop(s.ID)

	rec := httptest.NewRecorder()
	began := time.Now()
	s.ServeHTTP(rec, httptest.NewRequest("GET", "/subs/0/4.vtt", nil), "subs/0/4.vtt")
	seg := rec.Body.String()
	if took := time.Since(began); took > 10*time.Second {
		t.Fatalf("segment took %s", took)
	}
	// Segment 4 is 2:00 to 2:30: cues 120 through 145, nothing either side.
	if !strings.Contains(seg, "00:02:00.000 --> 00:02:03.000\ncue at 120") || !strings.Contains(seg, "cue at 145") ||
		strings.Contains(seg, "cue at 115") || strings.Contains(seg, "cue at 150") {
		t.Fatalf("segment 4: %s", seg)
	}
}

// markedSource is a file whose low-priority reads go by another name.
type markedSource struct {
	*FileSource
	bg string
}

func (s markedSource) BackgroundInput() string { return s.bg }

// A player that says where it is gets the lines there before the conversion
// has reached them, and everything is read at low priority.
func TestPartialSubtitleAroundViewer(t *testing.T) {
	tmp := t.TempDir()
	log := filepath.Join(tmp, "log")
	ff := filepath.Join(tmp, "ffmpeg")
	// The conversion writes its first cue and stays there; windows have one
	// cue at their start and one from the lead-in.
	script := `#!/bin/sh
echo "$*" >> "` + log + `"
case " $* " in
*" -ss "*" -to 630"*) printf 'WEBVTT\n\n00:09:55.000 --> 00:09:56.000\nlead\n\n00:10:00.000 --> 00:10:01.000\nhere\n\n'; exit;;
*" -ss "*" -to 660"*) printf 'WEBVTT\n\n00:10:00.000 --> 00:10:01.000\nhere\n\n00:10:31.000 --> 00:10:32.000\nnext\n\n'; exit;;
*" -ss "*) exit 1;;
esac
for out; do :; done
printf 'WEBVTT\n\n00:00:01.000 --> 00:00:02.000\nfirst\n\n' > "$out"
exec sleep 60
`
	if err := os.WriteFile(ff, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	m := NewManager(Config{FFmpeg: ff, ScratchDir: filepath.Join(tmp, "scratch"), SubtitleDir: filepath.Join(tmp, "subs")})
	f, err := OpenFile(ff)
	if err != nil {
		t.Fatal(err)
	}
	info := &media.Info{Size: 44, Duration: 7200, Subtitles: []media.Stream{{TypeIdx: 0, TextBased: true}}}
	s, err := m.Create(NewSessionOpts{FileID: "f4", Info: info, Src: markedSource{f, "LOW"}, Decision: media.Decision{Method: media.MethodDirect}})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Stop(s.ID)
	get := func(at string) string {
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, httptest.NewRequest("GET", "/subs/0.vtt?partial=1&at="+at, nil), "subs/0.vtt")
		if c := rec.Header().Get("X-Subtitle-Complete"); c != "false" {
			t.Fatalf("complete=%s", c)
		}
		return rec.Body.String()
	}
	if b := get("605"); !strings.Contains(b, "first") || !strings.Contains(b, "lead") || !strings.Contains(b, "here") {
		t.Fatalf("first ask: %q", b)
	}
	b := get("605")
	if !strings.Contains(b, "next") || strings.Count(b, "here") != 1 {
		t.Fatalf("second ask: %q", b)
	}
	// A window that can't be read isn't read again.
	get("3605")
	get("3605")
	raw, _ := os.ReadFile(log)
	runs := strings.Split(strings.TrimSpace(string(raw)), "\n")
	bad := 0
	for _, r := range runs {
		if !strings.Contains(r, "-i LOW ") {
			t.Fatalf("read at full priority: %s", r)
		}
		if strings.Contains(r, "-to 3630") {
			bad++
		}
	}
	if bad != 1 {
		t.Fatalf("failed window read %d times: %s", bad, raw)
	}
}

// AVPlayer holds the video until a segment is answered, and takes one with
// nothing in it as not loaded.
func TestSubtitleSegmentNeverHoldsTheVideo(t *testing.T) {
	tmp := t.TempDir()
	ff := filepath.Join(tmp, "ffmpeg")
	// The conversion gets nowhere, and the lines ahead take four seconds.
	script := `#!/bin/sh
case " $* " in
*" -ss "*) sleep 4; printf 'WEBVTT\n\n00:10:01.000 --> 00:10:02.000\none\n\n00:10:19.000 --> 00:10:20.000\nfour\n\n00:10:25.000 --> 00:10:26.000\nfive\n\n'; exit;;
esac
exec sleep 60
`
	if err := os.WriteFile(ff, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	m := NewManager(Config{FFmpeg: ff, ScratchDir: filepath.Join(tmp, "scratch"), SubtitleDir: filepath.Join(tmp, "subs")})
	src, err := OpenFile(ff)
	if err != nil {
		t.Fatal(err)
	}
	info := &media.Info{Size: 45, Duration: 7200, Subtitles: []media.Stream{{TypeIdx: 0, TextBased: true}}}
	s, err := m.Create(NewSessionOpts{FileID: "f5", Info: info, Src: src, Decision: media.Decision{Method: media.MethodDirect}})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Stop(s.ID)
	began := time.Now()
	get := func(n int) string {
		p := fmt.Sprintf("subs/0/s%d.vtt", n)
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, httptest.NewRequest("GET", "/"+p, nil), p)
		b := rec.Body.String()
		start, end := vttTime(float64(n)*hlsSubLen), vttTime(float64(n+1)*hlsSubLen)
		if rec.Code != 200 || !strings.HasPrefix(b, "WEBVTT") || !strings.Contains(b, "\n"+start+" --> ") || !strings.Contains(b, " --> "+end+"\n") {
			t.Fatalf("segment %d: %d %q", n, rec.Code, b)
		}
		return b
	}
	get(100)
	if took := time.Since(began); took > 2*time.Second {
		t.Fatalf("first segment took %s", took)
	}
	get(101)
	if took := time.Since(began); took > 3*time.Second {
		t.Fatalf("second segment took until %s", took)
	}
	// From here on there's time to wait for the lines.
	get(102)
	if b := get(103); !strings.Contains(b, "four") || strings.Contains(b, "five") {
		t.Fatalf("segment 103: %q", b)
	}
	if b := get(104); !strings.Contains(b, "five") {
		t.Fatalf("segment 104: %q", b)
	}
	// Skipping somewhere else starts over.
	began = time.Now()
	get(500)
	if took := time.Since(began); took > 2*time.Second {
		t.Fatalf("after a skip: %s", took)
	}
}

// countingSource serves a file over HTTP and counts what's read of it.
type countingSource struct {
	*FileSource
	url string
}

func (s countingSource) Input() string { return s.url }

// A window with no lines near it is read to its end, not to the next line.
func TestSubtitleWindowOfSparseTrack(t *testing.T) {
	real, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	tmp := t.TempDir()
	os.WriteFile(filepath.Join(tmp, "a.srt"), []byte("1\n00:00:35,000 --> 00:00:37,000\nearly\n\n2\n00:09:30,000 --> 00:09:32,000\nlate\n\n"), 0o644)
	mkv := filepath.Join(tmp, "t.mkv")
	if out, err := exec.Command(real, "-v", "error", "-f", "lavfi", "-t", "600", "-i", "testsrc=size=320x240:rate=10",
		"-i", filepath.Join(tmp, "a.srt"), "-map", "0", "-map", "1", "-c:v", "mpeg4", "-b:v", "1500k", "-g", "10", "-c:s", "srt", mkv).CombinedOutput(); err != nil {
		t.Fatalf("make mkv: %v %s", err, out)
	}
	f, err := OpenFile(mkv)
	if err != nil {
		t.Fatal(err)
	}
	var read atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// About 40 times playing speed, so how far a read gets shows.
		f.ServeHTTP(slowWriter{w, &read}, r)
	}))
	defer srv.Close()
	m := NewManager(Config{FFmpeg: real, ScratchDir: filepath.Join(tmp, "scratch"), SubtitleDir: filepath.Join(tmp, "subs")})
	info := &media.Info{Size: f.Size(), Duration: 600, Video: []media.Stream{{Codec: "mpeg4", Width: 320, Height: 240}},
		Subtitles: []media.Stream{{TypeIdx: 0, TextBased: true}}}
	s, err := m.Create(NewSessionOpts{FileID: "f6", Info: info, Src: countingSource{f, srv.URL}, Decision: media.Decision{Method: media.MethodDirect}})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Stop(s.ID)
	cues, err := s.windowCues(t.Context(), 0, 1)
	if err != nil || len(cues) != 1 || cues[0].text != "early" {
		t.Fatalf("window: %v %v", cues, err)
	}
	if got := read.Load(); got > f.Size()/3 {
		t.Fatalf("read %d of %d bytes for a 30 second window", got, f.Size())
	}
}

type slowWriter struct {
	http.ResponseWriter
	n *atomic.Int64
}

func (w slowWriter) Write(b []byte) (int, error) {
	time.Sleep(time.Duration(len(b)) * time.Second / (8 << 20))
	w.n.Add(int64(len(b)))
	return w.ResponseWriter.Write(b)
}
