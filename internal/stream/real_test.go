//go:build unix

package stream

import (
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/LTAGROUP/wrentv/internal/media"
)

func realFFmpeg(t *testing.T) (ff, fp string) {
	ff, err1 := exec.LookPath("ffmpeg")
	fp, err2 := exec.LookPath("ffprobe")
	if err1 != nil || err2 != nil {
		t.Skip("ffmpeg/ffprobe not installed")
	}
	out, _ := exec.Command(ff, "-hide_banner", "-encoders").Output()
	for _, enc := range []string{"libx264", "libx265"} {
		if !strings.Contains(string(out), enc) {
			t.Skip("ffmpeg without " + enc)
		}
	}
	return ff, fp
}

// Segments made before and after a change of source, codec, shape and frame
// rate play in one stream after the first run's init file, on one timeline.
func TestSwapRealFiles(t *testing.T) {
	ff, fp := realFFmpeg(t)
	tmp := t.TempDir()
	gen := func(name string, args ...string) (Source, *media.Info) {
		p := filepath.Join(tmp, name)
		if out, err := exec.Command(ff, append(append([]string{"-v", "error"}, args...), p)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		info, err := media.Probe(context.Background(), fp, p)
		if err != nil {
			t.Fatal(err)
		}
		src, err := OpenFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return src, info
	}
	a, ai := gen("a.mkv", "-f", "lavfi", "-i", "testsrc2=s=640x360:r=24000/1001", "-f", "lavfi", "-i", "sine=r=48000", "-t", "30",
		"-c:v", "libx265", "-x265-params", "log-level=error:keyint=96", "-c:a", "ac3")
	b, bi := gen("b.mp4", "-f", "lavfi", "-i", "testsrc2=s=640x480:r=25", "-f", "lavfi", "-i", "sine=r=44100", "-t", "30",
		"-c:v", "libx264", "-g", "50", "-c:a", "aac")
	m := NewManager(Config{FFmpeg: ff, FFprobe: fp, ScratchDir: filepath.Join(tmp, "scratch"),
		HW: HW{Kind: "software", H264Encoder: "libx264"}})
	defer m.Close()
	s, err := m.Create(NewSessionOpts{FileID: "a", Src: a, Info: ai, KbpsTarget: 800,
		Decision: media.Decision{Method: media.MethodTranscode, AudioIndex: 0, AudioCodec: "aac"}})
	if err != nil {
		t.Fatal(err)
	}
	read := func(p string) []byte {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	ctx := context.Background()
	initPath, err := s.tx.init(ctx)
	if err != nil {
		t.Fatal(err)
	}
	all := read(initPath)
	segment := func(n int) {
		p, err := s.tx.segment(ctx, n)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, read(p)...)
	}
	segment(0)
	segment(1)
	if err := s.Swap(SwapOpts{Src: b, Info: bi, FileID: "b"}); err != nil {
		t.Fatal(err)
	}
	// Drop what the old file made, so the rest must come from the new one.
	for n := 2; n < len(s.plan); n++ {
		os.Remove(s.tx.segPath(n))
	}
	segment(2)
	segment(3)
	out := filepath.Join(tmp, "joined.mp4")
	if err := os.WriteFile(out, all, 0o644); err != nil {
		t.Fatal(err)
	}
	if msg, err := exec.Command(ff, "-v", "error", "-xerror", "-i", out, "-map", "0:v", "-fps_mode", "passthrough", "-f", "null", "-").CombinedOutput(); err != nil {
		t.Fatalf("decode: %v: %s", err, msg)
	}
	times := func(entry string) []float64 {
		b, err := exec.Command(fp, "-v", "error", "-select_streams", "v", "-show_entries", entry, "-of", "csv=p=0", out).Output()
		if err != nil {
			t.Fatal(err)
		}
		var ts []float64
		for _, f := range strings.Fields(string(b)) {
			if v, err := strconv.ParseFloat(strings.Trim(f, ","), 64); err == nil {
				ts = append(ts, v)
			}
		}
		sort.Float64s(ts)
		return ts
	}
	pts := times("frame=pts_time")
	if want := 4 * s.gop; len(pts) < want-3 || len(pts) > want+1 {
		t.Fatalf("%d frames, want about %d", len(pts), want)
	}
	if math.Abs(pts[0]-tsOffset) > 0.05 {
		t.Errorf("starts at %.3f", pts[0])
	}
	for i := 1; i < len(pts); i++ {
		if d := pts[i] - pts[i-1]; d < 0.01 || d > 3*1001.0/24000 {
			t.Errorf("frame %d: step %.3f at %.3f", i, d, pts[i])
		}
	}
	sizes, _ := exec.Command(fp, "-v", "error", "-select_streams", "v", "-show_entries", "frame=width,height", "-of", "csv=p=0", out).Output()
	got := strings.Fields(string(sizes))
	for i := range got {
		got[i] = strings.Trim(got[i], ",")
	}
	if got = slices.Compact(got); len(got) != 1 || got[0] != "640,360" {
		t.Errorf("picture sizes %v", got)
	}
}

func TestEncoderTestsReal(t *testing.T) {
	if testing.Short() {
		t.Skip("slow")
	}
	ff, _ := realFFmpeg(t)
	m := NewManager(Config{FFmpeg: ff, ScratchDir: t.TempDir(), HW: HW{Kind: "software", H264Encoder: "libx264"}})
	defer m.Close()
	for _, r := range m.TestEncoders(context.Background()) {
		t.Logf("%+v", r)
		if !r.OK || r.Speed <= 0 {
			t.Errorf("%s: %s", r.Name, r.Error)
		}
	}
}

// A tone in the centre channel is heard over a louder one at the sides.
func TestSpeechLevels(t *testing.T) {
	ff, fp := realFFmpeg(t)
	p := filepath.Join(t.TempDir(), "a.mkv")
	if out, err := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "aevalsrc='0.4*sin(2*PI*500*t)|0.4*sin(2*PI*500*t)|0.1*sin(2*PI*900*t)*gt(mod(t,4),2)|0|0|0':c=5.1:s=48000",
		"-t", "20", "-c:a", "ac3", p).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	info, err := media.Probe(context.Background(), fp, p)
	if err != nil {
		t.Fatal(err)
	}
	src, err := OpenFile(p)
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(Config{FFmpeg: ff, FFprobe: fp, ScratchDir: t.TempDir(), HW: HW{Kind: "software", H264Encoder: "libx264"}})
	defer m.Close()
	s, err := m.Create(NewSessionOpts{FileID: "a", Src: src, Info: info, Decision: media.Decision{Method: media.MethodDirect}})
	if err != nil {
		t.Fatal(err)
	}
	lv, err := s.SpeechLevels(context.Background(), 0, 4, 8)
	if err != nil || len(lv) < 78 || len(lv) > 82 {
		t.Fatalf("%d levels, %v", len(lv), err)
	}
	// From 4 s: quiet for two seconds, speaking for two.
	if quiet, loud := lv[10], lv[30]; loud < quiet+15 {
		t.Fatalf("quiet %.0f dB, speaking %.0f dB", quiet, loud)
	}
}
