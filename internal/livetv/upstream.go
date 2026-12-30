package livetv

import (
	"bytes"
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
	// A viewer sent nothing for this long gets a packet of filler. Players hang
	// up on silence (ExoPlayer after 8 seconds) and start the channel over, and
	// providers that send in bursts are silent for longer than that at times.
	fillAfter = 2 * time.Second
	// How long the upstream outlives a viewer whose connection dropped while
	// their session goes on: they are most likely about to ask again.
	holdFor = 15 * time.Second
)

// filler is a null packet, which players skip.
var filler = append([]byte{0x47, 0x1f, 0xff, 0x10}, bytes.Repeat([]byte{0xff}, tsPacket-4)...)

// fillable says whether b is whole packets, so filler can follow it.
func fillable(b []byte) bool {
	return len(b) >= tsPacket && len(b)%tsPacket == 0 && b[0] == 0x47 && b[len(b)-tsPacket] == 0x47
}

const (
	tsPacket = 188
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
	gone   chan struct{} // closed once the provider connection is
	source string        // the provider last read from; only run uses it
	// How far the provider's stream has come, and where it goes: only run uses
	// them. The viewers' clock is another one when a picture is added.
	clock tsClock
	in    *intake

	// Guarded by s.feeds.mu.
	subs    map[*subscriber]struct{}
	backlog backlog
	err     error
	closed  bool
	hold    *time.Timer // closes it, when it's held with nobody watching
}

type subscriber struct {
	*queue
	f *feed
}

type feeds struct {
	mu sync.Mutex
	m  map[string]*feed
}

// subscribe joins a channel's upstream, opening it if nobody is watching.
func (s *Service) subscribe(key string, cands []candidate) *subscriber {
	s.feeds.mu.Lock()
	defer s.feeds.mu.Unlock()
	if s.feeds.m == nil {
		s.feeds.m = map[string]*feed{}
	}
	f := s.feeds.m[key]
	if f == nil || f.closed {
		// A held channel mustn't cost the provider a second connection. With a
		// limit set it has a place of its own, and its viewer keeps it.
		limited := s.cfg.Snapshot().LiveTV.MaxStreams > 0
		for _, x := range s.feeds.m {
			if !limited && x.hold != nil && len(cands) > 0 && x.cands[0].source == cands[0].source {
				x.closeLocked()
			}
		}
		ctx, cancel := context.WithCancel(context.Background())
		f = &feed{s: s, key: key, cands: cands, ctx: ctx, cancel: cancel, gone: make(chan struct{}), subs: map[*subscriber]struct{}{}}
		s.feeds.m[key] = f
		safe.Go("live TV upstream", f.run)
	}
	sub := &subscriber{f: f, queue: newQueue()}
	for _, c := range f.backlog.chunks {
		sub.push(c.b)
	}
	f.subs[sub] = struct{}{}
	if f.hold != nil {
		f.hold.Stop()
		f.hold = nil
	}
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

// drop ends the subscription of a viewer whose connection went away. While
// their session goes on, the upstream is held for them to come back to.
func (sub *subscriber) drop(session context.Context) {
	f := sub.f
	f.s.feeds.mu.Lock()
	defer f.s.feeds.mu.Unlock()
	delete(f.subs, sub)
	if len(f.subs) > 0 || f.closed {
		return
	}
	if session.Err() != nil {
		f.closeLocked()
		return
	}
	f.hold = time.AfterFunc(holdFor, f.release)
	context.AfterFunc(session, f.release)
}

// release closes an upstream that is only being held.
func (f *feed) release() {
	f.s.feeds.mu.Lock()
	defer f.s.feeds.mu.Unlock()
	if f.hold != nil && !f.closed {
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
	if f.hold != nil {
		f.hold.Stop()
		f.hold = nil
	}
	f.cancel()
	for sub := range f.subs {
		sub.close()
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
	f.backlog.add(b)
	for sub := range f.subs {
		sub.push(b)
	}
}

// run keeps the channel coming: the same address again and again, then
// another provider's copy, until none answer.
func (f *feed) run() {
	defer func() {
		close(f.gone)
		if f.in != nil {
			f.in.close()
		}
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
	// The same provider starts again a little way back; another one's clock
	// has nothing to do with it.
	join := &splice{state: spliceDone}
	if f.source == c.source {
		join = newSplice(f.clock)
	}
	if f.in == nil {
		f.in = &intake{f: f}
	}
	f.in.reconnected()
	defer f.in.flush()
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
				joining := join.state != spliceDone
				fresh := join.next(data[:whole:whole])
				if joining && join.state == spliceDone {
					slog.Info("live TV connection resumed", "channel", f.key, "source", c.source,
						"repeat_skipped", join.skipped.Round(100*time.Millisecond))
				}
				if len(fresh) > 0 {
					f.source = c.source
					f.clock.read(fresh)
					f.in.write(fresh)
				}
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
// shared upstream. The response stays open while the upstream is reopened,
// with filler in the silences.
func (x *Session) serveTS(ctx context.Context, w http.ResponseWriter) {
	sub := x.svc.subscribe(x.ChannelID, x.cands)
	defer sub.drop(x.ctx)
	flusher, _ := w.(http.Flusher)
	started, fill := false, false
	quiet := time.NewTimer(fillAfter)
	defer quiet.Stop()
	for {
		quiet.Reset(fillAfter)
		b, ok := sub.nextOr(ctx.Done(), quiet.C)
		if ctx.Err() != nil {
			return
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
		if b == nil {
			if !fill {
				continue
			}
			b = filler
		} else {
			fill = fillable(b)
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
