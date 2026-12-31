package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/go-chi/chi/v5"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/metadata/tmdb"
)

// ---------- preferences ----------

func (s *Server) handleGetPrefs(w http.ResponseWriter, r *http.Request) {
	// As they play, so settings don't say Off while the server's language is on.
	p, err := s.playPrefs(r.Context(), principal(r).User.ID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, p)
}

func (s *Server) handlePatchPrefs(w http.ResponseWriter, r *http.Request) {
	uid := principal(r).User.ID
	// The first save keeps the server's languages the viewer has had so far.
	p, err := s.playPrefs(r.Context(), uid)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	var req struct {
		AudioLanguage    *string `json:"audioLanguage"`
		SubtitleLanguage *string `json:"subtitleLanguage"`
		ForcedSubtitles  *bool   `json:"forcedSubtitles"`
		ForeignAudioSubs *bool   `json:"foreignAudioSubtitles"`
		WatchedPercent   *int    `json:"watchedPercent"`
		ContinueAfter    *int    `json:"continueAfter"`
		PosterSize       *string `json:"posterSize"`
		HideWatched      *bool   `json:"hideWatched"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if req.AudioLanguage != nil {
		p.AudioLanguage = db.NormalizeLang(*req.AudioLanguage)
	}
	if req.SubtitleLanguage != nil {
		p.SubtitleLanguage = db.NormalizeLang(*req.SubtitleLanguage)
	}
	if req.ForcedSubtitles != nil {
		p.ForcedSubtitles = *req.ForcedSubtitles
	}
	if req.ForeignAudioSubs != nil {
		p.ForeignAudioSubtitles = *req.ForeignAudioSubs
	}
	if req.WatchedPercent != nil {
		if *req.WatchedPercent < 50 || *req.WatchedPercent > 98 {
			writeErr(w, 400, "watchedPercent must be between 50 and 98")
			return
		}
		p.WatchedPercent = *req.WatchedPercent
	}
	if req.ContinueAfter != nil {
		if *req.ContinueAfter < 10 || *req.ContinueAfter > 1800 {
			writeErr(w, 400, "continueAfter must be between 10 and 1800 seconds")
			return
		}
		p.ContinueAfter = *req.ContinueAfter
	}
	if req.HideWatched != nil {
		p.HideWatched = *req.HideWatched
	}
	if req.PosterSize != nil {
		switch *req.PosterSize {
		case "small", "medium", "large":
			p.PosterSize = *req.PosterSize
		default:
			writeErr(w, 400, "posterSize must be small, medium or large")
			return
		}
	}
	if err := s.DB.SetPrefs(r.Context(), uid, p); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, p)
}

// ---------- genres ----------

// libraryScope is the caller's accessible libraries, narrowed to ?libraryId.
func (s *Server) libraryScope(r *http.Request) ([]string, error) {
	_, ids, err := s.visibleLibraries(r)
	if err != nil {
		return nil, err
	}
	if lid := r.URL.Query().Get("libraryId"); lid != "" {
		for _, id := range ids {
			if id == lid {
				return []string{lid}, nil
			}
		}
		return []string{}, nil
	}
	return ids, nil
}

func (s *Server) handleGenres(w http.ResponseWriter, r *http.Request) {
	ids, err := s.libraryScope(r)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	gs, err := s.DB.GenreCounts(r.Context(), ids)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, gs)
}

func (s *Server) handleGenreItems(w http.ResponseWriter, r *http.Request) {
	g := r.URL.Query().Get("genre")
	if g == "" {
		writeErr(w, 400, "genre required")
		return
	}
	ids, err := s.libraryScope(r)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	kind := "movie,show"
	if k := r.URL.Query().Get("kind"); k == "movie" || k == "show" {
		kind = k
	}
	items, total, err := s.DB.QueryItems(r.Context(), db.ItemQuery{LibraryIDs: ids, Kind: kind, Genre: g, Sort: r.URL.Query().Get("sort"),
		Limit: queryInt(r, "limit", 5000), UserID: principal(r).User.ID, Unwatched: r.URL.Query().Get("unwatched") == "1"})
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"items": nonNil(items), "total": total})
}

// ---------- collections ----------

// collectionItems resolves a collection to the library items the caller can
// see, plus (for TMDB sources) the titles the server doesn't have.
func (s *Server) collectionItems(ctx context.Context, r *http.Request, c *db.Collection, limit int) ([]*db.Item, []titleView, error) {
	q, err := s.collectionQuery(r, c, limit)
	if err != nil {
		return nil, nil, err
	}
	if c.Kind == "tmdb" {
		return s.tmdbCollectionItems(ctx, r, c, q)
	}
	most := q.Limit
	if filtersItems(c) {
		q.Limit = 0 // count after leaving things out
	}
	items, _, err := s.DB.QueryItems(ctx, q)
	if filtersItems(c) {
		items = slices.DeleteFunc(items, func(it *db.Item) bool { return !keepItem(c, it) })
		if most > 0 && len(items) > most {
			items = items[:most]
		}
	}
	return nonNil(items), []titleView{}, err
}

// collectionQuery is the library query for a collection's items, up to
// limit (or the collection's own limit). A TMDB collection's has only its
// libraries, sort and limit: its titles say which items.
func (s *Server) collectionQuery(r *http.Request, c *db.Collection, limit int) (db.ItemQuery, error) {
	_, ids, err := s.visibleLibraries(r)
	if err != nil {
		return db.ItemQuery{}, err
	}
	if c.LibraryID != "" {
		scoped := []string{}
		for _, id := range ids {
			if id == c.LibraryID {
				scoped = append(scoped, id)
			}
		}
		ids = scoped
	}
	if c.ItemLimit > 0 && (limit <= 0 || c.ItemLimit < limit) {
		limit = c.ItemLimit
	}
	uid := principal(r).User.ID
	q := db.ItemQuery{LibraryIDs: ids, Kind: "movie,show", Sort: c.Sort, Limit: limit, UserID: uid}
	if c.Kind != "tmdb" {
		q.ExcludeGenres = excludeOf(c).Genres
	}
	switch c.Kind {
	case "manual":
		q.CollectionID = c.ID
		if q.Sort == "" {
			q.Sort = "custom"
		}
	case "smart":
		ru := c.Rules
		if ru.Kind == "movie" || ru.Kind == "show" {
			q.Kind = ru.Kind
		}
		q.AnyGenres, q.ExcludeGenres = ru.Genres, append(slices.Clone(ru.ExcludeGenres), q.ExcludeGenres...)
		q.YearFrom, q.YearTo, q.MinRating = ru.YearFrom, ru.YearTo, ru.MinRating
		q.ContentRatings, q.Unwatched, q.MinHeight, q.HDR = ru.ContentRatings, ru.Unwatched, ru.MinHeight, ru.HDR
		q.Search = ru.TitleContains
		if ru.AddedDays > 0 {
			q.AddedSince = time.Now().AddDate(0, 0, -ru.AddedDays).Unix()
		}
	}
	return q, nil
}

// collectionTitles is every title of a TMDB collection in its own order,
// linked to the library items the caller can see.
func (s *Server) collectionTitles(ctx context.Context, r *http.Request, c *db.Collection) []titleView {
	views := s.linkLibrary(ctx, r, uniqueTitles(c), false)
	if filtersItems(c) {
		// Some rules can only be checked against the library's copy.
		views = slices.DeleteFunc(views, func(v titleView) bool {
			if v.Item == nil {
				return c.Rules.MaxMinutes > 0
			}
			return !keepItem(c, v.Item)
		})
	}
	return nonNil(views)
}

// uniqueTitles is a TMDB collection's titles in order, not yet linked to
// the library.
func uniqueTitles(c *db.Collection) []titleView {
	views := make([]titleView, 0, len(c.Titles))
	seen := map[string]bool{}
	exclude := excludeOf(c)
	for _, t := range c.Titles {
		if !keepTitle(exclude, t) || (c.HideAdult && t.Adult) {
			continue
		}
		// Lists can name a title twice; it's shown once.
		k := t.MediaType + strconv.Itoa(t.TMDBID)
		if seen[k] {
			continue
		}
		seen[k] = true
		views = append(views, titleView{TMDBID: t.TMDBID, MediaType: t.MediaType, Title: t.Title, Year: t.Year, PosterPath: t.PosterPath, BackdropPath: t.BackdropPath})
	}
	return views
}

// canStream reports whether the caller can play titles the server doesn't
// have. Then a TMDB collection holds everything in it.
func (s *Server) canStream(r *http.Request) bool {
	return s.limitsFor(principal(r).User).CanStream
}

func (s *Server) tmdbCollectionItems(ctx context.Context, r *http.Request, c *db.Collection, q db.ItemQuery) ([]*db.Item, []titleView, error) {
	// linkLibrary uses every accessible library; respect the collection's own scope.
	views := s.collectionTitles(ctx, r, c)
	streaming := s.canStream(r)
	var items []*db.Item
	missing := []titleView{}
	for _, v := range views {
		switch {
		case v.Item != nil && !keepItem(c, v.Item):
		case v.Item == nil && c.Rules.MaxMinutes > 0:
		case v.Item == nil:
			missing = append(missing, v)
		case streaming || len(q.LibraryIDs) == 0 || containsStr(q.LibraryIDs, v.Item.LibraryID):
			items = append(items, v.Item)
		}
	}
	if q.Sort != "" && q.Sort != "custom" {
		sortItems(items, q.Sort)
	}
	if q.Limit > 0 && len(items) > q.Limit {
		items = items[:q.Limit]
	}
	if !c.ShowMissing && !streaming {
		missing = []titleView{}
	}
	return nonNil(items), missing, nil
}

func sortItems(items []*db.Item, by string) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		switch by {
		case "added":
			return a.AddedAt > b.AddedAt
		case "year":
			return a.Year > b.Year
		case "year_asc":
			return a.Year < b.Year
		case "rating":
			return a.Rating > b.Rating
		}
		return db.SortTitle(a.Title) < db.SortTitle(b.Title)
	})
}

func containsStr(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// visibleCollection reports whether the caller may see a collection now.
// Admins see every one in the libraries they can reach, to manage them.
func visibleCollection(r *http.Request, c *db.Collection) bool {
	p := principal(r)
	// A personal catalog is only its owner's, even to an admin looking at
	// that viewer's pages.
	if c.OwnerID != "" && (c.OwnerID != p.User.ID || p.User.Kids || lookingIn(r)) {
		return false
	}
	if c.OnlyAdult() || (c.LibraryID != "" && !p.CanAccess(c.LibraryID)) {
		return false
	}
	return p.IsAdmin() || (c.ActiveOn(time.Now()) && c.For(p.User.ID, p.User.AccountID))
}

func (s *Server) handleCollections(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	cs, err := s.DB.CollectionsFor(ctx, principal(r).User.ID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	s.syncStaleCollections()
	lib := r.URL.Query().Get("libraryId")
	// ?q= finds collections by name, as search does.
	q := searchKey(r.URL.Query().Get("q"))
	out := []*db.Collection{}
	for _, c := range cs {
		if !visibleCollection(r, c) || (lib != "" && c.LibraryID != "" && c.LibraryID != lib) {
			continue
		}
		if q != "" && !strings.Contains(searchKey(c.Name), q) {
			continue
		}
		items, _, err := s.collectionItems(ctx, r, c, 0)
		if err != nil {
			continue
		}
		// A collection that applies to all libraries shows under a library
		// only when it has something from it.
		if lib != "" && c.LibraryID == "" {
			n := 0
			for _, it := range items {
				if it.LibraryID == lib {
					n++
				}
			}
			if n == 0 {
				continue
			}
		}
		c.ItemCount = len(items)
		if c.Kind == "tmdb" && s.canStream(r) {
			c.ItemCount = len(uniqueTitles(c))
			if c.ItemLimit > 0 {
				c.ItemCount = min(c.ItemCount, c.ItemLimit)
			}
		}
		c.Active = c.ActiveOn(time.Now())
		if c.PosterPath == "" && len(items) > 0 {
			c.PosterPath = items[0].PosterPath
		}
		if c.BackdropPath == "" && len(items) > 0 {
			c.BackdropPath = items[0].BackdropPath
		}
		if c.ItemCount == 0 && !principal(r).IsAdmin() {
			continue
		}
		c.Group = c.GroupOf()
		c.Posters = tilePosters(c, items, s.canStream(r))
		out = append(out, shownCollection(r, c))
	}
	// Grouped into shelves, each in the usual order.
	sort.SliceStable(out, func(i, j int) bool { return db.GroupRank(out[i].Group) < db.GroupRank(out[j].Group) })
	if q != "" && lib == "" {
		name := r.URL.Query().Get("q")
		for _, c := range s.searchTMDBCollections(r, name, cs) {
			c.Active, c.Group = true, c.GroupOf()
			out = append(out, shownCollection(r, c))
		}
		sort.SliceStable(out, func(i, j int) bool { return nameRank(out[i].Name, name) < nameRank(out[j].Name, name) })
	}
	writeJSON(w, 200, out)
}

func (s *Server) collectionFor(r *http.Request) (*db.Collection, bool) {
	id := chi.URLParam(r, "id")
	if n, ok := strings.CutPrefix(id, tmdbCollectionPrefix); ok {
		tid, _ := strconv.Atoi(n)
		// One saved since it was found opens as saved, or not at all if it's
		// hidden from this viewer.
		if c, err := s.DB.CollectionByTMDB(r.Context(), "collection", tid); err == nil {
			return c, visibleCollection(r, c)
		}
		c := s.tmdbCollection(r.Context(), tid)
		return c, c != nil
	}
	c, err := s.DB.GetCollection(r.Context(), id)
	if err != nil || !visibleCollection(r, c) {
		return nil, false
	}
	return c, true
}

func (s *Server) handleCollection(w http.ResponseWriter, r *http.Request) {
	c, ok := s.collectionFor(r)
	if !ok {
		writeErr(w, 404, "collection not found")
		return
	}
	if srt := r.URL.Query().Get("sort"); srt != "" {
		c.Sort = srt
	}
	// Apps that page ask for a limit; older ones get everything at once.
	if r.URL.Query().Get("limit") == "" {
		s.writeWholeCollection(w, r, c)
		return
	}
	offset := max(queryInt(r, "offset", 0), 0)
	limit := min(max(queryInt(r, "limit", 40), 1), collectionPageMax)
	entries, total, label, err := s.collectionEntries(r.Context(), r, c, offset, limit)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	c.ItemCount = total
	c.Active = c.ActiveOn(time.Now())
	if c.BackdropPath == "" {
		for _, e := range entries {
			if e.BackdropPath != "" {
				c.BackdropPath = e.BackdropPath
				break
			}
		}
	}
	writeJSON(w, 200, map[string]any{"collection": shownCollection(r, c), "entries": entries, "total": total, "offset": offset, "countLabel": label})
}

// writeWholeCollection is a collection's items, and its titles when
// streaming, all at once.
func (s *Server) writeWholeCollection(w http.ResponseWriter, r *http.Request, c *db.Collection) {
	items, missing, err := s.collectionItems(r.Context(), r, c, 0)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	c.ItemCount = len(items)
	resp := map[string]any{"items": items, "missing": missing}
	// When streaming, a TMDB collection is everything in it, in its order.
	if c.Kind == "tmdb" && s.canStream(r) {
		titles := s.collectionTitles(r.Context(), r, c)
		if c.ItemLimit > 0 && len(titles) > c.ItemLimit {
			titles = titles[:c.ItemLimit]
		}
		resp["titles"] = titles
		c.ItemCount = len(titles)
		for _, t := range titles {
			if c.BackdropPath == "" && t.BackdropPath != "" {
				c.BackdropPath = t.BackdropPath
			}
		}
	}
	c.Active = c.ActiveOn(time.Now())
	if c.BackdropPath == "" {
		for _, it := range items {
			if it.BackdropPath != "" {
				c.BackdropPath = it.BackdropPath
				break
			}
		}
	}
	resp["collection"] = shownCollection(r, c)
	writeJSON(w, 200, resp)
}

// collectionPageMax is the most entries a collection page sends at once.
const collectionPageMax = 200

// collectionEntries is one page of a collection's shelf, from offset: its
// titles in order when streaming (a TMDB collection is all of them then),
// else its library items followed by the titles the server doesn't have.
// Library items come as views carrying the item. A first page that's most
// of the collection is all of it, so a small one loads at once. It also
// returns how many there are, and that count as the page shows it.
func (s *Server) collectionEntries(ctx context.Context, r *http.Request, c *db.Collection, offset, limit int) ([]titleView, int, string, error) {
	window := func(total int) (int, int) {
		from := min(offset, total)
		to := min(from+limit, total)
		if offset == 0 && total <= limit*3/2 {
			to = total
		}
		return from, to
	}
	plural := func(n int, one string) string {
		if n == 1 {
			return "1 " + one
		}
		return strconv.Itoa(n) + " " + one + "s"
	}
	switch {
	case c.Kind == "tmdb" && s.canStream(r):
		views, linked := uniqueTitles(c), false
		if filtersItems(c) {
			views, linked = s.collectionTitles(ctx, r, c), true
		}
		if c.ItemLimit > 0 && len(views) > c.ItemLimit {
			views = views[:c.ItemLimit]
		}
		// Titles and years are known without the library; other orders
		// need every title linked first.
		switch c.Sort {
		case "", "custom":
		case "title", "year", "year_asc":
			sortViews(views, c.Sort)
		default:
			if !linked {
				views = s.linkLibrary(ctx, r, views, false)
			}
			sortViews(views, c.Sort)
			linked = true
		}
		from, to := window(len(views))
		page := views[from:to]
		if !linked {
			page = s.linkLibrary(ctx, r, page, false)
		}
		return nonNil(page), len(views), plural(len(views), "title"), nil
	case c.Kind == "tmdb":
		items, missing, err := s.collectionItems(ctx, r, c, 0)
		if err != nil {
			return nil, 0, "", err
		}
		all := make([]titleView, 0, len(items)+len(missing))
		for _, it := range items {
			all = append(all, itemView(it))
		}
		all = append(all, missing...)
		label := strconv.Itoa(len(items)) + " in your library"
		if len(missing) > 0 {
			label += " · " + strconv.Itoa(len(missing)) + " not"
		}
		from, to := window(len(all))
		return all[from:to], len(all), label, nil
	}
	if filtersItems(c) {
		items, _, err := s.collectionItems(ctx, r, c, 0)
		if err != nil {
			return nil, 0, "", err
		}
		from, to := window(len(items))
		out := make([]titleView, 0, to-from)
		for _, it := range items[from:to] {
			out = append(out, itemView(it))
		}
		return out, len(items), strconv.Itoa(len(items)) + " in your library", nil
	}
	q, err := s.collectionQuery(r, c, 0)
	if err != nil {
		return nil, 0, "", err
	}
	q.Offset, q.Limit = offset, limit
	if offset == 0 {
		q.Limit = limit * 3 / 2
	}
	if c.ItemLimit > 0 {
		q.Limit = max(min(q.Limit, c.ItemLimit-offset), 0)
	}
	var items []*db.Item
	total := 0
	if q.Limit > 0 {
		if items, total, err = s.DB.QueryItems(ctx, q); err != nil {
			return nil, 0, "", err
		}
	}
	if c.ItemLimit > 0 {
		total = min(total, c.ItemLimit)
	}
	if !(offset == 0 && total <= limit*3/2) && len(items) > limit {
		items = items[:limit]
	}
	out := make([]titleView, 0, len(items))
	for _, it := range items {
		out = append(out, itemView(it))
	}
	return out, total, strconv.Itoa(total) + " in your library", nil
}

// itemView is a library item as an entry of a collection's shelf.
func itemView(it *db.Item) titleView {
	return titleView{TMDBID: it.TMDBID, MediaType: it.Kind, Title: it.Title, Year: it.Year, Overview: it.Overview,
		PosterPath: it.PosterPath, BackdropPath: it.BackdropPath, Rating: it.Rating, Item: it}
}

// sortViews orders a collection's titles: by title, year (newest or
// oldest first), rating or when the library added them.
func sortViews(views []titleView, by string) {
	rating := func(v titleView) float64 {
		if v.Item != nil && v.Item.Rating > 0 {
			return v.Item.Rating
		}
		return v.Rating
	}
	added := func(v titleView) int64 {
		if v.Item != nil {
			return v.Item.AddedAt
		}
		return 0
	}
	year := func(v titleView, none int) int {
		if v.Year == 0 {
			return none
		}
		return v.Year
	}
	sort.SliceStable(views, func(i, j int) bool {
		a, b := views[i], views[j]
		switch by {
		case "year":
			return year(a, 0) > year(b, 0)
		case "year_asc":
			return year(a, 9999) < year(b, 9999)
		case "rating":
			return rating(a) > rating(b)
		case "added":
			return added(a) > added(b)
		}
		return db.SortTitle(a.Title) < db.SortTitle(b.Title)
	})
}

// searchKey is a name lowercased with only its letters and digits, so
// "spiderman" finds "Spider-Man".
func searchKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

type collectionReq struct {
	Name         *string             `json:"name"`
	Description  *string             `json:"description"`
	Kind         *string             `json:"kind"`
	Rules        *db.CollectionRules `json:"rules"`
	LibraryID    *string             `json:"libraryId"`
	PosterPath   *string             `json:"posterPath"`
	Sort         *string             `json:"sort"`
	ItemLimit    *int                `json:"itemLimit"`
	ShowOnHome   *bool               `json:"showOnHome"`
	HomeOrder    *int                `json:"homeOrder"`
	ShowMissing  *bool               `json:"showMissing"`
	ShowInLib    *bool               `json:"showInLibrary"`
	LibraryOrder *int                `json:"libraryOrder"`
	VisibleFrom  *string             `json:"visibleFrom"`
	VisibleUntil *string             `json:"visibleUntil"`
	ItemIDs      []string            `json:"itemIds"`
	// BackdropPath and Options are for the console's editor.
	BackdropPath *string               `json:"backdropPath"`
	Options      *db.CollectionOptions `json:"options"`
}

func (req collectionReq) apply(c *db.Collection) error {
	set := func(dst *string, v *string) {
		if v != nil {
			*dst = strings.TrimSpace(*v)
		}
	}
	set(&c.Name, req.Name)
	set(&c.Description, req.Description)
	set(&c.Kind, req.Kind)
	set(&c.LibraryID, req.LibraryID)
	set(&c.PosterPath, req.PosterPath)
	set(&c.Sort, req.Sort)
	set(&c.VisibleFrom, req.VisibleFrom)
	set(&c.VisibleUntil, req.VisibleUntil)
	if req.BackdropPath != nil {
		if p := strings.TrimSpace(*req.BackdropPath); p == "" || tmdbImagePath.MatchString(p) {
			c.BackdropPath = p
		} else {
			return errors.New("the backdrop must be a TMDB image path, like /abc123.jpg")
		}
	}
	if req.Rules != nil {
		c.Rules = *req.Rules
	}
	if req.ItemLimit != nil {
		c.ItemLimit = max(0, *req.ItemLimit)
	}
	if req.ShowOnHome != nil {
		c.ShowOnHome = *req.ShowOnHome
	}
	if req.HomeOrder != nil {
		c.HomeOrder = *req.HomeOrder
	}
	if req.ShowMissing != nil {
		c.ShowMissing = *req.ShowMissing
	}
	if req.ShowInLib != nil {
		c.ShowInLibrary = *req.ShowInLib
	}
	if req.LibraryOrder != nil {
		c.LibraryOrder = *req.LibraryOrder
	}
	if req.Options != nil {
		o, err := cleanOptions(c.Kind, req.Options)
		if err != nil {
			return err
		}
		c.Options = o
	}
	if c.Opts().WatchOrder {
		// Watch order is the list's own; a library rule's is oldest first.
		switch {
		case c.Kind != "smart":
			c.Sort = ""
		case c.Sort == "":
			c.Sort = "year_asc"
		}
	}
	switch {
	case c.Name == "" && c.Kind != "tmdb":
		return errors.New("name required")
	case c.Kind != "manual" && c.Kind != "smart" && c.Kind != "tmdb":
		return errors.New(`kind must be "manual", "smart" or "tmdb"`)
	case c.Kind == "tmdb" && c.Rules.Source == "":
		return errors.New("a source is required")
	case c.Kind == "tmdb" && externalRef(c.Rules) != nil:
		return externalRef(c.Rules)
	case (c.VisibleFrom == "") != (c.VisibleUntil == ""):
		return errors.New("set both visibility dates, or neither")
	}
	for _, d := range []string{c.VisibleFrom, c.VisibleUntil} {
		if d != "" {
			if _, err := time.Parse("01-02", d); err != nil {
				return errors.New("visibility dates must be MM-DD")
			}
		}
	}
	return nil
}

// sharedCollection is the collection an admin's request is about. The
// catalogs people added for themselves aren't theirs to change.
func (s *Server) sharedCollection(r *http.Request) (*db.Collection, error) {
	c, err := s.DB.GetCollection(r.Context(), chi.URLParam(r, "id"))
	if err == nil && c.OwnerID != "" {
		return nil, db.ErrNotFound
	}
	return c, err
}

func (s *Server) handleCreateCollection(w http.ResponseWriter, r *http.Request) {
	var req collectionReq
	if err := decode(r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	c := &db.Collection{Kind: "manual"}
	if err := req.apply(c); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if err := restoreRefs(c, nil); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	ownWatchlist(r, c, db.CollectionRules{})
	ownSourceWatchlists(r, c, nil)
	s.resolveExclude(r.Context(), c)
	if c.Kind == "tmdb" {
		if err := s.syncCollection(r.Context(), c); err != nil {
			writeErr(w, 502, err.Error())
			return
		}
	}
	if err := s.DB.SaveCollection(r.Context(), c); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if len(req.ItemIDs) > 0 && c.Kind == "manual" {
		if err := s.DB.AddToCollection(r.Context(), c.ID, req.ItemIDs); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
	}
	writeJSON(w, 201, shownCollection(r, c))
}

func (s *Server) handleUpdateCollection(w http.ResponseWriter, r *http.Request) {
	c, err := s.sharedCollection(r)
	if err != nil {
		writeErr(w, 404, "collection not found")
		return
	}
	var req collectionReq
	if err := decode(r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	before, beforeSources := c.Rules, allSources(c)
	if err := req.apply(c); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if err := restoreRefs(c, beforeSources); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	ownWatchlist(r, c, before)
	ownSourceWatchlists(r, c, beforeSources)
	if req.Options != nil {
		s.resolveExclude(r.Context(), c)
	}
	if c.Kind == "tmdb" && !slices.Equal(beforeSources, allSources(c)) {
		if err := s.syncCollection(r.Context(), c); err != nil {
			writeErr(w, 502, err.Error())
			return
		}
	}
	if err := s.DB.SaveCollection(r.Context(), c); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, shownCollection(r, c))
}

func (s *Server) handleDeleteCollection(w http.ResponseWriter, r *http.Request) {
	c, err := s.sharedCollection(r)
	if err != nil {
		w.WriteHeader(http.StatusNoContent) // gone already
		return
	}
	if err := s.DB.DeleteCollection(r.Context(), c.ID); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleCollectionAdd(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ItemIDs []string `json:"itemIds"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	c, err := s.sharedCollection(r)
	if err != nil || c.Kind != "manual" {
		writeErr(w, 404, "manual collection not found")
		return
	}
	if err := s.DB.AddToCollection(r.Context(), c.ID, req.ItemIDs); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleCollectionRemove(w http.ResponseWriter, r *http.Request) {
	if err := s.DB.RemoveFromCollection(r.Context(), chi.URLParam(r, "id"), chi.URLParam(r, "itemId")); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleCollectionOrder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ItemIDs []string `json:"itemIds"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if err := s.DB.ReorderCollection(r.Context(), chi.URLParam(r, "id"), req.ItemIDs); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleSyncCollection(w http.ResponseWriter, r *http.Request) {
	c, err := s.sharedCollection(r)
	if err != nil {
		writeErr(w, 404, "collection not found")
		return
	}
	if c.Kind == "tmdb" {
		s.refreshNow(r.Context(), c)
	}
	writeJSON(w, 200, shownCollection(r, c))
}

// handleItemCollections lists the manual collections containing an item.
func (s *Server) handleItemCollections(w http.ResponseWriter, r *http.Request) {
	it, ok := s.itemFor(r)
	if !ok {
		writeErr(w, 404, "item not found")
		return
	}
	ids, err := s.DB.CollectionsWithItem(r.Context(), it.ID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, ids)
}

func (s *Server) handleSearchFranchises(w http.ResponseWriter, r *http.Request) {
	if !s.TMDB.Enabled() {
		writeErr(w, 400, "add a TMDB key in Settings first")
		return
	}
	res, err := s.TMDB.SearchCollections(r.Context(), r.URL.Query().Get("q"))
	if err != nil {
		writeErr(w, 502, err.Error())
		return
	}
	writeJSON(w, 200, nonNil(res))
}

// ownWatchlist ties a collection made of a tracker's watchlist to the account
// of the admin who picked it; it stays with them until the source changes.
func ownWatchlist(r *http.Request, c *db.Collection, before db.CollectionRules) {
	ru := &c.Rules
	switch {
	case !ru.IsWatchlist():
		ru.SimklUser = ""
	case before.Source == ru.Source && before.SourceRef == ru.SourceRef && before.SimklUser != "":
		ru.SimklUser = before.SimklUser
	default:
		ru.SimklUser = principal(r).User.ID
	}
}

func chartName(source, mt string) string {
	kind := "Movies"
	if mt == "tv" {
		kind = "Shows"
	}
	switch source {
	case "trending":
		return "Trending " + kind
	case "popular":
		return "Popular " + kind
	case "top_rated":
		return "Top Rated " + kind
	case "now_playing":
		return "In Theaters"
	case "upcoming":
		return "Coming Soon"
	case "airing":
		return "On the Air"
	}
	return "TMDB " + kind
}

// handleAutoFranchises creates a TMDB collection for every franchise with at
// least two movies in the library (like Plex's automatic collections).
func (s *Server) handleAutoFranchises(w http.ResponseWriter, r *http.Request) {
	if !s.TMDB.Enabled() {
		writeErr(w, 400, "add a TMDB key in Settings first")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Minute)
	defer cancel()
	movies, _, err := s.DB.QueryItems(ctx, db.ItemQuery{Kind: "movie"})
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	type group struct {
		ref  *tmdb.CollectionRef
		libs map[string]bool
		n    int
	}
	groups := map[int]*group{}
	for _, m := range movies {
		if m.TMDBID <= 0 {
			continue
		}
		md, err := s.TMDB.Movie(ctx, m.TMDBID) // cached from the scan
		if err != nil || md.BelongsToCollection == nil {
			continue
		}
		g := groups[md.BelongsToCollection.ID]
		if g == nil {
			g = &group{ref: md.BelongsToCollection, libs: map[string]bool{}}
			groups[g.ref.ID] = g
		}
		g.libs[m.LibraryID] = true
		g.n++
	}
	created := 0
	for id, g := range groups {
		if g.n < 2 {
			continue
		}
		if _, err := s.DB.CollectionByTMDB(ctx, "collection", id); err == nil {
			continue
		}
		c := &db.Collection{Kind: "tmdb", Name: g.ref.Name, PosterPath: g.ref.PosterPath, BackdropPath: g.ref.BackdropPath,
			ShowMissing: true, Rules: db.CollectionRules{Source: "collection", SourceID: id}}
		if len(g.libs) == 1 {
			for l := range g.libs {
				c.LibraryID = l
			}
		}
		if err := s.syncCollection(ctx, c); err != nil {
			continue
		}
		if s.DB.SaveCollection(ctx, c) == nil {
			created++
		}
	}
	writeJSON(w, 200, map[string]int{"created": created})
}

// ownSourceWatchlists does for combined sources what ownWatchlist does for
// the main one.
func ownSourceWatchlists(r *http.Request, c *db.Collection, before []db.CollectionSource) {
	if c.Options == nil {
		return
	}
	for i := range c.Options.Sources {
		src := &c.Options.Sources[i]
		switch {
		case !rulesOf(*src).IsWatchlist():
			src.SimklUser = ""
		default:
			src.SimklUser = principal(r).User.ID
			for _, b := range before {
				if b.Source == src.Source && b.SourceRef == src.SourceRef && b.SimklUser != "" {
					src.SimklUser = b.SimklUser
				}
			}
		}
	}
}

// homeCollections are the collections promoted to the home screen.
func (s *Server) homeCollections(ctx context.Context, r *http.Request) []map[string]any {
	out := []map[string]any{}
	cs, err := s.DB.CollectionsFor(ctx, principal(r).User.ID)
	if err != nil {
		return out
	}
	s.syncStaleCollections()
	for _, c := range cs {
		if !c.ShowOnHome || !rowCollection(r, c) {
			continue
		}
		items, missing, err := s.collectionItems(ctx, r, c, 24)
		if err != nil || len(items) == 0 {
			continue
		}
		c.ItemCount = len(items)
		c.Active = true
		if len(missing) > 12 {
			missing = missing[:12]
		}
		out = append(out, map[string]any{"collection": shownCollection(r, c), "items": startAtUpNext(c, items), "missing": missing})
	}
	return out
}

// handleLibraryRows lists the collections shown as rows on a library's
// page, in the admin's order, each with its first titles.
func (s *Server) handleLibraryRows(w http.ResponseWriter, r *http.Request) {
	ctx, lib := r.Context(), chi.URLParam(r, "id")
	if !principal(r).CanAccess(lib) {
		writeErr(w, 404, "library not found")
		return
	}
	cs, err := s.DB.ListCollections(ctx)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	s.syncStaleCollections()
	sort.SliceStable(cs, func(i, j int) bool { return cs[i].LibraryOrder < cs[j].LibraryOrder })
	out := []map[string]any{}
	for _, c := range cs {
		if !c.ShowInLibrary || c.LibraryID != lib || !rowCollection(r, c) {
			continue
		}
		items, missing, err := s.collectionItems(ctx, r, c, 30)
		if err != nil || len(items)+len(missing) == 0 {
			continue
		}
		c.ItemCount, c.Active = len(items), true
		if len(missing) > 30 {
			missing = missing[:30]
		}
		out = append(out, map[string]any{"collection": shownCollection(r, c), "items": startAtUpNext(c, items), "missing": missing})
	}
	writeJSON(w, 200, out)
}

// handleLibraryRowsOrder sets which collections are rows on a library's
// page and their order: the listed ones, top to bottom; the rest are off.
func (s *Server) handleLibraryRowsOrder(w http.ResponseWriter, r *http.Request) {
	ctx, lib := r.Context(), chi.URLParam(r, "id")
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	cs, err := s.DB.ListCollections(ctx)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	pos := map[string]int{}
	for i, id := range req.IDs {
		pos[id] = i + 1
	}
	for _, c := range cs {
		n, on := pos[c.ID]
		if !on && !(c.ShowInLibrary && c.LibraryID == lib) {
			continue
		}
		if on {
			c.LibraryID = lib
		}
		c.ShowInLibrary, c.LibraryOrder = on, n
		if err := s.DB.SaveCollection(ctx, c); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- stats ----------

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	days := queryInt(r, "days", 30)
	if days < 1 || days > 365 {
		days = 30
	}
	tz := queryInt(r, "tz", 0)
	// Day buckets start at local midnight `days-1` days ago.
	loc := time.FixedZone("client", tz)
	now := time.Now().In(loc)
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, -(days - 1))
	since := start.Unix()
	stats, err := s.DB.Stats(ctx, since, days, tz)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	lib, err := s.DB.LibraryStats(ctx)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	recent, _ := s.DB.RecentHistory(ctx, since, "", 25)
	added, _ := s.DB.RecentlyAdded(ctx, 24)
	writeJSON(w, 200, map[string]any{"days": days, "stats": stats, "library": lib, "nowPlaying": s.nowPlayingFor(r), "recent": recent,
		"recentlyAdded": added})
}

// tilePosters are the posters of a collection's first few titles, so its tile
// can show them without asking for its page.
func tilePosters(c *db.Collection, items []*db.Item, canStream bool) []string {
	const n = 3
	var out []string
	add := func(p string) {
		if p != "" && len(out) < n && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	// Someone who streams sees all of a list, whether it's in the library or not.
	if c.Kind == "tmdb" && canStream {
		for _, t := range uniqueTitles(c) {
			add(t.PosterPath)
		}
	}
	for _, it := range items {
		add(it.PosterPath)
	}
	return out
}
