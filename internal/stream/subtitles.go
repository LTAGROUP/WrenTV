package stream

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/LTAGROUP/wrentv/internal/media"
	"github.com/LTAGROUP/wrentv/internal/proc"
	"github.com/LTAGROUP/wrentv/internal/safe"
)

// ---------- subtitles ----------
//
// Subtitles inside a file are spread through it, so converting one to WebVTT
// means reading the whole file: minutes for a large file on a network mount.
// The conversion runs once per file and track into a cache shared by every
// session. Most players load a subtitle file once, so a request waits for
// the whole track, with the cues sent as they're converted. Players that
// fetch again (the web player) ask with ?partial=1 and get whatever has been
// converted so far; the X-Subtitle-Complete header says whether that's all.
// Those that also say where they are (&at=seconds) get the lines around there
// first, read by seeking, so the conversion itself can stay out of
// playback's way: at full speed it takes the whole connection.

type subExtraction struct {
	done chan struct{}
	err  string
}

func (s *Session) serveSubtitle(w http.ResponseWriter, r *http.Request, typeIdx int) {
	var sub *media.Stream
	for i := range s.orig.Subtitles {
		if s.orig.Subtitles[i].TypeIdx == typeIdx {
			sub = &s.orig.Subtitles[i]
		}
	}
	if sub == nil || !sub.TextBased {
		http.Error(w, "subtitle not available as text", http.StatusNotFound)
		return
	}
	cache := s.subtitleCache(typeIdx)
	complete := true
	if _, err := os.Stat(cache); err != nil {
		complete = false
		at, placed := viewerAt(r)
		x := s.m.extractSubtitle(s, cache, typeIdx, placed)
		// Short tracks and cached-on-disk files finish quickly; wait a moment
		// so most requests get the whole track in one go.
		select {
		case <-x.done:
		case <-time.After(3 * time.Second):
		case <-r.Context().Done():
			return
		}
		select {
		case <-x.done:
			if x.err != "" {
				http.Error(w, "subtitle extraction failed: "+x.err, http.StatusInternalServerError)
				return
			}
			complete = true
		default:
			if r.URL.Query().Get("partial") != "1" {
				streamSubtitle(w, r, cache+".part", x)
				return
			}
			if placed {
				s.servePlacedSubtitle(w, r, typeIdx, cache+".part", at)
				return
			}
		}
	}
	name := cache
	if !complete {
		name = cache + ".part"
	}
	b, err := os.ReadFile(name)
	if err != nil || len(b) == 0 {
		b = []byte("WEBVTT\n\n")
	}
	w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Subtitle-Complete", fmt.Sprint(complete))
	w.Write(b)
}

// viewerAt is where a player asking for part of a track says it is.
func viewerAt(r *http.Request) (float64, bool) {
	q := r.URL.Query()
	if q.Get("partial") != "1" {
		return 0, false
	}
	at, err := strconv.ParseFloat(q.Get("at"), 64)
	return at, err == nil && at >= 0 && !math.IsInf(at, 0)
}

// servePlacedSubtitle sends what's converted so far and, when that hasn't
// reached the viewer (they resumed or skipped ahead), the lines around them.
func (s *Session) servePlacedSubtitle(w http.ResponseWriter, r *http.Request, typeIdx int, part string, at float64) {
	b, _ := os.ReadFile(part)
	cues := parseVTT(string(b), false)
	reached := 0.0
	if len(cues) > 0 {
		reached = cues[len(cues)-1].start
	}
	if at < s.orig.Duration && reached < at+subSegLen {
		select {
		case <-s.readWindows(typeIdx, int(at/subSegLen)):
		case <-time.After(5 * time.Second): // the next ask gets it
		case <-r.Context().Done():
			return
		}
	}
	type line struct {
		start int64
		text  string
	}
	seen := map[line]bool{}
	s.subMu.Lock()
	for key, win := range s.subWin {
		if !strings.HasPrefix(key, strconv.Itoa(typeIdx)+"/") {
			continue
		}
		for _, c := range win {
			// Windows overlap each other, and the conversion catches up with them.
			k := line{int64(math.Round(c.start * 1000)), c.text}
			if c.start > reached && !seen[k] {
				seen[k] = true
				cues = append(cues, c)
			}
		}
	}
	s.subMu.Unlock()
	sort.SliceStable(cues, func(i, j int) bool { return cues[i].start < cues[j].start })
	var out strings.Builder
	out.WriteString("WEBVTT\n\n")
	for _, c := range cues {
		fmt.Fprintf(&out, "%s --> %s\n%s\n\n", vttTime(c.start), vttTime(c.end), c.text)
	}
	w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Subtitle-Complete", "false")
	io.WriteString(w, out.String())
}

// readWindows reads window n of a track and then the one after it. The
// channel closes once n is done.
func (s *Session) readWindows(typeIdx, n int) <-chan struct{} {
	first := s.readWindow(typeIdx, n)
	if float64(n+1)*subSegLen < s.orig.Duration {
		safe.Go("subtitle window", func() {
			<-first
			s.readWindow(typeIdx, n+1)
		})
	}
	return first
}

// readWindow reads one window in the background, once: a window that
// couldn't be read is left for the conversion, since asking again every few
// seconds would load a source that's already struggling.
func (s *Session) readWindow(typeIdx, n int) <-chan struct{} {
	key := fmt.Sprintf("%d/%d", typeIdx, n)
	s.subMu.Lock()
	defer s.subMu.Unlock()
	if read, ok := s.subReads[key]; ok {
		return read
	}
	if s.subReads == nil {
		s.subReads = map[string]chan struct{}{}
	}
	done := make(chan struct{})
	s.subReads[key] = done
	safe.Go("subtitle window", func() {
		defer close(done)
		if _, err := s.windowCues(s.ctx, typeIdx, n); err != nil && s.ctx.Err() == nil {
			slog.Debug("subtitle window", "session", ShortID(s.ID), "track", typeIdx, "segment", n, "err", err)
		}
	})
	return done
}

// streamSubtitle sends a track as its conversion writes it, whole cues at a
// time, and ends when the conversion does. Blank lines (harmless between
// cues) keep the connection alive while it's between cues, so players don't
// time out the read.
func streamSubtitle(w http.ResponseWriter, r *http.Request, part string, x *subExtraction) {
	w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Subtitle-Complete", "true")
	flush := func() {
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	}
	io.WriteString(w, "WEBVTT\n\n")
	flush()
	var f *os.File
	defer func() {
		if f != nil {
			f.Close()
		}
	}()
	var pending []byte
	header := true // the file's own WEBVTT header, already sent
	buf := make([]byte, 64<<10)
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	idle := 0
	for {
		finished := isDone(x)
		if f == nil {
			// The open handle keeps reading after the finished file is renamed.
			f, _ = os.Open(part)
			if f == nil && finished {
				f, _ = os.Open(strings.TrimSuffix(part, ".part"))
			}
		}
		if f != nil {
			for {
				n, err := f.Read(buf)
				pending = append(pending, buf[:n]...)
				if n == 0 || err != nil {
					break
				}
			}
		}
		if header {
			if i := strings.Index(string(pending), "\n\n"); i >= 0 {
				pending, header = pending[i+2:], false
			}
		}
		sent := false
		if !header {
			// Whole cues only: a cue cut short would show cut short.
			end := len(pending)
			if !finished {
				end = strings.LastIndex(string(pending), "\n\n") + 2
			}
			if end > 1 {
				w.Write(pending[:end])
				pending, sent = pending[end:], true
			}
		}
		if finished {
			flush()
			return
		}
		if sent {
			idle = 0
			flush()
		} else if idle++; idle >= 4 {
			idle = 0
			io.WriteString(w, "\n")
			flush()
		}
		select {
		case <-r.Context().Done():
			return
		case <-x.done:
		case <-tick.C:
		}
	}
}

// SubtitleText starts (or joins) converting a text subtitle track and gives
// what's converted so far, whether that's the whole track, and a channel
// closed when the conversion ends.
func (s *Session) SubtitleText(typeIdx int) (text string, complete bool, done <-chan struct{}, err error) {
	cache := s.subtitleCache(typeIdx)
	if b, err := os.ReadFile(cache); err == nil {
		closed := make(chan struct{})
		close(closed)
		return string(b), true, closed, nil
	}
	x := s.m.extractSubtitle(s, cache, typeIdx, true)
	if isDone(x) {
		if x.err != "" {
			return "", false, x.done, errors.New(x.err)
		}
		b, err := os.ReadFile(cache)
		return string(b), err == nil, x.done, err
	}
	b, _ := os.ReadFile(cache + ".part")
	return string(b), false, x.done, nil
}

// extractSubtitle starts (or joins) converting one subtitle track to WebVTT.
// It runs for as long as the session that started it, reading the whole
// file. It reads at low priority (bg) unless the lines can't reach the viewer
// any other way: at full speed it starves the player beside it. Only players
// that load the track once need that, to keep up with a play resumed partway;
// the rest get the lines around the viewer from windowCues. A later caller
// joins the run as it is.
func (m *Manager) extractSubtitle(s *Session, cache string, typeIdx int, bg bool) *subExtraction {
	m.mu.Lock()
	defer m.mu.Unlock()
	if x, ok := m.subs[cache]; ok {
		select {
		case <-x.done:
			if x.err == "" {
				return x
			}
			// A failed or cancelled run: try again.
		default:
			return x
		}
	}
	x := &subExtraction{done: make(chan struct{})}
	m.subs[cache] = x
	track := s.subTrack(typeIdx)
	src := s.source()
	safe.Go("subtitle conversion", func() {
		ctx := s.ctx
		defer close(x.done)
		// Set until the run ends well, so a crash here reads as a failure.
		x.err = "subtitles couldn't be converted"
		_ = os.MkdirAll(filepath.Dir(cache), 0o755)
		part := cache + ".part"
		input := src.Input()
		if bg {
			input = BackgroundInput(src)
		}
		cmd := proc.Command(ctx, m.cfg.FFmpeg, "-nostdin", "-v", "error", "-y", "-i", input,
			"-map", fmt.Sprintf("0:s:%d", track), "-f", "webvtt", "-flush_packets", "1", part)
		var out bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &out
		if err := proc.Run(cmd, 0); err != nil {
			x.err = scrub(strings.TrimSpace(out.String()))
			if x.err == "" {
				x.err = err.Error()
			}
			return
		}
		if err := os.Rename(part, cache); err != nil {
			x.err = err.Error()
			return
		}
		x.err = ""
		m.mu.Lock()
		delete(m.subs, cache) // the file on disk answers from now on
		m.mu.Unlock()
	})
	return x
}

func safeName(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == '.' {
			return '_'
		}
		return r
	}, s)
}

// ---------- subtitles inside HLS ----------
//
// Text subtitles are also offered as HLS subtitle renditions, so players with
// their own subtitle menus (AVKit's, Safari's) list them alongside any
// captions in the video. Each segment is a stretch of the track.
//
// AVPlayer holds the video until it has the subtitles for where it is, and
// asks for one segment at a time. So a segment is answered by the time it's
// needed, with or without its lines: they're short, so that little is lost
// when the source is slow. An error is no way out, since AVPlayer asks again a
// few times and then gives up on the whole stream.
//
// AVPlayer also takes a segment with no lines as not loaded, and holds the
// video while it reads on to the next line, however far off. So each segment
// starts and ends with a cue that has nothing in it to show.

const (
	// subSegLen is the length of the windows read for players that say where
	// they are, and of the HLS segments of playlists from before hlsSubLen.
	subSegLen = 30.0
	hlsSubLen = 6.0
	subMark   = "<c></c>"
	// subFirstWait is how long the video may be held for the first segment
	// after subtitles are turned on or the viewer moves.
	subFirstWait = 1500 * time.Millisecond
	// subNextWait is the least a later segment waits.
	subNextWait = time.Second
	// subLongestWait keeps players from timing out.
	subLongestWait = 15 * time.Second
	// subAheadLen is how much of a track is read at a time ahead of the viewer.
	subAheadLen = 60.0
)

// subRun is a player reading one track's segments in order.
type subRun struct {
	length   float64
	last     int
	runway   float64   // where the first segment ended
	answered time.Time // when it was
	read     *cueRead  // the stretch being read for it
}

// subtitleRenditions writes EXT-X-MEDIA lines for the text subtitles and
// reports whether there were any. None are on by default: clients pick.
func (s *Session) subtitleRenditions(b *strings.Builder) bool {
	any := false
	for _, st := range s.orig.Subtitles {
		if !st.TextBased {
			continue
		}
		name := subtitleName(st)
		lang := ""
		if l := st.Language; l != "" && l != "und" {
			lang = fmt.Sprintf(",LANGUAGE=%q", l)
		}
		forced := ""
		if st.Forced {
			forced = ",FORCED=YES"
		}
		fmt.Fprintf(b, "#EXT-X-MEDIA:TYPE=SUBTITLES,GROUP-ID=\"subs\",NAME=%q%s,DEFAULT=NO,AUTOSELECT=NO%s,URI=\"subs/%d.m3u8\"\n",
			name, lang, forced, st.TypeIdx)
		any = true
	}
	return any
}

// subtitleName is unique per track, so clients can find a track by name.
func subtitleName(st media.Stream) string {
	name := st.Title
	if name == "" {
		name = strings.ToUpper(st.Language)
	}
	if name == "" || name == "UND" {
		name = "Subtitles"
	}
	return fmt.Sprintf("%s (%d)", name, st.TypeIdx+1)
}

func (s *Session) textSubtitle(typeIdx int) *media.Stream {
	for i := range s.orig.Subtitles {
		if st := &s.orig.Subtitles[i]; st.TypeIdx == typeIdx && st.TextBased {
			return st
		}
	}
	return nil
}

func (s *Session) serveSubtitlePlaylist(w http.ResponseWriter, r *http.Request, typeIdx int) {
	if s.textSubtitle(typeIdx) == nil {
		http.NotFound(w, r)
		return
	}
	var b strings.Builder
	fmt.Fprintf(&b, "#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-TARGETDURATION:%d\n#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-PLAYLIST-TYPE:VOD\n", int(hlsSubLen))
	for n, at := 0, 0.0; at < s.orig.Duration; n, at = n+1, at+hlsSubLen {
		fmt.Fprintf(&b, "#EXTINF:%.3f,\n%d/s%d.vtt\n", math.Min(hlsSubLen, s.orig.Duration-at), typeIdx, n)
	}
	b.WriteString("#EXT-X-ENDLIST\n")
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", "no-cache")
	io.WriteString(w, b.String())
}

// serveSubtitleSegment answers segment n of a track cut every length seconds.
func (s *Session) serveSubtitleSegment(w http.ResponseWriter, r *http.Request, typeIdx, n int, length float64) {
	if s.textSubtitle(typeIdx) == nil || n < 0 {
		http.NotFound(w, r)
		return
	}
	cues, ok := s.segmentCues(r.Context(), typeIdx, n, length)
	if !ok {
		return
	}
	start := float64(n) * length
	end := math.Min(start+length, math.Max(s.orig.Duration, start+1))
	var b strings.Builder
	// Media timestamps start at tsOffset (90 kHz clock); cue times count from 0.
	fmt.Fprintf(&b, "WEBVTT\nX-TIMESTAMP-MAP=MPEGTS:%d,LOCAL:00:00:00.000\n\n", int64(tsOffset*90000))
	mark := func(at float64) { fmt.Fprintf(&b, "%s --> %s\n%s\n\n", vttTime(at), vttTime(at+0.001), subMark) }
	mark(start)
	for _, c := range cues {
		fmt.Fprintf(&b, "%s --> %s\n%s\n\n", vttTime(c.start), vttTime(c.end), c.text)
	}
	mark(end - 0.001)
	w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
	io.WriteString(w, b.String())
}

// startSegment notes that a player asks for segment n, and says how long the
// answer can wait. The viewer can't be further than the end of the first
// segment answered plus the time since, or twice that at double speed.
func (s *Session) startSegment(typeIdx, n int, length float64) (run *subRun, deadline time.Time, urgent bool) {
	s.subMu.Lock()
	defer s.subMu.Unlock()
	now := time.Now()
	run = s.subRuns[typeIdx]
	if run == nil || run.length != length || n < run.last || n > run.last+1 {
		if run != nil && run.read != nil {
			// The viewer moved: what was being read for where they were
			// would only slow this down.
			run.read.cancel()
		}
		run = &subRun{length: length, runway: float64(n+1) * length}
		if s.subRuns == nil {
			s.subRuns = map[int]*subRun{}
		}
		s.subRuns[typeIdx] = run
	}
	run.last = n
	if run.answered.IsZero() {
		return run, now.Add(subFirstWait), true
	}
	deadline = run.answered.Add(time.Duration((float64(n)*length - run.runway) / 2 * float64(time.Second)))
	if least := now.Add(subNextWait); deadline.Before(least) {
		return run, least, true
	}
	if most := now.Add(subLongestWait); deadline.After(most) {
		deadline = most
	}
	return run, deadline, false
}

// segmentCues gives segment n's lines, or none if they can't be read in
// time. ok is false when the player has gone.
func (s *Session) segmentCues(ctx context.Context, typeIdx, n int, length float64) (cues []vttCue, ok bool) {
	run, deadline, urgent := s.startSegment(typeIdx, n, length)
	defer func() {
		s.subMu.Lock()
		if run.answered.IsZero() {
			run.answered = time.Now()
		}
		s.subMu.Unlock()
	}()
	start, end := float64(n)*length, float64(n+1)*length
	within := func(all []vttCue) (in []vttCue) {
		for _, c := range all {
			if c.end > start && c.start < end {
				in = append(in, c)
			}
		}
		return in
	}
	readAt := time.Now()
	if !urgent {
		readAt = readAt.Add(time.Second) // the conversion may get there first
	}
	for {
		converted, reached := s.convertedCues(typeIdx)
		if reached >= end {
			return within(converted), true
		}
		s.subMu.Lock()
		read := run.read
		if (read == nil || start < read.from || end > read.to) && !time.Now().Before(readAt) {
			if read != nil {
				read.cancel()
			}
			read = s.readAhead(typeIdx, start, math.Max(subAheadLen, length))
			run.read = read
		}
		s.subMu.Unlock()
		so := converted
		if read != nil && start >= read.from && end <= read.to {
			ahead, ok := read.upTo(end)
			if ok {
				return within(ahead), true
			}
			so = ahead
		}
		if !time.Now().Before(deadline) {
			slog.Debug("subtitle segment sent before its lines were read", "session", ShortID(s.ID), "track", typeIdx, "at", start)
			return within(so), true
		}
		select {
		case <-ctx.Done():
			return nil, false
		case <-time.After(max(min(100*time.Millisecond, time.Until(deadline)), time.Millisecond)):
		}
	}
}

// readAhead reads a stretch of a track in the background, at full priority:
// the viewer is about to be there.
func (s *Session) readAhead(typeIdx int, from, length float64) *cueRead {
	ctx, cancel := context.WithCancel(s.ctx)
	c := s.newCueRead(typeIdx, from, from+length, false)
	c.cancel = cancel
	safe.Go("subtitle read-ahead", func() {
		defer cancel()
		if err := c.run(ctx); err != nil && ctx.Err() == nil {
			slog.Debug("subtitle read-ahead", "session", ShortID(s.ID), "track", typeIdx, "from", from, "err", err)
		}
	})
	return c
}

// convertedCues starts (or joins) the whole-track conversion, and gives its
// cues so far and the time it has reached.
func (s *Session) convertedCues(typeIdx int) ([]vttCue, float64) {
	cache := s.subtitleCache(typeIdx)
	complete := true
	if _, err := os.Stat(cache); err != nil {
		x := s.m.extractSubtitle(s, cache, typeIdx, true)
		complete = isDone(x) && x.err == ""
	}
	name := cache
	if !complete {
		name += ".part"
	}
	b, _ := os.ReadFile(name)
	cues := parseVTT(string(b), complete)
	switch {
	case complete:
		return cues, math.Inf(1)
	case len(cues) > 0:
		return cues, cues[len(cues)-1].start
	}
	return nil, 0
}

// windowCues reads window n of a subtitle track at low priority.
func (s *Session) windowCues(ctx context.Context, typeIdx, n int) ([]vttCue, error) {
	key := fmt.Sprintf("%d/%d", typeIdx, n)
	s.subMu.Lock()
	cues, ok := s.subWin[key]
	s.subMu.Unlock()
	if ok {
		return cues, nil
	}
	c := s.newCueRead(typeIdx, float64(n)*subSegLen, float64(n+1)*subSegLen, true)
	if err := c.run(ctx); err != nil {
		return nil, err
	}
	cues = c.cues(true)
	s.subMu.Lock()
	if s.subWin == nil {
		s.subWin = map[string][]vttCue{}
	}
	s.subWin[key] = cues
	s.subMu.Unlock()
	return cues, nil
}

// cueRead converts a stretch of a subtitle track by seeking to it, which
// reads about that much of the file instead of all of it up to there. Its
// lines can be had while it runs.
type cueRead struct {
	from, to float64
	cancel   context.CancelFunc
	ffmpeg   string
	args     []string

	mu   sync.Mutex
	out  bytes.Buffer
	pos  float64 // how far the video beside it has been read
	done bool    // all of it is read
}

// lineLag is how long a line may take from being read to being written, and
// lineSlack how far after the video at the same time it may be in the file.
const (
	lineLag   = 200 * time.Millisecond
	lineSlack = 1.0
)

// newCueRead sets up reading from one time to another. It starts a little
// early to catch cues already on screen. bg reads at low priority; the rest
// are in a hurry, so they start less early.
func (s *Session) newCueRead(typeIdx int, from, to float64, bg bool) *cueRead {
	input, early := s.source().Input(), 5.0
	if bg {
		input, early = BackgroundInput(s.source()), 10
	}
	c := &cueRead{from: from, to: to, ffmpeg: s.m.cfg.FFmpeg}
	c.args = []string{"-nostdin", "-v", "error", "-ss", fmtTS(math.Max(0, from-early)), "-i", input,
		"-copyts", "-map", fmt.Sprintf("0:s:%d", s.subTrack(typeIdx)), "-to", fmtTS(to), "-flush_packets", "1", "-f", "webvtt", "-"}
	if s.orig.PrimaryVideo() != nil {
		// ffmpeg only notices the end at the next line past it, which in a
		// track with few lines can be the rest of the file away. The video's
		// packets say where the read has got to.
		c.args = append(c.args, "-map", "0:V:0", "-c", "copy", "-flush_packets", "1", "-f", "framecrc", "pipe:2")
	}
	return c
}

func (c *cueRead) run(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	past := false
	report := &packetTimes{at: func(t float64) {
		c.mu.Lock()
		if t > c.pos {
			c.pos = t
		}
		c.mu.Unlock()
		if !past && t >= c.to+lineSlack {
			past = true
			time.AfterFunc(lineLag, cancel)
		}
	}}
	cmd := proc.Command(ctx, c.ffmpeg, c.args...)
	cmd.Stdout, cmd.Stderr = c, report
	if err := proc.Run(cmd, 0); err != nil && !past {
		if msg := strings.TrimSpace(report.msg.String()); msg != "" {
			return fmt.Errorf("%w: %s", err, msg)
		}
		return err
	}
	c.mu.Lock()
	c.done = true
	c.mu.Unlock()
	return nil
}

func (c *cueRead) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.out.Write(p)
}

func (c *cueRead) cues(complete bool) []vttCue {
	c.mu.Lock()
	text := c.out.String()
	c.mu.Unlock()
	return parseVTT(text, complete)
}

// upTo gives the lines read so far, and whether that's every one before end.
func (c *cueRead) upTo(end float64) ([]vttCue, bool) {
	c.mu.Lock()
	done := c.done
	ready := done || c.pos >= end+lineSlack
	c.mu.Unlock()
	if ready && !done {
		time.Sleep(lineLag)
	}
	return c.cues(done), ready
}

// packetTimes reads ffmpeg's stderr where framecrc lists the video's packets,
// and keeps the rest as messages.
type packetTimes struct {
	at   func(seconds float64)
	tick float64 // seconds per unit of the packets' times
	line []byte
	msg  strings.Builder
}

func (w *packetTimes) Write(p []byte) (int, error) {
	w.line = append(w.line, p...)
	for {
		i := bytes.IndexByte(w.line, '\n')
		if i < 0 {
			return len(p), nil
		}
		w.read(string(w.line[:i]))
		w.line = w.line[i+1:]
	}
}

func (w *packetTimes) read(line string) {
	if tb, ok := strings.CutPrefix(line, "#tb 0: "); ok {
		num, den, _ := strings.Cut(tb, "/")
		a, _ := strconv.ParseFloat(num, 64)
		if b, _ := strconv.ParseFloat(den, 64); b > 0 {
			w.tick = a / b
		}
		return
	}
	if strings.HasPrefix(line, "#") {
		return
	}
	if f := strings.Split(line, ","); len(f) >= 6 && f[0] == "0" {
		if dts, err := strconv.ParseInt(strings.TrimSpace(f[1]), 10, 64); err == nil {
			w.at(float64(dts) * w.tick)
			return
		}
	}
	if w.msg.Len() < 4<<10 {
		w.msg.WriteString(line + "\n")
	}
}

func (s *Session) subtitleCache(typeIdx int) string {
	dir := s.m.cfg.SubtitleDir
	if dir == "" {
		dir = filepath.Join(s.dir, "subs")
	}
	_, info, fileID := s.Current()
	return filepath.Join(dir, fmt.Sprintf("%s-%d-%d.vtt", safeName(fileID), info.Size, s.subTrack(typeIdx)))
}

func isDone(x *subExtraction) bool {
	select {
	case <-x.done:
		return true
	default:
		return false
	}
}

type vttCue struct {
	start, end float64
	text       string
}

// parseVTT reads cues; a file still being written may end mid-cue, so its
// last block waits for the next read unless the file is complete.
func parseVTT(text string, complete bool) []vttCue {
	blocks := strings.Split(strings.ReplaceAll(text, "\r", ""), "\n\n")
	if !complete && len(blocks) > 0 {
		blocks = blocks[:len(blocks)-1]
	}
	var out []vttCue
	for _, blk := range blocks {
		lines := strings.Split(strings.Trim(blk, "\n"), "\n")
		for i, l := range lines {
			a, z, ok := strings.Cut(l, "-->")
			if !ok {
				continue
			}
			start, ok1 := parseVTTTime(a)
			end, ok2 := parseVTTTime(strings.Fields(z + " x")[0])
			body := strings.TrimSpace(strings.Join(lines[i+1:], "\n"))
			if ok1 && ok2 && body != "" && end > start {
				out = append(out, vttCue{start, end, body})
			}
			break
		}
	}
	return out
}

func parseVTTTime(s string) (float64, bool) {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, false
	}
	t := 0.0
	for _, p := range parts {
		v, err := strconv.ParseFloat(strings.Replace(p, ",", ".", 1), 64)
		if err != nil {
			return 0, false
		}
		t = t*60 + v
	}
	return t, true
}

func vttTime(t float64) string {
	ms := int64(math.Round(t * 1000))
	return fmt.Sprintf("%02d:%02d:%02d.%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}
