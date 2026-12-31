package streaming

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/LTAGROUP/wrentv/internal/redact"
)

// throttle caps throughput with one or more token buckets (bytes/second).
// nil limiters are skipped.
type throttle []*rate.Limiter

func newLimiter(mbps float64) *rate.Limiter {
	if mbps <= 0 {
		return nil
	}
	bps := mbps * 1e6 / 8
	return rate.NewLimiter(rate.Limit(bps), int(max(bps/4, 1<<20)))
}

func (t throttle) wait(ctx context.Context, n int) error {
	for _, l := range t {
		if l == nil {
			continue
		}
		for n > 0 {
			c := min(n, l.Burst())
			if err := l.WaitN(ctx, c); err != nil {
				return err
			}
			n -= c
		}
	}
	return nil
}

type throttledReader struct {
	ctx context.Context
	r   io.Reader
	t   throttle
}

func (tr *throttledReader) Read(p []byte) (int, error) {
	if len(p) > 256<<10 {
		p = p[:256<<10]
	}
	n, err := tr.r.Read(p)
	if n > 0 {
		if werr := tr.t.wait(tr.ctx, n); werr != nil {
			return n, werr
		}
	}
	return n, err
}

var upstream = &http.Client{
	// No overall timeout: playback reads stream for hours. Stalls are cut by
	// the request contexts (players disconnect) and transport timeouts.
	Transport: guarded(&http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		ResponseHeaderTimeout: 30 * time.Second,
		IdleConnTimeout:       90 * time.Second,
		MaxIdleConnsPerHost:   8,
	}),
}

// debridSource plays a stored stream through the server: every byte comes
// from the debrid CDN via this proxy, so bandwidth limits apply and the
// debrid link never reaches clients. ffmpeg reads it through a loopback URL.
type debridSource struct {
	svc      *Service
	streamID string
	token    string
	size     int64
	name     string
	itemID   string
	// source is the id usage is counted under.
	source  string
	t       throttle
	release func()
	once    sync.Once

	mu     sync.Mutex
	closed bool // no cache is joined after Close
	url    string
	// served is the size of the file upstream first sent.
	served int64
	// chunks keeps what ffmpeg reads (see chunkCache); made on first use.
	chunks *chunkCache
	stop   context.CancelFunc
}

func (s *debridSource) Input() string {
	return fmt.Sprintf("http://127.0.0.1:%d/internal/stream/%s", s.svc.HTTPPort, s.token)
}

// BackgroundInput is Input for reads all over the file, such as seek
// thumbnails: they go straight upstream instead of pushing playback's
// chunks out of the cache.
func (s *debridSource) BackgroundInput() string { return s.Input() + "?bg=1" }

func (s *debridSource) Size() int64           { return s.size }
func (s *debridSource) ReaderAt() io.ReaderAt { return s }

func (s *debridSource) Close() error {
	s.once.Do(func() {
		s.mu.Lock()
		s.closed = true
		if s.stop != nil {
			s.stop()
		}
		shared := s.chunks != nil
		s.chunks = nil
		s.mu.Unlock()
		if shared {
			s.svc.chunkPool.leave(s)
		}
		s.svc.closed(s.streamID, s.token)
		if s.release != nil {
			s.release()
		}
	})
	return nil
}

// cache is the stream's chunk cache, once upstream has said how big the
// file is (an addon's own idea of it can be a little off); nil before.
func (s *debridSource) cache() *chunkCache {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.chunks == nil && s.served > 0 && s.stop == nil && !s.closed {
		ctx, cancel := context.WithCancel(context.Background())
		s.chunks, s.stop = s.svc.chunksFor(ctx, s), cancel
	}
	return s.chunks
}

// ServeInternal serves ffmpeg's reads from the chunk cache; background
// reads, and any before upstream has answered once, are proxied as they come.
func (s *debridSource) ServeInternal(w http.ResponseWriter, r *http.Request) {
	c := s.cache()
	if r.URL.Query().Get("bg") != "" || c == nil {
		s.ServeHTTP(w, r)
		return
	}
	size := c.size
	start, end, ok := parseRange(r.Header.Get("Range"), size)
	if !ok {
		w.Header().Set("Content-Range", "bytes */"+strconv.FormatInt(size, 10))
		http.Error(w, "bad range", http.StatusRequestedRangeNotSatisfiable)
		return
	}
	w.Header().Set("Content-Type", contentType(s.name))
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Content-Length", strconv.FormatInt(end-start+1, 10))
	status := http.StatusOK
	if r.Header.Get("Range") != "" {
		status = http.StatusPartialContent
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, size))
	}
	w.WriteHeader(status)
	if r.Method == http.MethodHead {
		return
	}
	if dl := s.svc.downloading(s.streamID); dl != nil {
		n, err := dl.copyTo(r.Context(), w, start, end-start+1)
		if start += n; err != nil || start > end {
			return
		}
	}
	if err := c.writeRange(r.Context(), w, start, end); err != nil && r.Context().Err() == nil {
		slog.Warn("debrid stream failed", "stream", s.streamID, "offset", start, "err", redactURL(err))
	}
}

func (s *debridSource) link() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.url
}

// refresh asks the provider for a new link after the old one stopped working.
func (s *debridSource) refresh(ctx context.Context, old string) (string, error) {
	if purposeOf(ctx) == PurposeBackground {
		ctx = withPurpose(ctx, PurposePlay)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.url != old {
		return s.url, nil // another request already refreshed it
	}
	u, _, err := s.svc.linkFor(ctx, s.streamID, true)
	if err != nil {
		return "", err
	}
	s.url = u
	return u, nil
}

// open issues a request upstream, refreshing the link once if it expired.
func (s *debridSource) open(ctx context.Context, method, rng string) (*http.Response, error) {
	u := s.link()
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, u, nil)
		if err != nil {
			return nil, err
		}
		if rng != "" {
			req.Header.Set("Range", rng)
		}
		resp, err := upstream.Do(req)
		// TorBox's CDN answers an expired link with 400 as well.
		expired := err == nil && (resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusNotFound ||
			resp.StatusCode == http.StatusGone || resp.StatusCode == http.StatusUnauthorized)
		if err == nil && !expired && resp.StatusCode < 500 {
			if total := responseTotal(resp); total > 0 && s.otherFile(total) {
				// Not this file any more: an addon that gave up on the
				// release (StreamNZB's "stream failed" clip) sends another.
				resp.Body.Close()
				s.svc.dropStream(ctx, s.streamID, fmt.Sprintf("upstream sent a %d-byte file for a %d-byte one", total, s.size), s.token)
				return nil, ErrUnavailable
			}
			return resp, nil
		}
		if resp != nil {
			resp.Body.Close()
		}
		if attempt > 0 || ctx.Err() != nil {
			if err == nil {
				err = cdnError{resp.StatusCode, resp.Status}
			}
			return nil, err
		}
		if u, err = s.refresh(ctx, u); err != nil {
			return nil, err
		}
	}
}

// responseTotal is the size of the whole file a response is part of, or 0
// when it doesn't say.
func responseTotal(resp *http.Response) int64 {
	if cr := resp.Header.Get("Content-Range"); cr != "" {
		if _, total, ok := strings.Cut(cr, "/"); ok {
			n, _ := strconv.ParseInt(total, 10, 64)
			return n
		}
		return 0
	}
	if resp.StatusCode == http.StatusOK {
		return max(resp.ContentLength, 0)
	}
	return 0
}

// otherFile reports whether upstream sent a different file from the one it
// first served: a clip far smaller than the film, or a change of size
// partway through. Addons' own idea of the size can be a little off, so
// that alone doesn't count.
func (s *debridSource) otherFile(total int64) bool {
	if s.size >= 200<<20 && total < 50<<20 {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.served == 0 {
		s.served = total
		return false
	}
	return !sameSize(total, s.served)
}

// sameSize allows for providers that report a file's size slightly off.
func sameSize(a, b int64) bool {
	d := a - b
	return d >= -b/100 && d <= b/100
}

// redactURL drops a request error's URL down to its host: debrid links
// carry the account's download token.
func redactURL(err error) error { return redact.URL(err) }

// check reads the first byte, refreshing the link once if it fails.
func (s *debridSource) check(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	resp, err := s.open(ctx, http.MethodGet, "bytes=0-0")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent && resp.StatusCode != http.StatusOK {
		return cdnError{resp.StatusCode, resp.Status}
	}
	_, err = io.ReadFull(resp.Body, make([]byte, 1))
	return err
}

func (s *debridSource) ReadAt(p []byte, off int64) (int, error) {
	if off >= s.size {
		return 0, io.EOF
	}
	end := min(off+int64(len(p)), s.size) - 1
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	resp, err := s.openResuming(ctx, http.MethodGet, "bytes="+strconv.FormatInt(off, 10)+"-"+strconv.FormatInt(end, 10))
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent {
		return 0, fmt.Errorf("range request: %s", resp.Status)
	}
	n, err := io.ReadFull(&throttledReader{ctx: ctx, r: resp.Body, t: s.t}, p[:end-off+1])
	if err == nil && n < len(p) {
		err = io.EOF
	}
	return n, err
}

// serveDownloaded answers a request from a download of the same stream that's
// under way, and the CDN for what that doesn't have yet. false when it can't.
func (s *debridSource) serveDownloaded(w http.ResponseWriter, r *http.Request) bool {
	dl := s.svc.downloading(s.streamID)
	s.mu.Lock()
	size := s.served
	s.mu.Unlock()
	if dl == nil || size <= 0 || r.Method != http.MethodGet {
		return false
	}
	start, end, ok := parseRange(r.Header.Get("Range"), size)
	if !ok || dl.good(start) < min(end-start+1, 1<<20) {
		return false
	}
	w.Header().Set("Content-Type", contentType(s.name))
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Content-Length", strconv.FormatInt(end-start+1, 10))
	status := http.StatusOK
	if r.Header.Get("Range") != "" {
		status = http.StatusPartialContent
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, size))
	}
	w.WriteHeader(status)
	n, err := dl.copyTo(r.Context(), w, start, end-start+1)
	if start += n; err != nil || start > end {
		return true
	}
	resp, err := s.openResuming(r.Context(), http.MethodGet, fmt.Sprintf("bytes=%d-%d", start, end))
	if err != nil {
		if r.Context().Err() == nil {
			slog.Warn("debrid stream failed", "stream", s.streamID, "offset", start, "err", redactURL(err))
		}
		panic(http.ErrAbortHandler) // the length is promised already
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent {
		panic(http.ErrAbortHandler)
	}
	n, _ = io.Copy(w, &throttledReader{ctx: r.Context(), r: resp.Body, t: s.t})
	if s.source != "" {
		s.svc.health.count(s.source, PurposePlay, 0, 0, 0, n)
	}
	return true
}

// ServeHTTP proxies a (Range) request to the CDN, throttled.
func (s *debridSource) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.serveDownloaded(w, r) {
		return
	}
	resp, err := s.openResuming(r.Context(), r.Method, r.Header.Get("Range"))
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			slog.Warn("debrid stream failed", "stream", s.streamID, "range", r.Header.Get("Range"), "err", redactURL(err))
			http.Error(w, "stream unavailable", http.StatusBadGateway)
		}
		return
	}
	defer resp.Body.Close()
	for _, h := range []string{"Content-Length", "Content-Range", "Accept-Ranges", "Last-Modified", "ETag"} {
		if v := resp.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	w.Header().Set("Content-Type", contentType(s.name))
	if w.Header().Get("Accept-Ranges") == "" {
		w.Header().Set("Accept-Ranges", "bytes")
	}
	w.WriteHeader(resp.StatusCode)
	if r.Method == http.MethodHead {
		return
	}
	n, _ := io.Copy(w, &throttledReader{ctx: r.Context(), r: resp.Body, t: s.t})
	if s.source != "" {
		s.svc.health.count(s.source, PurposePlay, 0, 0, 0, n)
	}
}

func contentType(name string) string {
	switch ext := extOf(name); ext {
	case ".mp4", ".m4v":
		return "video/mp4"
	case ".mkv":
		return "video/x-matroska"
	case ".webm":
		return "video/webm"
	case ".ts", ".m2ts":
		return "video/mp2t"
	case ".avi":
		return "video/x-msvideo"
	case ".mov":
		return "video/quicktime"
	}
	return "application/octet-stream"
}

func extOf(name string) string {
	for i := len(name) - 1; i >= 0 && name[i] != '/'; i-- {
		if name[i] == '.' {
			b := []byte(name[i:])
			for j := range b {
				if b[j] >= 'A' && b[j] <= 'Z' {
					b[j] += 'a' - 'A'
				}
			}
			return string(b)
		}
	}
	return ""
}
