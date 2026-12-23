//go:build unix

package stream

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/media"
	"github.com/LTAGROUP/wrentv/internal/ops"
)

// A stand-in ffmpeg: it records each run and then does what the test says.
// "make count delay" writes the init file and count segments from where it was
// started.
const standIn = `#!/bin/sh
ctl='CTL'
n=0; pat=; init=; enc=; dec=sw; in=; prev=
for a; do
	case "$prev" in
	-start_number) n=$a ;;
	-hls_segment_filename) pat=$a ;;
	-hls_fmp4_init_filename) init=$a ;;
	-c:v) enc=$a ;;
	-hwaccel) dec=hw ;;
	-i) in=$a ;;
	esac
	prev=$a
done
echo "$n $enc $dec $in $$" >> "$ctl/log"
dir=${pat%/*}
seg() { echo "seg $1 $enc $in" > "$dir/$1.tmp" && mv "$dir/$1.tmp" "$dir/$1.m4s"; }
make() {
	echo "init $enc" > "$dir/$init"
	i=$n; e=$((n+$1))
	while [ $i -lt $e ]; do seg $i; sleep ${2:-0.02}; i=$((i+1)); done
}
. "$ctl/behave"
`

type rig struct {
	t   *testing.T
	dir string
	ff  string
	m   *Manager
}

// quicken shortens every wait for one test.
func quicken(t *testing.T) {
	tend, stall, long, idle, wait, limit, first := tendEvery, stallAfter, longPause, reclaimIdle, slotWait, waitLimit, gpuFirstPenalty
	tendEvery, stallAfter, waitLimit = 20*time.Millisecond, 20*time.Second, 20*time.Second
	t.Cleanup(func() {
		tendEvery, stallAfter, longPause, reclaimIdle, slotWait, waitLimit, gpuFirstPenalty = tend, stall, long, idle, wait, limit, first
	})
}

func newRig(t *testing.T, behave string, cfg Config) *rig {
	t.Helper()
	dir := t.TempDir()
	r := &rig{t: t, dir: dir, ff: filepath.Join(dir, "ffmpeg")}
	if err := os.WriteFile(r.ff, []byte(strings.Replace(standIn, "CTL", dir, 1)), 0o755); err != nil {
		t.Fatal(err)
	}
	r.behave(behave)
	cfg.FFmpeg, cfg.ScratchDir = r.ff, filepath.Join(dir, "scratch")
	if cfg.HW.Kind == "" {
		cfg.HW = HW{Kind: "videotoolbox", Decode: true, H264Encoder: "h264_videotoolbox"}
	}
	r.m = NewManager(cfg)
	t.Cleanup(r.m.Close)
	return r
}

func (r *rig) behave(script string) {
	p := filepath.Join(r.dir, "behave")
	if err := os.WriteFile(p+".new", []byte(script+"\n"), 0o644); err != nil {
		r.t.Fatal(err)
	}
	if err := os.Rename(p+".new", p); err != nil {
		r.t.Fatal(err)
	}
}

// runs are the recorded launches: start segment, encoder, decode, input, pid.
func (r *rig) runs() [][]string {
	b, _ := os.ReadFile(filepath.Join(r.dir, "log"))
	var out [][]string
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if l != "" {
			out = append(out, strings.Fields(l))
		}
	}
	return out
}

func (r *rig) source(name string) Source {
	p := filepath.Join(r.dir, name)
	if err := os.WriteFile(p, []byte(name), 0o644); err != nil {
		r.t.Fatal(err)
	}
	s, err := OpenFile(p)
	if err != nil {
		r.t.Fatal(err)
	}
	return s
}

func film() *media.Info {
	return &media.Info{Duration: 600, Video: []media.Stream{{Codec: "h264", Width: 1920, Height: 1080, BitDepth: 8, FrameRate: 24}}}
}

func (r *rig) session() *Session {
	r.t.Helper()
	s, err := r.m.Create(NewSessionOpts{UserID: "u", ItemID: "i", FileID: "f", Src: r.source("film.mkv"), Info: film(),
		Decision: media.Decision{Method: media.MethodTranscode, AudioIndex: -1}, KbpsTarget: 4000})
	if err != nil {
		r.t.Fatal(err)
	}
	return s
}

func fetch(s *Session, file string) (int, string) {
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest("GET", "/"+file, nil), file)
	return rec.Code, rec.Body.String()
}

func want(t *testing.T, s *Session, n int) string {
	t.Helper()
	code, body := fetch(s, strconv.Itoa(n)+".m4s")
	if code != 200 {
		t.Fatalf("segment %d: %d %s", n, code, body)
	}
	return body
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("never happened: " + what)
		}
	}
}

func alive(pid string) bool {
	n, _ := strconv.Atoi(pid)
	return n > 0 && syscall.Kill(n, 0) == nil
}

// A run that dies part way is started again at the segment asked for.
func TestTranscodeRelaunchesAfterCrash(t *testing.T) {
	quicken(t)
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	events := ops.New(d)
	ctx, stopEvents := context.WithCancel(context.Background())
	go events.Run(ctx)
	r := newRig(t, `make 2; echo "Segmentation fault" >&2; exit 139`, Config{Ops: events})
	s := r.session()
	want(t, s, 0)
	eventually(t, "the run to die", func() bool { return s.tx.snapshot().running == false })
	r.behave(`make 6; exec sleep 60`)
	for _, n := range []int{2, 3, 5} {
		want(t, s, n)
	}
	if runs := r.runs(); len(runs) != 2 || runs[1][0] != "2" || runs[1][1] != "h264_videotoolbox" {
		t.Fatalf("runs %v", runs)
	}
	if s.Stats().EncoderRestarts != 1 {
		t.Errorf("restarts %d", s.Stats().EncoderRestarts)
	}
	stopEvents()
	events.Wait(5 * time.Second)
	got, err := d.Events(context.Background(), db.EventQuery{})
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]bool{}
	for _, e := range got {
		kinds[e.Kind] = e.SessionID == s.ID && e.Area == ops.Transcode
	}
	if !kinds[ops.EncoderFailed] || !kinds[ops.PlayRecovered] {
		t.Errorf("events %+v", got)
	}
}

// Two GPU failures move to software decoding, two more to software encoding,
// and other sessions then keep off the GPU.
func TestFallsBackToSoftware(t *testing.T) {
	quicken(t)
	r := newRig(t, `case $enc in *videotoolbox*) echo "[h264_videotoolbox] Error: cannot create compression session" >&2; exit 1;; esac
make 4; exec sleep 60`, Config{})
	s := r.session()
	want(t, s, 0)
	var got []string
	for _, run := range r.runs() {
		got = append(got, run[1]+"/"+run[2])
	}
	exp := "h264_videotoolbox/hw h264_videotoolbox/hw h264_videotoolbox/sw h264_videotoolbox/sw libx264/sw"
	if strings.Join(got, " ") != exp {
		t.Fatalf("runs %v", got)
	}
	if s.Stats().Route != "software" {
		t.Errorf("route %q", s.Stats().Route)
	}
	other := r.session()
	want(t, other, 0)
	if runs := r.runs(); len(runs) != 6 || runs[5][1] != "libx264" {
		t.Errorf("the other session used the failed card: %v", runs)
	}
}

func TestGivesUpOnlyWhenSoftwareFails(t *testing.T) {
	quicken(t)
	r := newRig(t, `echo "Error while opening encoder" >&2; exit 1`, Config{})
	s := r.session()
	code, _ := fetch(s, "0.m4s")
	if code != 500 || len(r.runs()) != 7 {
		t.Fatalf("code %d after %d runs, want 500 after 7", code, len(r.runs()))
	}
	fetch(s, "0.m4s")
	if len(r.runs()) != 7 {
		t.Errorf("tried again after giving up: %d runs", len(r.runs()))
	}
}

// A broken source never costs the session its hardware encoder.
func TestInputFailureKeepsTheRoute(t *testing.T) {
	quicken(t)
	var asked atomic.Int32
	r := newRig(t, `echo "Error opening input: Server returned 404 Not Found" >&2; exit 1`, Config{
		OnSourceFailed: func(*Session, error) bool { asked.Add(1); return false }})
	s := r.session()
	code, body := fetch(s, "0.m4s")
	if code != 500 || strings.Contains(body, "404") {
		t.Fatalf("%d %q", code, body)
	}
	if asked.Load() == 0 {
		t.Fatal("nobody was told the source failed")
	}
	for _, run := range r.runs() {
		if run[1] != "h264_videotoolbox" || run[2] != "hw" {
			t.Fatalf("route changed: %v", r.runs())
		}
	}
}

// OnSourceFailed swaps the file and the request carries on from the new one.
func TestSwapOnSourceFailure(t *testing.T) {
	quicken(t)
	var r *rig
	r = newRig(t, `case $in in *film.mkv) make 2; echo "[in#0] Error during demuxing: Input/output error" >&2; exit 1;; esac
make 4; exec sleep 60`, Config{OnSourceFailed: func(s *Session, err error) bool {
		info := film()
		info.Video[0].Width, info.Video[0].Height = 1280, 720
		if e := s.Swap(SwapOpts{Src: r.source("other.mp4"), Info: info, FileID: "f2"}); e != nil {
			t.Error(e)
			return false
		}
		return true
	}})
	s := r.session()
	want(t, s, 0)
	body := want(t, s, 3)
	if !strings.Contains(body, "other.mp4") {
		t.Fatalf("segment 3 came from %q", body)
	}
	if _, _, id := s.Current(); id != "f2" || s.Stats().SourceSwaps != 1 {
		t.Errorf("file %s, swaps %d", id, s.Stats().SourceSwaps)
	}
	runs := r.runs()
	if last := runs[len(runs)-1]; last[0] != "3" {
		t.Errorf("carried on at %v", runs)
	}
}

// A swap while a run is going stops it and serves what follows from the new file.
func TestSwapWhilePlaying(t *testing.T) {
	quicken(t)
	r := newRig(t, `make 3; exec sleep 60`, Config{})
	s := r.session()
	want(t, s, 0)
	first := r.runs()[0][4]
	if err := s.Swap(SwapOpts{Src: r.source("other.mp4"), Info: film(), FileID: "f2"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the old run to stop", func() bool { return !alive(first) })
	if body := want(t, s, 4); !strings.Contains(body, "other.mp4") {
		t.Fatalf("segment 4: %q", body)
	}
}

func TestRemuxCannotSwap(t *testing.T) {
	s := &Session{}
	if err := s.Swap(SwapOpts{}); !errors.Is(err, ErrCannotSwap) {
		t.Fatal(err)
	}
}

// A run that stops making anything is ended and started again.
func TestStallIsRestarted(t *testing.T) {
	quicken(t)
	stallAfter = 300 * time.Millisecond
	r := newRig(t, `make 1; exec sleep 60`, Config{})
	s := r.session()
	want(t, s, 0)
	first := r.runs()[0][4]
	eventually(t, "the stuck run to be killed", func() bool { return !alive(first) })
	r.behave(`make 4; exec sleep 60`)
	want(t, s, 1)
}

// The encoder stops while it is far ahead and carries on as the player nears.
func TestPausesWhenAhead(t *testing.T) {
	quicken(t)
	r := newRig(t, `make 100 0.05; exec sleep 60`, Config{Limits: func() Limits { return Limits{AheadSec: 24} }})
	s := r.session()
	want(t, s, 0)
	paused := func() bool { return s.tx.snapshot().paused }
	eventually(t, "a pause", paused)
	at := s.tx.snapshot().hi
	time.Sleep(300 * time.Millisecond)
	if hi := s.tx.snapshot().hi; hi > at+1 {
		t.Fatalf("still encoding while paused: %d -> %d", at, hi)
	}
	want(t, s, at)
	eventually(t, "it to carry on", func() bool { return s.tx.snapshot().hi > at+1 })
	// Closing a paused run still ends it.
	eventually(t, "another pause", paused)
	pid := r.runs()[0][4]
	r.m.Stop(s.ID)
	eventually(t, "the paused run to die", func() bool { return !alive(pid) })
}

// An unwatched session loses its encoder but keeps playing when asked again.
func TestLongPauseReleasesTheEncoder(t *testing.T) {
	quicken(t)
	longPause = 200 * time.Millisecond
	r := newRig(t, `make 2; exec sleep 60`, Config{})
	s := r.session()
	want(t, s, 0)
	eventually(t, "the slot to be freed", func() bool { return r.m.Slots().Used == 0 })
	eventually(t, "the run to die", func() bool { return !alive(r.runs()[0][4]) })
	want(t, s, 5)
}

func TestPrunesBehindAndRemakesOnRewind(t *testing.T) {
	quicken(t)
	r := newRig(t, `make 12; exec sleep 60`, Config{Limits: func() Limits { return Limits{KeepBehindSec: 12, AheadSec: 600} }})
	s := r.session()
	for n := 0; n < 10; n++ {
		want(t, s, n)
	}
	eventually(t, "old segments to go", func() bool { return !exists(s.segmentPath("", 0)) })
	if !exists(s.segmentPath("", 8)) || !exists(filepath.Join(s.dir, "tx", "init.mp4")) {
		t.Fatal("pruned too much")
	}
	want(t, s, 0)
	if runs := r.runs(); len(runs) != 2 || runs[1][0] != "0" {
		t.Fatalf("runs %v", runs)
	}
	// After a seek back, what was far ahead goes too.
	s.lastSeg.Store(60)
	eventually(t, "segment 0 to go", func() bool { return !exists(s.segmentPath("", 0)) })
}

func TestPrunesBothRemuxRenditions(t *testing.T) {
	quicken(t)
	m := NewManager(Config{ScratchDir: t.TempDir(), Limits: func() Limits { return Limits{KeepBehindSec: 12, AheadSec: 30} }})
	defer m.Close()
	s, err := m.Create(NewSessionOpts{Info: film(), Keyframes: []float64{0, 6, 12, 18, 24, 30, 36, 42, 48, 54},
		Decision: media.Decision{Method: media.MethodRemux, AudioIndex: -1}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tr := range []string{"v", "a"} {
		os.MkdirAll(filepath.Join(s.dir, tr), 0o755)
		for _, f := range []string{"init.mp4", "0.m4s", "1.m4s", "8.m4s"} {
			os.WriteFile(filepath.Join(s.dir, tr, f), []byte("x"), 0o644)
		}
	}
	held := s.pin(s.segmentPath("v", 1))
	defer held()
	s.lastSeg.Store(8)
	s.lastAudio.Store(8)
	eventually(t, "pruning", func() bool { return !exists(s.segmentPath("v", 0)) && !exists(s.segmentPath("a", 1)) })
	for _, p := range []string{s.segmentPath("v", 1), s.segmentPath("v", 8), s.segmentPath("a", 8), filepath.Join(s.dir, "a", "init.mp4")} {
		if !exists(p) {
			t.Errorf("%s was removed", p)
		}
	}
}

// Closing the server ends ffmpeg and anything it started.
func TestCloseLeavesNoProcesses(t *testing.T) {
	quicken(t)
	child := filepath.Join(t.TempDir(), "child")
	ended := map[string]string{}
	var mu sync.Mutex
	r := newRig(t, `make 2; sleep 60 & echo $! > `+child+`; wait`, Config{OnEnd: func(s *Session, why string) {
		mu.Lock()
		defer mu.Unlock()
		ended[s.ID] = why
	}})
	s := r.session()
	want(t, s, 0)
	var pid []byte
	eventually(t, "the child", func() bool { pid, _ = os.ReadFile(child); return len(pid) > 0 })
	r.m.Close()
	eventually(t, "both to die", func() bool { return !alive(r.runs()[0][4]) && !alive(strings.TrimSpace(string(pid))) })
	if ended[s.ID] != EndShutdown {
		t.Errorf("ended %v", ended)
	}
	if exists(s.dir) {
		t.Error("scratch left behind")
	}
}

func TestSlots(t *testing.T) {
	quicken(t)
	slotWait = 200 * time.Millisecond
	r := newRig(t, `make 2; exec sleep 60`, Config{Limits: func() Limits { return Limits{MaxTranscodes: 1} }})
	a, b := r.session(), r.session()
	want(t, a, 0)
	if u := r.m.Slots(); u != (SlotUse{Used: 2, Capacity: 2, Running: 1}) {
		t.Fatalf("%+v", u)
	}
	code, body := fetch(b, "0.m4s")
	if code != 503 || !strings.Contains(body, "try again") {
		t.Fatalf("%d %q", code, body)
	}
	// Once the first has been quiet long enough its slot is taken for the next.
	reclaimIdle = 0
	want(t, b, 0)
	eventually(t, "the first encoder to stop", func() bool { return !alive(r.runs()[0][4]) })
}

func TestSlotOrder(t *testing.T) {
	q := newSlots(func() int { return 2 }, nil)
	ctx := context.Background()
	first := q.try(nil, 2)
	order := make(chan string, 3)
	var wg sync.WaitGroup
	queue := func(name string, background bool, n int) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			l, err := q.acquire(ctx, nil, 2, background, 0)
			if err == nil {
				order <- name
				l.release()
			}
		}()
		eventually(t, "queued "+name, func() bool { q.mu.Lock(); defer q.mu.Unlock(); return len(q.queue) == n })
	}
	queue("background", true, 1)
	queue("one", false, 2)
	queue("two", false, 3)
	first.release()
	wg.Wait()
	if got := <-order + " " + <-order + " " + <-order; got != "one two background" {
		t.Fatal(got)
	}
	for _, c := range []struct{ w, h, depth, units int }{{1280, 720, 8, 1}, {1920, 800, 8, 2}, {3840, 1600, 8, 8}, {1920, 1080, 10, 3}, {720, 480, 10, 2}, {3840, 2160, 10, 12}} {
		if got := slotUnits(c.w, c.h, c.depth); got != c.units {
			t.Errorf("%dx%d/%d = %d units, want %d", c.w, c.h, c.depth, got, c.units)
		}
	}
}

func TestRestoreSessionID(t *testing.T) {
	quicken(t)
	r := newRig(t, `make 4; exec sleep 60`, Config{})
	id := "0123456789abcdef0123456789abcdef"
	o := NewSessionOpts{ID: id, Src: r.source("film.mkv"), Info: film(), Decision: media.Decision{Method: media.MethodTranscode, AudioIndex: -1}}
	s, err := r.m.Create(o)
	if err != nil || s.ID != id {
		t.Fatal(s, err)
	}
	want(t, s, 40)
	if _, err := r.m.Create(o); err == nil {
		t.Error("made the same session twice")
	}
	o.ID = "../../etc"
	if _, err := r.m.Create(o); err == nil {
		t.Error("took a path for an id")
	}
}

func TestClassify(t *testing.T) {
	const url = "https://cdn.example/qsv/film.mkv?key=SECRET"
	for _, c := range []struct {
		msg  string
		kind int
	}{
		{url + ": Connection timed out", failInput},
		{url + ": Input/output error", failInput},
		{"[h264_qsv @ 0x1] Error: invalid data found when processing input", failEncoder},
		{"Device creation failed: -5.\nNo such file or directory", failEncoder},
		{"", failEncoder},
	} {
		if got := classify(c.msg, url); got != c.kind {
			t.Errorf("%q = %d, want %d", c.msg, got, c.kind)
		}
	}
	e := &ffmpegError{"run", errors.New("exit 1"), url + ": broken"}
	if strings.Contains(e.Error(), "SECRET") {
		t.Error("the address leaked: " + e.Error())
	}
}

// A session's id stays taken until the old one's files are gone.
func TestIDIsTakenWhileEnding(t *testing.T) {
	quicken(t)
	hold, reached := make(chan struct{}), make(chan struct{})
	r := newRig(t, `make 4; exec sleep 60`, Config{OnEnd: func(*Session, string) { close(reached); <-hold }})
	s := r.session()
	go r.m.Stop(s.ID)
	<-reached
	o := NewSessionOpts{ID: s.ID, Src: r.source("film.mkv"), Info: film(), Decision: media.Decision{Method: media.MethodTranscode, AudioIndex: -1}}
	if _, err := r.m.Create(o); err == nil {
		t.Fatal("restored over a session being closed")
	}
	close(hold)
	if err := r.m.Settle(t.Context(), s.ID); err != nil {
		t.Fatal(err)
	}
	r.m.cfg.OnEnd = nil
	if _, err := r.m.Create(o); err != nil {
		t.Fatal(err)
	}
	r.m.Close()
	o.ID = ""
	if _, err := r.m.Create(o); !errors.Is(err, ErrClosing) {
		t.Fatal(err)
	}
}

// Several requests for one session hold one place in the queue between them.
func TestOneSessionQueuesOnce(t *testing.T) {
	quicken(t)
	slotWait = 5 * time.Second
	r := newRig(t, `make 6; exec sleep 60`, Config{Limits: func() Limits { return Limits{MaxTranscodes: 1} }})
	a, b := r.session(), r.session()
	want(t, a, 0)
	codes := make(chan int, 4)
	for i := range 4 {
		go func() { c, _ := fetch(b, strconv.Itoa(i)+".m4s"); codes <- c }()
	}
	time.Sleep(200 * time.Millisecond)
	r.m.slots.mu.Lock()
	n := len(r.m.slots.queue)
	r.m.slots.mu.Unlock()
	if n != 1 {
		t.Errorf("%d places in the queue", n)
	}
	r.m.Stop(a.ID)
	for range 4 {
		if c := <-codes; c != 200 {
			t.Errorf("status %d", c)
		}
	}
	if u := r.m.Slots(); u.Running != 1 {
		t.Errorf("%+v", u)
	}
}
