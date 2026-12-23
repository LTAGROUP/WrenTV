package streaming

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/LTAGROUP/wrentv/internal/breaker"
	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/redact"
	"github.com/LTAGROUP/wrentv/internal/safe"
	"github.com/LTAGROUP/wrentv/internal/usenet"
)

// What the console needs to show and manage sources.

// SourceState is how a source is doing.
type SourceState struct {
	State    string // ok, degraded, down or unchecked
	Reason   string
	Fix      string
	Paused   bool
	Until    int64
	LastOK   int64
	LastFail int64
}

// SourceState reports on one source.
func (s *Service) SourceState(id, name string) SourceState {
	n := s.health.breaker(id, name).Snapshot()
	st := SourceState{State: n.State(), Paused: s.health.isPaused(id), Until: unixOrZero(n.Until), LastOK: unixOrZero(n.LastOK),
		LastFail: unixOrZero(n.LastFail)}
	if st.State != breaker.OK {
		st.Reason = n.Error
		if n.Auth {
			st.Fix = "Check the key or password for " + name + "."
		} else {
			st.Fix = "Check that it's up and your plan is active, then test it."
		}
	} else if st.LastOK == 0 {
		st.State = "unchecked"
	}
	return st
}

// PauseSource stops (or starts) asking a source.
func (s *Service) PauseSource(ctx context.Context, id, name string, on bool) error {
	return s.health.setPaused(ctx, id, name, on)
}

// ResumeSource puts a source back in use at once, forgetting its failures.
func (s *Service) ResumeSource(ctx context.Context, id, name string) error {
	if err := s.health.setPaused(ctx, id, name, false); err != nil {
		return err
	}
	s.health.breaker(id, name).Reset()
	s.newsPool().Forget()
	return nil
}

// RenameSource keeps a source's pause and usage under its new id.
func (s *Service) RenameSource(ctx context.Context, from, to string) error {
	if from == to {
		return nil
	}
	s.health.flush()
	paused := s.health.isPaused(from)
	s.health.forget(from)
	s.health.forget(to)
	if err := s.DB.RenameSource(ctx, from, to); err != nil {
		return err
	}
	s.health.mu.Lock()
	s.health.paused[to] = paused
	s.health.mu.Unlock()
	return nil
}

// ForgetSource drops what is held about a removed source.
func (s *Service) ForgetSource(ctx context.Context, id string) error {
	s.health.forget(id)
	return s.DB.DeleteSourceHealth(ctx, id)
}

// Connections reports the news server connections open now and allowed, by
// source id.
func (s *Service) Connections() map[string][2]int {
	s.usenet.mu.Lock()
	pool := s.usenet.pool
	s.usenet.mu.Unlock()
	out := map[string][2]int{}
	for _, st := range pool.Status() {
		id := SourceID(KindUsenet, st.Host)
		c := out[id]
		out[id] = [2]int{c[0] + st.Open, c[1] + st.Max}
	}
	return out
}

// FlushUsage writes the usage counts not yet saved.
func (s *Service) FlushUsage() { s.health.flush() }

// ---------- debrid accounts ----------

type accountCache struct {
	mu   sync.Mutex
	rows map[string]cachedAccount
}

type cachedAccount struct {
	key  string
	at   time.Time
	a    Account
	busy bool
}

const accountFor = 6 * time.Hour

// DebridAccount is what is known of a debrid account, without waiting: a
// stale or missing answer is asked for in the background.
func (s *Service) DebridAccount(provider, key string) (Account, bool) {
	c := &s.accounts
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.rows == nil {
		c.rows = map[string]cachedAccount{}
	}
	row := c.rows[provider]
	if row.key != key {
		row = cachedAccount{key: key}
	}
	if !row.busy && time.Since(row.at) > accountFor && key != "" {
		row.busy = true
		safe.Go("account check", func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			s.keepAccount(provider, key, CheckAccount(ctx, provider, key))
		})
	}
	c.rows[provider] = row
	return row.a, row.a.Provider != ""
}

func (s *Service) keepAccount(provider, key string, a Account) {
	c := &s.accounts
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.rows == nil {
		c.rows = map[string]cachedAccount{}
	}
	c.rows[provider] = cachedAccount{key: key, at: time.Now(), a: a}
}

// ---------- testing ----------

// TestResult is how a source answered a test.
type TestResult struct {
	OK      bool     `json:"ok"`
	Message string   `json:"message"`
	MS      int64    `json:"ms"`
	Account *Account `json:"account,omitempty"`
	Name    string   `json:"name,omitempty"` // what an addon calls itself
}

// TestTarget is what to test: the fields its kind needs.
type TestTarget struct {
	ID, Kind, Name string
	Key, URL       string
	Server         config.NewsServerConfig
}

// TestSource asks a source something small and records how it went.
func (s *Service) TestSource(ctx context.Context, t TestTarget) TestResult {
	began := time.Now()
	res, auth := s.probe(ctx, t)
	if res.OK || ctx.Err() == nil {
		s.RecordTest(t, res, auth, time.Since(began))
	}
	return res
}

// ProbeSource is a test that leaves no trace, for a source not saved yet:
// a mistyped key mustn't count against the one already in use.
func (s *Service) ProbeSource(ctx context.Context, t TestTarget) TestResult {
	res, _ := s.probe(ctx, t)
	return res
}

func (s *Service) probe(ctx context.Context, t TestTarget) (res TestResult, auth bool) {
	ctx, cancel := context.WithTimeout(withPurpose(ctx, PurposeCheck), 25*time.Second)
	defer cancel()
	began := time.Now()
	var err error
	switch t.Kind {
	case KindDebrid:
		a := CheckAccount(ctx, t.Name, t.Key)
		res.Account = &a
		if !a.OK {
			err = errors.New(a.Error)
			auth = a.Error == errKeyRejected.Error()
		}
	case KindUsenet:
		ns := t.Server
		pool := usenet.NewPool([]usenet.Server{{Host: ns.Host, Port: ns.Port, TLS: ns.TLS, User: ns.Username, Pass: ns.Password, MaxConns: 1}})
		defer pool.Close()
		err = pool.Check(ctx)
		auth = errors.Is(err, usenet.ErrAuth)
	case KindIndexer:
		err = (usenet.Indexer{Name: t.Name, URL: t.URL, APIKey: t.Key}).Check(ctx)
		if f := indexerFailure(err); f != nil {
			auth = f.Auth
		}
	case KindAddon:
		var a Addon
		if a, err = ParseAddon(t.Name, t.URL); err == nil {
			res.Name, err = Manifest(ctx, a)
		}
	default:
		err = errors.New("that source can't be tested here")
	}
	res.MS = time.Since(began).Milliseconds()
	if err != nil {
		res.Message = redact.Plain(err)
		return res, auth
	}
	res.OK, res.Message = true, "Working."
	return res, false
}

// RecordTest counts a test's result against a saved source.
func (s *Service) RecordTest(t TestTarget, res TestResult, auth bool, took time.Duration) {
	if t.Kind == KindDebrid && res.Account != nil {
		s.keepAccount(t.Name, t.Key, *res.Account)
	}
	b := s.health.breaker(t.ID, t.Name)
	if !res.OK {
		b.Fail(breaker.Failure{Message: res.Message, Auth: auth})
		s.health.count(t.ID, PurposeCheck, 0, 1, took, 0)
		return
	}
	b.Success()
	if b.Snapshot().State() != breaker.OK {
		b.Reset()
	}
	if t.Kind == KindUsenet {
		s.newsPool().Forget()
	}
	s.health.count(t.ID, PurposeCheck, 1, 0, took, 0)
}

// ---------- speed ----------

// SpeedResult is how fast a source sent data.
type SpeedResult struct {
	Mbps        float64 `json:"mbps"`
	Connections int     `json:"connections"`
	Bytes       int64   `json:"bytes"`
	Seconds     float64 `json:"seconds"`
	Verdict     string  `json:"verdict"`
}

var (
	speedFor = 10 * time.Second
	speedMax = int64(1 << 30)
)

// ErrNoSample means there's nothing stored to measure with.
var ErrNoSample = errors.New("play or look up a title from this source first: there's nothing to download for the test yet")

func speedResult(n int64, took time.Duration, conns int) SpeedResult {
	r := SpeedResult{Connections: conns, Bytes: n, Seconds: math.Round(took.Seconds()*10) / 10}
	r.Mbps = math.Round(float64(n)*8/1e6/max(took.Seconds(), 0.001)*10) / 10
	switch {
	case r.Mbps >= 100:
		r.Verdict = "Plenty for several 4K streams."
	case r.Mbps >= 40:
		r.Verdict = "Enough for one 4K stream."
	case r.Mbps >= 12:
		r.Verdict = "Enough for 1080p, not for 4K."
	default:
		r.Verdict = "Too slow for smooth HD playback."
	}
	return r
}

// SpeedTest downloads from one news server or debrid service for about ten
// seconds, using a file already stored.
func (s *Service) SpeedTest(ctx context.Context, t TestTarget) (SpeedResult, error) {
	sts, err := s.DB.AllStreams(ctx)
	if err != nil {
		return SpeedResult{}, err
	}
	switch t.Kind {
	case KindUsenet:
		return s.speedUsenet(ctx, t.Server, sts)
	case KindDebrid:
		return s.speedDebrid(ctx, t.Name, sts)
	}
	return SpeedResult{}, errors.New("speed can only be measured for news servers and debrid services")
}

func (s *Service) speedUsenet(ctx context.Context, ns config.NewsServerConfig, sts []*db.Stream) (SpeedResult, error) {
	conns := min(max(ns.Connections, 1), 20)
	pool := usenet.NewPool([]usenet.Server{{Host: ns.Host, Port: ns.Port, TLS: ns.TLS, User: ns.Username, Pass: ns.Password, MaxConns: conns}})
	defer pool.Close()
	var ids []string
	for _, st := range sts {
		if st.NZB == "" || len(ids) > 2000 {
			continue
		}
		nzb, err := s.nzb(ctx, st.NZB)
		if err != nil {
			continue
		}
		for _, f := range nzb.Files {
			for _, seg := range f.Segments {
				ids = append(ids, seg.ID)
			}
		}
	}
	if len(ids) == 0 {
		return SpeedResult{}, ErrNoSample
	}
	// Start somewhere else each time, so the provider can't answer from a
	// warm cache.
	var seed [1]byte
	_, _ = rand.Read(seed[:])
	start := int(seed[0]) * len(ids) / 256
	ctx, cancel := context.WithTimeout(ctx, speedFor)
	defer cancel()
	var got, next atomic.Int64
	var wg sync.WaitGroup
	var lastErr atomic.Value
	began := time.Now()
	for range conns {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer safe.Recover("speed test")
			for ctx.Err() == nil && got.Load() < speedMax {
				i := next.Add(1) - 1
				if i >= int64(len(ids)) {
					return
				}
				b, err := pool.Body(ctx, ids[(start+int(i))%len(ids)])
				if err != nil {
					if !errors.Is(err, usenet.ErrMissing) {
						lastErr.Store(err.Error())
						return
					}
					continue
				}
				got.Add(int64(len(b)))
			}
		}()
	}
	wg.Wait()
	if got.Load() == 0 {
		if msg, ok := lastErr.Load().(string); ok {
			return SpeedResult{}, errors.New(msg)
		}
		return SpeedResult{}, ErrNoSample
	}
	used := 0
	for _, st := range pool.Status() {
		used += st.Max
	}
	return speedResult(got.Load(), time.Since(began), used), nil
}

func (s *Service) speedDebrid(ctx context.Context, provider string, sts []*db.Stream) (SpeedResult, error) {
	var p Provider
	for _, x := range s.Providers() {
		if x.Name() == provider {
			p = x
		}
	}
	if p == nil {
		return SpeedResult{}, errors.New("that service isn't set up")
	}
	ctx = withPurpose(ctx, PurposeCheck)
	var link string
	for _, st := range sts {
		if st.Provider != provider || st.Kind == "usenet" || st.ProviderRef == "" {
			continue
		}
		if u, err := p.Link(ctx, st.ProviderRef, st.ProviderFile); err == nil {
			link = u
			break
		}
	}
	if link == "" {
		return SpeedResult{}, ErrNoSample
	}
	tctx, cancel := context.WithTimeout(ctx, speedFor)
	defer cancel()
	req, err := http.NewRequestWithContext(tctx, http.MethodGet, link, nil)
	if err != nil {
		return SpeedResult{}, errors.New("the service gave a link that can't be used")
	}
	began := time.Now()
	resp, err := upstream.Do(req)
	if err != nil {
		return SpeedResult{}, redactURL(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return SpeedResult{}, fmt.Errorf("its CDN answered %s", resp.Status)
	}
	n, err := io.Copy(io.Discard, io.LimitReader(resp.Body, speedMax))
	if n == 0 && err != nil {
		return SpeedResult{}, redactURL(err)
	}
	return speedResult(n, time.Since(began), 1), nil
}
