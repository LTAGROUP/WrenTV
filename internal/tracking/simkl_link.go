package tracking

import (
	"cmp"
	"context"
	"errors"
	"fmt"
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

// paused lists where the user stopped partway, or only since a time.
func (t simklTracker) paused(ctx context.Context, call caller, since string) ([]pausedTitle, error) {
	var got []simkl.Playback
	if err := call(func(access string) (err error) {
		got, err = t.c.Playbacks(ctx, access, since)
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
