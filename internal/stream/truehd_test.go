package stream

import (
	"bytes"
	"context"
	"encoding/binary"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/LTAGROUP/wrentv/internal/media"
)

// Copied TrueHD goes out in samples of 16 access units in every segment, and
// no unit is lost or repeated: the segments together are the source's sound.
func TestRemuxTrueHDGroups(t *testing.T) {
	ff, err1 := exec.LookPath("ffmpeg")
	fp, err2 := exec.LookPath("ffprobe")
	if err1 != nil || err2 != nil {
		t.Skip("ffmpeg/ffprobe not installed")
	}
	if out, _ := exec.Command(ff, "-hide_banner", "-encoders").Output(); !strings.Contains(string(out), " truehd") {
		t.Skip("ffmpeg without truehd")
	}
	// Sound that starts with the picture, or a little after it, which moves
	// the units among Matroska's whole milliseconds.
	for _, c := range []struct{ rate, delay string }{{"48000", "0"}, {"48000", "0.007"}, {"48000", "0.0214"}, {"96000", "0"}} {
		t.Run(c.rate+"+"+c.delay, func(t *testing.T) {
			t.Parallel()
			testRemuxTrueHD(t, ff, fp, c.rate, c.delay)
		})
	}
}

func testRemuxTrueHD(t *testing.T, ff, fp, rate, delay string) {
	tmp := t.TempDir()
	run := func(args ...string) []byte {
		t.Helper()
		cmd := exec.Command(ff, append([]string{"-v", "error", "-y"}, args...)...)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("ffmpeg %v: %v: %s", args, err, stderr.String())
		}
		return out
	}
	snd, src := filepath.Join(tmp, "a.thd"), filepath.Join(tmp, "src.mkv")
	run("-f", "lavfi", "-i", "anoisesrc=r="+rate+":d=40:a=0.2:seed=1", "-ac", "2", "-c:a", "truehd", "-strict", "-2", snd)
	run("-f", "lavfi", "-i", "testsrc2=size=128x72:rate=24000/1001:duration=40", "-itsoffset", delay, "-i", snd,
		"-c:v", "libx264", "-preset", "ultrafast", "-g", "83", "-c:a", "copy", src)

	ctx := context.Background()
	info, err := media.Probe(ctx, fp, src)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	st, _ := f.Stat()
	kf, err := media.Keyframes(ctx, fp, src, f, st.Size())
	if err != nil {
		t.Fatal(err)
	}
	source, err := OpenFile(src)
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(Config{FFmpeg: ff, FFprobe: fp, ScratchDir: filepath.Join(tmp, "scratch")})
	s, err := m.Create(NewSessionOpts{FileID: "thd", Info: info, Src: source, Keyframes: kf,
		Decision: media.Decision{Method: media.MethodRemux, VideoCopy: true, AudioIndex: 0, AudioCopy: true, AudioCodec: "truehd"}})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Stop(s.ID)
	if len(s.plan) < 5 {
		t.Fatalf("plan too short: %v", s.plan)
	}
	var sound, first []byte
	prevEnd := math.NaN()
	for n := range s.plan {
		if err := s.remux.produce(ctx, "a", n); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(s.dir, "a", strconv.Itoa(n)+".m4s"))
		if err != nil {
			t.Fatal(err)
		}
		init, err := os.ReadFile(filepath.Join(s.dir, "a", "init.mp4"))
		if err != nil {
			t.Fatal(err)
		}
		ts, _ := initTiming(t, init)
		smp := fragmentSamples(t, b, ts)
		for i, x := range smp {
			// Only where the sound starts or ends may a sample be short.
			edge := i == 0 && n == 0 && delay != "0" || i == len(smp)-1 && n == len(s.plan)-1
			if math.Abs(x.dur-16.0/1200) > 1e-6 && !edge {
				t.Fatalf("segment %d: sample %d of %d lasts %.3f ms", n, i, len(smp), x.dur*1000)
			}
		}
		if gap := smp[0].dts - prevEnd; !math.IsNaN(gap) && math.Abs(gap) > 1e-6 {
			t.Errorf("segment %d: gap of %.2f ms", n, gap*1000)
		}
		prevEnd = smp[len(smp)-1].dts + smp[len(smp)-1].dur
		if n == 0 {
			// Matroska rounds to whole milliseconds, and the cut to a unit.
			if d, _ := strconv.ParseFloat(delay, 64); math.Abs(smp[0].dts-tsOffset-d) > 0.0015 {
				t.Errorf("the sound starts at %.4f, want %s", smp[0].dts-tsOffset, delay)
			}
			first = append(append([]byte(nil), init...), b...)
		}
		sound = append(sound, fragmentMedia(t, b)...)
	}
	want, err := os.ReadFile(snd)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(sound, want) {
		t.Fatalf("the segments hold %d bytes that aren't the source's %d", len(sound), len(want))
	}
	// ffmpeg reads the first segment back as the same sound.
	joined := filepath.Join(tmp, "first.mp4")
	if err := os.WriteFile(joined, first, 0o644); err != nil {
		t.Fatal(err)
	}
	back := run("-i", joined, "-c:a", "copy", "-f", "truehd", "-")
	if len(back) == 0 || !bytes.HasPrefix(want, back) {
		t.Fatalf("read back %d bytes that aren't the source's start", len(back))
	}
}

// fragmentMedia returns the media the sample tables point at.
func fragmentMedia(t *testing.T, b []byte) []byte {
	t.Helper()
	top, err := boxes(b, 0, len(b))
	if err != nil {
		t.Fatal(err)
	}
	var out []byte
	for i, m := range top {
		if m.typ != "moof" {
			continue
		}
		trun, ok := child(b, m.body, m.end, "traf", "trun")
		if !ok || binary.BigEndian.Uint32(b[trun.body:])&0xffffff != 0x701 {
			t.Fatal("unexpected trun")
		}
		at := m.start + int(int32(binary.BigEndian.Uint32(b[trun.body+8:])))
		size := 0
		for k := range int(binary.BigEndian.Uint32(b[trun.body+4:])) {
			size += int(binary.BigEndian.Uint32(b[trun.body+12+12*k+4:]))
		}
		if d := top[i+1]; d.typ != "mdat" || at != d.body || at+size != d.end {
			t.Fatalf("samples cover %d-%d, the media is %s %d-%d", at, at+size, d.typ, d.body, d.end)
		}
		out = append(out, b[at:at+size]...)
	}
	return out
}
