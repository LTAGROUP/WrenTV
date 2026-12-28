package stream

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LTAGROUP/wrentv/internal/media"
)

// AAC made for Android names its speaker layout by number. Spelled out in the
// stream instead (number 0), Android's decoder refuses it.
func TestAACLayoutHasNumber(t *testing.T) {
	ff, err1 := exec.LookPath("ffmpeg")
	fp, err2 := exec.LookPath("ffprobe")
	if err1 != nil || err2 != nil {
		t.Skip("ffmpeg/ffprobe not installed")
	}
	for layout, channels := range map[string]string{"5.1(side)": "6", "5.1": "6", "7.1": "8", "6.1": "8", "stereo": "2", "mono": "1"} {
		t.Run(layout, func(t *testing.T) {
			tmp := t.TempDir()
			// WAV keeps which speakers are which.
			src, out := filepath.Join(tmp, "src.wav"), filepath.Join(tmp, "out.mp4")
			if b, err := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "sine=440:r=48000:d=4",
				"-af", "aformat=channel_layouts="+layout, src).CombinedOutput(); err != nil {
				t.Fatalf("source: %v %s", err, b)
			}
			in, err := OpenFile(src)
			if err != nil {
				t.Fatal(err)
			}
			defer in.Close()
			s := &Session{Src: in, m: &Manager{cfg: Config{FFmpeg: ff}},
				plan: []segment{{start: 0, end: 2}, {start: 2, end: 4}}}
			if err := (&remuxer{s: s}).encodeAAC(context.Background(), &media.Stream{SampleRate: 48000}, 1, out); err != nil {
				t.Fatal(err)
			}
			b, err := exec.Command(fp, "-v", "error", "-show_entries", "stream=channels,extradata", "-show_data", "-of", "default=nw=1", out).CombinedOutput()
			if err != nil {
				t.Fatalf("probe: %v %s", err, b)
			}
			text := string(b)
			if !strings.Contains(text, "channels="+channels+"\n") {
				t.Errorf("want %s channels: %s", channels, text)
			}
			// The layout number is bits 9 to 12 of the header: the second byte's 0x78.
			_, hex, ok := strings.Cut(text, "00000000: ")
			if !ok || len(hex) < 4 {
				t.Fatalf("no header: %s", text)
			}
			var second int
			for _, c := range hex[2:4] {
				second = second*16 + strings.IndexRune("0123456789abcdef", c)
			}
			if second&0x78 == 0 {
				t.Errorf("layout isn't numbered: %s", hex)
			}
		})
	}
}
