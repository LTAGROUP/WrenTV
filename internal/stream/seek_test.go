package stream

import (
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/LTAGROUP/wrentv/internal/media"
)

// ffmpeg counts -ss from a file's own start, which sound that begins a moment
// before zero moves (AAC in Matroska), and one that begins late moves further.
// Each segment still has to hold the frames its time says it does: retiming
// labels the wrong ones just as neatly.
func TestRemuxFilesNotStartingAtZero(t *testing.T) {
	ff, fp := realFFmpeg(t)
	for name, extra := range map[string][]string{"early": nil, "late": {"-output_ts_offset", "1.4"}} {
		t.Run(name, func(t *testing.T) {
			tmp := t.TempDir()
			src := filepath.Join(tmp, "src.mkv")
			args := append([]string{"-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=24000/1001", "-f", "lavfi", "-i", "sine=r=48000",
				"-t", "30", "-c:v", "libx264", "-g", "24", "-keyint_min", "24", "-bf", "3", "-c:a", "aac"}, extra...)
			if out, err := exec.Command(ff, append(args, src)...).CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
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
			s0, err := OpenFile(src)
			if err != nil {
				t.Fatal(err)
			}
			m := NewManager(Config{FFmpeg: ff, FFprobe: fp, ScratchDir: filepath.Join(tmp, "scratch")})
			s, err := m.Create(NewSessionOpts{FileID: "start", Info: info, Src: s0, Keyframes: kf,
				Decision: media.Decision{Method: media.MethodRemux, VideoCopy: true, AudioIndex: 0, AudioCopy: true}})
			if err != nil {
				t.Fatal(err)
			}
			defer m.Stop(s.ID)
			for track, sel := range map[string]string{"v": "v:0", "a": "a:0"} {
				out, err := exec.Command(fp, "-v", "error", "-select_streams", sel, "-show_entries", "packet=pts_time,size", "-of", "csv=p=0", src).Output()
				if err != nil {
					t.Fatal(err)
				}
				for i, seg := range s.plan {
					if err := s.remux.produce(ctx, track, i); err != nil {
						t.Fatalf("%s segment %d: %v", track, i, err)
					}
					want := 0
					for _, l := range strings.Fields(string(out)) {
						p := strings.Split(l, ",")
						at, _ := strconv.ParseFloat(p[0], 64)
						n, _ := strconv.Atoi(p[1])
						if (i == 0 || at >= seg.start-0.002) && (i == len(s.plan)-1 || at < seg.end-0.002) {
							want += n
						}
					}
					b, err := os.ReadFile(filepath.Join(s.dir, track, strconv.Itoa(i)+".m4s"))
					if err != nil {
						t.Fatal(err)
					}
					top, err := boxes(b, 0, len(b))
					if err != nil {
						t.Fatal(err)
					}
					got := 0
					for _, x := range top {
						if x.typ == "mdat" {
							got += x.end - x.body
						}
					}
					// Sound may be cut a packet either way.
					slack := 0.0
					if track == "a" {
						slack = 1200
					}
					if math.Abs(float64(got-want)) > slack {
						t.Errorf("%s segment %d (%.3f to %.3f) holds %d bytes, the source has %d there", track, i, seg.start, seg.end, got, want)
					}
				}
			}
		})
	}
}
