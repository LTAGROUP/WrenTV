package livetv

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/LTAGROUP/wrentv/internal/safe"
)

// An HLS channel is a playlist and many short files, which each player asks
// for at its own pace. Those watching the same channel share the answers, so
// the provider sees one viewer however many there are.

const (
	// How long a segment is kept for the channel's other viewers, who may be
	// a few segments behind.
	keepSegment = 30 * time.Second
	// The most memory finished segments may take, over all channels.
	keepBytes = 128 << 20
	// A file longer than this isn't a segment but most likely a stream without
	// an end. It is passed on as it comes and not kept.
	maxSegment = 32 << 20
	// A main playlist, and the address it leads to, is kept while the channel
	// is watched, and this long after.
	keepMaster  = time.Minute
	maxPlaylist = 8 << 20
	// A viewer who asked for nothing in this long isn't counted as watching.
	watchingFor = 30 * time.Second
)

// download is one file on its way from the provider, or just arrived.
// Everything is guarded by downloads.mu, except what is set before ready.
type download struct {
	key, channel string
	playlist     bool
	cancel       context.CancelFunc

	ready  chan struct{} // closed when the provider has answered, or failed to
	header http.Header
	base   *url.URL // where redirects ended up
	err    error    // why there is nothing to send

	buf     []byte
	start   int           // where buf starts in the file
	changed chan struct{} // closed, and replaced, when there's news
	done    bool
	broken  error // the file ended early
	long    bool  // over maxSegment
	master  bool
	until   time.Time // when a finished one is forgotten
	readers map[*reader]struct{}
}

type downloads struct {
	mu sync.Mutex
	m  map[string]*download
}

// reader is one viewer's place in a download.
type reader struct {
	ds  *downloads
	d   *download
	off int
}

func (d *download) newsLocked() {
	close(d.changed)
	d.changed = make(chan struct{})
}

// open joins a download, or starts it. Files that have already arrived are
// only used when somebody else is watching too, so that a lone viewer trying
// again is really trying again.
func (ds *downloads) open(x *Session, target string, playlist bool) *reader {
	others, well := x.others()
	ds.mu.Lock()
	defer ds.mu.Unlock()
	ds.sweepLocked()
	key := x.ChannelID + "\n" + x.userAgent + "\n" + target
	d := ds.m[key]
	if d == nil || (d.done && !(others && (well || !d.master))) {
		ctx, cancel := context.WithCancel(context.Background())
		d = &download{key: key, channel: x.ChannelID, playlist: playlist, cancel: cancel,
			ready: make(chan struct{}), changed: make(chan struct{}), readers: map[*reader]struct{}{}}
		if ds.m == nil {
			ds.m = map[string]*download{}
		}
		ds.m[key] = d
		svc, agent := x.svc, x.userAgent
		safe.Go("live TV download", func() { ds.run(ctx, svc, d, target, agent) })
	}
	r := &reader{ds: ds, d: d}
	d.readers[r] = struct{}{}
	return r
}

// close leaves a download; the last one out stops it.
func (r *reader) close() {
	r.ds.mu.Lock()
	defer r.ds.mu.Unlock()
	delete(r.d.readers, r)
	if len(r.d.readers) == 0 && !r.d.done {
		r.d.cancel()
		r.ds.forgetLocked(r.d)
	}
	r.d.newsLocked()
}

func (ds *downloads) forgetLocked(d *download) {
	if ds.m[d.key] == d {
		delete(ds.m, d.key)
	}
}

func (ds *downloads) sweepLocked() {
	now := time.Now()
	for _, d := range ds.m {
		if d.done && now.After(d.until) {
			ds.forgetLocked(d)
		}
	}
}

func (ds *downloads) sweep() {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	ds.sweepLocked()
}

// watched keeps a channel's main playlists while it's being watched.
func (ds *downloads) watched(channel string) {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	for _, d := range ds.m {
		if d.master && d.channel == channel {
			d.until = time.Now().Add(keepMaster)
		}
	}
}

// run fetches a file for those reading it.
func (ds *downloads) run(ctx context.Context, svc *Service, d *download, target, agent string) {
	defer d.cancel()
	answered := false
	finish := func(err error) {
		// Asked before the lock is taken: it needs the sessions' own.
		shared := svc.watchers(d.channel) > 1
		ds.mu.Lock()
		defer ds.mu.Unlock()
		if !answered {
			d.err = err
			close(d.ready)
		}
		d.done, d.broken = true, err
		d.newsLocked()
		if err != nil || d.long {
			ds.forgetLocked(d)
			return
		}
		keep := keepSegment
		switch {
		case d.playlist && bytes.Contains(d.buf, []byte("#EXT-X-STREAM-INF")):
			d.master = true
			keep = keepMaster
		case d.playlist:
			keep = playlistFresh(d.buf)
		case !shared:
			ds.forgetLocked(d)
			return
		}
		d.until = time.Now().Add(keep)
		ds.trimLocked()
		time.AfterFunc(keep+time.Millisecond, ds.sweep)
	}

	resp, err := get(ctx, target, agent)
	if err != nil {
		finish(&lost{"the channel didn't answer", netReason(err)})
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		finish(&lost{"the provider answered " + resp.Status, refusal(resp, target)})
		return
	}
	var body io.Reader = resp.Body
	if d.playlist {
		body = io.LimitReader(body, maxPlaylist)
	}
	d.header, d.base = resp.Header, resp.Request.URL
	answered = true
	close(d.ready)

	chunk := make([]byte, 64<<10)
	for {
		n, err := body.Read(chunk)
		if n > 0 && !ds.add(ctx, d, chunk[:n]) {
			finish(ctx.Err())
			return
		}
		if err == io.EOF {
			finish(nil)
			return
		}
		if err != nil {
			finish(&lost{"the channel stopped", netReason(err)})
			return
		}
	}
}

// add hands on what arrived. A file without an end waits for its readers
// instead of filling the memory.
func (ds *downloads) add(ctx context.Context, d *download, b []byte) bool {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	d.buf = append(d.buf, b...)
	d.newsLocked()
	for len(d.buf) > maxSegment {
		if !d.long {
			d.long = true
			ds.forgetLocked(d) // too late to join
		}
		slowest := d.start + len(d.buf)
		for r := range d.readers {
			slowest = min(slowest, r.off)
		}
		if n := slowest - d.start; n > 0 {
			d.buf, d.start = d.buf[n:], slowest
			continue
		}
		news := d.changed
		ds.mu.Unlock()
		select {
		case <-news:
		case <-ctx.Done():
		}
		ds.mu.Lock()
		if ctx.Err() != nil {
			return false
		}
	}
	return ctx.Err() == nil
}

// trimLocked forgets the oldest segments when they take too much memory.
func (ds *downloads) trimLocked() {
	for {
		total := 0
		var oldest *download
		for _, d := range ds.m {
			if !d.done || d.playlist {
				continue
			}
			total += len(d.buf)
			if oldest == nil || d.until.Before(oldest.until) {
				oldest = d
			}
		}
		if total <= keepBytes {
			return
		}
		ds.forgetLocked(oldest)
	}
}

// next is what arrived since the last call. io.EOF is the end of the file.
func (r *reader) next(ctx context.Context) ([]byte, error) {
	for {
		r.ds.mu.Lock()
		b, done, broken, news := r.d.buf[r.off-r.d.start:], r.d.done, r.d.broken, r.d.changed
		r.ds.mu.Unlock()
		switch {
		case len(b) > 0:
			return b, nil
		case done && broken != nil:
			return nil, broken
		case done:
			return nil, io.EOF
		}
		select {
		case <-news:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// took moves on, once n bytes have been passed to the viewer.
func (r *reader) took(n int) {
	r.ds.mu.Lock()
	defer r.ds.mu.Unlock()
	r.off += n
	if r.d.long {
		r.d.newsLocked()
	}
}

// answer waits for the provider to answer.
func (r *reader) answer(ctx context.Context) error {
	select {
	case <-r.d.ready:
		return r.d.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// all is the whole file, once it's there.
func (r *reader) all(ctx context.Context) ([]byte, error) {
	if err := r.answer(ctx); err != nil {
		return nil, err
	}
	var out []byte
	for {
		b, err := r.next(ctx)
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		out = append(out, b...)
		r.took(len(b))
	}
}

// playlistFresh is how long a channel's playlist can be handed to others.
// Players ask again after one segment's length, or half of that when nothing
// was new, so half never holds one up.
func playlistFresh(body []byte) time.Duration {
	const tag = "#EXT-X-TARGETDURATION:"
	secs := 0.0
	if _, after, ok := strings.Cut(string(body), tag); ok {
		line, _, _ := strings.Cut(after, "\n")
		secs, _ = strconv.ParseFloat(strings.TrimSpace(line), 64)
	}
	return min(max(time.Duration(secs/2*float64(time.Second)), time.Second), 3*time.Second)
}

// say is what a viewer is told about a failure.
func say(err error) string {
	var l *lost
	if errors.As(err, &l) {
		return l.say
	}
	return "the channel didn't answer"
}

// ---------- who else is watching ----------

func (x *Session) watchingHLS() bool {
	return x.Kind == "hls" && (x.open.Load() > 0 || time.Since(time.Unix(x.last.Load(), 0)) < watchingFor)
}

// well says that nothing this viewer asked for last has failed.
func (x *Session) well() bool { return x.fails.Load() == 0 && !x.segFailed.Load() }

// others says whether somebody else is watching this session's channel, and
// whether it's working for one of them.
func (x *Session) others() (any, well bool) {
	ss := &x.svc.sessions
	ss.mu.Lock()
	defer ss.mu.Unlock()
	for _, y := range ss.byID {
		if y.ID != x.ID && y.ChannelID == x.ChannelID && y.watchingHLS() {
			any = true
			well = well || y.well()
		}
	}
	return any, well
}

// watchers counts those watching an HLS channel.
func (s *Service) watchers(channelID string) (n int) {
	ss := &s.sessions
	ss.mu.Lock()
	defer ss.mu.Unlock()
	for _, x := range ss.byID {
		if x.ChannelID == channelID && x.watchingHLS() {
			n++
		}
	}
	return n
}

// sharedLink is the address an HLS channel is being watched at. An addon gives
// every viewer another one, which would be another connection.
func (s *Service) sharedLink(channelID string) (link, agent string, ok bool) {
	ss := &s.sessions
	ss.mu.Lock()
	defer ss.mu.Unlock()
	for _, x := range ss.byID {
		if x.ChannelID == channelID && x.watchingHLS() && x.well() {
			return x.upstream, x.userAgent, true
		}
	}
	return "", "", false
}
