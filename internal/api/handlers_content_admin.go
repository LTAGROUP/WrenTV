package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/LTAGROUP/wrentv/internal/auth"
	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/safe"
)

// The console's calendar, collections and home screens.

var errNoViewer = errors.New("viewer not found")

// asViewer is the request as another account would make it: the same
// request, holding their role and library access. Previews and household
// views reuse the viewer's own code paths, so they can't show more.
func (s *Server) asViewer(r *http.Request, u *db.User) (*http.Request, error) {
	ctx := r.Context()
	if me := principal(r); me.User.ID == u.ID {
		return r, nil
	}
	if u.IsProfile() {
		// What the account can reach, less being an admin.
		acct, err := s.DB.UserByID(ctx, u.AccountID)
		if err != nil {
			return nil, err
		}
		ar, err := s.asViewer(r, acct)
		if err != nil {
			return nil, err
		}
		p := *principal(ar)
		p.User, p.Role = u, "user"
		return r.WithContext(context.WithValue(ctx, principalKey, &p)), nil
	}
	var p *auth.Principal
	// Usernames made on this server have no Wren TV account to ask about.
	if s.Supa != nil && u.ExternalID != "" {
		var err error
		if p, err = s.Supa.PrincipalOf(ctx, u); err != nil {
			return nil, err
		}
	} else if u.IsAdmin {
		p = &auth.Principal{User: u, Role: "admin"}
	} else {
		libs, err := s.DB.LibraryAccess(ctx, u.ID)
		if err != nil {
			return nil, err
		}
		p = &auth.Principal{User: u, Role: "user", LibraryIDs: nonNil(libs)}
	}
	return r.WithContext(context.WithValue(ctx, principalKey, s.withStreamingAccess(ctx, p))), nil
}

// viewerRequest is asViewer by ID.
func (s *Server) viewerRequest(r *http.Request, id string) (*http.Request, error) {
	u, err := s.DB.UserByID(r.Context(), id)
	if err != nil {
		return nil, errNoViewer
	}
	vr, err := s.asViewer(r, u)
	if err != nil {
		return nil, errNoViewer
	}
	return vr, nil
}

// ---------- calendar ----------

func (s *Server) handleAdminCalendar(w http.ResponseWriter, r *http.Request) {
	q, bad := calendarRange(r, 100, "library")
	if bad != "" {
		writeErr(w, 400, bad)
		return
	}
	q.extended = true
	people, ok := s.calendarPeople(w, r, r.URL.Query().Get("viewer"), "all")
	if !ok {
		return
	}
	res, err := s.buildCalendar(r.Context(), people, q, true)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	users, err := s.DB.ListPeople(r.Context())
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	viewers := []calendarViewer{}
	for _, u := range users {
		viewers = append(viewers, viewerOf(u))
	}
	writeJSON(w, 200, map[string]any{"from": q.from.Format(time.DateOnly), "to": q.to.Format(time.DateOnly),
		"today": time.Now().In(q.loc).Format(time.DateOnly), "viewers": viewers, "entries": res.entries,
		"truncated": res.truncated, "refreshedAt": res.refreshed.UTC().Format(time.RFC3339)})
}

// ---------- collections ----------

// previewMax is how many titles a preview shows.
const previewMax = 40

type collectionPreview struct {
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Items       []titleView `json:"items"`
	Count       int         `json:"count"`
	// Missing is how many of them the library doesn't have.
	Missing  int      `json:"missing"`
	Warnings []string `json:"warnings"`
	// Excluded is what was left out by name.
	Excluded []excludedTitle `json:"excluded,omitempty"`
}

// handleCollectionPreview shows what a collection would hold, without
// saving it. The body is the one creating it takes.
func (s *Server) handleCollectionPreview(w http.ResponseWriter, r *http.Request) {
	var req collectionReq
	if err := decode(r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	c := &db.Collection{Kind: "manual"}
	if req.Name == nil || strings.TrimSpace(*req.Name) == "" {
		name := ""
		if req.Kind == nil || *req.Kind != "tmdb" {
			name = "Preview"
		}
		req.Name = &name
	}
	if err := req.apply(c); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	// Editing a saved collection sends its addresses back masked.
	var before []db.CollectionSource
	if id := r.URL.Query().Get("id"); id != "" {
		if old, err := s.DB.GetCollection(ctx, id); err == nil && old.OwnerID == "" {
			before = allSources(old)
		}
	}
	if err := restoreRefs(c, before); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	ownWatchlist(r, c, db.CollectionRules{})
	ownSourceWatchlists(r, c, before)
	s.resolveExclude(ctx, c)

	out := collectionPreview{Items: []titleView{}, Warnings: []string{}}
	var views []titleView
	switch {
	case c.Kind == "tmdb":
		warnings, err := s.syncSources(ctx, c)
		if err != nil {
			writeErr(w, 502, err.Error())
			return
		}
		out.Warnings = append(out.Warnings, warnings...)
		views = s.collectionTitles(ctx, r, c)
		if c.ItemLimit > 0 && len(views) > c.ItemLimit {
			views = views[:c.ItemLimit]
		}
		if c.Sort != "" && c.Sort != "custom" {
			sortViews(views, c.Sort)
		}
	case c.Kind == "manual":
		for _, id := range req.ItemIDs {
			if it, err := s.DB.GetItem(ctx, id); err == nil && principal(r).CanAccess(it.LibraryID) && keepItem(c, it) {
				views = append(views, itemView(it))
			}
		}
		// As the saved collection would order and cap them.
		if c.Sort != "" && c.Sort != "custom" {
			sortViews(views, c.Sort)
		}
		if c.ItemLimit > 0 && len(views) > c.ItemLimit {
			views = views[:c.ItemLimit]
		}
	default:
		items, _, err := s.collectionItems(ctx, r, c, 0)
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		for _, it := range items {
			views = append(views, itemView(it))
		}
	}
	out.Name, out.Description, out.Count = c.Name, c.Description, len(views)
	for _, v := range views {
		if v.Item == nil {
			out.Missing++
		}
	}
	if len(views) == 0 {
		out.Warnings = append(out.Warnings, "Nothing matches yet")
	}
	out.Items = nonNil(views[:min(len(views), previewMax)])
	out.Excluded = s.excludedTitles(ctx, r, c)
	writeJSON(w, 200, out)
}

type collectionTemplate struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Category    string `json:"category"`
	// Needs names the fields the owner must fill in first.
	Needs []string `json:"needs,omitempty"`
	// Collection is a body for creating or previewing it.
	Collection map[string]any `json:"collection"`
}

func collectionTemplates() []collectionTemplate {
	type m = map[string]any
	chart := func(name, source, mt string) m {
		return m{"name": name, "kind": "tmdb", "rules": m{"source": source, "mediaType": mt}, "itemLimit": 40, "showOnHome": true, "showMissing": true}
	}
	smart := func(name, sort string, rules m, more ...m) m {
		out := m{"name": name, "kind": "smart", "rules": rules, "sort": sort, "showOnHome": true}
		for _, x := range more {
			for k, v := range x {
				out[k] = v
			}
		}
		return out
	}
	list := func(name string, rules m) m {
		return m{"name": name, "kind": "tmdb", "rules": rules, "showMissing": true, "showOnHome": true}
	}
	t := func(id, name, category, desc string, c m, needs ...string) collectionTemplate {
		return collectionTemplate{ID: id, Name: name, Category: category, Description: desc, Needs: needs, Collection: c}
	}
	return []collectionTemplate{
		t("trending-movies", "Trending movies", "Charts", "What TMDB says is being watched this week.", chart("Trending Movies", "trending", "movie")),
		t("trending-shows", "Trending shows", "Charts", "The series people are watching this week.", chart("Trending Shows", "trending", "show")),
		t("popular-movies", "Popular movies", "Charts", "The most popular films right now.", chart("Popular Movies", "popular", "movie")),
		t("acclaimed", "All-time favourites", "Charts", "The highest rated films on TMDB.", chart("Top Rated Movies", "top_rated", "movie")),
		t("in-theaters", "In theaters", "Charts", "Films playing at the cinema now.", chart("In Theaters", "now_playing", "movie")),
		t("coming-soon", "Coming soon", "Charts", "Films due at the cinema.", chart("Coming Soon", "upcoming", "movie")),
		t("on-the-air", "On the air", "Charts", "Series with new episodes.", chart("On the Air", "airing", "show")),
		t("awards", "Award winners", "Lists", "Paste an MDBList list of the awards you care about.",
			list("Award Winners", m{"source": "mdblist", "sourceRef": ""}), "rules.sourceRef"),
		t("letterboxd", "A Letterboxd list", "Lists", "Follow any public Letterboxd list or watchlist.",
			list("", m{"source": "letterboxd", "sourceRef": ""}), "rules.sourceRef"),
		t("anime", "Trending anime", "Lists", "What's trending on AniList.", list("Trending Anime", m{"source": "anilist", "sourceRef": "trending"})),
		t("director", "A director's films", "People", "Everything one director has made.",
			list("", m{"source": "person", "sourceId": 0, "sourceRef": "directing", "mediaType": "movie"}), "rules.sourceId"),
		t("actor", "An actor's films", "People", "One performer's work, best known first.",
			list("", m{"source": "person", "sourceId": 0, "sourceRef": "acting", "mediaType": "movie"}), "rules.sourceId"),
		t("christmas", "Christmas", "Seasonal", "Titles with Christmas in the name, shown through December.",
			smart("Christmas", "title", m{"titleContains": "Christmas"}, m{"visibleFrom": "12-01", "visibleUntil": "12-31"})),
		t("halloween", "Halloween", "Seasonal", "Your horror films, shown through October.",
			smart("Halloween", "rating", m{"kind": "movie", "genres": []string{"Horror"}}, m{"visibleFrom": "10-01", "visibleUntil": "10-31"})),
		t("eighties", "The 1980s", "Library", "Films from the 1980s.", smart("The 80s", "rating", m{"kind": "movie", "yearFrom": 1980, "yearTo": 1989})),
		t("nineties", "The 1990s", "Library", "Films from the 1990s.", smart("The 90s", "rating", m{"kind": "movie", "yearFrom": 1990, "yearTo": 1999})),
		t("short-films", "Short films", "Library", "Films of 40 minutes or less.", smart("Short Films", "added", m{"kind": "movie", "maxMinutes": 40})),
		t("4k-hdr", "4K HDR", "Library", "What shows off a good screen.", smart("4K HDR", "added", m{"minHeight": 1500, "hdr": true})),
		t("unwatched-gems", "Unwatched gems", "Library", "Highly rated and not yet watched.", smart("Unwatched Gems", "rating", m{"unwatched": true, "minRating": 7.5})),
		t("new-arrivals", "New this month", "Library", "Added in the last 30 days.", smart("New This Month", "added", m{"addedDays": 30})),
	}
}

func (s *Server) handleCollectionTemplates(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"templates": collectionTemplates()})
}

// shownOn is one place a collection appears.
type shownOn struct {
	Type  string `json:"type"` // "home", "library", "layout" or "hub"
	Label string `json:"label"`
}

type adminCollection struct {
	Collection *db.Collection `json:"collection"`
	// Status is "ok", "error", "waiting" (not read yet) or "hidden" (out of season).
	Status   string    `json:"status"`
	Count    int       `json:"count"`
	Missing  int       `json:"missing"`
	LastSync int64     `json:"lastSync,omitempty"`
	NextSync int64     `json:"nextSync,omitempty"`
	Error    string    `json:"error,omitempty"`
	ShownOn  []shownOn `json:"shownOn"`
	// Art is a few of its posters, for a collage when it has no art of its own.
	Art []string `json:"art,omitempty"`
}

// artMax is how many posters a collection's tile can use.
const artMax = 4

func (a *adminCollection) addArt(path string) {
	if path != "" && len(a.Art) < artMax {
		a.Art = append(a.Art, path)
	}
}

// collectionPlaces maps each collection to the pages and hubs that show it.
func (s *Server) collectionPlaces(ctx context.Context, cs []*db.Collection) (map[string][]shownOn, error) {
	out := map[string][]shownOn{}
	add := func(id, kind, label string) {
		if p := (shownOn{kind, label}); !slices.Contains(out[id], p) {
			out[id] = append(out[id], p)
		}
	}
	libs, err := s.DB.ListLibraries(ctx)
	if err != nil {
		return nil, err
	}
	libName := map[string]string{}
	for _, l := range libs {
		libName[l.ID] = l.Name
	}
	for _, c := range cs {
		if c.ShowOnHome {
			add(c.ID, "home", "Home")
		}
		if c.ShowInLibrary && libName[c.LibraryID] != "" {
			add(c.ID, "library", libName[c.LibraryID])
		}
	}
	layouts, err := s.DB.AllLayouts(ctx)
	if err != nil {
		return nil, err
	}
	users, err := s.DB.ListPeople(ctx)
	if err != nil {
		return nil, err
	}
	names := map[string]string{"": "everyone"}
	for _, u := range users {
		names[u.ID] = viewerOf(u).Name
	}
	for _, l := range layouts {
		page := l.Scope
		if id, ok := strings.CutPrefix(l.Scope, "library:"); ok {
			page = libName[id]
		}
		for _, e := range l.Entries {
			if e.Type == "collection" && !e.Hidden && page != "" && names[l.UserID] != "" {
				add(e.Ref, "layout", page+" page of "+names[l.UserID])
			}
		}
	}
	hubs, err := s.DB.ListHubs(ctx)
	if err != nil {
		return nil, err
	}
	for _, h := range hubs {
		for _, sh := range h.Shelves {
			if sh.Source == "collection" {
				add(sh.CollectionID, "hub", h.Name)
			}
		}
	}
	return out, nil
}

func (s *Server) handleAdminCollections(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	cs, err := s.DB.ListCollections(ctx)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	places, err := s.collectionPlaces(ctx, cs)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	s.syncStaleCollections()
	out := []adminCollection{}
	for _, c := range cs {
		a := adminCollection{Status: "ok", Error: c.SyncError, ShownOn: nonNil(places[c.ID])}
		if c.Kind == "tmdb" {
			a.LastSync, a.NextSync = c.SyncedAt, nextSync(c).Unix()
		}
		// One collection that can't be counted mustn't empty the list.
		err := safe.Call("collection count", func() error {
			if c.Kind == "tmdb" {
				views := s.collectionTitles(ctx, r, c)
				if c.ItemLimit > 0 && len(views) > c.ItemLimit {
					views = views[:c.ItemLimit]
				}
				a.Count = len(views)
				for _, v := range views {
					a.addArt(v.PosterPath)
					if v.Item == nil {
						a.Missing++
					}
				}
				return nil
			}
			items, _, err := s.collectionItems(ctx, r, c, 0)
			a.Count = len(items)
			for _, it := range items {
				a.addArt(it.PosterPath)
			}
			return err
		})
		switch {
		case err != nil:
			a.Status, a.Error = "error", err.Error()
		case c.SyncError != "":
			a.Status = "error"
		case c.Kind == "tmdb" && c.SyncedAt == 0:
			a.Status = "waiting"
		case !c.ActiveOn(time.Now()):
			a.Status = "hidden"
		}
		c.ItemCount, c.Active, c.Group = a.Count, c.ActiveOn(time.Now()), c.GroupOf()
		a.Collection = shownCollection(r, c)
		out = append(out, a)
	}
	writeJSON(w, 200, out)
}

// ---------- home screens ----------

// layoutUser is who an admin's layout request is about: a viewer's ID, or
// "" for everyone's default. vr is the request as that viewer, and the
// page is the one they'd see.
func (s *Server) layoutUser(w http.ResponseWriter, r *http.Request) (vr *http.Request, uid string, sc *pageScope, ok bool) {
	user := r.URL.Query().Get("user")
	vr = r
	if user == "" {
		writeErr(w, 400, `user is a viewer's ID or "default"`)
		return
	}
	if user != "default" {
		var err error
		if vr, err = s.viewerRequest(r, user); err != nil {
			writeErr(w, 404, err.Error())
			return
		}
		uid = user
	}
	vr = lookAt(vr)
	sc, ok = s.pageScope(w, vr)
	return
}

func (s *Server) handleAdminLayout(w http.ResponseWriter, r *http.Request) {
	vr, uid, sc, ok := s.layoutUser(w, r)
	if !ok {
		return
	}
	cfg, err := s.layoutConfig(vr.Context(), vr, sc, uid)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, cfg)
}

// handleAdminSetLayout saves a layout exactly as sent, row rules and all.
func (s *Server) handleAdminSetLayout(w http.ResponseWriter, r *http.Request) {
	_, uid, sc, ok := s.layoutUser(w, r)
	if !ok {
		return
	}
	var req struct {
		Entries []db.LayoutEntry `json:"entries"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	entries, err := cleanEntries(req.Entries)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if uid != "" {
		entries = s.keepCatalogs(r.Context(), sc.key, uid, entries)
	}
	if err := s.DB.SetLayout(r.Context(), sc.key, uid, entries); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAdminResetLayout(w http.ResponseWriter, r *http.Request) {
	_, uid, sc, ok := s.layoutUser(w, r)
	if !ok {
		return
	}
	if err := s.DB.ResetLayout(r.Context(), sc.key, uid); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type skippedRow struct {
	Type  string `json:"type"`
	Ref   string `json:"ref"`
	Title string `json:"title"`
	Why   string `json:"why"`
}

// handlePreviewLayout is a page as a viewer would get it now, saying why
// each row is there and why the others aren't. For "default" it's the
// default layout with the admin's own access. POSTed entries are previewed
// in place of the saved ones, so an editor can show a change before saving.
func (s *Server) handlePreviewLayout(w http.ResponseWriter, r *http.Request) {
	vr, uid, sc, ok := s.layoutUser(w, r)
	if !ok {
		return
	}
	var draft []db.LayoutEntry
	if r.Method == http.MethodPost {
		var req struct {
			Entries []db.LayoutEntry `json:"entries"`
		}
		if err := decode(r, &req); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		var err error
		if draft, err = cleanEntries(req.Entries); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
	}
	ctx, cancel := context.WithTimeout(vr.Context(), 30*time.Second)
	defer cancel()
	entries, custom := []db.LayoutEntry{}, false
	def, hasDefault, _ := s.DB.Layout(ctx, sc.key, "")
	newCols := func() []db.LayoutEntry {
		return s.scopeCollections(ctx, vr, sc, func(c *db.Collection) bool { return rowCollection(vr, c) })
	}
	switch {
	case draft != nil && uid != "":
		entries, custom = withNewCollections(underDefault(draft, def, uid, s.DB.AccountOf(ctx, uid)), newCols()), true
	case draft != nil:
		entries, hasDefault = withNewCollections(draft, newCols()), true
	case uid != "":
		entries, custom = s.effectiveLayout(ctx, vr, sc)
	case hasDefault:
		entries = withNewCollections(def, newCols())
	default:
		entries = s.builtinLayout(vr, sc)
	}
	source := "built-in"
	switch {
	case custom:
		source = "own"
	case hasDefault:
		source = "default"
	}
	from := map[string]string{"own": "On their own layout", "default": "On the default layout", "built-in": "On the built-in layout"}[source]

	titles := map[string]string{}
	for _, o := range s.layoutOptions(ctx, r, sc) {
		titles[o.Type+"|"+o.Ref] = o.Title
	}
	rows, skipped := []layoutRow{}, []skippedRow{}
	got := make([][]layoutRow, len(entries))
	why := make([]string, len(entries))
	each(len(entries), func(i int) {
		e := entries[i]
		if e.Hidden {
			why[i] = "hidden"
			return
		}
		why[i] = "it couldn't be loaded" // stands if the row crashes
		got[i], why[i] = s.resolveEntry(ctx, vr, sc, e)
	})
	seen := map[string]bool{}
	for i, e := range entries {
		if len(got[i]) == 0 {
			skipped = append(skipped, skippedRow{Type: e.Type, Ref: e.Ref, Title: firstNonEmpty(titles[e.Type+"|"+e.Ref], e.Ref), Why: why[i]})
			continue
		}
		for _, row := range got[i] {
			if !seen[row.ID] {
				seen[row.ID] = true
				row.Why = rowReason(from, e)
				rows = append(rows, row)
			}
		}
	}
	writeJSON(w, 200, map[string]any{"source": source, "custom": custom, "rows": rows, "skipped": skipped})
}

// rowReason says why a row is on the page.
func rowReason(from string, e db.LayoutEntry) string {
	parts := []string{from}
	if o := e.Options; o != nil {
		if o.Audience != nil {
			parts = append(parts, "they're in its audience")
		}
		if o.Schedule != nil && scheduleText(o.Schedule) != "" {
			parts = append(parts, "scheduled "+scheduleText(o.Schedule))
		}
	}
	return strings.Join(parts, "; ")
}

func scheduleText(s *db.RowSchedule) string {
	var parts []string
	if s.From != "" {
		parts = append(parts, s.From+" to "+s.Until)
	}
	if len(s.Weekdays) > 0 {
		var days []string
		for _, d := range s.Weekdays {
			days = append(days, time.Weekday(d).String()[:3])
		}
		parts = append(parts, strings.Join(days, ", "))
	}
	if s.StartHour != s.EndHour {
		parts = append(parts, strconv.Itoa(s.StartHour)+":00 to "+strconv.Itoa(s.EndHour)+":00")
	}
	return strings.Join(parts, ", ")
}

// handleCopyLayout gives other viewers (or the default) the same page as
// one viewer's or the default's.
func (s *Server) handleCopyLayout(w http.ResponseWriter, r *http.Request) {
	sc, ok := s.pageScope(w, r)
	if !ok {
		return
	}
	var req struct {
		From string   `json:"from"`
		To   []string `json:"to"` // viewer IDs, "default", or "all" viewers
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	ctx := r.Context()
	users, err := s.DB.ListPeople(ctx)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	id := func(v string) (string, bool) {
		if v == "default" {
			return "", true
		}
		return v, slices.ContainsFunc(users, func(u *db.User) bool { return u.ID == v })
	}
	from, ok := id(req.From)
	if !ok {
		writeErr(w, 404, errNoViewer.Error())
		return
	}
	entries, saved, err := s.DB.Layout(ctx, sc.key, from)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if !saved {
		writeErr(w, 400, "there's no saved layout to copy from; arrange and save it first")
		return
	}
	var targets []string
	for _, v := range req.To {
		if v == "all" {
			for _, u := range users {
				targets = append(targets, u.ID)
			}
			continue
		}
		t, ok := id(v)
		if !ok {
			writeErr(w, 404, errNoViewer.Error())
			return
		}
		targets = append(targets, t)
	}
	slices.Sort(targets)
	targets = slices.DeleteFunc(slices.Compact(targets), func(t string) bool { return t == from })
	if len(targets) == 0 {
		writeErr(w, 400, "choose who to copy the layout to")
		return
	}
	for _, t := range targets {
		if err := s.DB.SetLayout(ctx, chi.URLParam(r, "scope"), t, entries); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
	}
	writeJSON(w, 200, map[string]int{"copied": len(targets)})
}
