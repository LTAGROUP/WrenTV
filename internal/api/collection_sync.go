package api

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/metadata/tmdb"
	"github.com/LTAGROUP/wrentv/internal/ops"
	"github.com/LTAGROUP/wrentv/internal/safe"
)

// Keeping list collections up to date: reading their sources, and doing so
// on each one's schedule.

const collectionSyncFailed = "collection.sync_failed"

// sourceResult is what one source holds.
type sourceResult struct {
	name, description, poster, backdrop string
	titles                              []db.CollectionTitle
	unmatched                           int
}

// readSource reads one source. n caps its titles; 0 keeps them all.
func (s *Server) readSource(ctx context.Context, src db.CollectionSource, n int) (res sourceResult, err error) {
	mt := "movie"
	if src.MediaType == "show" {
		mt = "tv"
	}
	cut := func(ts []db.CollectionTitle) []db.CollectionTitle {
		if n > 0 && len(ts) > n {
			return ts[:n]
		}
		return ts
	}
	listCap := maxListTitles
	if n > 0 {
		listCap = min(n, listCap)
	}
	fromEntries := func(name string, entries []listEntry, err error) (sourceResult, error) {
		if err != nil {
			return sourceResult{}, err
		}
		ts, unmatched := s.matchEntries(ctx, entries)
		if len(ts) == 0 {
			return sourceResult{}, errors.New("none of the list's titles could be found on TMDB")
		}
		ts = cut(ts)
		s.withPosters(ctx, ts)
		return sourceResult{name: name, titles: ts, unmatched: unmatched}, nil
	}
	if ru := rulesOf(src); ru.IsWatchlist() && (src.Source == db.MDBList || src.Source == db.Bingecat) {
		return fromEntries(s.trackerList(ctx, src, listCap))
	}
	switch src.Source {
	case "mdblist", "simkl", "trakt":
		var ts []db.CollectionTitle
		switch src.Source {
		case "mdblist":
			res.name, ts, err = mdblistTitles(ctx, src.SourceRef)
		case "trakt":
			res.name, ts, err = s.traktTitles(ctx, src.SourceRef, src.SimklUser)
		default:
			res.name, ts, err = s.simklTitles(ctx, src.SourceRef, src.SimklUser)
		}
		if err != nil {
			return res, err
		}
		res.titles = cut(ts)
		s.withPosters(ctx, res.titles)
		return res, nil
	case "letterboxd":
		return fromEntries(letterboxdList(ctx, src.SourceRef))
	case "anilist":
		return fromEntries(anilistList(ctx, src.SourceRef, listCap))
	case "stremio":
		return fromEntries(addonList(ctx, src.SourceRef, listCap))
	case "person":
		res.name, res.titles, err = s.personTitles(ctx, src.SourceID, src.SourceRef, src.MediaType)
		res.titles = cut(res.titles)
		return res, err
	}
	return s.readTMDB(ctx, src, mt, n)
}

// readTMDB reads a TMDB franchise, list or chart.
func (s *Server) readTMDB(ctx context.Context, src db.CollectionSource, mt string, n int) (res sourceResult, err error) {
	add := func(id int, media, title string, year int, poster, backdrop string, genres []int, adult bool) {
		res.titles = append(res.titles, db.CollectionTitle{TMDBID: id, MediaType: media, Title: title, Year: year,
			PosterPath: poster, BackdropPath: backdrop, GenreIDs: genres, Adult: adult})
	}
	switch src.Source {
	case "collection":
		f, err := s.TMDB.Collection(ctx, src.SourceID)
		if err != nil {
			return res, err
		}
		parts := f.Parts
		sort.SliceStable(parts, func(i, j int) bool {
			a, b := parts[i].ReleaseDate, parts[j].ReleaseDate
			return a != "" && (b == "" || a < b)
		})
		res.name, res.description, res.poster, res.backdrop = f.Name, f.Overview, f.PosterPath, f.BackdropPath
		for _, t := range parts {
			if v := viewOf(t, ""); t.MediaType == "movie" || t.MediaType == "tv" {
				add(v.TMDBID, v.MediaType, v.Title, v.Year, v.PosterPath, v.BackdropPath, t.GenreIDs, t.Adult)
			}
		}
	case "list":
		l, err := s.TMDB.List(ctx, src.SourceID, n)
		if err != nil {
			return res, err
		}
		res.name, res.description = l.Name, l.Description
		for _, t := range l.Items {
			if v := viewOf(t, ""); t.MediaType == "movie" || t.MediaType == "tv" {
				add(v.TMDBID, v.MediaType, v.Title, v.Year, v.PosterPath, v.BackdropPath, t.GenreIDs, t.Adult)
			}
		}
	default:
		if n <= 0 {
			n = chartDefault
		}
		ts, err := s.TMDB.Chart(ctx, src.Source, mt, (n+19)/20)
		if err != nil {
			return res, err
		}
		if len(ts) > n {
			ts = ts[:n]
		}
		res.name = chartName(src.Source, mt)
		for _, t := range ts {
			if v := viewOf(t, ""); t.MediaType == "movie" || t.MediaType == "tv" {
				add(v.TMDBID, v.MediaType, v.Title, v.Year, v.PosterPath, v.BackdropPath, t.GenreIDs, t.Adult)
			}
		}
	}
	return res, nil
}

// syncSources rereads a list collection's sources into it. When one fails
// and the collection already has titles, they're kept as they were; a new
// collection takes what did answer, with a warning.
func (s *Server) syncSources(ctx context.Context, c *db.Collection) (warnings []string, err error) {
	if c.OwnerID != "" && !s.homeOwner(ctx, c.OwnerID) {
		ctx = publicOnly(ctx)
	}
	if !s.TMDB.Enabled() {
		return nil, errors.New("TMDB collections need a TMDB key (Settings)")
	}
	c.HideAdult = c.HideAdult || db.AdultHidden(ctx)
	// Adult titles are saved marked, and left out when the collection is read.
	ctx, cancel := context.WithTimeout(tmdb.WithAdult(ctx, true), 2*time.Minute)
	defer cancel()
	var titles []db.CollectionTitle
	var failed error
	var first sourceResult
	ok := 0
	seen := map[string]bool{}
	for _, src := range allSources(c) {
		var res sourceResult
		err := safe.Call("collection source", func() (err error) {
			res, err = s.readSource(ctx, src, titleCap(c, 0))
			return err
		})
		if err != nil {
			failed = err
			warnings = append(warnings, err.Error())
			continue
		}
		if ok == 0 {
			first = res
		}
		ok++
		if res.unmatched > 0 {
			warnings = append(warnings, fmt.Sprintf("%d titles from %s couldn't be found on TMDB", res.unmatched, res.name))
		}
		for _, t := range res.titles {
			if k := t.MediaType + strconv.Itoa(t.TMDBID); !seen[k] {
				seen[k] = true
				titles = append(titles, t)
			}
		}
	}
	if failed != nil && (ok == 0 || len(c.Titles) > 0) {
		return warnings, failed
	}
	if n := titleCap(c, 0); n > 0 && len(titles) > n {
		titles = titles[:n]
	}
	setIfEmpty := func(dst *string, v string) {
		if *dst == "" {
			*dst = v
		}
	}
	setIfEmpty(&c.Name, first.name)
	setIfEmpty(&c.Description, first.description)
	setIfEmpty(&c.PosterPath, first.poster)
	setIfEmpty(&c.BackdropPath, first.backdrop)
	c.Titles, c.SyncedAt, c.SyncError = titles, db.Now(), ""
	if failed != nil {
		c.SyncError = failed.Error()
	}
	return warnings, nil
}

// syncCollection refreshes a TMDB collection's title list.
func (s *Server) syncCollection(ctx context.Context, c *db.Collection) error {
	_, err := s.syncSources(ctx, c)
	return err
}

// refreshNow syncs a saved collection, stores how it went and tells the
// owner when it starts or stops failing.
func (s *Server) refreshNow(ctx context.Context, c *db.Collection) {
	before := c.SyncError
	syncTries.Store(c.ID, time.Now())
	if err := s.syncCollection(ctx, c); err != nil {
		c.SyncError = err.Error()
		slog.Debug("collection sync", "collection", c.Name, "err", err)
	}
	if err := s.DB.SaveCollectionSync(ctx, c); err != nil {
		slog.Warn("saving a collection sync", "collection", c.Name, "err", err)
		return
	}
	s.recordSync(c, before)
}

func (s *Server) recordSync(c *db.Collection, before string) {
	if c.OwnerID != "" {
		return // whoever added it sees this among their catalogs
	}
	switch {
	case c.SyncError != "":
		s.Ops.Record(ops.Event{Level: ops.Warn, Area: ops.Library, Kind: collectionSyncFailed, Key: c.ID,
			Message: "Couldn't refresh the collection " + c.Name + ": " + c.SyncError,
			Fix:     "Check the list's address and that it's public", Link: "/collections"})
	case before != "":
		s.Ops.Record(ops.Event{Level: ops.Info, Area: ops.Library, Kind: "collection.sync_ok", Key: c.ID, Resolves: collectionSyncFailed,
			Message: "The collection " + c.Name + " refreshed again", Link: "/collections"})
	}
}

// syncRetry is how long a failing collection waits before it's tried again.
const syncRetry = time.Hour

// syncTries is when each collection was last tried.
var syncTries sync.Map

// nextSync is when a collection is due, spread by up to a tenth of its
// interval so they don't all refresh at once.
func nextSync(c *db.Collection) time.Time {
	every := time.Duration(c.Opts().RefreshHours) * time.Hour
	if every <= 0 {
		every = 12 * time.Hour
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(c.ID))
	jitter := time.Duration(h.Sum32()%1000) * (every / 10) / 1000
	due := time.Unix(c.SyncedAt, 0).Add(every + jitter)
	if t, ok := syncTries.Load(c.ID); ok && c.SyncError != "" {
		if retry := t.(time.Time).Add(syncRetry); retry.After(due) {
			due = retry
		}
	}
	return due
}

var collectionSyncRunning atomic.Bool

// syncDue refreshes every list collection that's due, one at a time.
func (s *Server) syncDue(ctx context.Context) {
	cs, err := s.DB.AllCollections(ctx)
	if err != nil {
		return
	}
	for _, c := range cs {
		if ctx.Err() != nil {
			return
		}
		if c.Kind == "tmdb" && !time.Now().Before(nextSync(c)) {
			s.refreshNow(ctx, c)
		}
	}
}

// syncStaleCollections refreshes due collections in the background.
func (s *Server) syncStaleCollections() {
	if !s.TMDB.Enabled() || !collectionSyncRunning.CompareAndSwap(false, true) {
		return
	}
	safe.Go("collection sync", func() {
		defer collectionSyncRunning.Store(false)
		s.syncDue(context.Background())
	})
}

// RunCollectionSync keeps collections refreshed on their schedules, even
// when nobody is browsing, until ctx ends.
func (s *Server) RunCollectionSync(ctx context.Context) {
	tick := time.NewTicker(10 * time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if s.Idle != nil {
			// Not while someone's watching, but never put off for good.
			_ = s.Idle.Wait(ctx, time.Hour)
		}
		if s.TMDB.Enabled() && collectionSyncRunning.CompareAndSwap(false, true) {
			func() {
				defer collectionSyncRunning.Store(false)
				s.syncDue(ctx)
			}()
		}
	}
}
