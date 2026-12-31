package tracking

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/LTAGROUP/wrentv/internal/bingecat"
	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/mdblist"
	"github.com/LTAGROUP/wrentv/internal/simkl"
	"github.com/LTAGROUP/wrentv/internal/trakt"
)

// What someone watched before linking a tracker is sent to it once, with the
// dates it was watched. After that only what they watch is sent, so a play
// they delete on the tracker stays deleted.

const (
	// maxSendTitles and maxSendPlays bound one call; the trackers take up to
	// 1,000 entries, and are slower to answer the more there are.
	maxSendTitles = 100
	maxSendPlays  = 400
)

// sendPause is kept between calls: the trackers take one write a second.
var sendPause = 1100 * time.Millisecond

// refKeys are the names a title may be known by.
func refKeys(kind string, r extRef) (keys []string) {
	if r.tmdb > 0 {
		keys = append(keys, kind+":"+strconv.Itoa(r.tmdb))
	}
	if r.imdb != "" {
		keys = append(keys, kind+":"+r.imdb)
	}
	if r.title != "" && r.year > 0 {
		keys = append(keys, kind+":"+normTitle(r.title)+":"+strconv.Itoa(r.year))
	}
	return keys
}

// watchedHere is everything the user has watched on this server that a
// tracker could know, each title and episode once.
func (s *Service) watchedHere(ctx context.Context, userID string) (history, error) {
	var h history
	plays, err := s.DB.WatchedPlays(ctx, userID)
	if err != nil {
		return h, err
	}
	at := map[string]int{} // a title's names → its place in h
	type epKey struct{ show, season, number int }
	seen := map[epKey]bool{}
	for _, p := range plays {
		ref := extRef{tmdb: p.TMDBID, imdb: p.IMDBID, title: p.Title, year: p.Year}
		kind, list := "movie", &h.movies
		if p.Episode > 0 {
			kind, list = "show", &h.shows
		}
		keys := refKeys(kind, ref)
		i := -1
		for _, k := range keys {
			if n, ok := at[k]; ok {
				i = n
				break
			}
		}
		if i < 0 {
			i = len(*list)
			*list = append(*list, watchedTitle{ref: ref, at: p.At})
		}
		for _, k := range keys {
			at[k] = i
		}
		if k := (epKey{i, p.Season, p.Episode}); kind == "show" && !seen[k] {
			seen[k] = true
			(*list)[i].eps = append((*list)[i].eps, watchedEp{p.Season, p.Episode, p.At})
		}
	}
	return h, nil
}

// notThere is what of here the tracker doesn't have as watched.
func notThere(here, there history) history {
	var out history
	movies := map[string]bool{}
	for _, w := range there.movies {
		for _, k := range refKeys("movie", w.ref) {
			movies[k] = true
		}
	}
	type epKey struct {
		show           string
		season, number int
	}
	// A tracker can list one show several times, as Simkl does anime.
	eps, finished := map[epKey]bool{}, map[string]bool{}
	for _, w := range there.shows {
		for _, k := range refKeys("show", w.ref) {
			finished[k] = finished[k] || w.completed
			for _, e := range w.eps {
				eps[epKey{k, e.season, e.number}] = true
			}
		}
	}
	any := func(keys []string, has func(string) bool) bool {
		for _, k := range keys {
			if has(k) {
				return true
			}
		}
		return false
	}
	for _, w := range here.movies {
		if !any(refKeys("movie", w.ref), func(k string) bool { return movies[k] }) {
			out.movies = append(out.movies, w)
		}
	}
	for _, w := range here.shows {
		keys := refKeys("show", w.ref)
		if any(keys, func(k string) bool { return finished[k] }) {
			continue
		}
		rest := w
		rest.eps = nil
		for _, e := range w.eps {
			if !any(keys, func(k string) bool { return eps[epKey{k, e.season, e.number}] }) {
				rest.eps = append(rest.eps, e)
			}
		}
		if len(rest.eps) > 0 {
			out.shows = append(out.shows, rest)
		}
	}
	return out
}

func (h history) plays() (movies, episodes int) {
	for _, w := range h.shows {
		episodes += len(w.eps)
	}
	return len(h.movies), episodes
}

// batches splits a history into calls of a size the trackers take.
func (h history) batches() (out []history) {
	var b history
	titles, plays := 0, 0
	room := func() int {
		if titles == maxSendTitles || plays == maxSendPlays {
			out = append(out, b)
			b, titles, plays = history{}, 0, 0
		}
		return maxSendPlays - plays
	}
	for _, w := range h.movies {
		room()
		b.movies = append(b.movies, w)
		titles, plays = titles+1, plays+1
	}
	for _, w := range h.shows {
		for len(w.eps) > 0 {
			n := min(room(), len(w.eps))
			part := w
			part.eps, w.eps = w.eps[:n], w.eps[n:]
			b.shows = append(b.shows, part)
			titles, plays = titles+1, plays+n
		}
	}
	if plays > 0 {
		out = append(out, b)
	}
	return out
}

// turnedDown says the tracker won't take a call however often it's sent.
func turnedDown(err error) bool {
	var (
		sk *simkl.StatusError
		tr *trakt.StatusError
		md *mdblist.StatusError
		bc *bingecat.StatusError
	)
	code := 0
	switch {
	case errors.As(err, &sk):
		// Simkl says 400 while another of the user's writes is under way.
		if strings.Contains(sk.Body, "rate_limit") {
			return false
		}
		code = sk.Code
	case errors.As(err, &tr):
		code = tr.Code
	case errors.As(err, &md):
		code = md.Code
	case errors.As(err, &bc):
		code = bc.Code
	}
	switch code {
	case http.StatusUnauthorized, http.StatusRequestTimeout, http.StatusTooManyRequests:
		return false
	}
	return code >= 400 && code < 500
}

// sendEarlier sends the tracker what was watched here and it doesn't have.
// If it stops partway the next sync reads the tracker's history again and
// sends the rest, so nothing is counted twice.
func (r *importRun) sendEarlier(ctx context.Context, here, there history) error {
	todo := notThere(here, there)
	for i, b := range todo.batches() {
		if i > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(sendPause):
			}
		}
		if err := r.t.addHistory(ctx, r.call, b); turnedDown(err) {
			movies, eps := b.plays()
			slog.Warn(r.t.id()+" turned down earlier watches", "user", r.userID, "movies", movies, "episodes", eps, "err", err)
		} else if err != nil {
			return err
		}
	}
	if movies, eps := todo.plays(); movies+eps > 0 {
		slog.Info(r.t.id()+" sent earlier watches", "user", r.userID, "movies", movies, "episodes", eps)
	}
	r.unsent = false
	return r.s.DB.SetHistorySent(ctx, r.t.id(), r.userID, r.linkedAt)
}

// ---------- each tracker's way of taking it ----------

func stamp(at int64) string {
	if at <= 0 {
		return ""
	}
	return time.Unix(at, 0).UTC().Format(time.RFC3339)
}

// bySeason groups episodes by season, in the order they come.
func bySeason[S any](eps []watchedEp, season func(number int, eps []watchedEp) S) (out []S) {
	var order []int
	in := map[int][]watchedEp{}
	for _, e := range eps {
		if in[e.season] == nil {
			order = append(order, e.season)
		}
		in[e.season] = append(in[e.season], e)
	}
	for _, n := range order {
		out = append(out, season(n, in[n]))
	}
	return out
}

func (t simklTracker) addHistory(ctx context.Context, call caller, h history) error {
	md := func(r extRef) simkl.Media {
		return *media(&db.Item{Title: r.title, Year: r.year, TMDBID: r.tmdb, IMDBID: r.imdb})
	}
	var b simkl.History
	for _, w := range h.movies {
		b.Movies = append(b.Movies, simkl.HistoryItem{Media: md(w.ref), WatchedAt: stamp(w.at)})
	}
	for _, w := range h.shows {
		b.Shows = append(b.Shows, simkl.HistoryItem{Media: md(w.ref), Seasons: bySeason(w.eps, func(n int, eps []watchedEp) simkl.HistorySeason {
			s := simkl.HistorySeason{Number: n}
			for _, e := range eps {
				s.Episodes = append(s.Episodes, simkl.HistoryEpisode{Number: e.number, WatchedAt: stamp(e.at)})
			}
			return s
		})})
	}
	return call(func(access string) error { return t.c.AddHistory(ctx, access, b) })
}

func (t traktTracker) addHistory(ctx context.Context, call caller, h history) error {
	md := func(r extRef) trakt.Media {
		return trakt.Media{Title: r.title, Year: r.year, IDs: trakt.IDs{TMDB: r.tmdb, IMDB: r.imdb}}
	}
	var b trakt.History
	for _, w := range h.movies {
		b.Movies = append(b.Movies, trakt.HistoryItem{Media: md(w.ref), WatchedAt: stamp(w.at)})
	}
	for _, w := range h.shows {
		b.Shows = append(b.Shows, trakt.HistoryItem{Media: md(w.ref), Seasons: bySeason(w.eps, func(n int, eps []watchedEp) trakt.HistorySeason {
			s := trakt.HistorySeason{Number: n}
			for _, e := range eps {
				s.Episodes = append(s.Episodes, trakt.HistoryEpisode{Number: e.number, WatchedAt: stamp(e.at)})
			}
			return s
		})})
	}
	return call(func(access string) error { return t.c.AddHistory(ctx, access, b) })
}

func (t mdblistTracker) addHistory(ctx context.Context, call caller, h history) error {
	ids := func(r extRef) mdblist.IDs { return mdblist.IDs{TMDB: r.tmdb, IMDB: r.imdb} }
	var b mdblist.Titles
	for _, w := range h.movies {
		b.Movies = append(b.Movies, mdblist.Item{IDs: ids(w.ref), WatchedAt: stamp(w.at)})
	}
	for _, w := range h.shows {
		b.Shows = append(b.Shows, mdblist.Item{IDs: ids(w.ref), Seasons: bySeason(w.eps, func(n int, eps []watchedEp) mdblist.Season {
			s := mdblist.Season{Number: n}
			for _, e := range eps {
				s.Episodes = append(s.Episodes, mdblist.Episode{Number: e.number, WatchedAt: stamp(e.at)})
			}
			return s
		})})
	}
	return call(func(access string) error { return t.c.AddWatched(ctx, access, b) })
}

// addHistory lists episodes on their own: BingeCat takes no dates on those
// inside a show.
func (t bingecatTracker) addHistory(ctx context.Context, call caller, h history) error {
	var b bingecat.Titles
	for _, w := range h.movies {
		b.Movies = append(b.Movies, bingecat.Item{IDs: bingecatIDs(w.ref.tmdb, w.ref.imdb), WatchedAt: stamp(w.at)})
	}
	for _, w := range h.shows {
		show := bingecat.Item{IDs: bingecatIDs(w.ref.tmdb, w.ref.imdb)}
		for _, e := range w.eps {
			b.Episodes = append(b.Episodes, bingecat.Play{Show: show, Season: e.season, Number: e.number, WatchedAt: stamp(e.at)})
		}
	}
	return call(func(access string) error { return t.c.AddHistory(ctx, access, b) })
}
