package stream

import (
	"context"
	"encoding/binary"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/LTAGROUP/wrentv/internal/media"
)

func TestFrameDur(t *testing.T) {
	for _, c := range []struct {
		fps      float64
		num, den int64
	}{{23.975708, 1001, 24000}, {23.976, 1001, 24000}, {29.97, 1001, 30000}, {59.94, 1001, 60000}, {25, 1, 25}, {24, 1, 24}} {
		if n, d := frameDur(c.fps); n != c.num || d != c.den {
			t.Errorf("frameDur(%v) = %d/%d, want %d/%d", c.fps, n, d, c.num, c.den)
		}
	}
}

func TestParseKeyframe(t *testing.T) {
	k, err := parseKeyframe([]byte("25.025000\n24.942000\n24.858000\n24.900000\n25.192000\n25.108000\n"))
	if err != nil || k.pts != 25.025 || k.leading != 3 {
		t.Fatalf("got %+v, %v", k, err)
	}
}

// An open-GOP HEVC file remuxes into segments that join exactly: every frame
// once, decode times continuous, presentation steps of one frame. Matroska
// stores no decode times; MP4 (tagged hev1, which is remuxed for Apple) does.
func TestRemuxOpenGOPTimeline(t *testing.T) {
	for _, ext := range []string{"mkv", "mp4"} {
		t.Run(ext, func(t *testing.T) { testRemuxOpenGOP(t, ext) })
	}
}

func testRemuxOpenGOP(t *testing.T, ext string) {
	ff, err1 := exec.LookPath("ffmpeg")
	fp, err2 := exec.LookPath("ffprobe")
	if err1 != nil || err2 != nil {
		t.Skip("ffmpeg/ffprobe not installed")
	}
	if out, _ := exec.Command(ff, "-hide_banner", "-encoders").Output(); !strings.Contains(string(out), "libx265") {
		t.Skip("ffmpeg without libx265")
	}
	tmp := t.TempDir()
	src := filepath.Join(tmp, "src."+ext)
	const total = 720 // frames: 30 s at 23.976
	gen := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=256x144:rate=24000/1001",
		"-frames:v", strconv.Itoa(total), "-c:v", "libx265",
		"-x265-params", "log-level=error:keyint=150:min-keyint=24:open-gop=1:bframes=4:b-adapt=2:scenecut=40",
		"-tag:v", map[string]string{"mkv": "hvc1", "mp4": "hev1"}[ext], src)
	if out, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("encode: %v: %s", err, out)
	}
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
	m := NewManager(Config{FFmpeg: ff, FFprobe: fp, ScratchDir: filepath.Join(tmp, "scratch")})
	s0, err := OpenFile(src)
	if err != nil {
		t.Fatal(err)
	}
	s, err := m.Create(NewSessionOpts{FileID: "gop", Info: info, Src: s0, Keyframes: kf,
		Decision: media.Decision{Method: media.MethodRemux, VideoCopy: true, AudioIndex: -1}})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Stop(s.ID)
	if len(s.plan) < 3 {
		t.Fatalf("plan too short: %v", s.plan)
	}
	// Segments out of order, as after a seek: the init comes from a later one.
	order := []int{2}
	for i := range s.plan {
		if i != 2 {
			order = append(order, i)
		}
	}
	for _, n := range order {
		if err := s.remux.produce(ctx, "v", n); err != nil {
			t.Fatal(err)
		}
	}
	init, err := os.ReadFile(filepath.Join(s.dir, "v", "init.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	ts, shift := initTiming(t, init)
	fd := 1001.0 / 24000
	var pts []float64
	prevEnd := math.NaN()
	for n := range s.plan {
		b, err := os.ReadFile(filepath.Join(s.dir, "v", strconv.Itoa(n)+".m4s"))
		if err != nil {
			t.Fatal(err)
		}
		smp := fragmentSamples(t, b, ts)
		// Matroska times are whole milliseconds, so a boundary can be off by a
		// couple; the bug this guards against left 40-170 ms.
		if gap := smp[0].dts - prevEnd; !math.IsNaN(gap) && math.Abs(gap) > 0.005 {
			t.Errorf("segment %d: decode gap %.1f ms", n, gap*1000)
		}
		last := smp[len(smp)-1]
		prevEnd = last.dts + last.dur
		if first := smp[0].dts + smp[0].cts - shift - tsOffset; math.Abs(first-s.plan[n].start) > 0.002 && n > 0 {
			t.Errorf("segment %d: keyframe shown at %.3f, want %.3f", n, first, s.plan[n].start)
		}
		for _, x := range smp {
			pts = append(pts, x.dts+x.cts-shift)
		}
	}
	if len(pts) != total {
		t.Fatalf("%d frames, want %d", len(pts), total)
	}
	sort.Float64s(pts)
	if math.Abs(pts[0]-tsOffset) > 0.002 {
		t.Errorf("first frame at %.3f", pts[0]-tsOffset)
	}
	for i := 1; i < len(pts); i++ {
		if d := pts[i] - pts[i-1]; math.Abs(d-fd) > 0.002 {
			t.Fatalf("frame %d: step %.1f ms", i, d*1000)
		}
	}
}

type sample struct{ dts, cts, dur float64 }

func initTiming(t *testing.T, b []byte) (ts, shift float64) {
	mdhd, ok := child(b, 0, len(b), "moov", "trak", "mdia", "mdhd")
	if !ok {
		t.Fatal("no mdhd")
	}
	off := mdhd.body + 12
	if b[mdhd.body] == 1 {
		off = mdhd.body + 20
	}
	ts = float64(binary.BigEndian.Uint32(b[off:]))
	if elst, ok := child(b, 0, len(b), "moov", "trak", "edts", "elst"); ok {
		if b[elst.body] == 1 {
			shift = float64(int64(binary.BigEndian.Uint64(b[elst.body+16:]))) / ts
		} else {
			shift = float64(int32(binary.BigEndian.Uint32(b[elst.body+12:]))) / ts
		}
	}
	return ts, shift
}

func fragmentSamples(t *testing.T, b []byte, ts float64) []sample {
	top, err := boxes(b, 0, len(b))
	if err != nil {
		t.Fatal(err)
	}
	var out []sample
	for _, m := range top {
		if m.typ != "moof" {
			continue
		}
		tfhd, _ := child(b, m.body, m.end, "traf", "tfhd")
		tfdt, _ := child(b, m.body, m.end, "traf", "tfdt")
		trun, _ := child(b, m.body, m.end, "traf", "trun")
		var dflt uint32
		if fl := binary.BigEndian.Uint32(b[tfhd.body:]) & 0xffffff; fl&0x8 != 0 {
			p := tfhd.body + 8
			if fl&0x1 != 0 {
				p += 8
			}
			if fl&0x2 != 0 {
				p += 4
			}
			dflt = binary.BigEndian.Uint32(b[p:])
		}
		d := readTfdt(b, tfdt)
		fl := binary.BigEndian.Uint32(b[trun.body:]) & 0xffffff
		n := int(binary.BigEndian.Uint32(b[trun.body+4:]))
		p := trun.body + 8
		if fl&0x1 != 0 {
			p += 4
		}
		if fl&0x4 != 0 {
			p += 4
		}
		for i := 0; i < n; i++ {
			dur, cts := dflt, int32(0)
			if fl&0x100 != 0 {
				dur = binary.BigEndian.Uint32(b[p:])
				p += 4
			}
			if fl&0x200 != 0 {
				p += 4
			}
			if fl&0x400 != 0 {
				p += 4
			}
			if fl&0x800 != 0 {
				cts = int32(binary.BigEndian.Uint32(b[p:]))
				p += 4
			}
			out = append(out, sample{float64(d) / ts, float64(cts) / ts, float64(dur) / ts})
			d += int64(dur)
		}
	}
	if len(out) == 0 {
		t.Fatal("no samples")
	}
	return out
}
