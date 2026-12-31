package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/metadata/tmdb"
	"github.com/LTAGROUP/wrentv/internal/safe"
	"github.com/LTAGROUP/wrentv/internal/streaming"
)

// comingSoon reports whether a streamed film isn't out to watch at home and
// has no proper copy yet, and the day it's expected ("" when not known).
func (s *Server) comingSoon(ctx context.Context, it *db.Item) (soon bool, date string) {
	if it.Kind != "movie" || s.Streaming == nil || !s.isStreamLibrary(ctx, it.LibraryID) {
		return false, ""
	}
	out, date := s.Streaming.OutAtHome(ctx, it)
	if out {
		return false, ""
	}
	if files, _, err := s.offeredFiles(ctx, it); err != nil || len(files) > 0 {
		return false, ""
	}
	return true, date
}

// offeredFiles are the versions a title's page shows. Before a film is out
// at home most of what's posted under its name is fake, and only its length
// gives that away, so a stream found for one is kept back until it has been
// measured. checking says that's going on, and to ask again.
func (s *Server) offeredFiles(ctx context.Context, it *db.Item) (files []*db.MediaFile, checking bool, err error) {
	files, err = s.playableFiles(ctx, it)
	if err != nil || it.Kind != "movie" || s.Streaming == nil {
		return files, false, err
	}
	unmeasured := func(f *db.MediaFile) bool {
		if f.StreamID == "" || fileLength(f) > 0 {
			return false
		}
		st, err := s.DB.GetStream(ctx, f.StreamID)
		// One that can't be read without starting it can't be measured.
		return err == nil && s.Streaming.Probeable(st)
	}
	if !slices.ContainsFunc(files, unmeasured) {
		return files, false, nil
	}
	if out, _ := s.Streaming.OutAtHome(ctx, it); out {
		return files, false, nil
	}
	var pending []*db.MediaFile
	files = slices.DeleteFunc(files, func(f *db.MediaFile) bool {
		if !unmeasured(f) {
			return false
		}
		pending = append(pending, f)
		return true
	})
	return files, s.measure(it, pending), nil
}

// shownVersions is what a version picker lists. The same video is posted under
// many names, and those copies would read exactly alike, so each is listed
// once: the best of them, or the one this viewer picked or is playing. The
// others stay stored, for when it stops working.
func (s *Server) shownVersions(ctx context.Context, userID, device string, it *db.Item, files []*db.MediaFile) []*db.MediaFile {
	keep := map[string]bool{}
	if f := s.recall(ctx, userID, device, it).picked(ctx, files); f != nil {
		keep[f.ID] = true
	}
	if s.Streams != nil {
		for _, x := range s.Streams.List() {
			if x.UserID == userID && x.ItemID == it.ID {
				keep[currentFile(x)] = true
			}
		}
	}
	return lookalikesOnce(files, keep)
}

// lookalikesOnce keeps the first of the streams a viewer couldn't tell apart,
// or those in keep where there are any.
func lookalikesOnce(files []*db.MediaFile, keep map[string]bool) []*db.MediaFile {
	name := func(f *db.MediaFile) string {
		if f.StreamID == "" || f.Size == 0 {
			return ""
		}
		x := *f
		x.Duration = 0 // only known once it's been read
		return versionLabel(&x)
	}
	listed := map[string]bool{}
	for _, f := range files {
		if n := name(f); n != "" && keep[f.ID] {
			listed[n] = true
		}
	}
	out := make([]*db.MediaFile, 0, len(files))
	for _, f := range files {
		n := name(f)
		if n == "" || keep[f.ID] || !listed[n] {
			out = append(out, f)
		}
		if n != "" {
			listed[n] = true
		}
	}
	return out
}

// measureAgain is how long a stream that couldn't be measured is left.
const measureAgain = time.Minute

// measuring are the films whose streams are being measured, or were lately.
var measuring = struct {
	sync.Mutex
	m map[string]*measurement
}{m: map[string]*measurement{}}

type measurement struct {
	busy  bool
	ended time.Time
}

// measure starts measuring a film's streams in the background, dropping
// those that can't be it. It reports whether that's under way.
func (s *Server) measure(it *db.Item, files []*db.MediaFile) bool {
	measuring.Lock()
	defer measuring.Unlock()
	if m := measuring.m[it.ID]; m != nil && (m.busy || time.Since(m.ended) < measureAgain) {
		return m.busy
	}
	for id, m := range measuring.m {
		if !m.busy && time.Since(m.ended) > measureAgain {
			delete(measuring.m, id)
		}
	}
	m := &measurement{busy: true}
	measuring.m[it.ID] = m
	safe.Go("measure streams", func() {
		defer func() {
			measuring.Lock()
			m.busy, m.ended = false, time.Now()
			measuring.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		s.checkLengths(ctx, it, files, true)
	})
	return true
}

// soonWait is how long a page waits to learn which of its films aren't out.
// The answers are kept, so the next page has the rest.
const soonWait = 1500 * time.Millisecond

// markComingSoon says which films of a row can't be watched yet and when
// they can.
func (s *Server) markComingSoon(ctx context.Context, views []titleView) {
	if !s.TMDB.Enabled() || s.Streaming == nil || !s.Streaming.Active() {
		return
	}
	now := time.Now()
	recent := now.Add(-tmdb.CinemaWindow).Format("2006-01-02")
	ctx, cancel := context.WithTimeout(ctx, soonWait)
	defer cancel()
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for i := range views {
		v := &views[i]
		// Only a new or coming film may still be missing.
		if v.MediaType != "movie" || v.released != "" && v.released < recent || v.released == "" && v.Year < now.Year() {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer safe.Recover("coming soon")
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			if v.Item != nil {
				v.ComingSoon, v.AvailableOn = s.comingSoon(ctx, v.Item)
				return
			}
			if m, err := s.TMDB.Movie(ctx, v.TMDBID); err == nil && !m.OutAtHome(now) {
				v.ComingSoon, v.AvailableOn = true, m.HomeDate()
			}
		}()
	}
	wg.Wait()
}

// upcomingEpisode is an episode that hasn't aired.
type upcomingEpisode struct {
	SeasonNumber  int    `json:"seasonNumber"`
	EpisodeNumber int    `json:"episodeNumber"`
	Title         string `json:"title"`
	Overview      string `json:"overview,omitempty"`
	StillPath     string `json:"stillPath,omitempty"`
	AirDate       string `json:"airDate"`
}

// upcomingEpisodes are a streamed season's dated episodes still to air.
func (s *Server) upcomingEpisodes(ctx context.Context, show *db.Item, season int) []upcomingEpisode {
	out := []upcomingEpisode{}
	if show == nil || show.TMDBID <= 0 || !s.TMDB.Enabled() {
		return out
	}
	ctx, cancel := context.WithTimeout(ctx, soonWait)
	defer cancel()
	se, err := s.TMDB.Season(ctx, show.TMDBID, season)
	if err != nil {
		return out
	}
	today := time.Now().Format("2006-01-02")
	for _, e := range se.Episodes {
		if e.AirDate > today {
			out = append(out, upcomingEpisode{SeasonNumber: season, EpisodeNumber: e.EpisodeNumber, Title: e.Name,
				Overview: e.Overview, StillPath: e.StillPath, AirDate: e.AirDate})
		}
	}
	return out
}

// handleFindVersions looks for new versions of a streamed movie or episode
// for any viewer who may stream. What's stored stays; the versions list says
// when the search is over.
func (s *Server) handleFindVersions(w http.ResponseWriter, r *http.Request) {
	it, ok := s.itemFor(r)
	if !ok {
		writeErr(w, 404, "item not found")
		return
	}
	ctx, u := r.Context(), principal(r).User
	if it.Kind == "show" {
		// A show means the episode it would play.
		next, err := s.DB.NextEpisode(ctx, u.ID, it.ID)
		if err != nil {
			writeErr(w, 404, "there's no episode to look for")
			return
		}
		it = next
	}
	if !s.limitsFor(u).CanStream || !s.isStreamLibrary(ctx, it.LibraryID) {
		writeErr(w, http.StatusForbidden, "new versions can't be looked for here")
		return
	}
	if err := s.Streaming.FindNew(it, u.ID); err != nil {
		var lately *streaming.AskedLatelyError
		if errors.As(err, &lately) {
			w.Header().Set("Retry-After", strconv.Itoa(int(lately.Wait.Seconds())+1))
			writeErr(w, http.StatusTooManyRequests, lately.Error())
			return
		}
		writeErr(w, 400, err.Error())
		return
	}
	files, _, _ := s.offeredFiles(ctx, it)
	files = s.shownVersions(ctx, u.ID, deviceID(r, u.AccountKey()), it, files)
	writeJSON(w, http.StatusAccepted, map[string]any{"itemId": it.ID, "looking": true, "versions": versionViews(files)})
}

// notOutMessage is what a player is told of a film that can't be watched yet.
func notOutMessage(date string) string {
	if d, err := time.Parse("2006-01-02", date); err == nil {
		return "This isn't out to watch at home yet. It's expected on " + d.Format("January 2, 2006") + "."
	}
	return "This isn't out to watch at home yet."
}
