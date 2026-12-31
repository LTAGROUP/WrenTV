package tracking

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/safe"
	"github.com/LTAGROUP/wrentv/internal/simkl"
)

// Simkl suspends apps that poll it on a timer or read whole lists again and
// again (https://api.simkl.org/api-rules and /guides/sync). So a copy of each
// linked account's lists is kept here. It's brought up to date when its user
// opens an app or changes their watchlist: /sync/activities first, then only
// what that says has changed.

const (
	// visitGap is the least time between checks as a user comes and goes.
	visitGap = 15 * time.Minute
	// unseenGap is the same for reads nobody asked for, as when a collection
	// made from a Simkl list refreshes. Simkl allows services one a day.
	unseenGap = 24 * time.Hour
	// justRead lets a watchlist sync use what was read right before it.
	justRead = 3 * time.Second
)

// simklLibrary is the copy kept of one account's lists.
type simklLibrary struct {
	Loaded bool `json:"loaded"`
	// Activity is what /sync/activities said before the last read.
	Activity simkl.Activity `json:"activity"`
	Checked  int64          `json:"checked"`
	// Titles are by Simkl's kind and id.
	Titles map[string]simklTitle `json:"titles"`
	// Owed: the paused list has changed but couldn't be read.
	Owed bool `json:"owed,omitempty"`
	// Emptied: every title was gone the last time removals were looked for.
	Emptied bool `json:"emptied,omitempty"`
}

type simklTitle struct {
	Own     string `json:"own,omitempty"`
	Kind    string `json:"kind"` // "movie" or "show"
	Status  string `json:"status"`
	TMDB    int    `json:"tmdb,omitempty"`
	IMDB    string `json:"imdb,omitempty"`
	Title   string `json:"title"`
	Year    int    `json:"year,omitempty"`
	At      int64  `json:"at,omitempty"`
	Started bool   `json:"started,omitempty"`
}

func (l *simklLibrary) list(keep func(status string) bool) []listed {
	var out []listed
	for _, t := range l.Titles {
		if keep(t.Status) {
			out = append(out, listed{kind: t.Kind, ref: extRef{tmdb: t.TMDB, imdb: t.IMDB, title: t.Title, year: t.Year},
				at: t.At, own: t.Own, started: t.Started})
		}
	}
	// Newest first.
	slices.SortFunc(out, func(a, b listed) int {
		return cmp.Or(cmp.Compare(b.at, a.at), cmp.Compare(a.ref.title, b.ref.title), cmp.Compare(a.own, b.own))
	})
	return out
}

func (l *simklLibrary) watchlist() []listed {
	return l.list(func(st string) bool { return st == planToWatch })
}

// elsewhere lists the titles in Simkl's other lists. Adding one of those to
// Plan to Watch would take it out of Watching or Completed.
func (l *simklLibrary) elsewhere() []listed {
	return l.list(func(st string) bool { return st != planToWatch })
}

// each calls fn for every item with its kind ("movies", "shows", "anime").
func each(items simkl.AllItems, fn func(kind string, li simkl.ListItem, md *simkl.Media)) {
	for _, g := range []struct {
		kind string
		ls   []simkl.ListItem
	}{{"movies", items.Movies}, {"shows", items.Shows}, {"anime", items.Anime}} {
		for _, li := range g.ls {
			if md := cmp.Or(li.Movie, li.Show); md != nil {
				fn(g.kind, li, md)
			}
		}
	}
}

func ownID(md *simkl.Media) string { return cmp.Or(md.ID("simkl"), md.ID("simkl_id")) }

// put notes items where Simkl now has them.
func (l *simklLibrary) put(items simkl.AllItems) {
	each(items, func(kind string, li simkl.ListItem, md *simkl.Media) {
		ref := simklRef(md)
		t := simklTitle{Own: ownID(md), Kind: "show", Status: simklStatus(li.Status), TMDB: ref.tmdb, IMDB: ref.imdb, Title: ref.title, Year: ref.year,
			At: when(li.AddedAt), Started: li.WatchedEpisodes > 0 || when(li.LastWatchedAt) > 0}
		if li.Movie != nil || li.AnimeType == "movie" {
			t.Kind = "movie"
		}
		l.Titles[kind+":"+cmp.Or(t.Own, ref.imdb, fmt.Sprint(ref.tmdb))] = t
	})
}

// simklStatus is a list's name; apps registered before 2026 get an older one.
func simklStatus(st string) string {
	if st == "notinteresting" {
		return "dropped"
	}
	return st
}

// simklHistory is what items say was watched.
func simklHistory(items simkl.AllItems) (h history) {
	each(items, func(_ string, li simkl.ListItem, md *simkl.Media) {
		st := simklStatus(li.Status)
		if st == planToWatch {
			return
		}
		w := watchedTitle{ref: simklRef(md), at: when(li.LastWatchedAt)}
		if li.Movie != nil {
			if st == "completed" {
				h.movies = append(h.movies, w)
			}
			return
		}
		w.completed = st == "completed"
		for _, se := range li.Seasons {
			for _, ep := range se.Episodes {
				w.eps = append(w.eps, watchedEp{se.Number, ep.Number, when(ep.WatchedAt)})
			}
		}
		h.shows = append(h.shows, w)
	})
	return h
}

func (s *Service) loadSimkl(ctx context.Context, userID string) (*simklLibrary, error) {
	raw, err := s.DB.SimklLibrary(ctx, userID)
	if err != nil {
		return nil, err
	}
	l := &simklLibrary{}
	if raw == "" || json.Unmarshal([]byte(raw), l) != nil {
		l = &simklLibrary{}
	}
	if l.Titles == nil {
		l.Titles = map[string]simklTitle{}
	}
	return l, nil
}

// simklLock is held while an account's copy is brought up to date.
func (s *Service) simklLock(userID string) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.simkls[userID]
	if m == nil {
		m = &sync.Mutex{}
		s.simkls[userID] = m
	}
	return m
}

// readSimkl is the account's lists, checked against Simkl unless that was
// done less than age ago. What was watched or paused there since comes in
// with it. all reads everything again.
func (s *Service) readSimkl(ctx context.Context, userID string, age time.Duration, all bool) (l *simklLibrary, movies, episodes int, err error) {
	m := s.simklLock(userID)
	m.Lock()
	defer m.Unlock()
	t := simklTracker{s.Simkl}
	r, err := s.newRun(ctx, t, userID)
	if err != nil {
		return nil, 0, 0, err
	}
	if l, err = s.loadSimkl(ctx, userID); err != nil {
		return nil, 0, 0, err
	}
	// What they watched before linking is compared with all of it.
	all = all || !l.Loaded || r.unsent
	now := s.now()
	if since := now.Sub(time.Unix(l.Checked, 0)); !all && since >= 0 && since < age {
		return l, 0, 0, nil
	}
	var act simkl.Activity
	if err = r.call(func(access string) (err error) {
		act, err = s.Simkl.Activities(ctx, access)
		return err
	}); err != nil {
		return nil, 0, 0, err
	}
	save := func() error {
		l.Checked = now.Unix()
		b, err := json.Marshal(l)
		if err != nil {
			return err
		}
		return s.DB.SetSimklLibrary(ctx, userID, r.linkedAt, string(b))
	}
	if !all && act.All == l.Activity.All && !l.Owed {
		return l, 0, 0, save()
	}
	if !all && l.Activity.All == "" {
		all = true // there's nothing to ask for changes since
	}
	before := l.Activity

	if all || act.Lists() != before.Lists() {
		var here history
		if r.unsent {
			if here, err = s.watchedHere(ctx, userID); err != nil {
				return nil, 0, 0, err
			}
		}
		var items simkl.AllItems
		if all {
			items, err = t.everything(ctx, r.call)
			l.Titles = map[string]simklTitle{}
		} else {
			items, err = t.items(ctx, r.call, "", "", before.All)
		}
		if err != nil {
			return nil, 0, 0, err
		}
		if movies, episodes, err = r.take(ctx, here, simklHistory(items)); err != nil {
			return nil, movies, episodes, err
		}
		l.put(items)
	}
	if !all && act.Removed() != before.Removed() {
		ok, err := t.dropRemoved(ctx, r.call, l)
		if err != nil {
			return nil, movies, episodes, err
		}
		if !ok {
			// Looked at again next time.
			act.Movies.Removed, act.Shows.Removed, act.Anime.Removed = before.Movies.Removed, before.Shows.Removed, before.Anime.Removed
			act.All = before.All
		}
	}
	if all || l.Owed || act.Paused() != before.Paused() {
		since := before.All
		if all || l.Owed {
			since = ""
		}
		// A failure here doesn't lose the rest.
		paused, err := t.paused(ctx, r.call, since)
		if err == nil {
			err = r.paused(ctx, paused)
		}
		if l.Owed = err != nil; l.Owed {
			slog.Warn("simkl playback import", "user", userID, "err", err)
		}
	}
	l.Loaded, l.Activity = true, act
	return l, movies, episodes, save()
}

// items reads the titles in one of Simkl's lists, or in all of them, with
// every episode watched. since asks for those changed after it.
func (t simklTracker) items(ctx context.Context, call caller, kind, status, since string) (out simkl.AllItems, err error) {
	err = call(func(access string) (err error) {
		out, err = t.c.AllItems(ctx, access, kind, status, since)
		return err
	})
	return out, err
}

// everything reads the whole library, a kind at a time as Simkl asks, and a
// list at a time if that's more than it will send at once.
func (t simklTracker) everything(ctx context.Context, call caller) (all simkl.AllItems, err error) {
	add := func(kind, status string) error {
		got, err := t.items(ctx, call, kind, status, "")
		all.Movies = append(all.Movies, got.Movies...)
		all.Shows = append(all.Shows, got.Shows...)
		all.Anime = append(all.Anime, got.Anime...)
		return err
	}
	for _, kind := range []string{"shows", "movies", "anime"} {
		err := add(kind, "")
		var se *simkl.StatusError
		if errors.As(err, &se) && strings.Contains(se.Body, "max_items") {
			statuses := []string{"watching", planToWatch, "hold", "completed", "dropped"}
			if kind == "movies" {
				statuses = []string{planToWatch, "completed", "dropped"}
			}
			for _, st := range statuses {
				if err = add(kind, st); err != nil {
					break
				}
			}
		}
		if err != nil {
			return all, err
		}
	}
	return all, nil
}

// dropRemoved forgets titles no longer in any list. It reports false when
// all of them are gone at once, which is believed the second time.
func (t simklTracker) dropRemoved(ctx context.Context, call caller, l *simklLibrary) (bool, error) {
	var got simkl.AllItems
	if err := call(func(access string) (err error) {
		got, err = t.c.ItemIDs(ctx, access)
		return err
	}); err != nil {
		return false, err
	}
	there, n := map[string]bool{}, 0
	each(got, func(kind string, _ simkl.ListItem, md *simkl.Media) {
		n++
		if id := ownID(md); id != "" {
			there[kind+":"+id] = true
		}
	})
	if n > 0 && len(there) == 0 {
		return false, errors.New("simkl listed titles without their IDs")
	}
	if n == 0 && len(l.Titles) > 3 && !l.Emptied {
		l.Emptied = true
		return false, nil
	}
	l.Emptied = false
	for k, x := range l.Titles {
		if n == 0 || x.Own != "" && !there[k] {
			delete(l.Titles, k)
		}
	}
	return true, nil
}

// syncSimkl brings in what changed on a user's Simkl account, and puts their
// watchlists in step.
func (s *Service) syncSimkl(ctx context.Context, userID string, age time.Duration) {
	k := linkKey(db.Simkl, userID)
	s.mu.Lock()
	if s.imports[k] {
		s.mu.Unlock()
		return
	}
	s.imports[k] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.imports, k)
		s.mu.Unlock()
	}()
	if a, err := s.DB.GetTracker(ctx, db.Simkl, userID); err != nil || a == nil {
		return
	}
	_, movies, episodes, err := s.readSimkl(ctx, userID, age, false)
	if err != nil {
		slog.Warn("simkl sync", "user", userID, "err", err)
		return
	}
	if movies+episodes > 0 {
		slog.Info("simkl sync", "user", userID, "movies", movies, "episodes", episodes)
	}
	s.syncWatchlist(ctx, simklTracker{s.Simkl}, userID, max(age, justRead))
}

// Visited says a user opened an app, or came back to it, which is when Simkl
// lets their account be looked at.
func (s *Service) Visited(userID string) {
	if !s.Simkl.Enabled() {
		return
	}
	now := s.now()
	s.mu.Lock()
	if last, ok := s.visits[userID]; ok && now.Sub(last) < visitGap {
		s.mu.Unlock()
		return
	}
	s.visits[userID] = now
	s.mu.Unlock()
	safe.Go("simkl sync", func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()
		s.syncSimkl(ctx, userID, visitGap)
	})
}

// SimklTitle is a title in one of a user's Simkl lists.
type SimklTitle struct {
	Movie  bool
	TMDBID int
	Title  string
	Year   int
}

// SimklWatchlist lists one status ("plantowatch", "watching", "completed"…)
// of a user's Simkl lists, newest first.
func (s *Service) SimklWatchlist(ctx context.Context, userID, status string) ([]SimklTitle, error) {
	if _, err := s.account(ctx, db.Simkl, userID); err != nil {
		return nil, err
	}
	l, _, _, err := s.readSimkl(ctx, userID, unseenGap, false)
	if err != nil {
		return nil, err
	}
	var out []SimklTitle
	for _, t := range l.list(func(st string) bool { return st == status }) {
		out = append(out, SimklTitle{Movie: t.kind == "movie", TMDBID: t.ref.tmdb, Title: t.ref.title, Year: t.ref.year})
	}
	return out, nil
}
