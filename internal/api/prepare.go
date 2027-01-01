package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/media"
	"github.com/LTAGROUP/wrentv/internal/safe"
)

// playBudget is how long play works on a streamed title before telling
// the client to ask again. Apps give up on the request after 90 seconds;
// what's still being done carries on, so the next ask finds it ready.
var playBudget = 20 * time.Second

// preps are streams being read ahead of play, by file.
var preps = struct {
	mu sync.Mutex
	m  map[string]*prep
}{m: map[string]*prep{}}

type prep struct {
	done chan struct{}
	at   time.Time
	stop context.CancelFunc
}

var (
	// prepPatience is how long one version may take to get ready and open
	// before a title's others are tried: a source can open and then hardly send
	// anything, and the version that's remembered would be waited on forever.
	prepPatience = 10 * time.Second
	// playPatience is how long a play may be told to ask again in all.
	// Players ask for as long as they're told to, so the server gives up.
	playPatience = 3*time.Minute + 30*time.Second
	// playProbe bounds what play itself reads once prepare has had its go.
	playProbe = 30 * time.Second
)

// prepared reports whether f's probe, and its keyframes if the client
// would have it remuxed, are stored, so play needn't read for them.
func (s *Server) prepared(ctx context.Context, f *db.MediaFile, caps media.ClientCaps) bool {
	var info media.Info
	if f.Probe == "" || json.Unmarshal([]byte(f.Probe), &info) != nil || info.Duration <= 0 {
		return false
	}
	if media.Decide(&info, caps, -1).Method != media.MethodRemux {
		return true
	}
	b, err := s.DB.Keyframes(ctx, f.ID)
	return err == nil && len(b) > 2
}

// readAhead is how much of a Usenet stream's start prepare reads into the
// cache once it's probed: the first few segments of a 4K remux.
const readAhead = 128 << 20

// prepare probes a stream and indexes its keyframes in the background,
// or joins that already under way. The channel closes when it's done,
// whether or not it worked: play then opens the stream itself and
// handles what went wrong. The stream's start is read ahead after that.
func (s *Server) prepare(f *db.MediaFile, caps media.ClientCaps) <-chan struct{} {
	return s.prepping(f, caps).done
}

func (s *Server) prepping(f *db.MediaFile, caps media.ClientCaps) *prep {
	preps.mu.Lock()
	defer preps.mu.Unlock()
	if p := preps.m[f.ID]; p != nil {
		return p
	}
	done := make(chan struct{})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	p := &prep{done: done, at: time.Now(), stop: cancel}
	preps.m[f.ID] = p
	fc := *f
	safe.Go("stream prepare", func() {
		var once sync.Once
		finish := func() {
			once.Do(func() {
				preps.mu.Lock()
				delete(preps.m, fc.ID)
				preps.mu.Unlock()
				close(done)
			})
		}
		defer finish()
		defer cancel()
		src, err := s.openSource(ctx, &fc)
		if err != nil {
			slog.Debug("prepare stream", "file", fc.ID, "err", err)
			return
		}
		defer src.Close()
		info, err := s.ensureProbe(ctx, &fc, src)
		if err != nil {
			slog.Debug("prepare probe", "file", fc.ID, "err", err)
			return
		}
		if media.Decide(info, caps, -1).Method == media.MethodRemux {
			if _, err := s.ensureKeyframes(ctx, &fc, src); err != nil {
				slog.Debug("prepare keyframes", "file", fc.ID, "err", err)
			}
		}
		finish()
		if ra, ok := src.(interface {
			ReadAhead(context.Context, int64) error
		}); ok {
			t := time.Now()
			err := ra.ReadAhead(ctx, readAhead)
			slog.Debug("prepare read ahead", "file", fc.ID, "err", err, "took", time.Since(t).Round(time.Millisecond))
		}
	})
	return p
}

// The next episode is got ready near the end of the current one, so it
// starts as soon as the viewer (or autoplay) asks.
const (
	nextAt       = 0.85
	nextLeftSec  = 360
	nextKeptOnce = 3 * time.Hour
)

// prepareNext finds, probes and indexes the episode after it, once.
func (s *Server) prepareNext(ctx context.Context, it *db.Item, u *db.User, device string, caps media.ClientCaps) {
	st := s.pb()
	key := u.ID + "|" + it.ID
	st.mu.Lock()
	if time.Since(st.nextDone[key]) < nextKeptOnce {
		st.mu.Unlock()
		return
	}
	for k, at := range st.nextDone {
		if time.Since(at) > nextKeptOnce {
			delete(st.nextDone, k)
		}
	}
	st.nextDone[key] = time.Now()
	st.mu.Unlock()
	// The request's rating limit still applies; its end doesn't.
	ctx = context.WithoutCancel(ctx)
	safe.Go("next episode", func() {
		ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
		defer cancel()
		next, err := s.DB.EpisodeAfter(ctx, it)
		if err != nil {
			return
		}
		s.communityMarkers(ctx, next)
		if s.isStreamLibrary(ctx, next.LibraryID) {
			if !s.limitsFor(u).CanStream {
				return
			}
			if ready, _ := s.Streaming.Ensure(ctx, next, time.Minute); !ready {
				return
			}
		}
		files, err := s.playableFiles(ctx, next)
		files = s.firstChoice(ctx, next.ID, files)
		if err != nil || len(files) == 0 {
			return
		}
		files, _ = s.withinReach(files)
		f := s.recall(ctx, u.ID, device, next).choose(ctx, files, playRequest{Caps: caps, backups: s.backups(ctx, next.ID)}, u.ID, next.ID)
		select {
		case <-s.prepare(f, caps):
		case <-ctx.Done():
			return
		}
		// The others may say where the intro is when this one doesn't, and
		// their lengths tell whether this one is right.
		if f.StreamID != "" {
			s.probeStreams(ctx, files)
		}
	})
}
