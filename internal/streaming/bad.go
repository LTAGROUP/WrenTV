package streaming

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/ops"
)

// Releases that turned out bad are remembered across restarts, so the server
// doesn't go back to them. Only a definite fault earns an entry: a timeout, a
// "slow down" or a refused login says nothing about the release.

// Why a release is on the list.
const (
	BadMissing        = "missing"         // articles gone from these news servers
	BadCorrupt        = "corrupt"         // broke while it was read
	BadWrongTitle     = "wrong_title"     // not the movie or episode it claimed
	BadFailedPlayback = "failed_playback" // failed plays, twice within a week
	BadOwner          = "owner"           // the owner blocked it
	badCDN            = "cdn"             // one CDN failure so far; not excluded
)

// maxBadFor bounds every automatic entry.
const maxBadFor = 90 * 24 * time.Hour

var (
	// ErrNoRelease is a release or stream that can't be named.
	ErrNoRelease = errors.New("that release isn't known")
)

func digest(prefix, s string) string {
	h := sha1.Sum([]byte(s))
	return prefix + hex.EncodeToString(h[:])
}

// ReleaseDigest names a release for the bad and pinned lists. Links can hold
// keys, so only their digest is kept.
func ReleaseDigest(r Release) string {
	switch {
	case r.InfoHash != "":
		return strings.ToLower(r.InfoHash)
	case r.Link != "":
		return digest("link:", r.Link)
	case r.NZB != "":
		return digest("nzb:", r.NZB)
	}
	return ""
}

// StreamDigest is ReleaseDigest for a stored stream.
func StreamDigest(st *db.Stream) string {
	return ReleaseDigest(Release{InfoHash: st.InfoHash, Link: st.Link, NZB: st.NZB})
}

func streamKind(st *db.Stream) string {
	if st.Link != "" {
		return "addon"
	}
	return st.Kind
}

// badList is the list, held in memory and written through to the database.
type badList struct {
	mu     sync.Mutex
	db     *db.DB
	loaded bool
	m      map[string]db.BadRelease
	// servers is the news servers missing entries are about.
	servers string
}

// load reads the saved list; l.mu is held.
func (l *badList) load() {
	if l.loaded {
		return
	}
	l.loaded, l.m = true, map[string]db.BadRelease{}
	if l.db == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	rows, err := l.db.BadReleases(ctx)
	if err != nil {
		slog.Warn("bad release list", "err", err)
		return
	}
	for _, b := range rows {
		l.m[b.Key] = b
	}
}

func (l *badList) get(key string) (db.BadRelease, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.load()
	b, ok := l.m[key]
	if ok && b.ExpiresAt > 0 && b.ExpiresAt <= db.Now() {
		delete(l.m, key)
		return db.BadRelease{}, false
	}
	return b, ok
}

// excluded reports whether a release mustn't be picked, and why.
func (l *badList) excluded(r Release) (string, bool) {
	b, ok := l.get(ReleaseDigest(r))
	if !ok || b.Class == badCDN || b.Class == BadMissing {
		return "", false
	}
	return b.Reason, true
}

// add records an entry lasting ttl (0 with owner: for good).
func (l *badList) add(b db.BadRelease, ttl time.Duration) {
	if b.Key == "" {
		return
	}
	b.CreatedAt = db.Now()
	b.Auto = b.Class != BadOwner
	if b.Auto {
		if ttl <= 0 || ttl > maxBadFor {
			ttl = maxBadFor
		}
		b.ExpiresAt = b.CreatedAt + int64(ttl/time.Second)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.load()
	if old, ok := l.m[b.Key]; ok && !old.Auto && b.Auto {
		return
	}
	l.m[b.Key] = b
	if l.db != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := l.db.PutBadRelease(ctx, b); err != nil {
			slog.Warn("bad release list", "err", err)
		}
	}
}

func (l *badList) remove(ctx context.Context, key string) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.load()
	_, ok := l.m[key]
	delete(l.m, key)
	if l.db == nil {
		return ok, nil
	}
	found, err := l.db.DeleteBadRelease(ctx, key)
	return ok || found, err
}

// useServers forgets what other news servers were missing.
func (l *badList) useServers(servers string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.servers == servers {
		return
	}
	l.load()
	l.servers = servers
	for k, b := range l.m {
		if b.Class == BadMissing && b.Source != servers {
			delete(l.m, k)
		}
	}
	if l.db != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := l.db.DeleteMissingExcept(ctx, servers); err != nil {
			slog.Warn("bad release list", "err", err)
		}
	}
}

// missingKey is one release's entry for one episode (0: the whole season).
func missingKey(r Release, season, episode int) string {
	return fmt.Sprintf("%s|%d|%d", ReleaseDigest(r), season, episode)
}

// wasMissing reports whether a check already found articles gone from r,
// for this episode or (a season pack) the whole season.
func (s *Service) wasMissing(r Release, season, episode int) bool {
	for _, ep := range []int{episode, 0} {
		if _, ok := s.bad.get(missingKey(r, season, ep)); ok {
			return true
		}
	}
	return false
}

func (s *Service) markMissing(r Release, season, episode int) {
	s.bad.mu.Lock()
	servers := s.bad.servers
	s.bad.mu.Unlock()
	s.bad.add(db.BadRelease{Key: missingKey(r, season, episode), Kind: "usenet", Name: r.Name, Class: BadMissing, Source: servers,
		Reason: "articles missing from your news servers"}, missingFor)
}

// isDead reports whether a release is on the list.
func (s *Service) isDead(r Release) bool {
	_, ok := s.bad.excluded(r)
	return ok
}

// markBad puts a stored stream's release on the list and notes it.
func (s *Service) markBad(st *db.Stream, class, reason string) {
	key := StreamDigest(st)
	s.bad.add(db.BadRelease{Key: key, Kind: streamKind(st), Name: st.Release, Class: class, Reason: reason, ItemID: st.ItemID}, deadFor)
	s.Ops.Record(ops.Event{Level: ops.Info, Area: ops.Sources, Kind: ops.ReleaseBad, Key: key, ItemID: st.ItemID, Link: "/releases",
		Message: "A release won't be used for a while: " + st.Release + " (" + reason + ")"})
}

// ---------- the owner's list ----------

// BlockedReleases lists what won't be picked.
func (s *Service) BlockedReleases(ctx context.Context) ([]db.BadRelease, error) {
	rows, err := s.DB.BadReleases(ctx)
	if err != nil {
		return nil, err
	}
	out := rows[:0]
	for _, b := range rows {
		if b.Class != badCDN {
			out = append(out, b)
		}
	}
	return out, nil
}

// Block keeps a release out for good and drops the streams stored from it.
func (s *Service) Block(ctx context.Context, key, kind, name, reason, itemID string) error {
	key = strings.ToLower(strings.TrimSpace(key))
	if len(key) == 0 || len(key) > 200 {
		return ErrNoRelease
	}
	if reason == "" {
		reason = "blocked by you"
	}
	s.bad.add(db.BadRelease{Key: key, Kind: kind, Name: name, Reason: reason, Class: BadOwner, ItemID: itemID}, 0)
	sts, err := s.DB.AllStreams(ctx)
	if err != nil {
		return err
	}
	for _, st := range sts {
		if StreamDigest(st) == key {
			s.discard(ctx, st)
		}
	}
	return nil
}

// BlockStream is Block for a stored stream's release ("this release is bad").
func (s *Service) BlockStream(ctx context.Context, streamID, reason string) error {
	st, err := s.DB.GetStream(ctx, streamID)
	if err != nil {
		return ErrNoRelease
	}
	return s.Block(ctx, StreamDigest(st), streamKind(st), st.Release, reason, st.ItemID)
}

// Unblock takes a release off the list.
func (s *Service) Unblock(ctx context.Context, key string) (bool, error) {
	return s.bad.remove(ctx, key)
}

// discard deletes a stored stream and lets its title be looked up again.
func (s *Service) discard(ctx context.Context, st *db.Stream) {
	ctx = context.WithoutCancel(ctx)
	s.mu.Lock()
	delete(s.links, st.ID)
	delete(s.cdnFails, st.ID)
	s.mu.Unlock()
	_ = s.DB.DeleteStream(ctx, st.ID)
	_ = s.DB.PutStreamLookup(ctx, db.StreamLookup{ItemID: st.ItemID, LookedAt: 0})
}

// ---------- pinned releases ----------

// How a pinned release is honoured.
const (
	PinStrict = "strict" // only this release
	PinPrefer = "prefer" // this release first
)

type pin struct{ db.PinnedRelease }

func (p *pin) matches(key, name string) bool {
	return p != nil && (p.Key == key || p.Name != "" && sameRelease(name) == sameRelease(p.Name))
}

func (s *Service) pinFor(ctx context.Context, itemID string) *pin {
	p, err := s.DB.GetPinnedRelease(ctx, itemID)
	if err != nil {
		return nil
	}
	return &pin{*p}
}

// PinnedStreams returns which of an item's stored streams are its pinned
// release, and whether nothing else may play.
func (s *Service) PinnedStreams(ctx context.Context, itemID string) (ids map[string]bool, strict bool) {
	p := s.pinFor(ctx, itemID)
	if p == nil {
		return nil, false
	}
	sts, _ := s.DB.StreamsForItem(ctx, itemID)
	ids = map[string]bool{}
	for _, st := range sts {
		if p.matches(StreamDigest(st), st.Release) {
			ids[st.ID] = true
		}
	}
	return ids, p.Mode == PinStrict
}

// Pin chooses the release for a movie or episode. Its streams are looked up
// again with the choice in place.
func (s *Service) Pin(ctx context.Context, itemID, key, name, mode string) error {
	it, err := s.DB.GetItem(ctx, itemID)
	if err != nil {
		return err
	}
	if it.Kind != "movie" && it.Kind != "episode" {
		return errors.New("only movies and episodes can have a pinned release")
	}
	if mode != PinStrict {
		mode = PinPrefer
	}
	key = strings.ToLower(strings.TrimSpace(key))
	if key == "" || len(key) > 200 {
		return ErrNoRelease
	}
	if b, ok := s.bad.get(key); ok {
		if !b.Auto {
			return errors.New("you blocked that release: take it off the blocked list first")
		}
		if _, err := s.bad.remove(ctx, key); err != nil {
			return err
		}
	}
	if err := s.DB.PutPinnedRelease(ctx, db.PinnedRelease{ItemID: itemID, Key: key, Name: name, Mode: mode, CreatedAt: db.Now()}); err != nil {
		return err
	}
	// Already the only or first choice: nothing to look up.
	if ids, _ := s.PinnedStreams(ctx, itemID); len(ids) > 0 && mode == PinPrefer {
		return nil
	}
	if err := s.DB.ClearStreams(ctx, itemID); err != nil {
		return err
	}
	if s.Active() {
		s.topUp(it)
	}
	return nil
}

// Unpin goes back to the ordinary choice.
func (s *Service) Unpin(ctx context.Context, itemID string) (bool, error) {
	ok, err := s.DB.DeletePinnedRelease(ctx, itemID)
	if ok && err == nil {
		_ = s.DB.PutStreamLookup(ctx, db.StreamLookup{ItemID: itemID, LookedAt: 0})
	}
	return ok, err
}
