package tracking

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/simkl"
)

// errSimklApp is shown to whoever is linking; only the owner can fix it.
var errSimklApp = errors.New("Simkl didn't accept this server's app. The server owner needs to check its client ID and secret under Integrations")

// simklTracker is Simkl for the shared sign-in and import code.
type simklTracker struct{ c *simkl.Client }

func (simklTracker) id() string    { return db.Simkl }
func (simklTracker) label() string { return "Simkl" }
func (t simklTracker) on() bool    { return t.c.Enabled() }

func (t simklTracker) start(ctx context.Context) (device, error) {
	d, err := t.c.StartDevice(ctx)
	if d.URL == "" {
		d.URL = "https://simkl.com/pin"
	}
	return device{code: d.DeviceCode, userCode: d.UserCode, url: d.URL, urlFull: d.URLFull, expiresIn: d.ExpiresIn, interval: d.Interval}, err
}

func (t simklTracker) poll(ctx context.Context, d device) (token, error) {
	tok, err := t.c.PollDevice(ctx, d.code)
	switch {
	case errors.Is(err, simkl.ErrPending):
		return token{}, errPending
	case errors.Is(err, simkl.ErrSlowDown):
		return token{}, errSlowDown
	case errors.Is(err, simkl.ErrExpired):
		return token{}, errExpired
	case errors.Is(err, simkl.ErrClient):
		return token{}, fmt.Errorf("%w (%w)", errSimklApp, err)
	}
	return token{tok.Access, tok.Refresh, tok.Expires}, err
}

func (t simklTracker) renew(ctx context.Context, refresh string) (token, error) {
	tok, err := t.c.Refresh(ctx, refresh)
	return token{tok.Access, tok.Refresh, tok.Expires}, err
}

func (t simklTracker) username(ctx context.Context, access string) (name, ref string, err error) {
	return t.c.Account(ctx, access)
}

func (simklTracker) rejected(err error) bool { return errors.Is(err, simkl.ErrUnauthorized) }

func simklRef(md *simkl.Media) extRef {
	if md == nil {
		return extRef{}
	}
	id, _ := strconv.Atoi(md.ID("tmdb"))
	return extRef{tmdb: id, imdb: md.ID("imdb"), title: md.Title, year: md.Year}
}

func (t simklTracker) history(ctx context.Context, call caller) (history, error) {
	var h history
	fetch := func(kind, status string) (out simkl.AllItems, err error) {
		err = call(func(access string) (err error) {
			out, err = t.c.AllItems(ctx, access, kind, status)
			return err
		})
		return out, err
	}
	got, err := fetch("movies", "completed")
	if err != nil {
		return h, err
	}
	for _, li := range got.Movies {
		if li.Movie != nil {
			h.movies = append(h.movies, watchedTitle{ref: simklRef(li.Movie), at: when(li.LastWatchedAt)})
		}
	}
	// Episodes watched, in every list a show can be in.
	for _, kind := range []string{"shows", "anime"} {
		for _, status := range []string{"watching", "completed", "hold", "dropped"} {
			got, err := fetch(kind, status)
			if err != nil {
				return h, err
			}
			for _, li := range append(got.Shows, got.Anime...) {
				if li.Show == nil {
					continue
				}
				w := watchedTitle{ref: simklRef(li.Show), at: when(li.LastWatchedAt), completed: status == "completed"}
				for _, se := range li.Seasons {
					for _, ep := range se.Episodes {
						w.eps = append(w.eps, watchedEp{se.Number, ep.Number, when(ep.WatchedAt)})
					}
				}
				h.shows = append(h.shows, w)
			}
		}
	}
	return h, nil
}

func (t simklTracker) activity(ctx context.Context, call caller) (at string, err error) {
	err = call(func(access string) (err error) {
		at, err = t.c.LastActivity(ctx, access)
		return err
	})
	return at, err
}

func (t simklTracker) paused(ctx context.Context, call caller) ([]pausedTitle, error) {
	var got []simkl.Playback
	if err := call(func(access string) (err error) {
		got, err = t.c.Playbacks(ctx, access)
		return err
	}); err != nil {
		return nil, err
	}
	out := make([]pausedTitle, 0, len(got))
	for _, pb := range got {
		p := pausedTitle{percent: pb.Progress, at: when(pb.When())}
		if pb.Movie != nil {
			p.movie, p.ref = true, simklRef(pb.Movie)
		} else if show := cmp.Or(pb.Show, pb.Anime); show != nil {
			p.ref = simklRef(show)
			p.season, p.number = pb.SeasonEpisode()
		} else {
			continue
		}
		out = append(out, p)
	}
	return out, nil
}

// ---------- watchlist ----------

// planToWatch is the Simkl list that is a watchlist here.
const planToWatch = "plantowatch"

func (t simklTracker) watchlist(ctx context.Context, call caller) ([]listed, error) {
	var out []listed
	for _, kind := range []string{"movies", "shows", "anime"} {
		var got simkl.AllItems
		if err := call(func(access string) (err error) {
			got, err = t.c.Watchlist(ctx, access, kind, planToWatch)
			return err
		}); err != nil {
			return nil, err
		}
		for _, li := range slices.Concat(got.Movies, got.Shows, got.Anime) {
			if li.Status != "" && li.Status != planToWatch {
				continue
			}
			l := listed{kind: "show", at: when(li.AddedAt), started: li.WatchedEpisodes > 0 || when(li.LastWatchedAt) > 0}
			md := li.Show
			if li.Movie != nil {
				md = li.Movie
			}
			if md == nil {
				continue
			}
			if li.Movie != nil || li.AnimeType == "movie" {
				l.kind = "movie"
			}
			l.ref, l.own = simklRef(md), cmp.Or(md.ID("simkl"), md.ID("simkl_id"))
			out = append(out, l)
		}
	}
	return out, nil
}

// elsewhere lists the titles in Simkl's other lists. Adding one of those to
// Plan to Watch would take it out of Watching or Completed.
func (t simklTracker) elsewhere(ctx context.Context, call caller) ([]listed, error) {
	var out []listed
	for _, kind := range []string{"movies", "shows", "anime"} {
		statuses := []string{"watching", "completed", "hold", "dropped"}
		if kind == "movies" {
			statuses = []string{"completed", "dropped"}
		}
		for _, status := range statuses {
			var got simkl.AllItems
			if err := call(func(access string) (err error) {
				got, err = t.c.Watchlist(ctx, access, kind, status)
				return err
			}); err != nil {
				return nil, err
			}
			for _, li := range slices.Concat(got.Movies, got.Shows, got.Anime) {
				switch {
				case li.Movie != nil:
					out = append(out, listed{kind: "movie", ref: simklRef(li.Movie)})
				case li.Show != nil && li.AnimeType == "movie":
					out = append(out, listed{kind: "movie", ref: simklRef(li.Show)})
				case li.Show != nil:
					out = append(out, listed{kind: "show", ref: simklRef(li.Show)})
				}
			}
		}
	}
	return out, nil
}

func (t simklTracker) addListed(ctx context.Context, call caller, ts []db.TitleRef) error {
	var l simkl.ToList
	for _, r := range ts {
		ids := map[string]any{}
		if r.TMDBID > 0 {
			ids["tmdb"] = strconv.Itoa(r.TMDBID)
		}
		if r.IMDBID != "" {
			ids["imdb"] = r.IMDBID
		}
		it := simkl.ToListItem{Media: simkl.Media{IDs: ids}, To: planToWatch}
		if r.Kind == "movie" {
			l.Movies = append(l.Movies, it)
		} else {
			l.Shows = append(l.Shows, it)
		}
	}
	return call(func(access string) error { return t.c.AddToList(ctx, access, l) })
}

// dropListed takes titles off Plan to Watch. Simkl's only way to do that
// also deletes the title's history, so one with anything watched is left.
func (t simklTracker) dropListed(ctx context.Context, call caller, ts []listed) error {
	var h simkl.History
	for _, l := range ts {
		if l.started {
			continue
		}
		ids := map[string]any{}
		if l.own != "" {
			ids["simkl"] = l.own
		} else {
			if l.ref.tmdb > 0 {
				ids["tmdb"] = strconv.Itoa(l.ref.tmdb)
			}
			if l.ref.imdb != "" {
				ids["imdb"] = l.ref.imdb
			}
		}
		it := simkl.HistoryItem{Media: simkl.Media{IDs: ids}}
		if l.kind == "movie" {
			h.Movies = append(h.Movies, it)
		} else {
			h.Shows = append(h.Shows, it)
		}
	}
	if len(h.Movies)+len(h.Shows) == 0 {
		return nil
	}
	return call(func(access string) error { return t.c.RemoveHistory(ctx, access, h) })
}

// SimklWatchlist lists one status ("plantowatch", "watching", "completed"…)
// of a user's Simkl watchlist across movies, shows and anime, refreshing
// the token when it's rejected.
func (s *Service) SimklWatchlist(ctx context.Context, userID, status string) (simkl.AllItems, error) {
	var out simkl.AllItems
	call, err := s.account(ctx, db.Simkl, userID)
	if err != nil {
		return out, err
	}
	for _, kind := range []string{"movies", "shows", "anime"} {
		if err := call(func(access string) error {
			l, err := s.Simkl.Watchlist(ctx, access, kind, status)
			if err == nil {
				out.Movies = append(out.Movies, l.Movies...)
				out.Shows = append(out.Shows, l.Shows...)
				out.Anime = append(out.Anime, l.Anime...)
			}
			return err
		}); err != nil {
			return out, err
		}
	}
	return out, nil
}
