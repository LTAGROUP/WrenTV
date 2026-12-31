package tracking

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"time"

	"github.com/LTAGROUP/wrentv/internal/bingecat"
	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/mdblist"
	"github.com/LTAGROUP/wrentv/internal/safe"
	"github.com/LTAGROUP/wrentv/internal/simkl"
	"github.com/LTAGROUP/wrentv/internal/trakt"
)

// The watchlist here and a tracker's are kept the same. What was in step the
// last time is remembered (db.SyncedTitle), so a title on one list only is
// known to be new there or gone from the other. The first sync remembers
// nothing, and so only adds.
//
// A title that left the tracker's list isn't always one somebody took off:
// Simkl moves a show they started to Watching, and Trakt drops what was
// watched. Those stay here. And only a title taken off the list here is
// taken off there: one that went because its library was deleted comes back.

// maxListAdds caps how many titles the server doesn't have one sync adds;
// the next one carries on.
const maxListAdds = 50

// listPause is how long after a change here the trackers hear of it, so
// several in a row go together.
var listPause = 4 * time.Second

// listState is one account's watchlist sync.
type listState struct {
	running bool
	// again: something changed while it ran, or it has more to add.
	again bool
	// emptied: the tracker's whole list was gone last time.
	emptied bool
	// failed counts the runs in a row that didn't get through.
	failed int
	timer  *time.Timer
}

func (s *Service) listState(k string) *listState { // s.mu held
	l := s.lists[k]
	if l == nil {
		l = &listState{}
		s.lists[k] = l
	}
	return l
}

// listsDue says whether the regular sync should look at the watchlist:
// something changed on the tracker, or the last run left work.
func (s *Service) listsDue(k string, changed bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return changed || s.listState(k).again
}

// listsLeft says whether a sync cut short is worth carrying on with while
// its user is away: a long list still coming in, or a few tries at a change
// they made that didn't get through.
func (s *Service) listsLeft(k string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.listState(k)
	return l.again && l.failed < 3
}

// WatchlistChanged tells a user's trackers, shortly, that their watchlist
// here changed.
func (s *Service) WatchlistChanged(userID string) {
	for _, id := range db.Trackers {
		t := s.tracker(id)
		if !t.on() {
			continue
		}
		k := linkKey(id, userID)
		s.mu.Lock()
		l := s.listState(k)
		if l.timer != nil {
			l.timer.Stop()
		}
		l.timer = time.AfterFunc(listPause, func() {
			_ = safe.Call("watchlist sync", func() error {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
				defer cancel()
				s.syncWatchlist(ctx, t, userID, justRead)
				return nil
			})
		})
		s.mu.Unlock()
	}
}

// titleIndex finds titles by either of their ids.
type titleIndex map[string]int

func (x titleIndex) add(kind string, tmdb int, imdb string, i int) {
	if tmdb > 0 {
		x[kind+":"+strconv.Itoa(tmdb)] = i
	}
	if imdb != "" {
		x[kind+":"+imdb] = i
	}
}

func (x titleIndex) find(kind string, tmdb int, imdb string) (int, bool) {
	if tmdb > 0 {
		if i, ok := x[kind+":"+strconv.Itoa(tmdb)]; ok {
			return i, true
		}
	}
	if imdb != "" {
		if i, ok := x[kind+":"+imdb]; ok {
			return i, true
		}
	}
	return 0, false
}

// passing says whether a failed call may work in a few minutes, unlike one
// the tracker turned down.
func passing(err error) bool {
	var (
		sk *simkl.StatusError
		tr *trakt.StatusError
		md *mdblist.StatusError
		bc *bingecat.StatusError
	)
	code := 0
	switch {
	case errors.As(err, &sk):
		code = sk.Code
	case errors.As(err, &tr):
		code = tr.Code
	case errors.As(err, &md):
		code = md.Code
	case errors.As(err, &bc):
		code = bc.Code
	}
	// Simkl's daily limit runs out; the others' calls would only add to theirs.
	return code == 0 || code >= 500 || (sk != nil && code == 429)
}

func (l listed) title() db.TitleRef {
	return db.TitleRef{Kind: l.kind, TMDBID: l.ref.tmdb, IMDBID: l.ref.imdb}
}

func refs(ls []listed) []db.TitleRef {
	out := make([]db.TitleRef, len(ls))
	for i, l := range ls {
		out[i] = l.title()
	}
	return out
}

// syncWatchlist brings a user's watchlist and a tracker's into step. A copy
// of the tracker's list no older than age will do.
func (s *Service) syncWatchlist(ctx context.Context, t tracker, userID string, age time.Duration) {
	if !t.on() {
		return
	}
	k := linkKey(t.id(), userID)
	s.mu.Lock()
	l := s.listState(k)
	if l.running {
		l.again = true
		s.mu.Unlock()
		return
	}
	l.running, l.again = true, false
	emptied := l.emptied
	s.mu.Unlock()
	for range 3 { // again at once if it changed meanwhile, within reason
		more, empty, err := s.mergeWatchlist(ctx, t, userID, emptied, age)
		if err != nil {
			slog.Warn(t.id()+" watchlist", "user", userID, "err", err)
			more = more || passing(err)
		}
		emptied, age = empty, 0
		s.mu.Lock()
		if l.failed++; err == nil {
			l.failed = 0
		}
		changed := l.again
		l.again, l.emptied = more, empty
		if !changed || err != nil || ctx.Err() != nil {
			l.running = false
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()
	}
	s.mu.Lock()
	l.running, l.again = false, true
	s.mu.Unlock()
}

// mergeWatchlist is one pass. more says it stopped at maxListAdds, and empty
// that the tracker's list came back empty when it hadn't been.
func (s *Service) mergeWatchlist(ctx context.Context, t tracker, userID string, emptied bool, age time.Duration) (more, empty bool, err error) {
	a, err := s.DB.GetTracker(ctx, t.id(), userID)
	if err != nil || a == nil || !a.Watchlist {
		return false, false, err
	}
	call := s.callFor(ctx, t, a)
	var there []listed
	var elsewhere func() ([]listed, error)
	if e, ok := t.(interface {
		elsewhere(ctx context.Context, call caller) ([]listed, error)
	}); ok {
		elsewhere = func() ([]listed, error) { return e.elsewhere(ctx, call) }
	}
	if l, ok := t.(lister); ok {
		there, err = l.watchlist(ctx, call)
	} else {
		var lib *simklLibrary
		if lib, _, _, err = s.readSimkl(ctx, userID, age, false); err == nil {
			there = lib.watchlist()
			elsewhere = func() ([]listed, error) { return lib.elsewhere(), nil }
		}
	}
	if err != nil {
		return false, false, err
	}
	// Read after the tracker's list, so a title added here meanwhile is new.
	here, err := s.DB.WatchlistTitles(ctx, userID)
	if err != nil {
		return false, false, err
	}
	before, err := s.DB.WatchlistSync(ctx, t.id(), userID)
	if err != nil {
		return false, false, err
	}
	both := 0
	was := titleIndex{}
	for i, b := range before {
		was.add(b.Kind, b.TMDBID, b.IMDBID, i)
		if b.State == db.WatchlistBoth {
			both++
		}
	}
	// A list that is suddenly empty is more often a tracker having trouble
	// than somebody clearing it, so it has to be so twice.
	if len(there) == 0 && both > 3 && !emptied {
		slog.Warn(t.id()+" watchlist came back empty; checking again before removing anything", "user", userID)
		return false, true, nil
	}
	hereAt, thereAt := titleIndex{}, titleIndex{}
	for i, h := range here {
		hereAt.add(h.Kind, h.TMDBID, h.IMDBID, i)
	}
	for i, r := range there {
		thereAt.add(r.kind, r.ref.tmdb, r.ref.imdb, i)
	}
	state := func(r db.TitleRef) (db.SyncedTitle, bool) {
		if i, ok := was.find(r.Kind, r.TMDBID, r.IMDBID); ok {
			return before[i], true
		}
		return db.SyncedTitle{TitleRef: r}, false
	}
	// set notes a title's state, under the ids it was first noted by.
	set := func(b db.SyncedTitle, to string) error {
		if b.State == to {
			return nil
		}
		return s.DB.SetWatchlistSync(ctx, t.id(), userID, b.TitleRef, to)
	}

	// Titles on the list here.
	var send []db.SyncedTitle
	seen := map[db.TitleRef]bool{}
	for _, h := range here {
		b, known := state(h.TitleRef)
		if seen[b.TitleRef] {
			continue // the same title in two libraries
		}
		seen[b.TitleRef] = true
		if _, ok := thereAt.find(h.Kind, h.TMDBID, h.IMDBID); ok {
			err = set(b, db.WatchlistBoth)
		} else if !known || b.State == db.WatchlistRemoved {
			send = append(send, b)
		} else if b.State == db.WatchlistBoth && !h.Started {
			err = s.dropHere(ctx, t, userID, b, here)
		} else {
			err = set(b, db.WatchlistKept)
		}
		if err != nil {
			return false, false, err
		}
	}

	// Titles only on the tracker's list.
	var drop, add []listed
	for _, r := range there {
		if _, ok := hereAt.find(r.kind, r.ref.tmdb, r.ref.imdb); ok {
			continue
		}
		if b, _ := state(r.title()); b.State == db.WatchlistRemoved {
			drop = append(drop, r)
		} else {
			add = append(add, r)
		}
	}
	// Titles on neither any more.
	for _, b := range before {
		_, h := hereAt.find(b.Kind, b.TMDBID, b.IMDBID)
		_, r := thereAt.find(b.Kind, b.TMDBID, b.IMDBID)
		if !h && !r {
			if err := s.DB.SetWatchlistSync(ctx, t.id(), userID, b.TitleRef, ""); err != nil {
				return false, false, err
			}
		}
	}
	if _, ok := t.(simklTracker); ok && age > justRead && len(send)+len(drop) > 0 {
		// Not by an old copy: what they've started there since would move, or
		// lose its history.
		return s.mergeWatchlist(ctx, t, userID, emptied, justRead)
	}
	added, more, err := s.addListedHere(ctx, t, userID, add)
	if err != nil {
		return more, false, err
	}
	if err := s.sendListed(ctx, t, call, send, set, elsewhere); err != nil {
		return more, false, err
	}
	if len(drop) > 0 {
		if err := t.dropListed(ctx, call, drop); err != nil {
			return more, false, err
		}
		for _, r := range drop {
			if b, _ := state(r.title()); !r.started {
				if err := s.DB.SetWatchlistSync(ctx, t.id(), userID, b.TitleRef, ""); err != nil {
					return more, false, err
				}
			}
		}
	}
	if added+len(send)+len(drop) > 0 {
		slog.Info(t.id()+" watchlist", "user", userID, "added", added, "sent", len(send), "removed there", len(drop))
	}
	return more, false, nil
}

// sendListed adds titles from the list here to the tracker's, passing over
// those that elsewhere, if set, says are in another of its lists.
func (s *Service) sendListed(ctx context.Context, t tracker, call caller, send []db.SyncedTitle, set func(db.SyncedTitle, string) error, elsewhere func() ([]listed, error)) error {
	if len(send) == 0 {
		return nil
	}
	if elsewhere != nil {
		other, err := elsewhere()
		if err != nil {
			return err
		}
		x := titleIndex{}
		for i, l := range other {
			x.add(l.kind, l.ref.tmdb, l.ref.imdb, i)
		}
		rest := send[:0:0]
		for _, b := range send {
			if _, ok := x.find(b.Kind, b.TMDBID, b.IMDBID); !ok {
				rest = append(rest, b)
			} else if err := set(b, db.WatchlistKept); err != nil {
				return err
			}
		}
		send = rest
	}
	for len(send) > 0 {
		n := min(len(send), 100)
		ts := make([]db.TitleRef, n)
		for i, b := range send[:n] {
			ts[i] = b.TitleRef
		}
		if err := t.addListed(ctx, call, ts); err != nil {
			return err
		}
		for _, b := range send[:n] {
			if err := set(b, db.WatchlistSent); err != nil {
				return err
			}
		}
		send = send[n:]
	}
	return nil
}

// dropHere takes a title the tracker no longer lists off the watchlist, in
// every library it's in. The user's other trackers hear of it as a removal.
func (s *Service) dropHere(ctx context.Context, t tracker, userID string, b db.SyncedTitle, here []db.WatchlistTitle) error {
	x := titleIndex{}
	x.add(b.Kind, b.TMDBID, b.IMDBID, 0)
	for _, h := range here {
		if _, ok := x.find(h.Kind, h.TMDBID, h.IMDBID); ok {
			if err := s.DB.SetWatchlist(ctx, userID, h.ItemID, false); err != nil {
				return err
			}
		}
	}
	return s.DB.SetWatchlistSync(ctx, t.id(), userID, b.TitleRef, "")
}

// addListedHere puts titles from the tracker's list on the one here, adding
// those the server doesn't have to the streaming library.
func (s *Service) addListedHere(ctx context.Context, t tracker, userID string, add []listed) (added int, more bool, err error) {
	if len(add) == 0 {
		return 0, false, nil
	}
	items, err := s.DB.ExternalItems(ctx)
	if err != nil {
		return 0, false, err
	}
	if s.CanSee != nil {
		see, err := s.CanSee(ctx, userID)
		if err != nil {
			return 0, false, err
		}
		kept := items[:0]
		for _, it := range items {
			if see(it.LibraryID) {
				kept = append(kept, it)
			}
		}
		items = kept
	}
	m := newMatcher(items)
	fetched := 0
	for _, r := range add {
		// By ID only: a title matched by name wouldn't be known again.
		id := m.find(r.kind, extRef{tmdb: r.ref.tmdb, imdb: r.ref.imdb})
		if id == "" {
			if s.AddTitle == nil || r.ref.tmdb <= 0 {
				continue
			}
			if fetched >= maxListAdds {
				more = true
				continue
			}
			it, err := s.AddTitle(ctx, userID, r.kind, r.ref.tmdb)
			if err != nil {
				if ctx.Err() != nil {
					return added, true, ctx.Err()
				}
				slog.Warn("watchlist title", "kind", r.kind, "tmdb", r.ref.tmdb, "err", err)
				continue
			}
			if it == nil {
				continue // they can't stream
			}
			fetched++
			id = it.ID
		}
		if err := s.DB.AddToWatchlistAt(ctx, userID, id, r.at); err != nil {
			return added, more, err
		}
		if err := s.DB.SetWatchlistSync(ctx, t.id(), userID, r.title(), db.WatchlistBoth); err != nil {
			return added, more, err
		}
		added++
	}
	return added, more, nil
}
