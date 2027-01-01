package tracking

import (
	"context"
	"errors"
	"math"
	"strings"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/mdblist"
)

// mdblistTracker is MDBList for the shared sign-in, import and sync code.
type mdblistTracker struct{ c *mdblist.Client }

func (mdblistTracker) id() string    { return db.MDBList }
func (mdblistTracker) label() string { return "MDBList" }
func (t mdblistTracker) on() bool    { return t.c.Enabled() }

func (t mdblistTracker) start(ctx context.Context) (device, error) {
	d, err := t.c.StartDevice(ctx)
	return device{code: d.DeviceCode, userCode: d.UserCode, url: d.URL, urlFull: d.URLFull, expiresIn: d.ExpiresIn, interval: d.Interval}, err
}

func (t mdblistTracker) poll(ctx context.Context, d device) (token, error) {
	tok, err := t.c.PollDevice(ctx, d.code)
	switch {
	case errors.Is(err, mdblist.ErrPending):
		return token{}, errPending
	case errors.Is(err, mdblist.ErrSlowDown):
		return token{}, errSlowDown
	case errors.Is(err, mdblist.ErrExpired):
		return token{}, errExpired
	}
	return token{tok.Access, tok.Refresh, tok.Expires}, err
}

func (t mdblistTracker) renew(ctx context.Context, refresh string) (token, error) {
	tok, err := t.c.Refresh(ctx, refresh)
	return token{tok.Access, tok.Refresh, tok.Expires}, err
}

func (t mdblistTracker) username(ctx context.Context, access string) (name, ref string, err error) {
	return t.c.Account(ctx, access)
}

func (mdblistTracker) rejected(err error) bool { return errors.Is(err, mdblist.ErrUnauthorized) }

func (t mdblistTracker) history(ctx context.Context, call caller) (history, error) {
	var h history
	var w mdblist.Watched
	if err := call(func(access string) (err error) {
		w, err = t.c.WatchedAll(ctx, access)
		return err
	}); err != nil {
		return h, err
	}
	for _, m := range w.Movies {
		if m.TMDB > 0 {
			h.movies = append(h.movies, watchedTitle{ref: extRef{tmdb: m.TMDB}, at: when(m.At)})
		}
	}
	at := map[int]int{} // show → its place in h.shows
	show := func(tmdb int) *watchedTitle {
		i, ok := at[tmdb]
		if !ok {
			i = len(h.shows)
			at[tmdb] = i
			h.shows = append(h.shows, watchedTitle{ref: extRef{tmdb: tmdb}})
		}
		return &h.shows[i]
	}
	for _, s := range w.Shows {
		if s.TMDB > 0 {
			wt := show(s.TMDB)
			wt.at, wt.completed = when(s.At), s.Completed
		}
	}
	for _, e := range w.Episodes {
		if e.Show > 0 && e.Episode > 0 {
			wt := show(e.Show)
			wt.eps = append(wt.eps, watchedEp{e.Season, e.Episode, when(e.At)})
		}
	}
	return h, nil
}

func (t mdblistTracker) activity(ctx context.Context, call caller) (string, error) {
	var a mdblist.Activities
	err := call(func(access string) (err error) {
		a, err = t.c.LastActivities(ctx, access)
		return err
	})
	if err != nil {
		return "", err
	}
	at := strings.Join([]string{a.Watched, a.SeasonWatched, a.EpisodeWatched, a.Journal, a.Watchlisted, a.Paused, a.EpisodePaused}, " ")
	if strings.TrimSpace(at) == "" {
		return "never", nil // an account with nothing on it yet
	}
	return at, nil
}

func mdblistRef(m *mdblist.Media) extRef {
	if m == nil {
		return extRef{}
	}
	return extRef{tmdb: m.IDs.TMDB, imdb: m.IDs.IMDB, title: m.Title, year: m.Year}
}

func (t mdblistTracker) paused(ctx context.Context, call caller) ([]pausedTitle, error) {
	var got []mdblist.Playback
	if err := call(func(access string) (err error) {
		got, err = t.c.Playbacks(ctx, access)
		return err
	}); err != nil {
		return nil, err
	}
	out := make([]pausedTitle, 0, len(got))
	for _, pb := range got {
		at := pb.PausedAt
		if at == "" {
			at = pb.Updated
		}
		p := pausedTitle{percent: float64(pb.Progress), at: when(at)}
		show := pb.Show
		if show == nil && pb.Episode != nil {
			show = pb.Episode.Show
		}
		switch {
		case pb.Movie != nil:
			p.movie, p.ref = true, mdblistRef(pb.Movie)
		case show != nil && pb.Episode != nil:
			p.ref, p.season, p.number = mdblistRef(show), pb.Episode.Season, max(pb.Episode.Number, pb.Episode.Episode)
		default:
			continue
		}
		out = append(out, p)
	}
	return out, nil
}

// ---------- scrobbling ----------

func mdblistIDs(it *db.Item) mdblist.IDs { return mdblist.IDs{TMDB: it.TMDBID, IMDB: it.IMDBID} }

func mdblistScrobbleBody(p *play) (mdblist.Scrobble, bool) {
	b := mdblist.Scrobble{Progress: p.percent()}
	switch p.item.Kind {
	case "movie":
		b.Movie = &mdblist.Media{IDs: mdblistIDs(p.item)}
		return b, b.Movie.IDs != mdblist.IDs{}
	case "episode":
		if p.show == nil || mdblistIDs(p.show) == (mdblist.IDs{}) {
			return b, false
		}
		b.Show = &mdblist.ScrobbleShow{IDs: mdblistIDs(p.show), Season: p.item.SeasonNumber, Episode: p.item.EpisodeNumber}
		return b, true
	}
	return b, false
}

// mdblistTitles is one title as MDBList's history calls take it.
func mdblistTitles(it, show *db.Item) (mdblist.Titles, bool) {
	var t mdblist.Titles
	switch it.Kind {
	case "movie":
		t.Movies = []mdblist.Item{{IDs: mdblistIDs(it)}}
		return t, mdblistIDs(it) != mdblist.IDs{}
	case "show":
		t.Shows = []mdblist.Item{{IDs: mdblistIDs(it)}}
		return t, mdblistIDs(it) != mdblist.IDs{}
	case "season", "episode":
		if show == nil || mdblistIDs(show) == (mdblist.IDs{}) {
			return t, false
		}
		season := mdblist.Season{Number: it.SeasonNumber}
		if it.Kind == "episode" {
			season.Episodes = []mdblist.Episode{{Number: it.EpisodeNumber}}
		}
		t.Shows = []mdblist.Item{{IDs: mdblistIDs(show), Seasons: []mdblist.Season{season}}}
		return t, true
	}
	return t, false
}

// mdblistLeast is the lowest progress MDBList can be told to count as watched.
const mdblistLeast = 50

// scrobbleMDBList maps a player event onto MDBList's start / pause / stop,
// which take the user's own watched percentage.
func (s *Service) scrobbleMDBList(event string, p *play) {
	body, ok := mdblistScrobbleBody(p)
	if !ok {
		return
	}
	var action string
	switch event {
	case EventStart, EventResume, EventPause, EventStop:
		if p.watched {
			return
		}
		action = map[string]string{EventStart: "start", EventResume: "start", EventPause: "pause", EventStop: "stop"}[event]
	case EventWatched:
		action = "stop"
		body.Progress = math.Max(body.Progress, math.Ceil(p.watchedAt*100))
		if body.Progress < mdblistLeast {
			s.markMDBList(p.user, p.item, p.show, true)
			return
		}
	default:
		return
	}
	minProgress := int(math.Round(p.watchedAt * 100))
	s.withAccount(db.MDBList, p.user.ID, func(ctx context.Context, access string) error {
		return s.MDBList.Scrobble(ctx, access, action, minProgress, body)
	})
}

// markMDBList adds a title marked watched by hand to the user's MDBList
// history, or removes it.
func (s *Service) markMDBList(u *db.User, it, show *db.Item, watched bool) {
	t, ok := mdblistTitles(it, show)
	if !ok {
		return
	}
	s.withAccount(db.MDBList, u.ID, func(ctx context.Context, access string) error {
		if watched {
			return s.MDBList.AddWatched(ctx, access, t)
		}
		return s.MDBList.RemoveWatched(ctx, access, t)
	})
}

// ---------- watchlist and lists ----------

func (t mdblistTracker) watchlist(ctx context.Context, call caller) ([]listed, error) {
	var movies, shows []mdblist.ListItem
	if err := call(func(access string) (err error) {
		movies, shows, err = t.c.Watchlist(ctx, access)
		return err
	}); err != nil {
		return nil, err
	}
	var out []listed
	for kind, items := range map[string][]mdblist.ListItem{"movie": movies, "show": shows} {
		for _, li := range items {
			out = append(out, listed{kind: kind, ref: extRef{tmdb: li.ID, imdb: li.IMDB, title: li.Title, year: li.Year}, at: when(li.Listed)})
		}
	}
	return out, nil
}

func mdblistRefs(ts []db.TitleRef) (out mdblist.Titles) {
	for _, r := range ts {
		it := mdblist.Item{IDs: mdblist.IDs{TMDB: r.TMDBID, IMDB: r.IMDBID}}
		if r.Kind == "movie" {
			out.Movies = append(out.Movies, it)
		} else {
			out.Shows = append(out.Shows, it)
		}
	}
	return out
}

func (t mdblistTracker) addListed(ctx context.Context, call caller, ts []db.TitleRef) error {
	return call(func(access string) error { return t.c.AddWatchlist(ctx, access, mdblistRefs(ts)) })
}

func (t mdblistTracker) dropListed(ctx context.Context, call caller, ts []listed) error {
	return call(func(access string) error { return t.c.RemoveWatchlist(ctx, access, mdblistRefs(refs(ts))) })
}
