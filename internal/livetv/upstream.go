package livetv

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/LTAGROUP/wrentv/internal/logbuf"
	"github.com/LTAGROUP/wrentv/internal/ops"
	"github.com/LTAGROUP/wrentv/internal/safe"
)

// Providers allow few connections and drop them often. So one channel is one
// connection however many watch it, and it's opened again behind the
// players' backs: their stream just pauses for a moment.

var (
	// The waits before opening a dropped stream again.
	retryDelays = []time.Duration{0, 500 * time.Millisecond, 1500 * time.Millisecond, 3 * time.Second, 4 * time.Second}
	// A connection that sends nothing for this long is dropped.
	stallAfter = 15 * time.Second
	// One that ran this long was working: its retries start over.
	healthyAfter = 10 * time.Second
)

const (
	tsPacket = 188
	// How far a viewer may fall behind, in reads, before skipping ahead.
	subscriberChunks = 128
	// What a viewer joining late is given to start on.
	backlogBytes = 1 << 20
	// Other providers' copies of a channel that are tried.
	maxAlternates = 3
)

// candidate is one place a channel can be had from.
type candidate struct {
	source string // provider id
	open   func(ctx context.Context) (link, userAgent string, err error)
}

// feed is one channel's upstream, shared by those watching it.
type feed struct {
	s      *Service
	key    string
	cands  []candidate
	ctx    context.Context
	cancel context.CancelFunc

	// Guarded by s.feeds.mu.
	subs      map[*subscriber]struct{}
	backlog   [][]byte
	backBytes int
	err       error
	closed    bool
}

type subscriber struct {
	f  *feed
	ch chan []byte
}

type feeds struct {
	mu sync.Mutex
	m  map[string]*feed
}

// subscribe joins a channel's upstream, opening it if nobody is watching.
// chunks is how far it may fall behind.
func (s *Service) subscribe(key string, cands []candidate, chunks int) *subscriber {
	s.feeds.mu.Lock()
	defer s.feeds.mu.Unlock()
	if s.feeds.m == nil {
		s.feeds.m = map[string]*feed{}
	}
	f := s.feeds.m[key]
	if f == nil || f.closed {
		ctx, cancel := context.WithCancel(context.Background())
		f = &feed{s: s, key: key, cands: cands, ctx: ctx, cancel: cancel, subs: map[*subscriber]struct{}{}}
		s.feeds.m[key] = f
		safe.Go("live TV upstream", f.run)
	}
	sub := &subscriber{f: f, ch: make(chan []byte, chunks)}
	for _, b := range f.backlog {
		select {
		case sub.ch <- b:
		default:
		}
	}
	f.subs[sub] = struct{}{}
	return sub
}

// leave ends a subscription; the last one out closes the upstream.
func (sub *subscriber) leave() {
	f := sub.f
	f.s.feeds.mu.Lock()
	defer f.s.feeds.mu.Unlock()
	delete(f.subs, sub)
	if len(f.subs) == 0 && !f.closed {
		f.closeLocked()
	}
}

// failure is why the upstream was given up on.
func (sub *subscriber) failure() error {
	sub.f.s.feeds.mu.Lock()
	defer sub.f.s.feeds.mu.Unlock()
	return sub.f.err
}

func (f *feed) closeLocked() {
	f.closed = true
	f.cancel()
	for sub := range f.subs {
		close(sub.ch)
	}
	f.subs = map[*subscriber]struct{}{}
	if f.s.feeds.m[f.key] == f {
		delete(f.s.feeds.m, f.key)
	}
}

// send hands a chunk to everyone. A viewer who can't keep up loses the
// oldest of theirs: nobody waits for them.
func (f *feed) send(b []byte) {
	f.s.feeds.mu.Lock()
	defer f.s.feeds.mu.Unlock()
	if f.closed {
		return
	}
	f.backlog, f.backBytes = append(f.backlog, b), f.backBytes+len(b)
	for len(f.backlog) > 1 && (f.backBytes > backlogBytes || len(f.backlog) > subscriberChunks/2) {
		f.backBytes -= len(f.backlog[0])
		f.backlog = f.backlog[1:]
	}
	for sub := range f.subs {
		for {
			select {
			case sub.ch <- b:
			default:
				select {
				case <-sub.ch:
				default:
				}
				continue
			}
			break
		}
	}
}

// run keeps the channel coming: the same address again and again, then
// another provider's copy, until none answer.
func (f *feed) run() {
	defer func() {
		f.s.feeds.mu.Lock()
		defer f.s.feeds.mu.Unlock()
		if !f.closed {
			f.closeLocked()
		}
	}()
	failed := 0  // candidates given up on since one last worked
	logged := "" // the last failure logged, so retries don't repeat it
	for i := 0; failed < len(f.cands); i++ {
		c := f.cands[i%len(f.cands)]
		worked := false
		for try := 0; try < len(retryDelays); try++ {
			select {
			case <-f.ctx.Done():
				return
			case <-time.After(retryDelays[try]):
			}
			began := time.Now()
			healthy, err := f.pull(c)
			if f.ctx.Err() != nil {
				return
			}
			if why := reason(err); healthy || c.source+why != logged {
				logged = c.source + why
				slog.Warn("live TV connection lost", "channel", f.key, "source", c.source, "reason", why,
					"after", time.Since(began).Round(100*time.Millisecond), "open_channels", f.s.openFeeds())
			}
			if healthy {
				worked, try = true, -1
				continue
			}
			f.s.feeds.mu.Lock()
			f.err = err
			f.s.feeds.mu.Unlock()
		}
		f.s.sourceDown(c.source)
		if worked {
			failed = 0
		}
		failed++
	}
}

// lost is why a connection ended: what the viewer is told, and what the log
// adds to it.
type lost struct{ say, why string }

func (e *lost) Error() string { return e.say }

func reason(err error) string {
	var l *lost
	if errors.As(err, &l) && l.why != "" {
		return l.why
	}
	return err.Error()
}

// openFeeds counts the channels being read, this one included: a provider
// that allows fewer is a likely reason for a lost connection.
func (s *Service) openFeeds() int {
	s.feeds.mu.Lock()
	defer s.feeds.mu.Unlock()
	return len(s.feeds.m)
}

// netReason is a network error without the address it was for, which holds
// the provider login.
func netReason(err error) string {
	var u *url.Error
	for errors.As(err, &u) {
		err = u.Err
	}
	return logbuf.Redact(err.Error())
}

// refusal is a provider's answer in its own words, when it's short text.
// Everything from the channel's address is taken out, as that has the login.
func refusal(resp *http.Response, link string) string {
	out := "the provider answered " + resp.Status
	if after := resp.Header.Get("Retry-After"); after != "" {
		out += ", retry after " + after
	}
	if !strings.HasPrefix(strings.ToLower(resp.Header.Get("Content-Type")), "text/plain") {
		return out
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
	text := strings.Join(strings.Fields(strings.ToValidUTF8(string(b), "")), " ")
	for _, a := range []string{link, resp.Request.URL.String()} {
		u, err := url.Parse(a)
		if err != nil {
			return out
		}
		pass, _ := u.User.Password()
		secrets := append(strings.Split(u.Path, "/"), u.User.Username(), pass)
		for _, vs := range u.Query() {
			secrets = append(secrets, vs...)
		}
		// Longest first, so one secret inside another leaves nothing behind.
		slices.SortFunc(secrets, func(a, b string) int { return len(b) - len(a) })
		for _, x := range secrets {
			if len(x) >= 3 {
				text = strings.ReplaceAll(text, x, "[redacted]")
			}
		}
	}
	text = logbuf.Redact(text)
	if r := []rune(text); len(r) > 200 {
		text = string(r[:200]) + "…"
	}
	if text != "" {
		out += ": " + text
	}
	return out
}

// pull reads the upstream until it ends. healthy says it ran long enough to
// count as working.
func (f *feed) pull(c candidate) (healthy bool, err error) {
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	stall := time.AfterFunc(stallAfter, cancel)
	defer stall.Stop()
	// Only the stall timer cancels ctx while the channel is wanted.
	silent := fmt.Sprintf("nothing arrived for %s", stallAfter)
	unanswered := func(err error) error {
		why := netReason(err)
		if ctx.Err() != nil {
			why = silent
		}
		return &lost{"the channel didn't answer", why}
	}
	link, agent, err := c.open(ctx)
	if err != nil {
		return false, unanswered(err)
	}
	if !webURL(link) {
		return false, errors.New("this channel's address isn't a web address")
	}
	resp, err := get(ctx, link, agent)
	if err != nil {
		return false, unanswered(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return false, &lost{"the provider answered " + resp.Status, refusal(resp, link)}
	}
	start := time.Now()
	buf := make([]byte, 64<<10)
	var rest []byte
	up := false
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			stall.Reset(stallAfter)
			if !up {
				up = true
				f.s.sourceUp(c.source)
			}
			// Whole packets only, so a viewer who skips or a new
			// connection doesn't split one.
			data := append(rest, buf[:n]...)
			whole := len(data)
			if data[0] == 0x47 {
				whole -= whole % tsPacket
			}
			rest = append([]byte(nil), data[whole:]...)
			if whole > 0 {
				f.send(data[:whole:whole])
			}
		}
		if rerr != nil {
			why := netReason(rerr)
			switch {
			case ctx.Err() != nil:
				why = silent
			case rerr == io.EOF && !up:
				why = "the provider closed the connection without sending anything"
			case rerr == io.EOF:
				why = "the provider closed the connection"
			}
			return time.Since(start) >= healthyAfter, &lost{"the channel stopped", why}
		}
	}
}

// candidates are where a session's channel can be had from: its own address,
// then the same channel from other providers.
func (s *Service) candidates(c *Channel, link, userAgent string) []candidate {
	open := func(c *Channel, link, agent string) candidate {
		first := c.stremio && link != ""
		return candidate{source: c.Source, open: func(ctx context.Context) (string, string, error) {
			if !c.stremio {
				return c.URL, c.UserAgent, nil
			}
			// An addon's links expire: ask again after the first.
			if first {
				first = false
				return link, agent, nil
			}
			return s.resolveStremio(ctx, c)
		}}
	}
	out := []candidate{{source: c.Source, open: open(c, link, userAgent).open}}
	name := normName(c.Name)
	s.mu.RLock()
	defer s.mu.RUnlock()
	seen := map[string]bool{c.Source: true}
	for _, x := range s.visible {
		if len(out) > maxAlternates {
			break
		}
		if !seen[x.Source] && ((c.TvgID != "" && strings.EqualFold(x.TvgID, c.TvgID)) || (name != "" && normName(x.Name) == name)) {
			seen[x.Source] = true
			out = append(out, open(x, "", ""))
		}
	}
	return out
}

// ---------- the providers' health ----------

func (s *Service) sourceName(id string) string {
	for _, src := range s.cfg.Snapshot().LiveTV.Sources {
		if src.ID == id && src.Name != "" {
			return src.Name
		}
	}
	return "A live TV provider"
}

func (s *Service) sourceDown(id string) {
	s.healthMu.Lock()
	defer s.healthMu.Unlock()
	if s.down == nil {
		s.down = map[string]bool{}
	}
	if s.down[id] {
		return
	}
	s.down[id] = true
	slog.Warn("live TV provider isn't answering", "source", id)
	s.Ops.Record(ops.Event{Level: ops.Warn, Area: ops.LiveTV, Kind: ops.SourceDown, Key: "livetv:" + id, Link: "/sources",
		Message: s.sourceName(id) + " stopped answering for a live TV channel.",
		Fix:     "Check that your plan is active and isn't using all its connections elsewhere."})
}

func (s *Service) sourceUp(id string) {
	s.healthMu.Lock()
	defer s.healthMu.Unlock()
	if !s.down[id] {
		return
	}
	delete(s.down, id)
	s.Ops.Record(ops.Event{Level: ops.Info, Area: ops.LiveTV, Kind: ops.SourceUp, Key: "livetv:" + id,
		Message: s.sourceName(id) + " is answering again.", Resolves: ops.SourceDown})
}

// serveTS passes a continuous MPEG-TS stream through, from the channel's
// shared upstream. The response stays open while the upstream is reopened.
func (x *Session) serveTS(ctx context.Context, w http.ResponseWriter) {
	sub := x.svc.subscribe(x.ChannelID, x.cands, subscriberChunks)
	defer sub.leave()
	flusher, _ := w.(http.Flusher)
	started := false
	for {
		var b []byte
		var ok bool
		select {
		case <-ctx.Done():
			return
		case b, ok = <-sub.ch:
		}
		if !ok {
			if !started {
				msg := "the channel didn't answer"
				if err := sub.failure(); err != nil {
					msg = err.Error()
				}
				http.Error(w, msg, http.StatusBadGateway)
			}
			return
		}
		if !started {
			started = true
			w.Header().Set("Content-Type", "video/mp2t")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusOK)
		}
		if _, err := w.Write(b); err != nil {
			return
		}
		if flusher != nil {
			flusher.Flush()
		}
		x.last.Store(time.Now().Unix())
	}
}
