package livetv

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A radio channel whose times are a millisecond out here and there, as real
// ones are, has to come out evenly timed: AVPlayer cuts the sound otherwise.
func TestRepackagedSoundIsEvenlyTimed(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("no ffprobe")
	}
	dir := t.TempDir()
	in := filepath.Join(dir, "radio.ts")
	if out, err := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", "sine=440:r=44100:d=12",
		"-c:a", "aac", "-bsf:a", "setts=ts=TS+44*gt(mod(N\\,10)\\,4)",
		"-pes_payload_size", "0", "-f", "mpegts", in).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	radio, err := os.ReadFile(in)
	if err != nil {
		t.Fatal(err)
	}
	// worst is how far the time between two packets is from what they hold.
	worst := func(path string) float64 {
		out, err := exec.Command(ffprobe, "-v", "error", "-select_streams", "a", "-show_entries", "packet=pts_time", "-of", "csv=p=0", path).Output()
		if err != nil {
			t.Fatal(err)
		}
		var last, most float64
		n := 0
		for _, f := range strings.Fields(strings.ReplaceAll(string(out), ",", " ")) {
			at, err := strconv.ParseFloat(f, 64)
			if err != nil {
				t.Fatal(err)
			}
			if n > 0 {
				most = max(most, math.Abs(at-last-1024.0/44100))
			}
			last = at
			n++
		}
		if n < 50 {
			t.Fatalf("only %d packets in %s", n, path)
		}
		return most
	}
	if w := worst(in); w < 0.0005 {
		t.Fatalf("the made-up channel is evenly timed already (%.6f s)", w)
	}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(radio)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer up.Close()
	s := testService(&Channel{ID: "c", Name: "Radio", URL: up.URL + "/radio.ts", Source: "a"})
	s.FFmpeg, s.dir = ffmpeg, dir
	x, err := s.Play(context.Background(), Viewer{UserID: "u"}, "c", true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		s.Close()
		<-x.remux.done
	}()
	w := httptest.NewRecorder()
	x.ServeHTTP(w, httptest.NewRequest("GET", "/", nil), "hls/index.m3u8")
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	// The third segment is whole once there's a fourth.
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(x.remux.dir, "seg00003.ts")); err == nil {
			break
		}
		if time.Now().After(end) {
			t.Fatal("no fourth segment")
		}
	}
	if got := worst(filepath.Join(x.remux.dir, "seg00002.ts")); got > 0.0001 {
		t.Errorf("packets are up to %.6f s out", got)
	}
}
