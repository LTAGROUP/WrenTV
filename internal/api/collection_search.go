package api

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/metadata/tmdb"
	"github.com/LTAGROUP/wrentv/internal/safe"
)

// Franchises the server has no collection for still show up in search, and
// open like any other collection. They're read from TMDB when asked for and
// never saved. To the apps they're ordinary collections, so ones that came
// out before this need no update.

const (
	// tmdbCollectionPrefix marks the id of a collection that's only on TMDB.
	tmdbCollectionPrefix = "tmdb-"
	// collectionSearchTime is how long search waits for TMDB: the server's
	// own collections shouldn't be held up by a slow answer.
	collectionSearchTime = 1500 * time.Millisecond
	collectionSearchMax  = 5
)

// tmdbCollection is a TMDB franchise as a collection, with only the titles
// the caller may see. It's nil when that leaves fewer than two.
func (s *Server) tmdbCollection(ctx context.Context, id int) *db.Collection {
	if id <= 0 || s.TMDB == nil || !s.TMDB.Enabled() {
		return nil
	}
	c := &db.Collection{ID: tmdbCollectionPrefix + strconv.Itoa(id), Kind: "tmdb", ShowMissing: true,
		Rules: db.CollectionRules{Source: "collection", SourceID: id}}
	res, err := s.readSource(ctx, db.CollectionSource{Source: "collection", SourceID: id}, 0)
	if err != nil {
		return nil
	}
	c.Name, c.Description, c.PosterPath, c.BackdropPath, c.Titles = res.name, res.description, res.poster, res.backdrop, res.titles
	if db.RatingLimitFrom(ctx) != nil {
		ok := map[int]bool{}
		for _, v := range s.allowedViews(ctx, uniqueTitles(c)) {
			ok[v.TMDBID] = true
		}
		c.Titles = slices.DeleteFunc(c.Titles, func(t db.CollectionTitle) bool { return !ok[t.TMDBID] })
	}
	if len(c.Titles) < 2 {
		return nil
	}
	return c
}

// searchTMDBCollections finds franchises by name, and the one the best
// matching movie belongs to, leaving out any the server already has a
// collection for (a hidden one stays hidden).
func (s *Server) searchTMDBCollections(r *http.Request, query string, have []*db.Collection) []*db.Collection {
	if s.TMDB == nil || !s.TMDB.Enabled() || len(searchKey(query)) < 2 {
		return nil
	}
	ctx, cancel := context.WithTimeout(r.Context(), collectionSearchTime)
	defer cancel()
	var wg sync.WaitGroup
	var named []tmdb.CollectionRef
	var ofBest int
	run := func(f func()) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer safe.Recover("collection search")
			f()
		}()
	}
	run(func() { named, _ = s.TMDB.SearchCollections(ctx, query) })
	run(func() { ofBest = s.bestMatchCollection(ctx, query) })
	wg.Wait()

	saved := map[int]bool{}
	for _, c := range have {
		if c.Kind == "tmdb" && c.Rules.Source == "collection" {
			saved[c.Rules.SourceID] = true
		}
	}
	// Exact names first, then the best movie's, then TMDB's order.
	slices.SortStableFunc(named, func(a, b tmdb.CollectionRef) int { return nameRank(a.Name, query) - nameRank(b.Name, query) })
	ids := make([]int, 0, len(named)+1)
	for _, n := range named {
		if nameRank(n.Name, query) > 0 && ofBest > 0 && !slices.Contains(ids, ofBest) {
			ids = append(ids, ofBest)
		}
		ids = append(ids, n.ID)
	}
	if ofBest > 0 {
		ids = append(ids, ofBest)
	}
	var pick []int
	for _, id := range ids {
		if id > 0 && !saved[id] && !slices.Contains(pick, id) {
			pick = append(pick, id)
		}
	}
	// A few more than are shown, as some have only one movie.
	pick = pick[:min(len(pick), collectionSearchMax*2)]
	found := make([]*db.Collection, len(pick))
	stream := s.canStream(r)
	for i, id := range pick {
		run(func() {
			c := s.tmdbCollection(ctx, id)
			if c == nil {
				return
			}
			c.ItemCount = len(uniqueTitles(c))
			if !stream {
				// Nothing to play unless the library has some of it.
				items, _, err := s.collectionItems(ctx, r, c, 0)
				if err != nil || len(items) == 0 {
					return
				}
				c.ItemCount = len(items)
			}
			found[i] = c
		})
	}
	wg.Wait()
	found = slices.DeleteFunc(found, func(c *db.Collection) bool { return c == nil })
	return found[:min(len(found), collectionSearchMax)]
}

// bestMatchCollection is the franchise of the movie a search most likely
// means, so "chamber of secrets" finds Harry Potter; 0 for none.
func (s *Server) bestMatchCollection(ctx context.Context, query string) int {
	ts, err := s.TMDB.SearchMulti(ctx, query)
	if err != nil || len(ts) == 0 {
		return 0
	}
	best := viewOf(ts[0], "")
	if best.MediaType != "movie" || !strings.Contains(searchKey(best.Title), searchKey(query)) {
		return 0
	}
	md, err := s.TMDB.Movie(ctx, best.TMDBID)
	if err != nil || md.BelongsToCollection == nil {
		return 0
	}
	return md.BelongsToCollection.ID
}

// nameRank is 0 for a collection called exactly what was searched for, with
// or without "Collection" on the end, and 1 for the rest.
func nameRank(name, query string) int {
	n, q := searchKey(name), searchKey(query)
	if n == q || n == q+"collection" {
		return 0
	}
	return 1
}
