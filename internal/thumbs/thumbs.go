// Package thumbs makes the small frames players show while seeking.
//
// Frames are cut one at a time by seeking to a keyframe near each point, so
// a streamed file is read a few megabytes per frame rather than end to end.
// They go out coarse to fine (every 8th frame first), and asking for a frame
// that isn't made yet gets the nearest one that is, so a partly done set is
// already useful.
package thumbs

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/LTAGROUP/wrentv/internal/idle"
	"github.com/LTAGROUP/wrentv/internal/proc"
	"github.com/LTAGROUP/wrentv/internal/safe"
)

// Width of each frame; height follows the video.
const Width = 320

// How long a set is held back while someone watches, so it is late rather
// than never made, and how often it looks again.
var (
	gateMost  = 6 * time.Hour
	gateCheck = 2 * time.Second
)

// wantedFor is how long a viewer's last look keeps their file's frames going.
const wantedFor = 10 * time.Minute

type Manager struct {
	Dir    string
	FFmpeg string
	// Gate holds sets nobody is looking at while something is playing.
	Gate *idle.Gate

	mu      sync.Mutex
	running map[string]bool
	wanted  map[string]time.Time // files a viewer has asked frames of
	// One set at a time keeps the CPU (and a stream's bandwidth) for playback.
	slot chan struct{}
}

func New(dir, ffmpeg string) *Manager {
	return &Manager{Dir: dir, FFmpeg: ffmpeg, running: map[string]bool{}, wanted: map[string]time.Time{}, slot: make(chan struct{}, 1)}
}

// Job describes one file's frames.
type Job struct {
	FileID   string
	Input    string  // path or URL ffmpeg reads
	Duration float64 // seconds
	Remote   bool    // read over the network: fewer frames
	// Filter turns the decoded frame into SDR at Width (scaling, tone mapping).
	Filter string
	// Urgent means a viewer is waiting for these: don't hold them back. Asking
	// Nearest for a frame marks a file the same way.
	Urgent bool
}

type manifest struct {
	Interval float64 `json:"interval"`
	Count    int     `json:"count"`
	Done     bool    `json:"done"`
}

// Interval is the spacing between frames for a file.
func Interval(duration float64, remote bool) float64 {
	min, most := 10.0, 400.0
	if remote {
		min, most = 20.0, 180.0
	}
	return math.Max(min, math.Ceil(duration/most))
}

// Start makes a file's frames in the background unless they're done or
// underway. It stops with ctx and picks up where it left off next time.
func (m *Manager) Start(ctx context.Context, j Job) (interval float64) {
	if j.Duration <= 0 || m.FFmpeg == "" {
		return 0
	}
	interval = Interval(j.Duration, j.Remote)
	dir := m.dir(j.FileID)
	if mf, ok := m.read(dir); ok {
		if mf.Done {
			return mf.Interval
		}
		interval = mf.Interval
	}
	if j.Urgent {
		m.want(j.FileID)
	}
	m.mu.Lock()
	if m.running[j.FileID] {
		m.mu.Unlock()
		return interval
	}
	m.running[j.FileID] = true
	m.mu.Unlock()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		m.finish(j.FileID)
		return 0
	}
	count := int(j.Duration/interval) + 1
	m.write(dir, manifest{Interval: interval, Count: count})
	safe.Go("seek thumbnails", func() {
		defer m.finish(j.FileID)
		start := time.Now()
		made := 0
		for _, n := range order(count) {
			out := m.Frame(j.FileID, n)
			if _, err := os.Stat(out); err == nil {
				continue
			}
			t := float64(n) * interval
			if n == 0 {
				t = math.Min(2, j.Duration/2) // the very first frame is often black
			}
			t = math.Min(t, math.Max(0, j.Duration-5)) // the last point can be the very end, past the last keyframe
			// One frame at a time, so a set held back never blocks one that a
			// viewer is waiting for.
			if !m.turn(ctx, j.FileID, start) {
				return
			}
			err := m.cut(ctx, j, t, out)
			<-m.slot
			if err != nil {
				if ctx.Err() == nil {
					slog.Debug("thumbnail", "file", j.FileID, "t", t, "err", err)
				}
				continue
			}
			made++
		}
		m.write(dir, manifest{Interval: interval, Count: count, Done: true})
		slog.Info("seek thumbnails ready", "file", j.FileID, "frames", made, "took", time.Since(start).Round(time.Second))
	})
	return interval
}

// turn waits until a set may cut its next frame, and takes the slot. It is
// false when ctx has ended.
func (m *Manager) turn(ctx context.Context, fileID string, began time.Time) bool {
	for ctx.Err() == nil {
		if m.Gate.Busy() && !m.isWanted(fileID) && time.Since(began) < gateMost {
			select {
			case <-ctx.Done():
			case <-time.After(gateCheck):
			}
			continue
		}
		select {
		case m.slot <- struct{}{}:
			return true
		case <-ctx.Done():
		}
	}
	return false
}

func (m *Manager) want(fileID string) {
	now := time.Now()
	m.mu.Lock()
	fresh := now.Sub(m.wanted[fileID]) < wantedFor
	m.wanted[fileID] = now
	m.mu.Unlock()
	if !fresh {
		// Remembered on disk, so Trim knows what was watched before a restart.
		_ = os.Chtimes(m.dir(fileID), now, now)
	}
}

func (m *Manager) isWanted(fileID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return time.Since(m.wanted[fileID]) < wantedFor
}

// Frame is where frame n lives (it may not exist yet).
func (m *Manager) Frame(fileID string, n int) string {
	return filepath.Join(m.dir(fileID), fmt.Sprintf("%05d.jpg", n))
}

// Nearest is the closest made frame to n, searching outward.
func (m *Manager) Nearest(fileID string, n int) (string, bool) {
	m.want(fileID)
	mf, ok := m.read(m.dir(fileID))
	if !ok || n < 0 || n >= mf.Count {
		return "", false
	}
	for d := 0; d < 16; d++ {
		for _, k := range []int{n - d, n + d} {
			if k < 0 || k >= mf.Count {
				continue
			}
			p := m.Frame(fileID, k)
			if _, err := os.Stat(p); err == nil {
				return p, true
			}
		}
	}
	return "", false
}

func (m *Manager) cut(ctx context.Context, j Job, t float64, out string) error {
	cctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	vf := j.Filter
	if vf == "" {
		vf = "scale=" + strconv.Itoa(Width) + ":-2,format=yuvj420p"
	}
	tmp := out + ".tmp.jpg"
	cmd := proc.Command(cctx, m.FFmpeg, "-nostdin", "-v", "error", "-threads", "1", "-filter_threads", "1",
		"-skip_frame", "nokey", "-noaccurate_seek",
		"-ss", strconv.FormatFloat(t, 'f', 2, 64), "-i", j.Input,
		"-map", "0:v:0", "-an", "-sn", "-dn", "-frames:v", "1", "-vf", vf, "-q:v", "6", "-threads", "1", "-y", tmp)
	var b bytes.Buffer
	cmd.Stdout, cmd.Stderr = &b, &b
	if err := proc.Run(cmd, proc.Background); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("%w: %s", err, b.Bytes())
	}
	return os.Rename(tmp, out)
}

// order is every 8th frame, then every 4th, 2nd and the rest.
func order(count int) []int {
	out := make([]int, 0, count)
	seen := make([]bool, count)
	for _, step := range []int{8, 4, 2, 1} {
		for n := 0; n < count; n += step {
			if !seen[n] {
				seen[n] = true
				out = append(out, n)
			}
		}
	}
	return out
}

// Sweep removes the frames of files that no longer exist (keep says which
// do), leaving anything made in the last day or being made now. It reports
// how many sets went.
func (m *Manager) Sweep(keep map[string]bool) int {
	entries, err := os.ReadDir(m.Dir)
	if err != nil {
		return 0
	}
	removed := 0
	for _, e := range entries {
		id := e.Name()
		if !e.IsDir() || keep[id] {
			continue
		}
		m.mu.Lock()
		busy := m.running[id]
		m.mu.Unlock()
		if info, err := e.Info(); busy || err != nil || time.Since(info.ModTime()) < 24*time.Hour {
			continue
		}
		if os.RemoveAll(filepath.Join(m.Dir, id)) == nil {
			removed++
		}
	}
	return removed
}

func (m *Manager) dir(fileID string) string { return filepath.Join(m.Dir, filepath.Base(fileID)) }

func (m *Manager) finish(fileID string) {
	m.mu.Lock()
	delete(m.running, fileID)
	m.mu.Unlock()
}

func (m *Manager) read(dir string) (manifest, bool) {
	var mf manifest
	b, err := os.ReadFile(filepath.Join(dir, "info.json"))
	if err != nil || json.Unmarshal(b, &mf) != nil || mf.Interval <= 0 {
		return mf, false
	}
	return mf, true
}

func (m *Manager) write(dir string, mf manifest) {
	b, _ := json.Marshal(mf)
	tmp := filepath.Join(dir, "info.json.tmp")
	if os.WriteFile(tmp, b, 0o644) == nil {
		_ = os.Rename(tmp, filepath.Join(dir, "info.json"))
	}
}
