package stream

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/LTAGROUP/wrentv/internal/proc"
	"github.com/LTAGROUP/wrentv/internal/safe"
)

// ---------- transcode: one continuous ffmpeg per playback position ----------
//
// An encode is started where the player asks and runs on. It is replaced when
// the player seeks, paused when it gets far ahead, ended when nobody is
// asking, and started again (down a safer route if need be) when it fails.

var (
	stallAfter = 30 * time.Second // no new output: the run is stuck
	longPause  = 5 * time.Minute  // no requests: give the encoder up
	waitLimit  = 90 * time.Second // the longest one request waits
)

const (
	aheadOfRun = 8 // a request this far past the encode restarts it there
	maxLaunch  = 8 // runs one request may start: the whole fallback ladder
)

// Why the server ended a run itself. None of these but a stall is a failure.
const (
	whyReplaced  = "replaced"
	whyThrottled = "throttled"
	whyIdle      = "idle"
	whyReclaimed = "reclaimed"
	whySwapped   = "swapped"
	whyClosed    = "closed"
	whyStalled   = "stalled"
	whyRepaired  = "repaired" // failed, and its source has been put right
)

type transcoder struct {
	s  *Session
	mu sync.Mutex

	run       *run
	lease     *lease
	acquiring chan struct{} // set while a request waits for the lease
	gen       int
	resume    int // where a run killed for being ahead carries on; -1 if none

	recovery
	procs sync.WaitGroup // ffmpeg processes not yet gone
}

// run is one ffmpeg process.
type run struct {
	gen     int
	start   int // first segment
	hi      int // highest finished segment; start-1 before the first
	route   int
	cmd     *exec.Cmd
	cancel  context.CancelFunc
	started time.Time
	why     string        // why the server ended it
	ended   bool          // the process is gone
	over    bool          // and its ending has been dealt with
	done    chan struct{} // closed when over
	err     error         // why it failed

	paused   bool
	pausedHi int
	pausedAt time.Time

	progress progress
	seenHi   int
	seenAt   time.Time // when hi last moved
}

func newTranscoder(s *Session) *transcoder { return &transcoder{s: s, resume: -1} }

func (t *transcoder) dir() string { return filepath.Join(t.s.dir, "tx") }

func (t *transcoder) segPath(n int) string { return filepath.Join(t.dir(), strconv.Itoa(n)+".m4s") }

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func (t *transcoder) init(ctx context.Context) (string, error) {
	p := filepath.Join(t.dir(), "init.mp4")
	return p, t.await(ctx, -1, p)
}

func (t *transcoder) segment(ctx context.Context, n int) (string, error) {
	p := t.segPath(n)
	return p, t.await(ctx, n, p)
}

// publishInit copies a run's init file to the one stable copy every run's
// segments are played with. ffmpeg writes it in place, so it is only whole
// once the run's first segment exists. Called with t.mu held.
func (t *transcoder) publishInit() {
	r := t.run
	p := filepath.Join(t.dir(), "init.mp4")
	if r == nil || r.hi < r.start || exists(p) {
		return
	}
	if b, err := os.ReadFile(filepath.Join(t.dir(), fmt.Sprintf("init_%d.mp4", r.gen))); err == nil && len(b) > 0 {
		_ = writeAtomic(p, b)
	}
}

// advance counts the segments the run has finished. Files left by an earlier
// run don't count until this one rewrites them. Called with t.mu held.
func (t *transcoder) advance(r *run) {
	for r.hi+1 < len(t.s.plan) {
		st, err := os.Stat(t.segPath(r.hi + 1))
		if err != nil || st.ModTime().Before(r.started.Add(-20*time.Millisecond)) {
			break
		}
		r.hi++
	}
	if r.hi >= r.start {
		t.recovered(r)
		t.publishInit()
	}
}

// await returns once the file at p exists, starting or restarting the encode
// as needed. n is the segment wanted, or -1 for any run's init file.
func (t *transcoder) await(ctx context.Context, n int, p string) error {
	deadline := time.Now().Add(waitLimit)
	launches, cleanEnds, counted := 0, 0, 0
	first := true
	for {
		if exists(p) {
			return nil
		}
		t.mu.Lock()
		r := t.run
		if r != nil {
			t.advance(r)
		}
		if exists(p) {
			t.mu.Unlock()
			return nil
		}
		need := r == nil || r.over
		// A new request behind the encode, far past it, or for a segment made
		// and since pruned, moves the encode. One already waiting doesn't: it
		// would drag the encode back from where the player has since gone.
		if !need && first && n >= 0 && !r.ended && (n < r.start || n > r.hi+aheadOfRun || n <= r.hi) {
			need = true
		}
		if !need && r.paused {
			t.unpause(r)
		}
		if need {
			err := t.verdict()
			if r != nil && r.over && r.why == "" {
				if r.err == nil && counted != r.gen {
					counted = r.gen
					cleanEnds++
				}
				if err == nil && (cleanEnds > 1 || launches >= maxLaunch) {
					if err = r.err; err == nil {
						err = errors.New("the video ended before this part of it was made")
					}
				}
			}
			if err != nil {
				t.mu.Unlock()
				return err
			}
			if t.s.ctx.Err() != nil {
				t.mu.Unlock()
				return errStopped
			}
			if other := t.acquiring; t.lease == nil && other != nil {
				// Another request is in the queue for this session. A second
				// place would have the session waiting on itself.
				t.mu.Unlock()
				select {
				case <-other:
				case <-ctx.Done():
					return ctx.Err()
				case <-t.s.ctx.Done():
					return errStopped
				}
				if time.Now().After(deadline) {
					return ErrTranscodeBusy
				}
				continue
			}
			if t.lease == nil {
				settled := make(chan struct{})
				t.acquiring = settled
				t.mu.Unlock()
				l, err := t.s.m.slots.acquire(ctx, t.s, t.s.units(), false, slotWait)
				t.mu.Lock()
				t.acquiring = nil
				close(settled)
				if err != nil {
					t.mu.Unlock()
					return err
				}
				if t.lease == nil && t.s.ctx.Err() == nil {
					t.lease = l
				} else {
					l.release()
				}
				t.mu.Unlock()
				if t.s.ctx.Err() != nil {
					return errStopped
				}
				continue
			}
			at := n
			if at < 0 {
				at = max(t.resume, 0)
			}
			t.launch(at)
			launches++
		}
		first = false
		var done chan struct{}
		if t.run != nil && !t.run.over {
			done = t.run.done
		}
		t.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.s.ctx.Done():
			return errStopped
		case <-done:
		case <-time.After(100 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			return errors.New("timed out waiting for transcode")
		}
	}
}

// drop ends the current run on purpose. Called with t.mu held.
func (t *transcoder) drop(why string) {
	r := t.run
	if r == nil {
		return
	}
	t.run = nil
	if r.why == "" {
		r.why = why
	}
	r.cancel() // kills the process group, paused or not
}

// release gives the encoder slot back. Called with t.mu held.
func (t *transcoder) release() {
	if t.lease != nil {
		t.lease.release()
		t.lease = nil
	}
}

// rest ends the encode but keeps the session, for a later request to start
// again. It reports whether there was a slot to give up.
func (t *transcoder) rest(why string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.lease == nil {
		return false
	}
	t.drop(why)
	t.resume = -1
	t.release()
	return true
}

func (t *transcoder) stop() {
	t.mu.Lock()
	t.drop(whyClosed)
	t.release()
	t.mu.Unlock()
	// Gone before their files are removed, or they would write them again.
	t.procs.Wait()
}

func (t *transcoder) unpause(r *run) {
	if r.paused {
		_ = proc.Resume(r.cmd)
		r.paused, r.seenAt = false, time.Now()
		r.progress.touch()
	}
}

// tick is the encode's upkeep: pausing one that is far enough ahead, carrying
// on as the player catches up, and ending one that is stuck or unwatched.
func (t *transcoder) tick() {
	s := t.s
	ahead := float64(s.m.limits().AheadSec)
	idle := s.Idle()
	if s.busy() {
		idle = 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if s.ctx.Err() != nil {
		return // closing: nothing may start or take a slot
	}
	r := t.run
	if idle > longPause {
		if t.lease != nil {
			t.drop(whyIdle)
			t.release()
		}
		t.resume = -1
		return
	}
	last := int(s.lastSeg.Load())
	if r == nil {
		t.carryOn(last, ahead)
		return
	}
	if r.ended {
		return
	}
	t.advance(r)
	if r.hi != r.seenHi {
		r.seenHi, r.seenAt = r.hi, time.Now()
	}
	ref := max(last, r.start)
	lead := 0.0
	if r.hi >= ref && ref < len(s.plan) {
		lead = s.plan[r.hi].end - s.plan[ref].start
	}
	switch {
	case !r.paused && lead > ahead && r.hi < len(s.plan)-1:
		if proc.CanSuspend && proc.Suspend(r.cmd) == nil {
			r.paused, r.pausedAt, r.pausedHi = true, time.Now(), r.hi
		} else {
			t.throttleKill(r)
		}
	case r.paused && lead < ahead/2:
		t.unpause(r)
	case r.paused && r.hi > r.pausedHi+1 && time.Since(r.pausedAt) > 3*tendEvery:
		// Some hardware encoders carry on while ffmpeg is stopped.
		t.throttleKill(r)
	case !r.paused && time.Since(r.seenAt) > stallAfter && time.Since(r.progress.at()) > stallAfter:
		r.why = whyStalled
		r.cancel()
	}
}

// throttleKill ends a run that is far enough ahead but can't be paused.
func (t *transcoder) throttleKill(r *run) {
	next := r.hi + 1
	t.drop(whyThrottled)
	t.release()
	t.resume = next
}

// carryOn restarts a run that was killed for being ahead, once the player is
// near where it left off.
func (t *transcoder) carryOn(last int, ahead float64) {
	s := t.s
	n := t.resume
	if n < 0 || n >= len(s.plan) || last >= len(s.plan) {
		return
	}
	ref := max(last, 0)
	if ref > n || s.plan[n].start-s.plan[ref].start >= ahead/2 {
		return
	}
	if t.lease == nil {
		if t.acquiring != nil {
			return
		}
		if t.lease = s.m.slots.try(s, s.units()); t.lease == nil {
			return
		}
	}
	t.launch(n)
}

// launch starts ffmpeg at segment n. Called with t.mu held.
func (t *transcoder) launch(n int) {
	t.drop(whyReplaced)
	s := t.s
	t.gen++
	t.resume = -1
	_ = os.MkdirAll(t.dir(), 0o755)
	t.clearPartial()
	args, route := t.args(n, t.gen)

	ctx, cancel := context.WithCancel(s.ctx)
	r := &run{gen: t.gen, start: n, hi: n - 1, route: route, cancel: cancel, started: time.Now(),
		done: make(chan struct{}), seenHi: n - 1, seenAt: time.Now()}
	r.progress.touch()
	r.cmd = proc.Command(ctx, s.m.cfg.FFmpeg, args...)
	stderr := &tail{}
	r.cmd.Stderr, r.cmd.Stdout = stderr, &r.progress
	t.run = r
	wait, err := proc.Start(r.cmd, 0)
	if err != nil {
		cancel()
		r.ended, r.over, r.err = true, true, errors.New("the video converter couldn't be started")
		t.failed(r, failEncoder, err.Error())
		close(r.done)
		return
	}
	t.procs.Add(1)
	safe.Go("transcode", func() { t.finish(r, wait, stderr) })
}

// clearPartial removes files a killed run was part way through writing.
func (t *transcoder) clearPartial() {
	old, _ := filepath.Glob(filepath.Join(t.dir(), "*.tmp"))
	for _, p := range old {
		_ = os.Remove(p)
	}
}

// finish waits for a run to end and deals with how it ended.
func (t *transcoder) finish(r *run, wait func() error, stderr *tail) {
	exit := func() error {
		defer t.procs.Done()
		return wait()
	}()
	s := t.s
	t.mu.Lock()
	r.ended = true
	r.cancel()
	kind := failNone
	msg := stderr.String()
	current := t.run == r && s.ctx.Err() == nil
	if current {
		t.advance(r)
		input := s.source().Input()
		switch {
		case r.why == whyStalled:
			kind = classifyStall(msg, input)
		case r.why != "":
		case exit != nil:
			kind = classify(msg, input)
		case r.hi < len(s.plan)-2:
			kind = failInput // a clean end far short of the end
		}
		if kind != failNone && msg == "" && exit != nil {
			msg = exit.Error()
		}
	}
	t.mu.Unlock()

	defer func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		r.over = true
		close(r.done)
	}()
	// A source that was swapped or repaired costs the session nothing.
	if kind == failInput && s.sourceFailed(&ffmpegError{"ffmpeg transcode", errors.New("source failed"), msg}) {
		t.mu.Lock()
		defer t.mu.Unlock()
		r.why = whyRepaired
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.run != r {
		return // replaced while the source was being looked at
	}
	switch {
	case kind != failNone:
		if r.why = ""; kind == failInput {
			r.err = errors.New("the video's source couldn't be read")
		} else {
			r.err = errors.New("the video couldn't be converted")
		}
		t.failed(r, kind, msg)
		if t.verdict() != nil {
			t.release()
		}
	case exit == nil:
		t.release() // the whole of it is made
	}
}

// running is what Delivery reports about the encode.
type running struct {
	kind     string
	hwDecode bool
	hi       int
	running  bool
	paused   bool
}

func (t *transcoder) snapshot() running {
	hw := t.s.m.HW()
	t.mu.Lock()
	defer t.mu.Unlock()
	out := running{kind: hw.Kind, hwDecode: hw.Decode, hi: -1}
	if r := t.run; r != nil {
		t.advance(r)
		out.hi, out.running, out.paused = r.hi, !r.ended, r.paused
		out.hwDecode = r.route == routeHardware
		if r.route == routeSoftware {
			out.kind = "software"
		}
	}
	return out
}

// progress follows ffmpeg's -progress report, which moves even between
// segments.
type progress struct {
	mu    sync.Mutex
	rest  []byte
	last  map[string]string
	moved atomic.Int64
}

func (p *progress) touch() { p.moved.Store(time.Now().UnixNano()) }

func (p *progress) at() time.Time { return time.Unix(0, p.moved.Load()) }

func (p *progress) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.rest = append(p.rest, b...)
	for {
		line, rest, ok := bytes.Cut(p.rest, []byte("\n"))
		if !ok {
			break
		}
		p.rest = rest
		k, v, _ := strings.Cut(string(line), "=")
		if k != "frame" && k != "out_time_us" {
			continue
		}
		if p.last == nil {
			p.last = map[string]string{}
		}
		if p.last[k] != v {
			p.last[k] = v
			p.touch()
		}
	}
	if len(p.rest) > 4096 {
		p.rest = nil
	}
	return len(b), nil
}

// tail keeps the end of ffmpeg's messages.
type tail struct {
	mu sync.Mutex
	b  []byte
}

func (t *tail) Write(b []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, b...)
	if len(t.b) > 8192 {
		t.b = append(t.b[:0], t.b[len(t.b)-4096:]...)
	}
	return len(b), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(string(t.b))
}
