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
	"testing"

	"github.com/LTAGROUP/wrentv/internal/media"
)

// Sound that starts late, or is missing for a while, stays where the source
// has it: AAC segments are timed by counting frames, so what's missing has to
// be there as silence. Sound that is all there gets none added.
func TestAACKeepsTheSourcesTiming(t *testing.T) {
	ff, _ := realFFmpeg(t)
	const rate, length = 48000, 24
	plan := []segment{{0, 6}, {6, 12}, {12, 18}, {18, length}}
	for _, c := range []struct {
		name     string
		from, to float64 // when the source has no sound
	}{
		{"whole", 0, 0},
		{"starts a little late", 0, 0.4},
		{"starts late", 0, 2.5},
		{"starts after the first segment", 0, 7.5},
		{"gap", 8.1, 8.8},
		{"gap across a boundary", 11.5, 12.6},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			tmp := t.TempDir()
			src := filepath.Join(tmp, "src.mkv")
			// A steady tone, so any silence is either the source's or ours. The
			// video makes the file start at zero whatever the sound does. Packets
			// are dropped after encoding: aselect drops nothing in ffmpeg 8.0.1.
			missing := "null"
			if c.to > 0 {
				missing = "noise=drop=gte(pts*tb\\," + ftoa(c.from) + ")*lt(pts*tb\\," + ftoa(c.to) + ")"
			}
			if b, err := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "color=s=64x64:r=24:d="+strconv.Itoa(length),
				"-f", "lavfi", "-i", "sine=1000:r=48000:d="+strconv.Itoa(length),
				"-c:v", "libx264", "-preset", "ultrafast", "-c:a", "ac3", "-bsf:a", missing, src).CombinedOutput(); err != nil {
				t.Fatalf("source: %v %s", err, b)
			}
			in, err := OpenFile(src)
			if err != nil {
				t.Fatal(err)
			}
			defer in.Close()
			s := &Session{Src: in, m: &Manager{cfg: Config{FFmpeg: ff}}, plan: plan}
			var joined []byte
			next := tsOffset
			for n := range plan {
				out, head, seg := filepath.Join(tmp, "out.mp4"), filepath.Join(tmp, "init.mp4"), filepath.Join(tmp, "seg.m4s")
				if err := (&remuxer{s: s}).encodeAAC(context.Background(), &media.Stream{SampleRate: rate}, n, out); err != nil {
					t.Fatal(err)
				}
				if err := splitFragment(out, head, seg, nil); err != nil {
					t.Fatalf("segment %d: %v", n, err)
				}
				init, err := os.ReadFile(head)
				if err != nil {
					t.Fatal(err)
				}
				b, err := os.ReadFile(seg)
				if err != nil {
					t.Fatal(err)
				}
				ts, _ := initTiming(t, init)
				smp := fragmentSamples(t, b, ts)
				if math.Abs(smp[0].dts-next) > 0.001 {
					t.Errorf("segment %d starts at %.3f, the one before ended at %.3f", n, smp[0].dts-tsOffset, next-tsOffset)
				}
				last := smp[len(smp)-1]
				next = last.dts + last.dur
				if n == 0 {
					joined = init
				}
				joined = append(joined, b...)
			}
			cmd := exec.Command(ff, "-v", "error", "-f", "mp4", "-i", "pipe:0", "-ac", "1", "-f", "s16le", "pipe:1")
			cmd.Stdin = bytes.NewReader(joined)
			pcm, err := cmd.Output()
			if err != nil {
				t.Fatal(err)
			}
			// Every 10 ms is silent where the source is, and only there. Cuts
			// fall on whole AC-3 frames (32 ms) and AAC smears a little.
			const step = rate / 100
			for i := 0; (i+1)*step*2 <= len(pcm); i++ {
				at, peak := float64(i)/100, 0.0
				for j := i * step; j < (i+1)*step; j++ {
					peak = math.Max(peak, math.Abs(float64(int16(binary.LittleEndian.Uint16(pcm[2*j:])))))
				}
				const edge = 0.08
				nearEdge := c.to > 0 && (math.Abs(at-c.from) < edge || math.Abs(at-c.to) < edge)
				if nearEdge || at < edge || at > length-edge {
					continue
				}
				if quiet, want := peak < 200, at > c.from && at < c.to; quiet != want {
					t.Fatalf("at %.2f s: silent %v, want %v", at, quiet, want)
				}
			}
		})
	}
}

func ftoa(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }
