package tracking

import (
	"context"
	"errors"
	"strconv"

	"github.com/LTAGROUP/wrentv/internal/bingecat"
	"github.com/LTAGROUP/wrentv/internal/db"
)

// bingecatTracker is BingeCat for the shared sign-in, import and sync code.
// It keeps no paused positions, and hears of a title once it's watched.
type bingecatTracker struct{ c *bingecat.Client }

func (bingecatTracker) id() string    { return db.Bingecat }
func (bingecatTracker) label() string { return "BingeCat" }
func (t bingecatTracker) on() bool    { return t.c.Enabled() }

func (t bingecatTracker) start(ctx context.Context) (device, error) {
	d, err := t.c.StartDevice(ctx)
	return device{code: d.DeviceCode, userCode: d.UserCode, url: d.URL, urlFull: d.URLFull, expiresIn: d.ExpiresIn, interval: d.Interval}, err
}

func (t bingecatTracker) poll(ctx context.Context, d device) (token, error) {
	tok, err := t.c.PollDevice(ctx, d.code)
	switch {
	case errors.Is(err, bingecat.ErrPending):
		return token{}, errPending
	case errors.Is(err, bingecat.ErrSlowDown):
		return token{}, errSlowDown
	case errors.Is(err, bingecat.ErrExpired):
		return token{}, errExpired
	}
	return token{tok.Access, tok.Refresh, tok.Expires}, err
}

func (t bingecatTracker) renew(ctx context.Context, refresh string) (token, error) {
	tok, err := t.c.Refresh(ctx, refresh)
	return token{tok.Access, tok.Refresh, tok.Expires}, err
}

// username is the main profile's name: it's the one synced.
func (t bingecatTracker) username(ctx context.Context, access string) (name, ref string, err error) {
	p, err := t.c.Main(ctx, access)
	if err != nil {
		return "", "", err
	}
	return p.Name, strconv.Itoa(p.ID), nil
}

func (bingecatTracker) rejected(err error) bool { return errors.Is(err, bingecat.ErrUnauthorized) }

func bingecatRef(m *bingecat.Media) extRef {
	if m == nil {
		return extRef{}
	}
	return extRef{tmdb: m.IDs.TMDB, imdb: m.IDs.IMDB, title: m.Title, year: m.Year}
}

func (t bingecatTracker) history(ctx context.Context, call caller) (history, error) {
	var h history
	read := func(kind string) (out []bingecat.Watched, err error) {
		err = call(func(access string) (err error) {
			out, err = t.c.Watched(ctx, access, kind)
			return err
		})
		return out, err
	}
	movies, err := read("movies")
	if err != nil {
		return h, err
	}
	for _, w := range movies {
		h.movies = append(h.movies, watchedTitle{ref: bingecatRef(w.Movie), at: when(w.LastWatchedAt)})
	}
	shows, err := read("shows")
	if err != nil {
		return h, err
	}
	for _, w := range shows {
		wt := watchedTitle{ref: bingecatRef(w.Show), at: when(w.LastWatchedAt)}
		for _, se := range w.Seasons {
			for _, ep := range se.Episodes {
				wt.eps = append(wt.eps, watchedEp{se.Number, ep.Number, when(ep.LastWatchedAt)})
			}
		}
		h.shows = append(h.shows, wt)
	}
	return h, nil
}

func (bingecatTracker) activity(context.Context, caller) (string, error) { return "", nil }

func (bingecatTracker) paused(context.Context, caller) ([]pausedTitle, error) { return nil, nil }

// bingecatIDs names a title by one ID: every one sent has to agree with
// BingeCat's, and TMDB's is what both sides go by.
func bingecatIDs(tmdb int, imdb string) bingecat.IDs {
	if tmdb > 0 {
		return bingecat.IDs{TMDB: tmdb}
	}
	return bingecat.IDs{IMDB: imdb}
}

func bingecatTitles(it, show *db.Item) (bingecat.Titles, bool) {
	var t bingecat.Titles
	of := it
	if it.Kind == "season" || it.Kind == "episode" {
		of = show
	}
	if of == nil {
		return t, false
	}
	item := bingecat.Item{IDs: bingecatIDs(of.TMDBID, of.IMDBID)}
	if item.IDs == (bingecat.IDs{}) {
		return t, false
	}
	switch it.Kind {
	case "movie":
		t.Movies = []bingecat.Item{item}
		return t, true
	case "show":
	case "season":
		item.Seasons = []bingecat.Season{{Number: it.SeasonNumber}}
	case "episode":
		item.Seasons = []bingecat.Season{{Number: it.SeasonNumber, Episodes: []bingecat.Episode{{Number: it.EpisodeNumber}}}}
	default:
		return t, false
	}
	t.Shows = []bingecat.Item{item}
	return t, true
}

// markBingecat adds a watched title to the user's BingeCat history, or
// removes it.
func (s *Service) markBingecat(u *db.User, it, show *db.Item, watched bool) {
	t, ok := bingecatTitles(it, show)
	if !ok {
		return
	}
	s.withAccount(db.Bingecat, u.ID, func(ctx context.Context, access string) error {
		if watched {
			return s.Bingecat.AddHistory(ctx, access, t)
		}
		return s.Bingecat.RemoveHistory(ctx, access, t)
	})
}

// ---------- watchlist ----------

func (t bingecatTracker) watchlist(ctx context.Context, call caller) ([]listed, error) {
	var out []listed
	for _, kind := range []string{"movies", "shows"} {
		var got []bingecat.Listed
		if err := call(func(access string) (err error) {
			got, err = t.c.Watchlist(ctx, access, kind)
			return err
		}); err != nil {
			return nil, err
		}
		for _, li := range got {
			switch {
			case li.Movie != nil:
				out = append(out, listed{kind: "movie", ref: bingecatRef(li.Movie), at: when(li.ListedAt)})
			case li.Show != nil:
				out = append(out, listed{kind: "show", ref: bingecatRef(li.Show), at: when(li.ListedAt)})
			}
		}
	}
	return out, nil
}

func bingecatRefs(ts []db.TitleRef) (out bingecat.Titles) {
	for _, r := range ts {
		it := bingecat.Item{IDs: bingecatIDs(r.TMDBID, r.IMDBID)}
		if r.Kind == "movie" {
			out.Movies = append(out.Movies, it)
		} else {
			out.Shows = append(out.Shows, it)
		}
	}
	return out
}

func (t bingecatTracker) addListed(ctx context.Context, call caller, ts []db.TitleRef) error {
	return call(func(access string) error { return t.c.AddWatchlist(ctx, access, bingecatRefs(ts)) })
}

func (t bingecatTracker) dropListed(ctx context.Context, call caller, ts []listed) error {
	return call(func(access string) error { return t.c.RemoveWatchlist(ctx, access, bingecatRefs(refs(ts))) })
}
