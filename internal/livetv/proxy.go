package livetv

import (
	"bufio"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ErrBusy: every stream the provider allows is in use.
var ErrBusy = errors.New("all live TV streams are in use")

// Session is one viewer watching one channel. Its id is the credential in
// the stream URLs, like a film's.
type Session struct {
	ID        string
	UserID    string
	ChannelID string
	// Kind is "hls" or "ts".
	Kind      string
	Started   time.Time
	upstream  string
	userAgent string
	key       []byte   // signs the upstream URLs in rewritten playlists
	remux     *remuxer // a TS channel repackaged as HLS, for players that need it
	ctx       context.Context
	cancel    context.CancelFunc
	last      atomic.Int64 // Unix seconds of the last request
	open      atomic.Int32 // requests in flight
	viewer    Viewer

	svc   *Service
	cands []candidate  // where the channel's TS stream can be had
	fails atomic.Int32 // HLS playlists missed in a row
	// The last HLS segment asked for didn't come.
	segFailed atomic.Bool
}

type sessions struct {
	mu   sync.Mutex
	byID map[string]*Session
	// kinds remembers whether a channel's stream is HLS or TS, so tuning
	// back to it needn't look again.
	kinds map[string]string
	bumps map[string]bump // sessions ended for a priority viewer, by id
}

var streamClient = &http.Client{
	// No overall timeout: a TS stream stays open for as long as it's watched.
	Transport: guarded(&http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		ResponseHeaderTimeout: 20 * time.Second,
		IdleConnTimeout:       60 * time.Second,
		MaxIdleConnsPerHost:   8,
	}),
}

func busy(limit int) error { return fmt.Errorf("%w (%d at once)", ErrBusy, limit) }

// Play starts a session on a channel for a viewer. The limit is on connections
// to providers, so joining a channel someone is watching costs nothing. When
// it's reached, roomLocked decides who makes room.
// wantHLS asks for a TS channel to be repackaged as HLS (Apple's players).
func (s *Service) Play(ctx context.Context, v Viewer, channelID string, wantHLS bool) (*Session, error) {
	c := s.Channel(channelID)
	if c == nil {
		return nil, errors.New("channel not found")
	}
	sctx, cancel := context.WithCancel(context.Background())
	// The place is held while the channel is looked up, by a session that is
	// swapped for the real one once it's known what that needs.
	hold := &Session{ID: randomHex(16), UserID: v.UserID, ChannelID: channelID, Started: time.Now(), viewer: v, ctx: sctx, cancel: cancel}
	hold.last.Store(time.Now().Unix())
	kind, err := s.claim(v, hold)
	if err != nil {
		cancel()
		return nil, err
	}
	ss := &s.sessions
	started := false
	defer func() {
		if !started {
			ss.mu.Lock()
			ss.stopLocked(hold.ID)
			ss.mu.Unlock()
			cancel()
		}
	}()
	// Losing the place ends the lookup too.
	ctx, done := context.WithCancel(ctx)
	defer done()
	defer context.AfterFunc(sctx, done)()

	listed, link, agent := c, "", ""
	if c.stremio {
		var shared bool
		link, agent, shared = s.sharedLink(channelID)
		if !shared {
			link, agent, err = s.resolveStremio(ctx, c)
		}
		if err != nil {
			if s.WasBumped(hold.ID) {
				err = errBumped{}
			}
			return nil, err
		}
		cc := *c
		cc.URL, cc.UserAgent = link, agent
		c = &cc
		kind = "" // the addon may send another kind of stream next time
		if shared {
			kind = "hls"
		}
	}
	if !webURL(c.URL) {
		return nil, errors.New("this channel's address isn't a web address")
	}
	if kind == "" {
		kind = s.probe(ctx, c)
	}
	sess := &Session{
		ID: hold.ID, UserID: v.UserID, ChannelID: channelID, Kind: kind, Started: hold.Started, viewer: v,
		upstream: c.URL, userAgent: c.UserAgent, key: []byte(randomHex(16)), ctx: sctx, cancel: cancel, svc: s,
	}
	if kind == "ts" {
		sess.cands = s.candidates(listed, link, agent)
	}
	if kind == "ts" && wantHLS && s.FFmpeg != "" {
		sess.remux = &remuxer{ffmpeg: s.FFmpeg, dir: filepath.Join(s.dir, "remux", sess.ID)}
	}
	sess.last.Store(time.Now().Unix())
	ss.mu.Lock()
	defer ss.mu.Unlock()
	if ss.byID[hold.ID] != hold {
		started = true // nothing left to give back
		if _, ok := ss.bumps[hold.ID]; ok {
			return nil, errBumped{}
		}
		return nil, errors.New("the channel was stopped")
	}
	started = true
	ss.byID[sess.ID] = sess
	ss.kinds[channelID] = kind
	return sess, nil
}

// Type is what the player gets: "hls" or "ts".
func (x *Session) Type() string {
	if x.remux != nil {
		return "hls"
	}
	return x.Kind
}

// URL is the session's stream, relative to the server.
func (x *Session) URL() string {
	if x.remux != nil {
		return "/live/" + x.ID + "/hls/index.m3u8"
	}
	if x.Kind == "hls" {
		return "/live/" + x.ID + "/index.m3u8"
	}
	return "/live/" + x.ID + "/stream.ts"
}

// probe looks at the start of a stream to tell HLS from MPEG-TS.
func (s *Service) probe(ctx context.Context, c *Channel) string {
	p := strings.ToLower(strings.SplitN(c.URL, "?", 2)[0])
	if strings.HasSuffix(p, ".m3u8") || strings.HasSuffix(p, ".m3u") {
		return "hls"
	}
	if strings.HasSuffix(p, ".ts") {
		return "ts"
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	resp, err := get(ctx, c.URL, c.UserAgent)
	if err != nil {
		return "ts"
	}
	defer resp.Body.Close()
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(ct, "mpegurl") {
		return "hls"
	}
	head := make([]byte, 16)
	n, _ := io.ReadFull(resp.Body, head)
	if bytes.HasPrefix(bytes.TrimSpace(head[:n]), []byte("#EXTM3U")) {
		return "hls"
	}
	return "ts"
}

// Get finds a live session.
func (s *Service) Get(id string) *Session {
	ss := &s.sessions
	ss.mu.Lock()
	defer ss.mu.Unlock()
	return ss.byID[id]
}

// Stop ends a session; only its viewer (or an admin) may.
func (s *Service) Stop(id, userID string, admin bool) bool {
	ss := &s.sessions
	ss.mu.Lock()
	defer ss.mu.Unlock()
	x := ss.byID[id]
	if x == nil || (x.UserID != userID && !admin) {
		return false
	}
	ss.stopLocked(id)
	return true
}

// Close ends every session (and any ffmpeg repackaging one), as the server
// shuts down.
func (s *Service) Close() {
	ss := &s.sessions
	ss.mu.Lock()
	defer ss.mu.Unlock()
	for id := range ss.byID {
		ss.stopLocked(id)
	}
}

// Sessions lists who is watching what, for the dashboard.
func (s *Service) Sessions() []*Session {
	ss := &s.sessions
	ss.mu.Lock()
	defer ss.mu.Unlock()
	out := make([]*Session, 0, len(ss.byID))
	for _, x := range ss.byID {
		out = append(out, x)
	}
	return out
}

// Remuxed says whether a TS channel is being repackaged as HLS by ffmpeg.
func (x *Session) Remuxed() bool { return x.remux != nil }

// Playing counts sessions, for the dashboard.
func (s *Service) Playing() int {
	ss := &s.sessions
	ss.mu.Lock()
	defer ss.mu.Unlock()
	return len(ss.byID)
}

func (ss *sessions) stopLocked(id string) {
	if x := ss.byID[id]; x != nil {
		x.cancel()
		delete(ss.byID, id)
	}
}

// reap ends sessions nobody has asked anything of for a minute: a TV that
// went to sleep, or a player that never said it stopped.
func (ss *sessions) reap(ctx context.Context) {
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		cutoff := time.Now().Add(-time.Minute).Unix()
		ss.mu.Lock()
		for id, x := range ss.byID {
			if x.open.Load() == 0 && x.last.Load() < cutoff {
				ss.stopLocked(id)
			}
		}
		ss.mu.Unlock()
	}
}

// ServeHTTP answers a request under /live/{id}/.
func (x *Session) ServeHTTP(w http.ResponseWriter, r *http.Request, file string) {
	x.open.Add(1)
	defer func() { x.open.Add(-1); x.last.Store(time.Now().Unix()) }()
	x.last.Store(time.Now().Unix())
	// Stopping the session ends its streams too.
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stop := context.AfterFunc(x.ctx, cancel)
	defer stop()

	switch {
	case x.remux != nil && strings.HasPrefix(file, "hls/"):
		x.remux.serve(ctx, x, w, r, strings.TrimPrefix(file, "hls/"))
	case file == "stream.ts" && x.Kind == "ts":
		x.serveTS(ctx, w)
	case file == "index.m3u8" && x.Kind == "hls":
		target := x.upstream
		if u := r.URL.Query().Get("u"); u != "" {
			var ok bool
			if target, ok = x.verify(u, r.URL.Query().Get("s")); !ok {
				http.Error(w, "bad link", http.StatusForbidden)
				return
			}
		}
		x.servePlaylist(ctx, w, target)
	case file == "seg" && x.Kind == "hls":
		target, ok := x.verify(r.URL.Query().Get("u"), r.URL.Query().Get("s"))
		if !ok {
			http.Error(w, "bad link", http.StatusForbidden)
			return
		}
		x.serveBytes(ctx, w, target)
	default:
		http.NotFound(w, r)
	}
}

// servePlaylist fetches an HLS playlist and points everything in it back
// through this session, so the player only ever talks to the server.
func (x *Session) servePlaylist(ctx context.Context, w http.ResponseWriter, target string) {
	dl := x.svc.downloads.open(x, target, true)
	defer dl.close()
	body, err := dl.all(ctx)
	if err != nil {
		x.playlistResult(ctx, false, reason(err))
		http.Error(w, say(err), http.StatusBadGateway)
		return
	}
	x.playlistResult(ctx, true, "")
	x.svc.downloads.watched(x.ChannelID)
	// Relative links are relative to where redirects ended up.
	out := x.rewrite(body, dl.d.base)
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(out)
}

// playlistResult notes the provider's health from an HLS channel's playlists,
// which the player asks for every few seconds.
func (x *Session) playlistResult(ctx context.Context, ok bool, why string) {
	if x.svc == nil || (!ok && ctx.Err() != nil) {
		return
	}
	c := x.svc.Channel(x.ChannelID)
	fails := int32(0)
	if !ok {
		fails = x.fails.Add(1)
	}
	if c != nil && fails == 1 {
		slog.Warn("live TV playlist missed", "channel", x.ChannelID, "source", c.Source, "reason", why)
	}
	switch {
	case c == nil:
	case ok:
		x.fails.Store(0)
		x.svc.sourceUp(c.Source)
	case fails == int32(len(retryDelays)):
		x.svc.sourceDown(c.Source)
	}
}

func (x *Session) rewrite(body []byte, base *url.URL) []byte {
	master := bytes.Contains(body, []byte("#EXT-X-STREAM-INF"))
	var out bytes.Buffer
	sc := bufio.NewScanner(bytes.NewReader(body))
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		switch {
		case strings.TrimSpace(line) == "":
		case strings.HasPrefix(line, "#"):
			// Keys, init segments and alternate renditions carry their links in URI="…".
			if i := strings.Index(line, `URI="`); i >= 0 {
				j := strings.Index(line[i+5:], `"`)
				if j >= 0 {
					ref := line[i+5 : i+5+j]
					playlist := strings.HasPrefix(line, "#EXT-X-MEDIA") || strings.HasPrefix(line, "#EXT-X-I-FRAME-STREAM-INF")
					line = line[:i+5] + x.link(base, ref, playlist) + line[i+5+j:]
				}
			}
		default:
			line = x.link(base, strings.TrimSpace(line), master)
		}
		out.WriteString(line)
		out.WriteByte('\n')
	}
	return out.Bytes()
}

// link points an upstream reference at this session, signed so the session
// can't be used to fetch anything else.
func (x *Session) link(base *url.URL, ref string, playlist bool) string {
	u, err := base.Parse(ref)
	if err != nil {
		return ref
	}
	abs := u.String()
	enc := base64.RawURLEncoding.EncodeToString([]byte(abs))
	q := "u=" + enc + "&s=" + x.sign(abs)
	if playlist {
		return "index.m3u8?" + q
	}
	return "seg?" + q
}

func (x *Session) sign(s string) string {
	m := hmac.New(sha256.New, x.key)
	m.Write([]byte(s))
	return hex.EncodeToString(m.Sum(nil)[:12])
}

func (x *Session) verify(enc, sig string) (string, bool) {
	b, err := base64.RawURLEncoding.DecodeString(enc)
	if err != nil {
		return "", false
	}
	s := string(b)
	return s, hmac.Equal([]byte(x.sign(s)), []byte(sig))
}

// serveBytes passes one segment (or key) through, as it arrives.
func (x *Session) serveBytes(ctx context.Context, w http.ResponseWriter, target string) {
	dl := x.svc.downloads.open(x, target, false)
	defer dl.close()
	if err := dl.answer(ctx); err != nil {
		if ctx.Err() == nil {
			x.segFailed.Store(true)
		}
		http.Error(w, say(err), http.StatusBadGateway)
		return
	}
	for _, h := range []string{"Content-Type", "Content-Length"} {
		if v := dl.d.header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	for {
		b, err := dl.next(ctx)
		if err != nil {
			if ctx.Err() == nil {
				x.segFailed.Store(err != io.EOF)
			}
			return
		}
		if _, err := w.Write(b); err != nil {
			return
		}
		if flusher != nil {
			flusher.Flush()
		}
		dl.took(len(b))
	}
}

func get(ctx context.Context, target, userAgent string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", ua(userAgent))
	return streamClient.Do(req)
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
