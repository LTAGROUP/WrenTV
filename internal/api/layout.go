package api

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/images"
	"github.com/LTAGROUP/wrentv/internal/metadata/tmdb"
	"github.com/LTAGROUP/wrentv/internal/safe"
)

// Pages are made of rows: built-in shelves (Continue Watching, a TMDB
// chart), hub categories (one row of hub tiles), single hubs and
// collections. Each page has a layout: the user's own, else the admin's
// default, else the built-in one below.

// layoutRow is one resolved row of a page.
type layoutRow struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"` // "landscape", "items", "titles", "hubs" or "collection"
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
	// Items are library items, Titles TMDB titles linked to the library.
	Items      []*db.Item     `json:"items,omitempty"`
	Titles     []titleView    `json:"titles,omitempty"`
	Hubs       []hubCard      `json:"hubs,omitempty"`
	Style      string         `json:"style,omitempty"` // a hub row's "tiles" or "logos"
	Collection *db.Collection `json:"collection,omitempty"`
	Missing    []titleView    `json:"missing,omitempty"`
	Ranked     bool           `json:"ranked,omitempty"`
	// More: a collection row has more than it shows.
	More bool `json:"more,omitempty"`
	// HubID is set on a single hub's row, which opens the hub.
	HubID string `json:"hubId,omitempty"`
	// Why says why the row shows, in the console's preview only.
	Why string `json:"why,omitempty"`

	// pool is every title the row could show, in its order: more than it
	// does, so ones an earlier row has can be passed over. Set for the rows
	// that suggest titles rather than list the viewer's own.
	pool []titleView
	// itemPool is the same for a row picked from the library.
	itemPool []*db.Item
}

// hubCard is a hub as a tile in a row.
type hubCard struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Kind         string `json:"kind"`
	Tagline      string `json:"tagline,omitempty"`
	BackdropPath string `json:"backdropPath,omitempty"`
	LogoPath     string `json:"logoPath,omitempty"`
	Color        string `json:"color,omitempty"`
}

// pageScope is the page a layout belongs to and the libraries it draws on.
type pageScope struct {
	key  string        // "home", "movies", "shows" or "library:<id>"
	kind string        // item kind: "movie", "show" or "movie,show"
	lib  *db.Library   // a library page's library
	libs []*db.Library // visible libraries of the page's kind
	ids  []string
}

func (sc *pageScope) home() bool { return sc.key == "home" }

// tmdbKinds are the TMDB media types the page shows.
func (sc *pageScope) tmdbKinds() []string {
	switch sc.kind {
	case "movie":
		return []string{"movie"}
	case "show":
		return []string{"tv"}
	}
	return []string{"movie", "tv"}
}

func (s *Server) scopeFor(r *http.Request, key string) (*pageScope, error) {
	libs, _, err := s.visibleLibraries(r)
	if err != nil {
		return nil, err
	}
	sc := &pageScope{key: key, kind: "movie,show"}
	switch {
	case key == "home":
	case key == "movies":
		sc.kind = "movie"
	case key == "shows":
		sc.kind = "show"
	case strings.HasPrefix(key, "library:"):
		id := strings.TrimPrefix(key, "library:")
		for _, l := range libs {
			if l.ID == id {
				sc.lib = l
			}
		}
		if sc.lib == nil {
			return nil, errNotFound
		}
		sc.kind = libKind(sc.lib)
		libs = []*db.Library{sc.lib}
	default:
		return nil, errNotFound
	}
	for _, l := range libs {
		if sc.kind == "movie,show" || libKind(l) == sc.kind {
			sc.libs = append(sc.libs, l)
			sc.ids = append(sc.ids, l.ID)
		}
	}
	return sc, nil
}

var errNotFound = fmt.Errorf("page not found")

func libKind(l *db.Library) string {
	if l.Type == "shows" {
		return "show"
	}
	return "movie"
}

func tmdbType(mediaType string) string {
	if mediaType == "show" || mediaType == "tv" {
		return "tv"
	}
	return "movie"
}

// ---------- built-in shelves ----------

type shelfInfo struct {
	ref, title string
	home       bool // only on Home
	tmdb       bool // needs TMDB
	library    bool // what the server has; a streaming server has everything, so it's left out
	media      string
}

// builtinShelves are the rows any layout can use, in the editor's order.
var builtinShelves = []shelfInfo{
	{ref: "continue", title: "Continue Watching"},
	{ref: "watchlist", title: "My Watchlist", home: true},
	{ref: "recentlyWatched", title: "Recently Watched", home: true},
	{ref: "because", title: "Because You Watched", home: true, tmdb: true},
	{ref: "recentlyAdded", title: "Recently Added", library: true},
	{ref: "topRated", title: "Top Rated in Your Library", library: true},
	{ref: "unwatched", title: "Unwatched", library: true},
	{ref: "trending", title: "Trending Now", home: true, tmdb: true},
	{ref: "chart:trending:movie", title: "Trending Movies", tmdb: true, media: "movie"},
	{ref: "chart:trending:tv", title: "Trending Series", tmdb: true, media: "tv"},
	{ref: "chart:popular:movie", title: "Popular Movies", tmdb: true, media: "movie"},
	{ref: "chart:popular:tv", title: "Popular Series", tmdb: true, media: "tv"},
	{ref: "chart:now_playing:movie", title: "New Releases", tmdb: true, media: "movie"},
	{ref: "chart:upcoming:movie", title: "Coming Soon", tmdb: true, media: "movie"},
	{ref: "chart:airing:tv", title: "New Episodes", tmdb: true, media: "tv"},
	{ref: "chart:top_rated:movie", title: "Top Rated Movies", tmdb: true, media: "movie"},
	{ref: "chart:top_rated:tv", title: "Top Rated Series", tmdb: true, media: "tv"},
}

func shelfByRef(ref string) (shelfInfo, bool) {
	for _, sh := range builtinShelves {
		if sh.ref == ref {
			return sh, true
		}
	}
	return shelfInfo{}, false
}

// streams reports whether the caller browses all of TMDB rather than the
// server's own titles.
func (s *Server) streams(r *http.Request) bool {
	return s.TMDB.Enabled() && s.Streaming.Active() && s.canStream(r)
}

// shelfFits reports whether a built-in shelf belongs on the page.
func (s *Server) shelfFits(r *http.Request, sc *pageScope, sh shelfInfo) bool {
	if (sh.home && !sc.home()) || (sh.library && s.streams(r)) {
		return false
	}
	if sh.tmdb && !s.TMDB.Enabled() {
		return false
	}
	return sh.media == "" || slices.Contains(sc.tmdbKinds(), sh.media)
}

// genresRef is the page's own genre category: one hub per genre its
// titles have.
func genresRef(sc *pageScope) string {
	kind := sc.kind
	if kind == "movie,show" {
		kind = "all"
	}
	lib := ""
	if sc.lib != nil {
		lib = sc.lib.ID
	}
	return "genres:" + kind + ":" + lib
}

// builtinLayout is a page's rows before anyone has arranged them.
func (s *Server) builtinLayout(r *http.Request, sc *pageScope) []db.LayoutEntry {
	shelf := func(refs ...string) []db.LayoutEntry {
		var out []db.LayoutEntry
		for _, ref := range refs {
			if sh, ok := shelfByRef(ref); ok && s.shelfFits(r, sc, sh) {
				out = append(out, db.LayoutEntry{Type: "shelf", Ref: ref})
			}
		}
		return out
	}
	category := func(ref string) []db.LayoutEntry { return []db.LayoutEntry{{Type: "category", Ref: ref}} }
	cols := s.scopeCollections(r.Context(), r, sc, func(c *db.Collection) bool { return rowCollection(r, c) })
	var out []db.LayoutEntry
	add := func(e ...[]db.LayoutEntry) {
		for _, x := range e {
			out = append(out, x...)
		}
	}
	streaming := s.streams(r)
	charts := map[string][]string{
		"movie": {"chart:trending:movie", "chart:popular:movie", "chart:now_playing:movie", "chart:upcoming:movie", "chart:top_rated:movie"},
		"show":  {"chart:trending:tv", "chart:popular:tv", "chart:airing:tv", "chart:top_rated:tv"},
	}
	switch {
	case sc.home() && streaming:
		add(shelf("continue", "watchlist", "trending"), cols, shelf("recentlyWatched", "because"), category(db.ServicesCategoryID), category(db.ChannelsCategoryID),
			shelf("chart:popular:movie", "chart:popular:tv"), category(db.GenresCategoryID),
			shelf("chart:now_playing:movie", "chart:airing:tv", "chart:top_rated:movie", "chart:top_rated:tv"))
	case sc.home():
		add(shelf("continue", "watchlist", "trending"), cols, shelf("recentlyAdded", "because", "topRated"), category(genresRef(sc)))
	case sc.lib == nil || streaming:
		// Library shelves drop out by themselves when the server streams.
		add(shelf("continue"), category(genresRef(sc)), shelf("recentlyAdded"), cols, shelf(charts[sc.kind]...))
	default:
		add(shelf("continue"), category(genresRef(sc)), shelf("recentlyAdded"), cols, shelf("topRated", "unwatched"))
	}
	return out
}

// scopeCollections are the collections an admin put on the page (Home, or
// a library's own rows), in their order, that keep accepts.
func (s *Server) scopeCollections(ctx context.Context, r *http.Request, sc *pageScope, keep func(*db.Collection) bool) []db.LayoutEntry {
	cs, err := s.DB.CollectionsFor(ctx, principal(r).User.ID)
	if err != nil {
		return nil
	}
	if !sc.home() {
		sort.SliceStable(cs, func(i, j int) bool { return cs[i].LibraryOrder < cs[j].LibraryOrder })
	}
	var out []db.LayoutEntry
	for _, c := range cs {
		on := c.ShowOnHome
		if !sc.home() {
			on = c.ShowInLibrary && slices.Contains(sc.ids, c.LibraryID)
		}
		if on && keep(c) {
			out = append(out, db.LayoutEntry{Type: "collection", Ref: c.ID, Mine: c.OwnerID != ""})
		}
	}
	return out
}

// effectiveLayout is the page's layout for the caller, and whether it's
// their own. Collections put on the page since it was saved are added, so promoting one still works.
func (s *Server) effectiveLayout(ctx context.Context, r *http.Request, sc *pageScope) (entries []db.LayoutEntry, custom bool) {
	uid := principal(r).User.ID
	entries, custom, _ = s.DB.Layout(ctx, sc.key, uid)
	def, hasDefault, _ := s.DB.Layout(ctx, sc.key, "")
	switch {
	case custom:
		entries = underDefault(entries, def, uid, principal(r).User.AccountID)
	case hasDefault:
		entries = def
	default:
		return s.builtinLayout(r, sc), false
	}
	return withNewCollections(entries, s.scopeCollections(ctx, r, sc, func(c *db.Collection) bool { return rowCollection(r, c) })), custom
}

// underDefault applies the default layout's row rules to a viewer's own
// page: a row kept from them stays so however they arrange it, and a row
// they haven't set rules on keeps the default's.
func underDefault(own, def []db.LayoutEntry, userIDs ...string) []db.LayoutEntry {
	rules := rowOptions(def)
	for i, e := range own {
		o := rules[e.Type+"|"+e.Ref]
		if o == nil {
			continue
		}
		if !o.Audience.Includes(userIDs...) {
			own[i].Hidden = true
		}
		if e.Options == nil {
			own[i].Options = o
			continue
		}
		mine := *e.Options
		mine.Audience, mine.Schedule = o.Audience, o.Schedule
		own[i].Options = &mine
	}
	return own
}

func rowOptions(entries []db.LayoutEntry) map[string]*db.RowOptions {
	out := map[string]*db.RowOptions{}
	for _, e := range entries {
		if e.Options != nil {
			out[e.Type+"|"+e.Ref] = e.Options
		}
	}
	return out
}

func withNewCollections(entries, cols []db.LayoutEntry) []db.LayoutEntry {
	seen := map[string]bool{}
	for _, e := range entries {
		if e.Type == "collection" {
			seen[e.Ref] = true
		}
	}
	// A catalog the viewer added for themselves goes near the top, under
	// Continue Watching and the watchlist; the rest at the end.
	top := 0
	for i, e := range entries[:min(4, len(entries))] {
		if e.Type == "shelf" && (e.Ref == "continue" || e.Ref == "watchlist") {
			top = i + 1
		}
	}
	entries = slices.Clone(entries)
	for _, c := range cols {
		switch {
		case seen[c.Ref]:
		case c.Mine:
			entries = slices.Insert(entries, top, c)
			top++
		default:
			entries = append(entries, c)
		}
	}
	return entries
}

// ---------- resolving rows ----------

// resolveLayout turns a page's entries into rows, fetching them in
// parallel. shown holds what's on the page above them, and gains theirs.
func (s *Server) resolveLayout(ctx context.Context, r *http.Request, sc *pageScope, entries []db.LayoutEntry, shown map[string]bool) []layoutRow {
	parts := make([][]layoutRow, len(entries))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for i, e := range entries {
		if e.Hidden {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer safe.Recover("page row") // a broken row drops out alone
			sem <- struct{}{}
			defer func() { <-sem }()
			parts[i], _ = s.resolveEntry(ctx, r, sc, e)
		}()
	}
	wg.Wait()
	out := []layoutRow{}
	seen := map[string]bool{}
	for _, p := range parts {
		for _, row := range p {
			if !seen[row.ID] {
				seen[row.ID] = true
				out = append(out, row)
			}
		}
	}
	return withoutRepeats(out, shown)
}

// resolveEntry is an entry's rows under its own rules, or why it has none.
func (s *Server) resolveEntry(ctx context.Context, r *http.Request, sc *pageScope, e db.LayoutEntry) ([]layoutRow, string) {
	o := db.RowOptions{}
	if e.Options != nil {
		o = *e.Options
	}
	if !o.Audience.Includes(principal(r).User.ID, principal(r).User.AccountID) {
		return nil, "not in this row's audience"
	}
	if !o.Schedule.ActiveAt(time.Now()) {
		return nil, "outside this row's schedule"
	}
	if e.Type == "collection" {
		c, err := s.DB.GetCollection(ctx, e.Ref)
		switch {
		case err != nil:
			return nil, "the collection no longer exists"
		case c.OwnerID != "" && lookingIn(r):
			return nil, "a catalog only this viewer can see"
		case !c.For(principal(r).User.ID, principal(r).User.AccountID):
			return nil, "not in the collection's audience"
		case !c.ActiveOn(time.Now()):
			return nil, "the collection is out of season"
		case !visibleCollection(r, c):
			return nil, "no access to the collection's library"
		}
	}
	rows := s.entryRows(ctx, r, sc, e)
	if len(rows) == 0 {
		return nil, "nothing to show"
	}
	if o.MinItems > 0 {
		rows = slices.DeleteFunc(rows, func(row layoutRow) bool { return rowSize(row) < o.MinItems })
		if len(rows) == 0 {
			return nil, fmt.Sprintf("fewer than %d titles", o.MinItems)
		}
	}
	if o.Title != "" {
		for i := range rows {
			rows[i].Title = o.Title
		}
	}
	return rows, ""
}

func rowSize(row layoutRow) int {
	return len(row.Items) + len(row.Titles) + len(row.Hubs) + len(row.Missing)
}

func (s *Server) entryRows(ctx context.Context, r *http.Request, sc *pageScope, e db.LayoutEntry) []layoutRow {
	switch e.Type {
	case "shelf":
		return s.builtinRows(ctx, r, sc, e.Ref)
	case "category":
		if row := s.categoryRow(ctx, r, e.Ref); row != nil {
			return []layoutRow{*row}
		}
	case "hub":
		h, err := s.hubFor(ctx, r, e.Ref)
		if err != nil {
			return nil
		}
		for _, sh := range h.Shelves {
			if row := s.resolveShelf(ctx, r, sh, 4); row != nil {
				row.ID, row.Title, row.HubID = "hub:"+h.ID, h.Name, h.ID
				return []layoutRow{*row}
			}
		}
	case "collection":
		c, err := s.DB.GetCollection(ctx, e.Ref)
		if err != nil || !rowCollection(r, c) {
			return nil
		}
		if row := s.collectionRow(ctx, r, c); row != nil {
			return []layoutRow{*row}
		}
	}
	return nil
}

func (s *Server) collectionRow(ctx context.Context, r *http.Request, c *db.Collection) *layoutRow {
	const shown = 30
	items, missing, err := s.collectionItems(ctx, r, c, shown+1)
	if err != nil || len(items)+len(missing) == 0 {
		return nil
	}
	more := len(items) > shown || len(missing) > shown
	items, missing = items[:min(shown, len(items))], missing[:min(shown, len(missing))]
	c.ItemCount, c.Active = len(items), true
	return &layoutRow{ID: "collection:" + c.ID, Kind: "collection", Title: c.Name, Collection: shownCollection(r, c),
		Items: startAtUpNext(c, items), Missing: missing, More: more}
}

func (s *Server) builtinRows(ctx context.Context, r *http.Request, sc *pageScope, ref string) []layoutRow {
	sh, ok := shelfByRef(ref)
	if !ok || !s.shelfFits(r, sc, sh) {
		return nil
	}
	uid := principal(r).User.ID
	items := func(id, title string, list []*db.Item) []layoutRow {
		if len(list) == 0 {
			return nil
		}
		return []layoutRow{{ID: id, Kind: "items", Title: title, Items: list}}
	}
	picked := func(id, title string, list []*db.Item) []layoutRow {
		rows := items(id, title, list[:min(rowTitles, len(list))])
		for i := range rows {
			rows[i].itemPool = list
		}
		return rows
	}
	query := func(q db.ItemQuery) []*db.Item {
		if len(sc.ids) == 0 {
			return nil
		}
		q.LibraryIDs, q.Kind, q.UserID = sc.ids, sc.kind, uid
		if q.Limit == 0 {
			q.Limit = 20
		}
		list, _, _ := s.DB.QueryItems(ctx, q)
		return list
	}
	switch {
	case ref == "continue":
		var list []*db.Item
		for _, it := range s.continueWatching(ctx, r, sc.ids) {
			if sc.kind == "movie,show" || (sc.kind == "movie") == (it.Kind == "movie") {
				list = append(list, it)
			}
		}
		if len(list) == 0 {
			return nil
		}
		return []layoutRow{{ID: "continue", Kind: "landscape", Title: sh.title, Items: list}}
	case ref == "watchlist":
		return items("watchlist", sh.title, s.watchlistRow(ctx, uid, sc.ids))
	case ref == "recentlyWatched":
		return items("recentlyWatched", sh.title, s.recentlyWatched(ctx, uid, sc.ids, 20))
	case ref == "recentlyAdded":
		var out []layoutRow
		for _, l := range sc.libs {
			list, _, _ := s.DB.QueryItems(ctx, db.ItemQuery{LibraryID: l.ID, Kind: libKind(l), Sort: "added", Limit: 20, UserID: uid})
			title := "Recently Added in " + l.Name
			if sc.lib != nil {
				title = sh.title
			}
			out = append(out, items("recentlyAdded:"+l.ID, title, list)...)
		}
		return out
	case ref == "topRated":
		if list := query(db.ItemQuery{Sort: "rating", MinRating: 7, Limit: poolTitles}); len(list) >= 4 {
			return picked("topRated", sh.title, list)
		}
	case ref == "unwatched":
		return picked("unwatched", sh.title, query(db.ItemQuery{Sort: "added", Unwatched: true, Limit: poolTitles}))
	case ref == "trending":
		ts, err := s.TMDB.Trending(ctx)
		if err != nil {
			return nil
		}
		if more, err := s.TMDB.MoreTrending(ctx); err == nil {
			ts = append(ts, more...)
		}
		views := s.titleRow(ctx, r, ts, true)
		if len(views) < 4 {
			return nil
		}
		row := poolRow(layoutRow{ID: "trending", Title: sh.title, Ranked: true}, views)
		if !s.canStream(r) {
			n := 0
			for _, v := range row.Titles {
				if v.Item != nil {
					n++
				}
			}
			row.Subtitle = fmt.Sprintf("%d in your library", n)
		}
		return []layoutRow{row}
	case ref == "because":
		var out []layoutRow
		for _, it := range s.finishedTitles(ctx, uid, sc.ids, 3) {
			ts, err := s.becauseYouWatched(it)(ctx)
			if err != nil {
				continue
			}
			// Nothing they've already seen.
			views := slices.DeleteFunc(s.titleRow(ctx, r, ts, false), func(v titleView) bool {
				return v.Watched || (v.Item != nil && v.Item.Progress != nil && v.Item.Progress.Watched)
			})
			if len(views) >= 4 {
				out = append(out, poolRow(layoutRow{ID: "because-" + it.ID, Title: "Because you watched " + it.Title}, views))
			}
		}
		return out
	case strings.HasPrefix(ref, "chart:"):
		parts := strings.Split(ref, ":")
		ts, err := s.TMDB.Chart(ctx, parts[1], parts[2], poolPages)
		if err != nil {
			slog.Debug("layout chart", "ref", ref, "err", err)
			return nil
		}
		if views := s.titleRow(ctx, r, ts, false); len(views) >= 4 {
			return []layoutRow{poolRow(layoutRow{ID: ref, Title: sh.title, Ranked: parts[1] == "trending"}, views)}
		}
	}
	return nil
}

// becauseYouWatched fetches TMDB's recommendations for a title.
func (s *Server) becauseYouWatched(it *db.Item) func(context.Context) ([]tmdb.Title, error) {
	return func(ctx context.Context) ([]tmdb.Title, error) {
		var ex *tmdb.Extras
		var err error
		if it.Kind == "show" {
			ex, err = s.TMDB.ShowExtras(ctx, it.TMDBID)
		} else {
			ex, err = s.TMDB.MovieExtras(ctx, it.TMDBID)
		}
		if err != nil {
			return nil, err
		}
		mt := map[bool]string{true: "tv", false: "movie"}[it.Kind == "show"]
		list := append(ex.Recommendations.Results, ex.Similar.Results...)
		for i := range list {
			list[i].MediaType = mt
		}
		return list, nil
	}
}

// rowTitles is how many titles a row of suggestions shows, and poolTitles
// how many it picks them from.
const (
	rowTitles  = 20
	poolTitles = 60
	poolPages  = 3 // of TMDB's 20
)

// poolRow makes a row of the first titles in views, which has the rest to
// pick from when some are on the page already.
func poolRow(row layoutRow, views []titleView) layoutRow {
	row.Kind, row.pool, row.Titles = "titles", views, views[:min(rowTitles, len(views))]
	return row
}

// rowKeys are what a row's titles are known by across rows: the library
// item (an episode's show), and the TMDB title.
func rowKeys(it *db.Item) []string {
	if it.Kind == "episode" || it.Kind == "season" {
		return []string{it.ShowID}
	}
	keys := []string{it.ID}
	if it.TMDBID != 0 {
		keys = append(keys, fmt.Sprint(it.Kind, ":", it.TMDBID))
	}
	return keys
}

func titleKeys(v titleView) []string {
	keys := []string{fmt.Sprint(v.MediaType, ":", v.TMDBID)}
	if v.Item != nil {
		keys = append(keys, rowKeys(v.Item)...)
	}
	return keys
}

// withoutRepeats goes down a page's rows so a title is suggested once: rows
// of suggestions pass over what's already on the page and fill up from
// further down their lists. What the viewer is watching, saved or put
// together stays whole. shown holds what's on the page so far.
func withoutRepeats(rows []layoutRow, shown map[string]bool) []layoutRow {
	// The viewer's own rows count wherever they sit among these.
	own := map[string]bool{}
	note := func(in map[string]bool, keys []string) {
		for _, k := range keys {
			in[k] = true
		}
	}
	for _, row := range rows {
		if row.pool != nil || row.itemPool != nil {
			continue
		}
		for _, it := range row.Items {
			note(own, rowKeys(it))
		}
		for _, v := range slices.Concat(row.Titles, row.Missing) {
			note(own, titleKeys(v))
		}
	}
	repeat := func(k string) bool { return shown[k] || own[k] }
	// What was watched and isn't finished is already in Continue Watching.
	going := maps.Clone(shown)
	if going == nil {
		going = map[string]bool{}
	}
	for _, row := range rows {
		if row.ID == "continue" {
			for _, it := range row.Items {
				note(going, rowKeys(it))
			}
		}
	}
	out := rows[:0:0]
	for _, row := range rows {
		if row.ID == "recentlyWatched" {
			row.Items = slices.DeleteFunc(slices.Clone(row.Items), func(it *db.Item) bool {
				return slices.ContainsFunc(rowKeys(it), func(k string) bool { return going[k] })
			})
			if len(row.Items) == 0 {
				continue
			}
		}
		if row.itemPool != nil {
			fresh := []*db.Item{}
			for _, it := range row.itemPool {
				if len(fresh) < rowTitles && !slices.ContainsFunc(rowKeys(it), repeat) {
					fresh = append(fresh, it)
				}
			}
			// A small library hasn't enough to pass anything over.
			if len(fresh) < 4 && len(row.itemPool) <= rowTitles {
				fresh = row.itemPool
			}
			if len(fresh) > 0 {
				row.Items = fresh
				for _, it := range fresh {
					note(shown, rowKeys(it))
				}
				out = append(out, row)
			}
			continue
		}
		if row.pool == nil {
			out = append(out, row)
			continue
		}
		fresh := []titleView{}
		for _, v := range row.pool {
			if len(fresh) < rowTitles && !slices.ContainsFunc(titleKeys(v), repeat) {
				fresh = append(fresh, v)
			}
		}
		// Too few left to be worth a row: everything in it is above.
		if len(fresh) < 4 && len(fresh) < len(row.pool) {
			continue
		}
		// Numbers would be wrong with titles passed over.
		row.Ranked = row.Ranked && slices.EqualFunc(fresh[:min(10, len(fresh))], row.Titles[:min(10, len(row.Titles))],
			func(a, b titleView) bool { return a.MediaType == b.MediaType && a.TMDBID == b.TMDBID })
		row.Titles = fresh
		for _, v := range fresh {
			note(shown, titleKeys(v))
		}
		out = append(out, row)
	}
	for k := range own {
		shown[k] = true
	}
	return out
}

// pageShown remembers what's on the part of a page a viewer has loaded, so
// the next part doesn't repeat it.
type pageShown struct {
	mu   sync.Mutex
	sets map[string]shownSet
}

type shownSet struct {
	keys map[string]bool
	at   time.Time
}

const shownFor = 30 * time.Minute

func (p *pageShown) get(key string) (map[string]bool, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	set, ok := p.sets[key]
	if !ok || time.Since(set.at) > shownFor {
		return nil, false
	}
	return maps.Clone(set.keys), true
}

func (p *pageShown) put(key string, keys map[string]bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.sets == nil {
		p.sets = map[string]shownSet{}
	}
	if len(p.sets) > 500 {
		maps.DeleteFunc(p.sets, func(_ string, s shownSet) bool { return time.Since(s.at) > shownFor })
	}
	if len(p.sets) > 500 {
		clear(p.sets)
	}
	p.sets[key] = shownSet{maps.Clone(keys), time.Now()}
}

// titleRow is TMDB titles with posters, linked to the library, as many as
// a row picks from.
// Callers who can't stream only see what the server has, unless keepAll.
func (s *Server) titleRow(ctx context.Context, r *http.Request, ts []tmdb.Title, keepAll bool) []titleView {
	seen := map[string]bool{}
	views := []titleView{}
	for _, t := range ts {
		v := viewOf(t, "")
		key := fmt.Sprint(v.MediaType, v.TMDBID)
		if t.PosterPath == "" || seen[key] || (v.MediaType != "movie" && v.MediaType != "show") {
			continue
		}
		seen[key] = true
		views = append(views, v)
		if len(views) == poolTitles {
			break
		}
	}
	views = s.linkLibrary(ctx, r, views, false)
	if keepAll || s.canStream(r) {
		return views
	}
	kept := []titleView{}
	for _, v := range views {
		if v.Item != nil {
			kept = append(kept, v)
		}
	}
	return kept
}

// resolveShelf fetches one hub shelf. Rows with fewer than least titles are dropped.
func (s *Server) resolveShelf(ctx context.Context, r *http.Request, sh db.ShelfDef, least int) *layoutRow {
	row := &layoutRow{ID: sh.ID, Title: sh.Title, Ranked: sh.Ranked}
	switch sh.Source {
	case "discover", "chart":
		if !s.TMDB.Enabled() {
			return nil
		}
		var ts []tmdb.Title
		var err error
		if sh.Source == "chart" {
			ts, err = s.TMDB.Chart(ctx, sh.Chart, tmdbType(sh.MediaType), poolPages)
		} else {
			q := tmdb.DiscoverQuery{Sort: sh.Sort, Genres: sh.GenreIDs, Providers: sh.Providers, Networks: sh.Networks}
			pages := 1
			ts, pages, err = s.TMDB.DiscoverWith(ctx, tmdbType(sh.MediaType), q)
			for q.Page = 2; err == nil && q.Page <= min(pages, poolPages); q.Page++ {
				more, _, moreErr := s.TMDB.DiscoverWith(ctx, tmdbType(sh.MediaType), q)
				if moreErr != nil {
					break
				}
				ts = append(ts, more...)
			}
		}
		if err != nil {
			slog.Debug("hub shelf", "shelf", sh.ID, "err", err)
			return nil
		}
		*row = poolRow(*row, s.titleRow(ctx, r, ts, false))
		if len(row.Titles) < least {
			return nil
		}
	case "library":
		if s.streams(r) {
			return nil
		}
		rules := sh.Rules
		if sh.MediaType != "" {
			rules.Kind = sh.MediaType
		}
		c := &db.Collection{Kind: "smart", Rules: rules, Sort: sh.Sort, LibraryID: sh.CollectionID}
		items, _, err := s.collectionItems(ctx, r, c, 30)
		if err != nil || len(items) < max(1, least/2) {
			return nil
		}
		row.Kind, row.Items = "items", items
	case "collection":
		c, err := s.DB.GetCollection(ctx, sh.CollectionID)
		if err != nil || !rowCollection(r, c) {
			return nil
		}
		cr := s.collectionRow(ctx, r, c)
		if cr == nil {
			return nil
		}
		cr.ID = sh.ID
		if sh.Title != "" {
			cr.Title = sh.Title
		}
		return cr
	default:
		return nil
	}
	return row
}

// ---------- hubs ----------

// hubFor is a saved hub or a page's own genre hub ("genre:<kind>:<library>:<name>").
func (s *Server) hubFor(ctx context.Context, r *http.Request, id string) (*db.Hub, error) {
	if strings.HasPrefix(id, "genre:") {
		parts := strings.SplitN(id, ":", 4)
		if len(parts) != 4 || parts[3] == "" {
			return nil, db.ErrNotFound
		}
		if parts[2] != "" && !principal(r).CanAccess(parts[2]) {
			return nil, db.ErrNotFound
		}
		return s.genreHub(ctx, r, parts[1], parts[2], parts[3]), nil
	}
	return s.DB.GetHub(ctx, id)
}

// genreHub builds the hub for one genre of a page: the library's titles in
// it, then TMDB's when the server has TMDB. A streaming server has only TMDB's.
func (s *Server) genreHub(ctx context.Context, r *http.Request, kind, lib, name string) *db.Hub {
	h := &db.Hub{ID: "genre:" + kind + ":" + lib + ":" + name, Name: name, Kind: "genre"}
	mediaTypes := []string{kind}
	if kind == "all" {
		mediaTypes = []string{"movie", "show"}
	}
	rules := db.CollectionRules{Genres: []string{name}}
	if kind != "all" {
		rules.Kind = kind
	}
	noun := map[string]string{"movie": "Movies", "show": "Series", "all": "Titles"}[kind]
	library := func(id, title, sort string, unwatched bool) db.ShelfDef {
		ru := rules
		ru.Unwatched = unwatched
		// CollectionID on a library shelf scopes it to that library.
		return db.ShelfDef{ID: id, Title: title, Source: "library", Sort: sort, Rules: ru, CollectionID: lib}
	}
	streaming := s.streams(r)
	if !streaming {
		h.Shelves = append(h.Shelves, library("recent", "Recently Added", "added", false))
	}
	if s.TMDB.Enabled() {
		for _, mt := range mediaTypes {
			if g := s.tmdbGenreID(ctx, tmdbType(mt), name); g > 0 {
				n := map[string]string{"movie": "Movies", "show": "Series"}[mt]
				h.Shelves = append(h.Shelves,
					db.ShelfDef{ID: "popular-" + mt, Title: "Popular " + name + " " + n, Source: "discover", MediaType: mt, Sort: "popular", GenreIDs: []int{g}},
					db.ShelfDef{ID: "top-" + mt, Title: "Top Rated " + name + " " + n, Source: "discover", MediaType: mt, Sort: "top_rated", GenreIDs: []int{g}, Ranked: true},
					db.ShelfDef{ID: "new-" + mt, Title: "New " + name + " " + n, Source: "discover", MediaType: mt, Sort: "new", GenreIDs: []int{g}},
				)
			}
		}
	}
	if !streaming {
		h.Shelves = append(h.Shelves,
			library("rated", "Top Rated in Your Library", "rating", false),
			library("unwatched", "Unwatched "+noun, "added", true),
			library("all", "All "+name+" "+noun, "title", false),
		)
	}
	return h
}

// genreAliases pairs the movie and series names TMDB gives the same genre.
var genreAliases = map[string]string{
	"science fiction":    "sci-fi & fantasy",
	"sci-fi & fantasy":   "science fiction",
	"action":             "action & adventure",
	"action & adventure": "action",
	"war":                "war & politics",
	"war & politics":     "war",
}

// tmdbGenreID finds a genre by name in TMDB's list for "movie" or "tv".
func (s *Server) tmdbGenreID(ctx context.Context, mediaType, name string) int {
	gs, err := s.TMDB.Genres(ctx, mediaType)
	if err != nil {
		return 0
	}
	n := strings.ToLower(name)
	for _, want := range []string{n, genreAliases[n]} {
		for _, g := range gs {
			if want != "" && strings.ToLower(g.Name) == want {
				return g.ID
			}
		}
	}
	return 0
}

// preferredGenres come first in a genre row; the rest follow alphabetically.
var preferredGenres = []string{"Action", "Action & Adventure", "Comedy", "Drama", "Science Fiction", "Sci-Fi & Fantasy", "Horror", "Thriller",
	"Crime", "Animation", "Documentary", "Romance", "Family", "Mystery", "Fantasy", "Adventure"}

// genreCards are the genre hubs of a page: the genres its libraries have,
// or with no libraries of the kind, TMDB's.
func (s *Server) genreCards(ctx context.Context, r *http.Request, kind, lib string) []hubCard {
	var ids []string
	if lib != "" {
		if !principal(r).CanAccess(lib) {
			return nil
		}
		ids = []string{lib}
	} else {
		libs, _, _ := s.visibleLibraries(r)
		for _, l := range libs {
			if kind == "all" || libKind(l) == kind {
				ids = append(ids, l.ID)
			}
		}
	}
	type genre struct {
		name  string
		count int
	}
	var gs []genre
	counts, _ := s.DB.GenreCounts(ctx, ids)
	for _, g := range counts {
		n := g.Count
		if kind == "movie" {
			n = g.Movies
		} else if kind == "show" {
			n = g.Shows
		}
		if n >= 3 {
			gs = append(gs, genre{g.Genre, n})
		}
	}
	// A streaming page browses all of TMDB, so it has every genre.
	if lib == "" && kind != "all" && s.TMDB.Enabled() && s.canStream(r) {
		have := map[string]bool{}
		for _, g := range gs {
			have[g.name] = true
		}
		if list, err := s.TMDB.Genres(ctx, tmdbType(kind)); err == nil {
			for _, g := range list {
				if !have[g.Name] {
					gs = append(gs, genre{name: g.Name})
				}
			}
		}
	}
	rank := func(name string) int {
		if i := slices.Index(preferredGenres, name); i >= 0 {
			return i
		}
		return len(preferredGenres)
	}
	sort.SliceStable(gs, func(i, j int) bool {
		a, b := rank(gs[i].name), rank(gs[j].name)
		if a != b {
			return a < b
		}
		return gs[i].name < gs[j].name
	})
	// Art: the server's own titles, or TMDB's when it streams or has none
	// of the genre.
	owned := map[string][]string{}
	if !s.streams(r) {
		owned, _ = s.DB.GenreBackdrops(ctx, ids, kind)
	}
	cards := make([]hubCard, len(gs))
	choices := make([][]string, len(gs))
	var wg sync.WaitGroup
	for i, g := range gs {
		cards[i] = hubCard{ID: "genre:" + kind + ":" + lib + ":" + g.name, Name: g.name, Kind: "genre"}
		choices[i] = owned[g.name]
		if len(choices[i]) == 0 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer safe.Recover("genre art")
				choices[i] = s.hubArt(ctx, r, s.genreHub(ctx, r, kind, lib, g.name))
			}()
		}
	}
	wg.Wait()
	for i, path := range distinctArt(choices) {
		cards[i].BackdropPath = path
	}
	return cards
}

// categoryRow is a row of hub tiles: a saved category or a page's genres
// ("genres:<kind>:<library>").
func (s *Server) categoryRow(ctx context.Context, r *http.Request, ref string) *layoutRow {
	if strings.HasPrefix(ref, "genres:") {
		parts := strings.SplitN(ref, ":", 3)
		if len(parts) != 3 {
			return nil
		}
		cards := s.genreCards(ctx, r, parts[1], parts[2])
		if len(cards) == 0 {
			return nil
		}
		return &layoutRow{ID: "category:" + ref, Kind: "hubs", Title: "Genres", Style: "tiles", Hubs: cards}
	}
	c, err := s.DB.GetHubCategory(ctx, ref)
	if err != nil {
		return nil
	}
	var cards []*hubCard
	var choices [][]string
	var wg sync.WaitGroup
	for _, id := range c.HubIDs {
		h, err := s.DB.GetHub(ctx, id)
		if err != nil || !s.hubAvailable(h) {
			continue
		}
		card := s.baseCard(ctx, h)
		cards = append(cards, card)
		choices = append(choices, nil)
		if card.BackdropPath == "" {
			i := len(choices) - 1
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer safe.Recover("hub art")
				choices[i] = s.hubArt(ctx, r, h)
			}()
		}
	}
	wg.Wait()
	art := distinctArt(choices)
	row := &layoutRow{ID: "category:" + c.ID, Kind: "hubs", Title: c.Name, Style: c.Style}
	for i, card := range cards {
		if card.BackdropPath == "" {
			card.BackdropPath = art[i]
		}
		row.Hubs = append(row.Hubs, *card)
	}
	if len(row.Hubs) == 0 {
		return nil
	}
	return row
}

// hubAvailable reports whether a hub can show anything: TMDB shelves need TMDB.
func (s *Server) hubAvailable(h *db.Hub) bool {
	for _, sh := range h.Shelves {
		if (sh.Source != "discover" && sh.Source != "chart") || s.TMDB.Enabled() {
			return true
		}
	}
	return false
}

// cardOf is a hub's card, with its art.
func (s *Server) cardOf(ctx context.Context, r *http.Request, h *db.Hub) *hubCard {
	c := s.baseCard(ctx, h)
	if c.BackdropPath == "" {
		if art := s.hubArt(ctx, r, h); len(art) > 0 {
			c.BackdropPath = art[0]
		}
	}
	return c
}

// baseCard is a hub's card with only the art it was saved with.
func (s *Server) baseCard(ctx context.Context, h *db.Hub) *hubCard {
	c := &hubCard{ID: h.ID, Name: h.Name, Kind: h.Kind, Tagline: h.Tagline, BackdropPath: h.BackdropPath, LogoPath: h.LogoPath, Color: h.Color}
	if c.LogoPath == "" && h.Kind == "service" {
		c.LogoPath = s.providerLogo(ctx, h)
	}
	if c.LogoPath == "" && h.Kind == "channel" {
		c.LogoPath = s.channelLogo(ctx, h)
	}
	return c
}

// hubArt is the backdrops a hub's tile could use, best first, remembered
// for a while since a row of tiles would otherwise fetch every hub's shelves.
func (s *Server) hubArt(ctx context.Context, r *http.Request, h *db.Hub) []string {
	// The art comes from titles, so it's shared only by viewers who may see
	// the same ones.
	limit := "all"
	if l := db.RatingLimitFrom(ctx); l != nil {
		limit = fmt.Sprint(*l)
	}
	if db.AdultHidden(ctx) {
		limit += "-clean"
	}
	_, libs, _ := s.visibleLibraries(r)
	slices.Sort(libs)
	key := h.ID + fmt.Sprint(h.UpdatedAt, s.streams(r), limit, libs)
	// A collection's art is only for its audience.
	if slices.ContainsFunc(h.Shelves, func(sh db.ShelfDef) bool { return sh.Source == "collection" }) {
		key += principal(r).User.ID
	}
	artCache.Lock()
	e, ok := artCache.m[key]
	artCache.Unlock()
	if ok && time.Since(e.at) < 6*time.Hour {
		return e.paths
	}
	var paths []string
	for _, sh := range h.Shelves {
		if paths = append(paths, s.shelfArt(ctx, r, sh)...); len(paths) >= 10 {
			break
		}
	}
	artCache.Lock()
	artCache.m[key] = artEntry{paths, time.Now()}
	artCache.Unlock()
	return paths
}

// shelfArt is a shelf's backdrops. On a genre shelf, titles that are
// mainly of the genre come first, so the art says which genre it is.
func (s *Server) shelfArt(ctx context.Context, r *http.Request, sh db.ShelfDef) []string {
	// These titles' certificates aren't known, so a limited viewer's art
	// comes from the shelf itself, which is filtered.
	if sh.Source == "discover" && len(sh.GenreIDs) > 0 && s.TMDB.Enabled() && db.RatingLimitFrom(ctx) == nil {
		ts, _, err := s.TMDB.DiscoverWith(ctx, tmdbType(sh.MediaType), tmdb.DiscoverQuery{Sort: sh.Sort, Genres: sh.GenreIDs, Providers: sh.Providers})
		if err != nil {
			return nil
		}
		var mainly, rest []string
		for _, t := range ts {
			switch {
			case t.BackdropPath == "":
			case len(t.GenreIDs) > 0 && slices.Contains(sh.GenreIDs, t.GenreIDs[0]):
				mainly = append(mainly, t.BackdropPath)
			default:
				rest = append(rest, t.BackdropPath)
			}
		}
		return append(mainly, rest...)
	}
	row := s.resolveShelf(ctx, r, sh, 1)
	if row == nil {
		return nil
	}
	var paths []string
	for _, v := range row.Titles {
		if v.BackdropPath != "" {
			paths = append(paths, v.BackdropPath)
		}
	}
	for _, it := range row.Items {
		if it.BackdropPath != "" {
			paths = append(paths, it.BackdropPath)
		}
	}
	return paths
}

// distinctArt picks each tile's backdrop from its choices, in order, never
// one an earlier tile has, so a title in several genres doesn't repeat.
func distinctArt(choices [][]string) []string {
	used := map[string]bool{}
	out := make([]string, len(choices))
	for i, c := range choices {
		for _, p := range c {
			if !used[p] {
				out[i] = p
				break
			}
		}
		if out[i] == "" && len(c) > 0 {
			out[i] = c[0]
		}
		used[out[i]] = true
	}
	return out
}

type artEntry struct {
	paths []string
	at    time.Time
}

var artCache = struct {
	sync.Mutex
	m map[string]artEntry
}{m: map[string]artEntry{}}

// providerLogo is TMDB's logo for a service hub's watch provider.
func (s *Server) providerLogo(ctx context.Context, h *db.Hub) string {
	if !s.TMDB.Enabled() {
		return ""
	}
	id := 0
	for _, sh := range h.Shelves {
		if len(sh.Providers) > 0 {
			id = sh.Providers[0]
			break
		}
	}
	if id == 0 {
		return ""
	}
	// The saved ID may no longer be listed; any of its service's will do.
	for _, p := range s.TMDB.ServiceProviders(ctx, []int{id}) {
		if p.LogoPath != "" {
			return p.LogoPath
		}
	}
	return ""
}

// channelLogo is a TV channel's logo as a square icon, the shape every app's
// service tiles expect (see images.IconPath).
func (s *Server) channelLogo(ctx context.Context, h *db.Hub) string {
	if !s.TMDB.Enabled() {
		return ""
	}
	for _, sh := range h.Shelves {
		if len(sh.Networks) > 0 {
			logo, err := s.TMDB.NetworkLogo(ctx, sh.Networks[0])
			if err != nil {
				slog.Debug("channel logo", "hub", h.ID, "err", err)
			}
			return images.IconPath(logo)
		}
	}
	return ""
}

// resolveHub is a hub's page: every shelf with something in it.
func (s *Server) resolveHub(ctx context.Context, r *http.Request, h *db.Hub) []layoutRow {
	rows := make([]*layoutRow, len(h.Shelves))
	var wg sync.WaitGroup
	for i, sh := range h.Shelves {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer safe.Recover("hub row")
			rows[i] = s.resolveShelf(ctx, r, sh, 1)
		}()
	}
	wg.Wait()
	out := []layoutRow{}
	for i, row := range rows {
		if row != nil {
			if row.ID == "" {
				row.ID = fmt.Sprint("shelf-", i)
			}
			out = append(out, *row)
		}
	}
	return withoutRepeats(out, map[string]bool{})
}
