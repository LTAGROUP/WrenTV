package stream

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/LTAGROUP/wrentv/internal/media"
	"github.com/LTAGROUP/wrentv/internal/ops"
	"github.com/LTAGROUP/wrentv/internal/safe"
)

type Config struct {
	FFmpeg     string
	FFprobe    string
	ScratchDir string
	// SubtitleDir caches text subtitles converted to WebVTT, across sessions.
	SubtitleDir string
	HW          HW

	// Limits gives the owner's transcode settings, read live. Nil or zero
	// fields mean the defaults.
	Limits func() Limits
	// Detect probes for the hardware encoder again, for ReDetect. Nil probes
	// with automatic selection.
	Detect func() HW
	// Ops records encoder trouble and recoveries. May be nil.
	Ops *ops.Log
	// OnEnd is told when a session is over, and why: EndStopped, EndIdle,
	// EndReplaced or EndShutdown.
	OnEnd func(s *Session, why string)
	// OnSourceFailed is called when video can't be made because the source
	// can't be read, at most once at a time per session. True means the source
	// was swapped or repaired, so try again. It must not be slow to say no.
	OnSourceFailed func(s *Session, err error) bool
}

// Limits are the owner's settings for transcoding.
type Limits struct {
	MaxTranscodes int // 1080p encodes at once; 0 works it out from the hardware
	AheadSec      int // how far ahead of the viewer an encode runs
	KeepBehindSec int // how much watched video stays on disk
}

const (
	defaultAhead      = 120
	defaultKeepBehind = 180
)

// Why a session ended.
const (
	EndStopped  = "stopped"
	EndIdle     = "idle"
	EndReplaced = "replaced"
	EndShutdown = "shutdown"
)

// How long a session may go without a request before it is closed.
var (
	// TranscodeIdleLimit is for transcodes, which cost the most to keep.
	TranscodeIdleLimit = 30 * time.Minute
	// SessionIdleLimit is for the rest: paused players stop fetching, so they
	// are kept long enough to resume.
	SessionIdleLimit = 4 * time.Hour
)

// Manager owns live playback sessions.
type Manager struct {
	cfg Config

	mu       sync.Mutex
	sessions map[string]*Session
	ending   map[string]chan struct{} // being closed; each closes when it's done
	closed   bool
	subs     map[string]*subExtraction
	hw       HW

	slots  *slots
	gpu    gpuHealth
	ctx    context.Context
	cancel context.CancelFunc
}

func NewManager(cfg Config) *Manager {
	wipeStale(cfg.ScratchDir)
	_ = os.MkdirAll(cfg.ScratchDir, 0o755)
	m := &Manager{cfg: cfg, hw: cfg.HW, sessions: map[string]*Session{}, ending: map[string]chan struct{}{}, subs: map[string]*subExtraction{}}
	m.ctx, m.cancel = context.WithCancel(context.Background())
	m.slots = newSlots(m.capacity, m.reclaim)
	safe.Loop(m.ctx, "session cleanup", m.reap)
	return m
}

// wipeStale removes the segments of sessions from a previous run. Only
// folders named like a session go: the scratch folder is the owner's choice
// and may hold other things.
func wipeStale(dir string) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.IsDir() && sessionName.MatchString(e.Name()) {
			_ = os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}
}

var (
	sessionName = regexp.MustCompile(`^[0-9a-f]{32}$`)
	validID     = regexp.MustCompile(`^[0-9A-Za-z_-]{8,64}$`)
)

// HW is the transcoding pipeline in use.
func (m *Manager) HW() HW {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.hw
}

func (m *Manager) limits() Limits {
	var l Limits
	if m.cfg.Limits != nil {
		l = m.cfg.Limits()
	}
	if l.AheadSec <= 0 {
		l.AheadSec = defaultAhead
	}
	if l.KeepBehindSec <= 0 {
		l.KeepBehindSec = defaultKeepBehind
	}
	return l
}

// Session is one playback of one file by one client.
type Session struct {
	ID       string         `json:"id"`
	UserID   string         `json:"userId"`
	ItemID   string         `json:"itemId"`
	FileID   string         `json:"fileId"`
	Decision media.Decision `json:"decision"`
	Info     *media.Info    `json:"-"`
	Started  time.Time      `json:"started"`
	Src      Source         `json:"-"`
	// KbpsTarget for transcodes.
	KbpsTarget int `json:"-"`
	MaxWidth   int `json:"-"`

	m         *Manager
	dir       string
	keyframes []float64
	plan      []segment
	segLen    float64 // transcode segment length (a whole number of frames)
	gop       int
	ctx       context.Context
	cancel    context.CancelFunc

	// What the player was told about: playlists, the segment grid and the
	// picture size come from it, and stay so when the source is swapped.
	orig       *media.Info
	outW, outH int
	audioRate  int

	// Guards Src, Info, FileID and the fields below, which Swap changes.
	srcMu    sync.RWMutex
	encAudio int // the audio track to encode, in the current source
	swapped  bool
	swaps    int
	failing  singleflight.Group // OnSourceFailed calls

	lastAccess  atomic.Int64 // unix nanoseconds
	pausedSince atomic.Int64 // unix nanoseconds; 0 while playing
	lastAudio   atomic.Int64 // last audio segment asked for (remux)
	pinMu       sync.Mutex
	pins        map[string]int // segments being made or sent
	tending     sync.WaitGroup

	remux *remuxer
	tx    *transcoder

	// Subtitle segments read straight from the file, for windows the
	// whole-track conversion hasn't reached yet.
	subMu    sync.Mutex
	subWin   map[string][]vttCue
	subReads map[string]chan struct{} // background window reads, by the same key; each closes when done
	subRuns  map[int]*subRun          // players' way through each track's HLS segments

	// Delivery stats: bytes sent, per-second buckets for the current rate,
	// the last segment asked for, and the encode's progress for its speed.
	bytes    atomic.Int64
	rateMu   sync.Mutex
	buckets  [12]rateBucket
	lastSeg  atomic.Int64
	txSample struct {
		at  time.Time
		end float64
	}
	txSpeed float64
}

type rateBucket struct {
	sec   int64
	bytes int64
}

type segment struct {
	start, end float64
}

// maxToneMapWidth caps the output of transcodes that tone-map on the CPU.
const maxToneMapWidth = 1920

type NewSessionOpts struct {
	UserID, ItemID, FileID string
	Src                    Source
	Info                   *media.Info
	Decision               media.Decision
	Keyframes              []float64
	KbpsTarget             int
	MaxWidth               int
	// ID restores a session under the id its player still holds, after a
	// restart. Empty picks a new one.
	ID string
}

func (m *Manager) Create(o NewSessionOpts) (*Session, error) {
	id := o.ID
	if id == "" {
		id = randID()
	} else if !validID.MatchString(id) {
		return nil, errors.New("that isn't a session id")
	}
	if err := m.free(id); err != nil {
		return nil, err
	}
	dir := filepath.Join(m.cfg.ScratchDir, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	// HDR tone mapping runs on the CPU (HDRFilter, DoviFilter): about 1.6x
	// real time at 4K on a 12th-gen Core i5, which falls behind as soon as
	// anything else wants the CPU, against about 4x at 1080p. The display is
	// SDR anyway, and 20 Mbps of H.264 looks better at 1080p than at 4K.
	if v := o.Info.PrimaryVideo(); o.Decision.Method == media.MethodTranscode && v != nil && v.HDR != "" &&
		m.HW().Dovi && v.Width > maxToneMapWidth && (o.MaxWidth <= 0 || o.MaxWidth > maxToneMapWidth) {
		o.MaxWidth = maxToneMapWidth
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Session{
		ID: id, UserID: o.UserID, ItemID: o.ItemID, FileID: o.FileID, Decision: o.Decision, Info: o.Info, Src: o.Src,
		Started: time.Now(), KbpsTarget: o.KbpsTarget, MaxWidth: o.MaxWidth,
		m: m, dir: dir, keyframes: o.Keyframes, ctx: ctx, cancel: cancel,
		orig: o.Info, encAudio: o.Decision.AudioIndex, pins: map[string]int{},
	}
	s.touch()
	s.lastSeg.Store(-1)
	s.lastAudio.Store(-1)
	switch o.Decision.Method {
	case media.MethodRemux:
		if len(o.Keyframes) < 2 {
			cancel()
			return nil, errors.New("no keyframe index for remux")
		}
		s.plan = planFromKeyframes(o.Keyframes, o.Info.Duration, 6)
		s.remux = newRemuxer(s)
	case media.MethodTranscode:
		s.segLen, s.gop = gopFor(o.Info.PrimaryVideo(), 6)
		s.plan = planFixed(o.Info.Duration, s.segLen)
		if v := o.Info.PrimaryVideo(); v != nil {
			s.outW, s.outH = outputSize(v.Width, v.Height, o.MaxWidth)
		}
		s.audioRate = encodeRate(s.audioStream())
		s.tx = newTranscoder(s)
	}
	m.mu.Lock()
	if err := m.freeLocked(id); err != nil {
		m.mu.Unlock()
		cancel()
		if errors.Is(err, ErrClosing) {
			_ = os.RemoveAll(dir)
		}
		return nil, err
	}
	m.sessions[id] = s
	m.mu.Unlock()
	if s.tx != nil || s.remux != nil {
		s.tending.Add(1)
		safe.Go("session upkeep", s.tend)
	}
	slog.Info("playback session", "id", ShortID(id), "engine", o.Decision.Engine, "method", o.Decision.Method, "reasons", o.Decision.Reasons)
	return s, nil
}

func (m *Manager) Get(id string) *Session {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.sessions[id]
	if s != nil {
		s.touch()
	}
	return s
}

// ErrClosing is returned once the server has begun to stop.
var ErrClosing = errors.New("the server is stopping")

func (m *Manager) has(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sessions[id] != nil || m.ending[id] != nil
}

func (m *Manager) free(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.freeLocked(id)
}

func (m *Manager) freeLocked(id string) error {
	switch {
	case m.closed:
		return ErrClosing
	case m.sessions[id] != nil:
		return errors.New("that session is already running")
	case m.ending[id] != nil:
		return errors.New("that session is being closed")
	}
	return nil
}

// Settle waits for a session that is being closed to be gone.
func (m *Manager) Settle(ctx context.Context, id string) error {
	m.mu.Lock()
	gone := m.ending[id]
	m.mu.Unlock()
	if gone == nil {
		return nil
	}
	select {
	case <-gone:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (m *Manager) List() []*Session {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		out = append(out, s)
	}
	return out
}

// Playing counts the sessions somebody is watching: asked for something in
// the last two minutes, or paused for less than ten.
func (m *Manager) Playing() int {
	n := 0
	for _, s := range m.List() {
		paused := s.pausedSince.Load()
		if s.Idle() < 2*time.Minute || (paused != 0 && time.Since(time.Unix(0, paused)) < 10*time.Minute) {
			n++
		}
	}
	return n
}

// Stop ends a session.
func (m *Manager) Stop(id string) { m.end(id, EndStopped) }

func (m *Manager) end(id, why string) {
	m.mu.Lock()
	s := m.sessions[id]
	delete(m.sessions, id)
	if s == nil {
		m.mu.Unlock()
		return
	}
	// Its id stays taken until its files are gone, or one restored under it
	// would lose them.
	gone := make(chan struct{})
	m.ending[id] = gone
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.ending, id)
		m.mu.Unlock()
		close(gone)
	}()
	s.close()
	if m.cfg.OnEnd != nil {
		_ = safe.Call("session end", func() error { m.cfg.OnEnd(s, why); return nil })
	}
}

// Close ends every session: their ffmpeg runs stop and their scratch files
// go. Called as the server shuts down.
func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true // or a request still running could start an encode nobody ends
	m.mu.Unlock()
	m.cancel()
	for _, s := range m.List() {
		m.end(s.ID, EndShutdown)
	}
}

// StopForFile ends every session reading a file (e.g. its stream was replaced).
func (m *Manager) StopForFile(fileID string) {
	for _, s := range m.List() {
		if _, _, id := s.Current(); id == fileID {
			m.end(s.ID, EndReplaced)
		}
	}
}

func (m *Manager) reap(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		for _, s := range m.List() {
			idle := s.Idle()
			if idle > SessionIdleLimit || (s.tx != nil && idle > TranscodeIdleLimit) {
				m.end(s.ID, EndIdle)
			}
		}
	}
}

// Done closes when the session ends.
func (s *Session) Done() <-chan struct{} { return s.ctx.Done() }

// Idle is how long since the client last fetched anything.
func (s *Session) Idle() time.Duration { return time.Since(time.Unix(0, s.lastAccess.Load())) }

func (s *Session) touch() { s.lastAccess.Store(time.Now().UnixNano()) }

// SetPaused notes what the player reports, so a paused viewer still counts as
// watching for a while.
func (s *Session) SetPaused(paused bool) {
	if !paused {
		s.pausedSince.Store(0)
	} else {
		s.pausedSince.CompareAndSwap(0, time.Now().UnixNano())
	}
}

// Original is what the player was told about: the file the session started on.
func (s *Session) Original() *media.Info { return s.orig }

// Current is the source being read now. Src, Info and FileID change when a
// session is swapped to another file, so read them through this.
func (s *Session) Current() (Source, *media.Info, string) {
	s.srcMu.RLock()
	defer s.srcMu.RUnlock()
	return s.Src, s.Info, s.FileID
}

func (s *Session) source() Source {
	src, _, _ := s.Current()
	return src
}

// Stats are a session's running totals.
type Stats struct {
	Bytes           int64  `json:"bytes"`
	LastRequest     int64  `json:"lastRequest"` // unix seconds
	EncoderRestarts int    `json:"encoderRestarts"`
	SourceSwaps     int    `json:"sourceSwaps"`
	Route           string `json:"route,omitempty"` // transcodes: how frames are decoded and encoded
}

// Stats reports the session's totals so far.
func (s *Session) Stats() Stats {
	st := Stats{Bytes: s.bytes.Load(), LastRequest: s.lastAccess.Load() / int64(time.Second)}
	s.srcMu.RLock()
	st.SourceSwaps = s.swaps
	s.srcMu.RUnlock()
	if s.tx != nil {
		st.EncoderRestarts, st.Route = s.tx.stats()
	}
	return st
}

func (s *Session) close() {
	s.cancel()
	if s.tx != nil {
		s.tx.stop()
	}
	s.tending.Wait()
	if src := s.source(); src != nil {
		src.Close()
	}
	_ = os.RemoveAll(s.dir)
}

// ServeHTTP handles /stream/{sid}/{file}.
//
//	file, file.<ext>          raw bytes (direct play)
//	main.m3u8                 master playlist
//	media.m3u8, init.mp4, N.m4s           transcode (muxed)
//	v/media.m3u8, v/init.mp4, v/N.m4s     remux video
//	a/media.m3u8, a/init.mp4, a/N.m4s     remux audio
//	subs/N.vtt                text subtitle as WebVTT
//	subs/N.m3u8, subs/N/sK.vtt the same as an HLS subtitle rendition
func (s *Session) ServeHTTP(w http.ResponseWriter, r *http.Request, file string) {
	s.touch()
	// Stopping the session cuts transfers already under way, not just new
	// ones: a direct-play client holds one long range request.
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stopWatch := context.AfterFunc(s.ctx, cancel)
	defer stopWatch()
	r = r.WithContext(ctx)
	w = &countingWriter{ResponseWriter: w, s: s}
	track := ""
	if s.remux != nil {
		if t, rest, ok := strings.Cut(file, "/"); ok && (t == "v" || t == "a") {
			track, file = t, rest
		}
	}
	switch {
	case file == "file" || strings.HasPrefix(file, "file."):
		s.source().ServeHTTP(w, r)
	case file == "main.m3u8":
		s.serveMaster(w)
	case file == "media.m3u8":
		s.serveMediaPlaylist(w)
	case file == "init.mp4":
		s.serveInit(w, r, track)
	case strings.HasSuffix(file, ".m4s"):
		n, err := strconv.Atoi(strings.TrimSuffix(file, ".m4s"))
		if err != nil || n < 0 || n >= len(s.plan) {
			http.NotFound(w, r)
			return
		}
		if track == "a" {
			s.lastAudio.Store(int64(n))
		} else {
			s.lastSeg.Store(int64(n))
		}
		s.serveSegment(w, r, track, n)
	case strings.HasPrefix(file, "subs/") && strings.HasSuffix(file, ".m3u8"):
		idx, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(file, "subs/"), ".m3u8"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		s.serveSubtitlePlaylist(w, r, idx)
	case strings.HasPrefix(file, "subs/") && strings.Count(file, "/") == 2 && strings.HasSuffix(file, ".vtt"):
		a, b, _ := strings.Cut(strings.TrimSuffix(strings.TrimPrefix(file, "subs/"), ".vtt"), "/")
		idx, err1 := strconv.Atoi(a)
		// Players that opened their playlist before segments got shorter
		// ask without the s.
		length := subSegLen
		if k, short := strings.CutPrefix(b, "s"); short {
			b, length = k, hlsSubLen
		}
		n, err2 := strconv.Atoi(b)
		if err1 != nil || err2 != nil {
			http.NotFound(w, r)
			return
		}
		s.serveSubtitleSegment(w, r, idx, n, length)
	case strings.HasPrefix(file, "subs/") && strings.HasSuffix(file, ".vtt"):
		idx, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(file, "subs/"), ".vtt"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		s.serveSubtitle(w, r, idx)
	default:
		http.NotFound(w, r)
	}
}

func (s *Session) serveInit(w http.ResponseWriter, r *http.Request, track string) {
	var path string
	var err error
	switch {
	case s.remux != nil && track != "":
		path, err = s.remux.init(r.Context(), track)
	case s.tx != nil:
		path, err = s.tx.init(r.Context())
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		// A stopped session kills its ffmpeg runs; that isn't a failure.
		if s.ctx.Err() == nil {
			slog.Warn("init segment failed", "session", ShortID(s.ID), "err", err)
		}
		httpError(w, err)
		return
	}
	w.Header().Set("Content-Type", "video/mp4")
	http.ServeFile(w, r, path)
}

func (s *Session) serveSegment(w http.ResponseWriter, r *http.Request, track string, n int) {
	// Held from before it is made until it is sent, so pruning leaves it be.
	defer s.pin(s.segmentPath(track, n))()
	var path string
	var err error
	switch {
	case s.remux != nil && track != "":
		path, err = s.remux.segment(r.Context(), track, n)
	case s.tx != nil:
		path, err = s.tx.segment(r.Context(), n)
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		if r.Context().Err() == nil {
			if s.ctx.Err() == nil { // a stopped session kills its ffmpeg runs
				slog.Warn("segment failed", "session", ShortID(s.ID), "track", track, "n", n, "err", err)
			}
			httpError(w, err)
		}
		return
	}
	w.Header().Set("Content-Type", "video/iso.segment")
	http.ServeFile(w, r, path)
}

var errStopped = errors.New("playback stopped")

// httpError answers a failed request without repeating ffmpeg's output, which
// can hold a source's address and key.
func httpError(w http.ResponseWriter, err error) {
	code := http.StatusInternalServerError
	if errors.Is(err, ErrTranscodeBusy) {
		code = http.StatusServiceUnavailable
		w.Header().Set("Retry-After", "5")
	}
	http.Error(w, scrub(err.Error()), code)
}

// countingWriter tallies what a session sends and refuses to write once the
// session has been stopped, which ends the response.
type countingWriter struct {
	http.ResponseWriter
	s *Session
}

func (c *countingWriter) Write(b []byte) (int, error) {
	if c.s.ctx.Err() != nil {
		return 0, errStopped
	}
	n, err := c.ResponseWriter.Write(b)
	c.s.addBytes(int64(n))
	c.s.touch() // one long request (direct play) is still somebody watching
	return n, err
}

func (c *countingWriter) Unwrap() http.ResponseWriter { return c.ResponseWriter }

func (s *Session) addBytes(n int64) {
	s.bytes.Add(n)
	now := time.Now().Unix()
	s.rateMu.Lock()
	b := &s.buckets[now%int64(len(s.buckets))]
	if b.sec != now {
		b.sec, b.bytes = now, 0
	}
	b.bytes += n
	s.rateMu.Unlock()
}

// Delivery is how a session is being sent right now.
type Delivery struct {
	Bytes int64 `json:"bytes"`
	// Kbps is the send rate over the last ten seconds.
	Kbps int `json:"kbps"`
	// For transcodes: how far the encode is ahead of the player, its speed
	// (2 = twice real time) and whether it has reached the end.
	BufferSeconds float64 `json:"bufferSeconds,omitempty"`
	Speed         float64 `json:"speed,omitempty"`
	Encoding      bool    `json:"encoding,omitempty"`
	EncodeDone    bool    `json:"encodeDone,omitempty"`
	// Output is what a transcode produces.
	OutWidth    int    `json:"outWidth,omitempty"`
	OutHeight   int    `json:"outHeight,omitempty"`
	OutKbps     int    `json:"outKbps,omitempty"`
	OutCodec    string `json:"outCodec,omitempty"`
	HWKind      string `json:"hw,omitempty"`
	HWDecode    bool   `json:"hwDecode,omitempty"`
	Tonemap     bool   `json:"tonemap,omitempty"`
	IdleSeconds int    `json:"idleSeconds"`
	// Throttled is set while the encoder waits for the player to catch up.
	Throttled bool `json:"throttled,omitempty"`
}

// Delivery reports the session's send rate and, for a transcode, its encode.
func (s *Session) Delivery() Delivery {
	now := time.Now().Unix()
	var sum int64
	s.rateMu.Lock()
	for _, b := range s.buckets {
		// The current second is still filling; average the ten before it.
		if b.sec < now && b.sec >= now-10 {
			sum += b.bytes
		}
	}
	s.rateMu.Unlock()
	d := Delivery{Bytes: s.bytes.Load(), Kbps: int(sum * 8 / 10 / 1000), IdleSeconds: int(s.Idle().Seconds())}
	if s.tx == nil {
		return d
	}
	enc := s.tx.snapshot()
	d.OutKbps, d.OutCodec, d.HWKind, d.HWDecode = s.KbpsTarget, "h264", enc.kind, enc.hwDecode
	_, info, _ := s.Current()
	if v := info.PrimaryVideo(); v != nil {
		d.OutWidth, d.OutHeight = s.outW, s.outH
		d.Tonemap = v.HDR != ""
	}
	hi := enc.hi
	d.Encoding, d.Throttled = enc.running, enc.paused
	if hi < 0 || hi >= len(s.plan) {
		return d
	}
	end := s.plan[hi].end
	d.EncodeDone = hi == len(s.plan)-1
	if seg := int(s.lastSeg.Load()); seg >= 0 && seg < len(s.plan) {
		d.BufferSeconds = max(0, end-s.plan[seg].start)
	}
	s.rateMu.Lock()
	t := time.Now()
	if prev := s.txSample; !prev.at.IsZero() && t.Sub(prev.at) >= 2*time.Second {
		if dt := t.Sub(prev.at).Seconds(); end >= prev.end {
			s.txSpeed = (end - prev.end) / dt
		}
		s.txSample.at, s.txSample.end = t, end
	} else if prev.at.IsZero() {
		s.txSample.at, s.txSample.end = t, end
	}
	if d.Encoding {
		d.Speed = s.txSpeed
	}
	s.rateMu.Unlock()
	return d
}

func randID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// planFromKeyframes groups keyframes into segments of at least target seconds.
func planFromKeyframes(kf []float64, duration, target float64) []segment {
	var plan []segment
	start := kf[0]
	if start < 0.5 {
		start = 0
	}
	for i, t := range kf[1:] {
		// Reads aim a little past a keyframe (seekNudge). With another one
		// inside that margin (a scene cut a frame or two later) they'd land
		// on it instead, and the segment could never be made.
		if next := i + 2; next < len(kf) && kf[next]-t <= seekNudge+0.01 {
			continue
		}
		if t-start >= target && (duration == 0 || duration-t > 1) {
			plan = append(plan, segment{start, t})
			start = t
		}
	}
	end := duration
	if end <= start {
		end = start + target
	}
	plan = append(plan, segment{start, end})
	return plan
}

// gopFor returns a segment length close to target that is a whole number of
// frames, and that frame count. Encoding with a fixed GOP of that size puts
// keyframes exactly on segment boundaries with any encoder or ffmpeg version
// (force_key_frames expressions evaluate t differently across versions).
// gop is 0 when the frame rate is unknown.
func gopFor(v *media.Stream, target float64) (segLen float64, gop int) {
	if v == nil || v.FrameRate <= 0 || v.FrameRate > 240 {
		return target, 0
	}
	gop = int(math.Round(target * v.FrameRate))
	return float64(gop) / v.FrameRate, gop
}

func planFixed(duration, target float64) []segment {
	var plan []segment
	for t := 0.0; t < duration; t += target {
		end := min(t+target, duration)
		// Fold a short tail into the previous segment (an encoder may never
		// produce a fraction-of-a-second segment).
		if len(plan) > 0 && end-t < 1 {
			plan[len(plan)-1].end = end
			break
		}
		plan = append(plan, segment{t, end})
	}
	if len(plan) == 0 {
		plan = append(plan, segment{0, target})
	}
	return plan
}

// ShortID is enough of a session's id to follow it in the log. The whole id
// plays the stream, so it isn't written down.
func ShortID(id string) string { return id[:min(len(id), 8)] }
