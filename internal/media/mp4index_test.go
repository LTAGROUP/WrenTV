package media

import (
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The MP4 sample tables give the same keyframe times as a full ffprobe scan.
func TestMP4KeyframesMatchFFprobe(t *testing.T) {
	ff, err1 := exec.LookPath("ffmpeg")
	fp, err2 := exec.LookPath("ffprobe")
	if err1 != nil || err2 != nil {
		t.Skip("ffmpeg/ffprobe not installed")
	}
	for name, codec := range map[string][]string{
		"h264-bframes": {"-c:v", "libx264", "-bf", "3", "-g", "48", "-sc_threshold", "40"},
		"mpeg4":        {"-c:v", "mpeg4", "-g", "30"},
	} {
		t.Run(name, func(t *testing.T) {
			src := filepath.Join(t.TempDir(), "src.mp4")
			args := append([]string{"-v", "error", "-f", "lavfi", "-i", "testsrc2=size=160x90:rate=24000/1001", "-frames:v", "500"}, codec...)
			if out, err := exec.Command(ff, append(args, src)...).CombinedOutput(); err != nil {
				t.Skipf("encode: %v: %s", err, out)
			}
			f, err := os.Open(src)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			st, _ := f.Stat()
			got, err := MP4Keyframes(f, st.Size())
			if err != nil {
				t.Fatal(err)
			}
			want, err := ffprobeKeyframes(context.Background(), fp, src)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(want) {
				t.Fatalf("%d keyframes, ffprobe found %d: %v vs %v", len(got), len(want), got, want)
			}
			for i := range got {
				if math.Abs(got[i]-want[i]) > 0.001 {
					t.Fatalf("keyframe %d at %.4f, ffprobe says %.4f", i, got[i], want[i])
				}
			}
		})
	}
}
