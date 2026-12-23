package streaming

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/ops"
)

// A debrid or addon response that breaks or stops partway is asked for again
// from the exact byte it got to, so whoever is reading sees one body.

const (
	// defaultStall is how long a response may go without a byte.
	defaultStall = 20 * time.Second
	// defaultResumeDelay is the wait before the first retry; it doubles
	// each time.
	defaultResumeDelay = 500 * time.Millisecond
	// resumeTries is how many times running a response is reconnected
	// without getting a byte further.
	resumeTries = 5
	// switchAfter is how many failures make another debrid account worth
	// trying.
	switchAfter = 2
)

// cdnError is the CDN answering with an error status.
type cdnError struct {
	code   int
	status string
}

func (e cdnError) Error() string { return "debrid CDN: " + e.status }

// transient reports whether an error is the kind that passes by itself: a
// timeout, being asked to slow down, or a login or source set aside.
func transient(err error) bool {
	var ne net.Error
	var cdn cdnError
	var cd *CooldownError
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded), errors.Is(err, ErrRateLimited),
		errors.Is(err, errSourceDown), errors.Is(err, errKeyRejected), errors.As(err, &cd):
		return true
	case errors.As(err, &cdn):
		return cdn.code == http.StatusTooManyRequests
	case errors.As(err, &ne):
		return ne.Timeout()
	}
	return false
}

// contentRange reads "bytes a-b/total".
func contentRange(h string) (start, end, total int64, ok bool) {
	spec, found := strings.CutPrefix(h, "bytes ")
	if !found {
		return 0, 0, 0, false
	}
	span, size, found := strings.Cut(spec, "/")
	a, b, found2 := strings.Cut(span, "-")
	if !found || !found2 {
		return 0, 0, 0, false
	}
	start, e1 := strconv.ParseInt(a, 10, 64)
	end, e2 := strconv.ParseInt(b, 10, 64)
	total, e3 := strconv.ParseInt(size, 10, 64)
	return start, end, total, e1 == nil && e2 == nil && e3 == nil
}

// openResuming is open with a body that picks itself up when it breaks.
func (s *debridSource) openResuming(ctx context.Context, method, rng string) (*http.Response, error) {
	// The request is cancelled on its own when its body stalls.
	rctx, cancel := context.WithCancel(ctx)
	resp, err := s.open(rctx, method, rng)
	if err != nil {
		cancel()
		return nil, err
	}
	r := &resumeBody{src: s, ctx: ctx, body: resp.Body, cancel: cancel}
	switch {
	case method == http.MethodHead:
		resp.Body = r
		return resp, nil
	case resp.StatusCode == http.StatusPartialContent:
		var ok bool
		if r.pos, r.end, r.total, ok = contentRange(resp.Header.Get("Content-Range")); !ok {
			r.end = -1
		}
	case resp.StatusCode == http.StatusOK && resp.ContentLength > 0:
		r.end, r.total = resp.ContentLength-1, resp.ContentLength
	default:
		r.end = -1 // nothing to resume against
	}
	resp.Body = r
	return resp, nil
}

// resumeBody reads bytes pos..end of a file of total bytes.
type resumeBody struct {
	src      *debridSource
	ctx      context.Context
	body     io.ReadCloser // nil between connections
	cancel   context.CancelFunc
	pos, end int64
	total    int64
	failed   int // failures since the last byte
	switched bool
	broke    bool
	noted    bool
}

func (r *resumeBody) Close() error {
	var err error
	if r.body != nil {
		err = r.body.Close()
		r.body = nil
	}
	if r.cancel != nil {
		r.cancel()
	}
	return err
}

func (r *resumeBody) Read(p []byte) (int, error) {
	if r.end < 0 {
		return r.body.Read(p)
	}
	for {
		if r.pos > r.end {
			return 0, io.EOF
		}
		var err error
		if r.body == nil {
			err = r.reconnect()
		}
		if err == nil {
			var n int
			n, err = r.read(p[:min(int64(len(p)), r.end-r.pos+1)])
			if n > 0 {
				r.pos += int64(n)
				r.failed = 0
				r.recovered()
				return n, nil // an error with it is met again next time
			}
			if err == nil {
				continue
			}
		}
		if r.ctx.Err() != nil {
			return 0, r.ctx.Err()
		}
		if errors.Is(err, ErrUnavailable) {
			return 0, err // another file came back and the stream was dropped
		}
		r.Close()
		r.failed++
		r.broke = true
		if r.failed > resumeTries {
			return 0, fmt.Errorf("the stream broke %d times at byte %d: %w", r.failed, r.pos, redactURL(err))
		}
		slog.Info("debrid stream broke, resuming", "stream", r.src.streamID, "at", r.pos, "try", r.failed, "err", redactURL(err))
		if r.failed >= switchAfter && !r.switched {
			r.switched = r.src.moveProvider(r.ctx, r.total)
		}
		select {
		case <-r.ctx.Done():
			return 0, r.ctx.Err()
		case <-time.After(cmp.Or(r.src.svc.resumeDelay, defaultResumeDelay) << (r.failed - 1)):
		}
	}
}

// read is one read that gives up when nothing arrives for stallAfter.
func (r *resumeBody) read(p []byte) (int, error) {
	after := r.stallAfter()
	stall := time.AfterFunc(after, r.cancel)
	n, err := r.body.Read(p)
	if !stall.Stop() && r.ctx.Err() == nil && err != nil {
		err = fmt.Errorf("nothing arrived for %s: %w", after, err)
	}
	if err == io.EOF && r.pos+int64(n) <= r.end {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}

func (r *resumeBody) stallAfter() time.Duration { return cmp.Or(r.src.svc.stallAfter, defaultStall) }

// reconnect asks for the rest of the file, checking it's the same file.
func (r *resumeBody) reconnect() error {
	ctx, cancel := context.WithCancel(r.ctx)
	stall := time.AfterFunc(r.stallAfter(), cancel)
	resp, err := r.src.open(ctx, http.MethodGet, fmt.Sprintf("bytes=%d-%d", r.pos, r.end))
	stall.Stop()
	if err != nil {
		cancel()
		return err
	}
	start, _, total, ok := contentRange(resp.Header.Get("Content-Range"))
	if resp.StatusCode != http.StatusPartialContent || !ok || start != r.pos || total != r.total {
		resp.Body.Close()
		cancel()
		return cdnError{resp.StatusCode, "didn't resume where it stopped (" + resp.Status + ")"}
	}
	r.body, r.cancel = resp.Body, cancel
	return nil
}

// recovered notes, once, that a break was got over.
func (r *resumeBody) recovered() {
	if !r.broke || r.noted {
		return
	}
	r.noted = true
	r.src.svc.Ops.Record(ops.Event{Level: ops.Info, Area: ops.Playback, Kind: ops.PlayRecovered, Key: r.src.streamID, ItemID: r.src.itemID,
		Message: "A stream broke partway and carried on where it stopped."})
}

// moveProvider points the source at the same file on another debrid account
// and remembers the node that failed.
func (s *debridSource) moveProvider(ctx context.Context, total int64) bool {
	st, err := s.svc.DB.GetStream(ctx, s.streamID)
	if err != nil {
		return false
	}
	old := s.link()
	u, ok := s.svc.switchProvider(ctx, st, total)
	if !ok {
		return false
	}
	s.svc.noteBrokenCDN(old)
	s.mu.Lock()
	s.url = u
	s.mu.Unlock()
	return true
}

// switchProvider finds the same torrent file, at the same size, cached on
// another debrid account, and returns its link. size 0 takes the stored one.
func (s *Service) switchProvider(ctx context.Context, st *db.Stream, size int64) (string, bool) {
	if st.InfoHash == "" || st.Link != "" || st.Kind == "usenet" {
		return "", false
	}
	if size <= 0 {
		size = st.Size
	}
	season, episode := 0, 0
	if it, err := s.DB.GetItem(ctx, st.ItemID); err == nil && it.Kind == "episode" {
		season, episode = it.SeasonNumber, it.EpisodeNumber
	}
	magnet := Release{InfoHash: st.InfoHash}.Magnet()
	for _, p := range s.Providers() {
		if p.Name() == st.Provider {
			continue
		}
		if cached, ok, err := p.Check(ctx, []string{st.InfoHash}); err != nil || ok && !cached[st.InfoHash] {
			continue
		}
		tor, err := p.Add(ctx, st.InfoHash, magnet)
		if err != nil {
			continue
		}
		f, ok := PickFile(tor.Files, st.FileName, season, episode)
		if !ok || f.Size != size {
			continue
		}
		u, err := p.Link(ctx, tor.Ref, f.ID)
		if err != nil || s.cdnBroken(u) {
			continue
		}
		_ = s.DB.SetStreamProvider(ctx, st.ID, p.Name(), tor.Ref, f.ID)
		s.mu.Lock()
		s.links[st.ID] = cachedLink{url: u, at: time.Now(), provider: p.Name()}
		s.mu.Unlock()
		s.Ops.Record(ops.Event{Level: ops.Info, Area: ops.Playback, Kind: ops.StreamSwitched, Key: st.ID, ItemID: st.ItemID,
			Message: "A stream moved from " + st.Provider + " to " + p.Name() + ": the same file, from another account."})
		st.Provider = p.Name()
		return u, true
	}
	return "", false
}

// streamSource is the source id a stream's bytes are counted under.
func (s *Service) streamSource(ctx context.Context, streamID string) string {
	st, err := s.DB.GetStream(ctx, streamID)
	if err != nil || st.Link != "" && st.Addon != "" {
		if err == nil {
			return SourceID(KindAddon, st.Addon)
		}
		return ""
	}
	if st.Provider == "" {
		return ""
	}
	return SourceID(KindDebrid, st.Provider)
}

// brokenCDNFor is how long a node that failed is passed over.
const brokenCDNFor = 6 * time.Hour

func cdnHostKey(link string) string {
	u, err := url.Parse(link)
	if err != nil || u.Host == "" {
		return ""
	}
	return "cdnhost:" + strings.ToLower(u.Host)
}

func (s *Service) noteBrokenCDN(link string) {
	if k := cdnHostKey(link); k != "" {
		u, _ := url.Parse(link)
		s.bad.add(db.BadRelease{Key: k, Kind: "torrent", Name: u.Hostname(), Class: badCDN, Reason: "this CDN node broke off"}, brokenCDNFor)
	}
}

func (s *Service) cdnBroken(link string) bool {
	k := cdnHostKey(link)
	if k == "" {
		return false
	}
	_, ok := s.bad.get(k)
	return ok
}
