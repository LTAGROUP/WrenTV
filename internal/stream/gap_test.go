package stream

import (
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/LTAGROUP/wrentv/internal/media"
)

// A keyframe a segment should open with is gone, as when a Usenet article is
// missing. Every segment is still made, the ones either side of the gap are
// shown at their own times, and nothing is shown twice.
func TestRemuxLostKeyframe(t *testing.T) {
	ff, fp := realFFmpeg(t)
	tmp := os.Getenv("GAPDIR") // kept there to be played by hand
	if tmp == "" {
		tmp = t.TempDir()
	}
	src := filepath.Join(tmp, "src.mkv")
	if out, err := exec.Command(ff, "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=size=640x360:rate=24000/1001", "-f", "lavfi", "-i", "sine=r=48000",
		"-t", "40", "-c:v", "libx264", "-b:v", "3M", "-g", "24", "-keyint_min", "24", "-bf", "3", "-c:a", "aac", src).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	ctx := context.Background()
	info, err := media.Probe(ctx, fp, src)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(src, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	st, _ := f.Stat()
	kf, err := media.Keyframes(ctx, fp, src, f, st.Size())
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(Config{FFmpeg: ff, FFprobe: fp, ScratchDir: filepath.Join(tmp, "scratch")})
	s0, err := OpenFile(src)
	if err != nil {
		t.Fatal(err)
	}
	s, err := m.Create(NewSessionOpts{FileID: "gap", Info: info, Src: s0, Keyframes: kf,
		Decision: media.Decision{Method: media.MethodRemux, VideoCopy: true, AudioIndex: 0, AudioCopy: true}})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Stop(s.ID)
	// Blank the keyframe segment 3 opens with, and a little either side.
	const n = 3
	out, err := exec.Command(fp, "-v", "error", "-select_streams", "v:0", "-show_entries", "packet=pos,size,pts_time", "-of", "csv=p=0", src).Output()
	if err != nil {
		t.Fatal(err)
	}
	pos, size := packetAt(t, out, s.plan[n].start)
	if _, err := f.WriteAt(voidOf(int(size)+16), pos); err != nil {
		t.Fatal(err)
	}
	for i := range s.plan {
		if err := s.remux.produce(ctx, "v", i); err != nil {
			t.Fatalf("segment %d: %v", i, err)
		}
		if err := s.remux.produce(ctx, "a", i); err != nil {
			t.Fatalf("audio %d: %v", i, err)
		}
	}
	init, err := os.ReadFile(filepath.Join(s.dir, "v", "init.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	ts, shift := initTiming(t, init)
	last := math.Inf(-1)
	for i := range s.plan {
		b, err := os.ReadFile(filepath.Join(s.dir, "v", strconv.Itoa(i)+".m4s"))
		if err != nil {
			t.Fatal(err)
		}
		smp := fragmentSamples(t, b, ts)
		first := smp[0].dts + smp[0].cts - shift - tsOffset
		late := first - s.plan[i].start
		if i == n && (late < 0.5 || late > 1.5) || i != n && math.Abs(late) > 0.05 {
			t.Errorf("segment %d opens at %.3f, planned %.3f", i, first, s.plan[i].start)
		}
		if smp[0].dts < last-0.005 {
			t.Errorf("segment %d: decode times go back %.3f s", i, last-smp[0].dts)
		}
		last = smp[len(smp)-1].dts + smp[len(smp)-1].dur
		for _, x := range smp {
			if at := x.dts + x.cts - shift - tsOffset; at > s.plan[i].end+0.05 {
				t.Errorf("segment %d shows a frame at %.3f, past its end %.3f", i, at, s.plan[i].end)
				break
			}
		}
	}
	if d := os.Getenv("GAPDIR"); d != "" {
		_ = os.CopyFS(filepath.Join(d, "hls"), os.DirFS(s.dir))
		w := newRecorder()
		s.serveMediaPlaylist(w)
		_ = os.WriteFile(filepath.Join(d, "hls", "v", "media.m3u8"), w.Body.Bytes(), 0o644)
		_ = os.WriteFile(filepath.Join(d, "hls", "a", "media.m3u8"), w.Body.Bytes(), 0o644)
	}
}
