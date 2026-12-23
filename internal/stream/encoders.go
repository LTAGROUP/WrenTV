package stream

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/LTAGROUP/wrentv/internal/media"
	"github.com/LTAGROUP/wrentv/internal/proc"
)

// ---------- testing what this machine can do ----------

// EncoderTest is one real trial encode.
type EncoderTest struct {
	Name  string  `json:"name"` // h264, hevc10, 4k, software
	Label string  `json:"label"`
	Route string  `json:"route"` // hardware or software
	OK    bool    `json:"ok"`
	Speed float64 `json:"speed,omitempty"` // times real time
	Error string  `json:"error,omitempty"`
}

const testSeconds = 3

// TestEncoders runs a short real transcode, through the same filters a viewer
// would, for each kind of source worth knowing about.
func (m *Manager) TestEncoders(ctx context.Context) []EncoderTest {
	hw := m.HW()
	dir, err := os.MkdirTemp(m.cfg.ScratchDir, "test-")
	if err != nil {
		return []EncoderTest{{Name: "h264", Label: "1080p H.264", Error: "there's no room to write the test files"}}
	}
	defer os.RemoveAll(dir)
	best := "hardware"
	if hw.Kind == "software" {
		best = "software"
	}
	cases := []struct {
		test    EncoderTest
		w, h    int
		codec   string
		depth   int
		pix     string
		outMax  int
		forceSW bool
	}{
		{EncoderTest{Name: "h264", Label: "1080p H.264", Route: best}, 1920, 1080, "libx264", 8, "yuv420p", 0, false},
		{EncoderTest{Name: "hevc10", Label: "1080p 10-bit HEVC to H.264", Route: best}, 1920, 1080, "libx265", 10, "yuv420p10le", 0, false},
		{EncoderTest{Name: "4k", Label: "4K to 1080p", Route: best}, 3840, 2160, "libx264", 8, "yuv420p", 1920, false},
		{EncoderTest{Name: "software", Label: "1080p without the graphics card", Route: "software"}, 1920, 1080, "libx264", 8, "yuv420p", 0, true},
	}
	out := make([]EncoderTest, 0, len(cases))
	for _, c := range cases {
		t := c.test
		src := filepath.Join(dir, c.codec+strconv.Itoa(c.w)+".mp4")
		if _, err := os.Stat(src); err != nil {
			err = m.trial(ctx, "-f", "lavfi", "-i", "testsrc2=size="+itoa(c.w)+"x"+itoa(c.h)+":rate=24",
				"-t", itoa(testSeconds), "-c:v", c.codec, "-preset", "ultrafast", "-pix_fmt", c.pix, "-y", src)
			if err != nil {
				t.Error = "this ffmpeg couldn't make the test video: " + err.Error()
				out = append(out, t)
				continue
			}
		}
		pipe := hw
		if c.forceSW {
			pipe = hw.pipeline(routeSoftware)
		}
		v := &media.Stream{Width: c.w, Height: c.h, BitDepth: c.depth}
		args := append([]string{}, pipe.DecodeArgs()...)
		args = append(args, "-i", src, "-an", "-vf", pipe.filter(v, c.outMax))
		args = append(args, pipe.EncodeArgs(8000)...)
		if pipe.Kind == "software" {
			_, h := outputSize(c.w, c.h, c.outMax)
			args = append(args, "-threads", strconv.Itoa(softwareThreads(h)))
		}
		began := time.Now()
		if err := m.trial(ctx, append(args, "-f", "null", "-")...); err != nil {
			t.Error = err.Error()
		} else {
			t.OK = true
			t.Speed = float64(int(testSeconds/time.Since(began).Seconds()*10)) / 10
		}
		out = append(out, t)
	}
	return out
}

func (m *Manager) trial(ctx context.Context, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	cmd := proc.Command(ctx, m.cfg.FFmpeg, append([]string{"-nostdin", "-hide_banner", "-v", "error"}, args...)...)
	stderr := &tail{}
	cmd.Stderr = stderr
	if err := proc.Run(cmd, 0); err != nil {
		if ctx.Err() != nil {
			return errors.New("it took too long")
		}
		msg := lastLines(scrub(stderr.String()), 2)
		if msg == "" {
			msg = err.Error()
		}
		return errors.New(msg)
	}
	return nil
}

// ReDetect looks for the hardware encoder again, after a driver is fixed or a
// card added, and forgets any cool-down.
func (m *Manager) ReDetect() HW {
	var hw HW
	if m.cfg.Detect != nil {
		hw = m.cfg.Detect()
	} else {
		hw = DetectHW(m.cfg.FFmpeg, "auto", m.HW().vaapiDevice)
	}
	m.mu.Lock()
	m.hw = hw
	m.mu.Unlock()
	m.gpu.reset()
	return hw
}
