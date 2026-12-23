package stream

import (
	"errors"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/LTAGROUP/wrentv/internal/ops"
	"github.com/LTAGROUP/wrentv/internal/safe"
)

// ---------- getting over failed runs ----------

var (
	failureWindow   = 2 * time.Minute  // failures older than this are forgotten
	gpuFirstPenalty = 15 * time.Second // how long a failed GPU is left alone
	gpuMaxPenalty   = 10 * time.Minute
)

// What ended a run badly.
const (
	failNone    = iota
	failInput   // the source couldn't be read
	failEncoder // decoding or encoding broke
	failStall   // stuck on a network source: either could be to blame
)

// ffmpegError is a failed ffmpeg or ffprobe run. Its text has no addresses:
// they can hold keys.
type ffmpegError struct {
	what   string
	err    error
	stderr string
}

func (e *ffmpegError) Error() string {
	return e.what + ": " + e.err.Error() + ": " + lastLines(scrub(e.stderr), 3)
}

func (e *ffmpegError) Unwrap() error { return e.err }

var link = regexp.MustCompile(`(?i)\b(https?|ftp|rtmp|rtsp|nntps?)://[^\s'"]+`)

func scrub(s string) string { return link.ReplaceAllString(s, "[link]") }

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.Join(lines[max(len(lines)-n, 0):], "; ")
}

var (
	// Said only about reading the input.
	inputSigns = []string{"error opening input", "server returned", "http error", "connection refused",
		"connection reset", "connection timed out", "network is unreachable", "failed to resolve", "moov atom not found",
		"error during demuxing", "[in#", "[http", "[https", "[tls", "[tcp"}
	// Said about the GPU and the encoder.
	encoderSigns = []string{"device creation failed", "init_hw_device", "hwaccel", "hardware", "nvenc", "nvdec", "cuda",
		"cuvid", "vaapi", "va-api", "qsv", "mfx", "videotoolbox", "compression session", "amf", "d3d11", "opencl",
		"opening encoder", "no capable devices", "hwupload", "hwdownload"}
	// Either could say these; without a word about the encoder it's the input.
	readSigns = []string{"operation timed out", "input/output error", "invalid data found when processing input",
		"no such file or directory", "end of file", "stream ends prematurely"}
)

func mentions(s string, signs []string) bool {
	for _, sign := range signs {
		if strings.Contains(s, sign) {
			return true
		}
	}
	return false
}

// classify says whether a failed run's messages blame the source or the
// encoder. Only the latter is a reason to change how we encode.
func classify(stderr, input string) int {
	// The file's own name mustn't count as a sign.
	s := strings.ToLower(strings.ReplaceAll(stderr, input, "input"))
	s = link.ReplaceAllString(s, "link")
	switch {
	case !strings.Contains(input, "://") && missing(input):
		return failInput
	case mentions(s, inputSigns):
		return failInput
	case mentions(s, encoderSigns):
		return failEncoder
	case mentions(s, readSigns):
		return failInput
	}
	return failEncoder
}

func missing(path string) bool {
	_, err := os.Stat(path)
	return err != nil
}

// classifyStall judges a run killed for making no progress.
func classifyStall(stderr, input string) int {
	if stderr != "" && classify(stderr, input) == failInput {
		return failInput
	}
	if strings.Contains(input, "://") {
		return failStall
	}
	return failEncoder
}

// inputError says whether a remux run failed because of its source.
func inputError(err error, input string) bool {
	var f *ffmpegError
	return errors.As(err, &f) && classify(f.stderr, input) == failInput
}

// sourceFailed asks the owner of the session to replace or repair a source
// that can't be read. Callers that arrive while one is asking share its answer.
func (s *Session) sourceFailed(err error) bool {
	f := s.m.cfg.OnSourceFailed
	if f == nil || s.ctx.Err() != nil {
		return false
	}
	v, _, _ := s.failing.Do("source", func() (any, error) {
		var ok bool
		_ = safe.Call("source failure", func() error { ok = f(s, err); return nil })
		return ok, nil
	})
	return v.(bool)
}

// gpuHealth keeps sessions off a GPU that just failed, for longer each time.
type gpuHealth struct {
	mu      sync.Mutex
	until   time.Time
	penalty time.Duration
}

func (g *gpuHealth) trip() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if time.Now().Before(g.until) {
		return
	}
	g.penalty = min(max(g.penalty*2, gpuFirstPenalty), gpuMaxPenalty)
	g.until = time.Now().Add(g.penalty)
}

func (g *gpuHealth) cooling() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return time.Now().Before(g.until)
}

// worked clears the record once the GPU does its job again.
func (g *gpuHealth) worked() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !time.Now().Before(g.until) {
		g.penalty = 0
	}
}

func (g *gpuHealth) reset() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.until, g.penalty = time.Time{}, 0
}

// recovery is a transcode's record of what has gone wrong. The transcoder's
// lock guards it.
type recovery struct {
	minRoute   int
	fails      [3][]time.Time // encoder failures, by route
	inputFails []time.Time
	troubled   bool // failed since it last made a segment
	restarts   int
	lastRoute  int
}

func recent(at []time.Time) []time.Time {
	for len(at) > 0 && time.Since(at[0]) > failureWindow {
		at = at[1:]
	}
	return at
}

// route picks how the next run works. softDecode is set when the frames must
// be decoded in software whatever happens.
func (t *transcoder) route(hw HW, softDecode bool) int {
	route := routeHardware
	if softDecode || !hw.Decode {
		route = routeEncode
	}
	route = max(route, t.minRoute)
	if hw.Kind == "software" || t.s.m.gpu.cooling() {
		route = routeSoftware
	}
	t.lastRoute = route
	return route
}

// verdict is the error to give up with, or nil to try again.
func (t *transcoder) verdict() error {
	t.fails[routeSoftware] = recent(t.fails[routeSoftware])
	t.inputFails = recent(t.inputFails)
	if len(t.fails[routeSoftware]) >= 3 {
		return errors.New("the video couldn't be converted, even without the graphics card")
	}
	if n := len(t.inputFails); n >= 3 && time.Since(t.inputFails[n-1]) < 10*time.Second {
		return errors.New("the video's source couldn't be read")
	}
	return nil
}

// failed records one run's failure and moves the session down a route once
// the current one has failed twice. Called with t.mu held.
func (t *transcoder) failed(r *run, kind int, detail string) {
	t.restarts++
	now := time.Now()
	key := t.s.m.HW().Kind
	if kind == failInput {
		t.inputFails = append(recent(t.inputFails), now)
		t.event(ops.Warn, "transcode.input", key, "A video being converted couldn't be read from its source.", "", detail)
		return
	}
	t.troubled = true
	t.fails[r.route] = append(recent(t.fails[r.route]), now)
	message := "The video converter stopped unexpectedly and was restarted."
	level := ops.Warn
	switch n := len(t.fails[r.route]); {
	case r.route == routeSoftware && n >= 3:
		level, message = ops.Error, "A video couldn't be converted, even without the graphics card."
	case r.route < routeSoftware && n >= 2:
		t.minRoute = max(t.minRoute, r.route+1)
		if r.route == routeHardware {
			message = "Decoding on the graphics card keeps failing, so the processor is decoding instead."
		} else {
			message = "The graphics card's encoder keeps failing, so the processor is converting instead."
			// A stuck network source says nothing about the card.
			if kind != failStall {
				t.s.m.gpu.trip()
			}
		}
	}
	t.event(level, ops.EncoderFailed, key, message, "", detail)
}

// recovered notes the first segment made after a failure.
func (t *transcoder) recovered(r *run) {
	if r.route < routeSoftware {
		t.s.m.gpu.worked()
	}
	if !t.troubled {
		return
	}
	t.troubled = false
	resolves := ""
	if r.route < routeSoftware {
		resolves = ops.EncoderFailed
	}
	t.event(ops.Info, ops.PlayRecovered, t.s.m.HW().Kind, "Playback carried on after the video converter failed.", resolves, "")
}

func (t *transcoder) event(level, kind, key, message, resolves, detail string) {
	s := t.s
	e := ops.Event{Level: level, Area: ops.Transcode, Kind: kind, Key: key, Message: message, Resolves: resolves,
		UserID: s.UserID, ItemID: s.ItemID, SessionID: s.ID}
	if detail != "" {
		e.Detail = map[string]any{"error": lastLines(scrub(detail), 3)}
	}
	if level != ops.Info {
		e.Link = "/playback"
	}
	s.m.cfg.Ops.Record(e)
}

func (t *transcoder) stats() (restarts int, route string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.restarts, [...]string{"hardware", "hardware encode", "software"}[t.lastRoute]
}
