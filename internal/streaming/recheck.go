package streaming

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
)

// Titles are looked for again after they have streams: when a viewer asks,
// around the day a film comes out at home, and while all there is of one is
// camera copies. What's stored is kept; new finds are added after it.

const (
	// moreFactor caps what repeated searches may add: this many times the
	// streams a quality normally keeps.
	moreFactor = 4
	// askAgain is how long a title waits between searches viewers ask for.
	askAgain = 10 * time.Minute
	// asksPerUser is how many titles one viewer may have searched in that time.
	asksPerUser = 6
	// recheckEvery is how often due films are looked over, recheckAfter how
	// long since its last search one is due, and settleDays how many days
	// after a home release it's still checked daily.
	recheckEvery = 3 * time.Hour
	recheckAfter = 24 * time.Hour
	settleDays   = 7
	// rechecksAtOnce caps the searches of one pass.
	rechecksAtOnce = 40
)

// AskedLatelyError is a search refused because one was just done.
type AskedLatelyError struct {
	Wait time.Duration
	// User: it's the viewer who has asked for many, not this title.
	User bool
}

func (e *AskedLatelyError) Error() string {
	n := max(int((e.Wait+time.Minute-1)/time.Minute), 1)
	unit := "minutes"
	if n == 1 {
		unit = "minute"
	}
	if e.User {
		return fmt.Sprintf("You've looked for new versions of several titles. Try again in %d %s.", n, unit)
	}
	return fmt.Sprintf("New versions were looked for just now. Try again in %d %s.", n, unit)
}

// askedNew remembers when viewers asked for new versions.
type askedNew struct {
	mu    sync.Mutex
	items map[string]time.Time
	users map[string][]time.Time
}

func (a *askedNew) allow(itemID, userID string, now time.Time) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.items == nil {
		a.items, a.users = map[string]time.Time{}, map[string][]time.Time{}
	}
	for id, at := range a.items {
		if now.Sub(at) >= askAgain {
			delete(a.items, id)
		}
	}
	if at, ok := a.items[itemID]; ok {
		return &AskedLatelyError{Wait: askAgain - now.Sub(at)}
	}
	var recent []time.Time
	for _, at := range a.users[userID] {
		if now.Sub(at) < askAgain {
			recent = append(recent, at)
		}
	}
	if len(recent) >= asksPerUser {
		a.users[userID] = recent
		return &AskedLatelyError{Wait: askAgain - now.Sub(recent[0]), User: true}
	}
	a.items[itemID], a.users[userID] = now, append(recent, now)
	return nil
}

// FindNew searches again for a movie or episode, whatever it has already.
// Nothing stored is removed. A search under way counts as this one.
func (s *Service) FindNew(it *db.Item, userID string) error {
	if !s.Active() {
		return ErrDisabled
	}
	if it.Kind != "movie" && it.Kind != "episode" {
		return fmt.Errorf("only movies and episodes have versions")
	}
	s.mu.Lock()
	running := s.lookups[it.ID] != nil
	s.mu.Unlock()
	if running {
		return nil
	}
	if err := s.asked.allow(it.ID, userID, time.Now()); err != nil {
		return err
	}
	s.startMore(it)
	return nil
}

// startMore starts a search for new releases of a title, or joins the one
// already running.
func (s *Service) startMore(it *db.Item) *lookup {
	s.mu.Lock()
	defer s.mu.Unlock()
	if lk := s.lookups[it.ID]; lk != nil {
		return lk
	}
	return s.beginLookup(it, false, true)
}

// recheckLoop looks again for films that are due.
func (s *Service) recheckLoop(ctx context.Context) {
	t := time.NewTimer(5 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		s.recheckDue(ctx)
		t.Reset(recheckEvery)
	}
}

func (s *Service) recheckDue(ctx context.Context) {
	if !s.Active() || !s.cfg().Prefetch {
		return
	}
	films, err := s.DB.LookedUpFilms(ctx, time.Now().Year()-1)
	if err != nil {
		slog.Warn("new version checks", "err", err)
		return
	}
	n := 0
	for _, f := range films {
		if n >= rechecksAtOnce || ctx.Err() != nil {
			return
		}
		if time.Since(time.Unix(f.LookedAt, 0)) < recheckAfter {
			continue
		}
		it, err := s.DB.GetItem(ctx, f.ItemID)
		if err != nil || !s.due(ctx, it, time.Unix(f.LookedAt, 0), time.Now()) {
			continue
		}
		// Playback comes first.
		for s.idleGate().Busy() {
			select {
			case <-ctx.Done():
				return
			case <-time.After(idleRecheck):
			}
		}
		n++
		slog.Info("checking for new versions", "title", it.Title)
		select {
		case <-s.startMore(it).done:
		case <-ctx.Done():
			return
		}
	}
}

// due reports whether a film last searched at looked, a day or more ago, is
// worth searching again.
func (s *Service) due(ctx context.Context, it *db.Item, looked, now time.Time) bool {
	out, date := s.OutAtHome(ctx, it)
	fit, err := s.Fit(ctx, it)
	if err != nil {
		return false
	}
	if !out {
		return len(fit) == 0
	}
	if date != "" {
		day, err := time.Parse("2006-01-02", date)
		if err == nil && (looked.Before(day) || now.Before(day.AddDate(0, 0, settleDays))) {
			return true
		}
	}
	if len(fit) > 0 {
		return false
	}
	// It's out, but all that's stored is camera copies or other films.
	all, _ := s.DB.StreamsForItem(ctx, it.ID)
	return len(all) > 0
}
