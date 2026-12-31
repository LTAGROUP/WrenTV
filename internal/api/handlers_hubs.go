package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/LTAGROUP/wrentv/internal/db"
)

// ---------- layouts ----------

// layoutTarget is whose layout a config request is about: the caller's own
// ("me", the default) or everyone's default ("default", admins only).
func layoutTarget(w http.ResponseWriter, r *http.Request) (userID string, ok bool) {
	switch r.URL.Query().Get("target") {
	case "", "me":
		return principal(r).User.ID, true
	case "default":
		if !principal(r).IsAdmin() {
			writeErr(w, 403, "admin only")
			return "", false
		}
		return "", true
	}
	writeErr(w, 400, "target must be me or default")
	return "", false
}

func (s *Server) pageScope(w http.ResponseWriter, r *http.Request) (*pageScope, bool) {
	sc, err := s.scopeFor(r, chi.URLParam(r, "scope"))
	if errors.Is(err, errNotFound) {
		writeErr(w, 404, "page not found")
		return nil, false
	}
	if err != nil {
		writeErr(w, 500, err.Error())
		return nil, false
	}
	return sc, true
}

// handleLayout is a page's rows for the caller.
func (s *Server) handleLayout(w http.ResponseWriter, r *http.Request) {
	sc, ok := s.pageScope(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	entries, custom := s.effectiveLayout(ctx, r, sc)
	resp := map[string]any{"custom": custom}
	// ?limit= resolves the page a few rows at a time, from ?offset=;
	// nextOffset is where the next request starts, until there's no more.
	limit := queryInt(r, "limit", 0)
	if limit <= 0 {
		resp["rows"] = s.resolveLayout(ctx, r, sc, entries, map[string]bool{})
		writeJSON(w, 200, resp)
		return
	}
	visible := entries[:0:0]
	for _, e := range entries {
		if !e.Hidden {
			visible = append(visible, e)
		}
	}
	// Entries with nothing in them drop out, so keep going until there are
	// limit rows: a page is never short (or empty) while more remain.
	to := min(max(queryInt(r, "offset", 0), 0), len(visible))
	rows := []layoutRow{}
	seen := map[string]bool{}
	page := principal(r).User.ID + "|" + sc.key + "|"
	shown := map[string]bool{}
	if to > 0 {
		var ok bool
		if shown, ok = s.shown.get(page + strconv.Itoa(to)); !ok {
			// Not known (the server restarted, or it was a while ago): work
			// out what's above again.
			shown = map[string]bool{}
			s.resolveLayout(ctx, r, sc, visible[:to], shown)
		}
	}
	for len(rows) < limit && to < len(visible) && ctx.Err() == nil {
		next := min(to+limit-len(rows), len(visible))
		for _, row := range s.resolveLayout(ctx, r, sc, visible[to:next], shown) {
			if !seen[row.ID] {
				seen[row.ID] = true
				rows = append(rows, row)
			}
		}
		to = next
	}
	if to < len(visible) {
		s.shown.put(page+strconv.Itoa(to), shown)
		resp["nextOffset"] = to
	}
	resp["rows"] = rows
	writeJSON(w, 200, resp)
}

// layoutOption is a row the editor can add, or one already on the page.
type layoutOption struct {
	db.LayoutEntry
	Title  string `json:"title"`
	Detail string `json:"detail,omitempty"`
}

// handleLayoutConfig is a page's layout for the editor: the saved (or
// inherited) entries and every row that could go on the page.
func (s *Server) handleLayoutConfig(w http.ResponseWriter, r *http.Request) {
	sc, ok := s.pageScope(w, r)
	if !ok {
		return
	}
	uid, ok := layoutTarget(w, r)
	if !ok {
		return
	}
	resp, err := s.layoutConfig(r.Context(), r, sc, uid)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	// Who a row is for is the admin's business.
	if !principal(r).IsAdmin() {
		me := principal(r).User.ID
		kept := []layoutOption{}
		for _, o := range resp.Entries {
			if o.Options != nil {
				if !o.Options.Audience.Includes(me, principal(r).User.AccountID) {
					continue
				}
				opts := *o.Options
				opts.Audience = nil
				o.Options = &opts
			}
			kept = append(kept, o)
		}
		resp.Entries = kept
	}
	writeJSON(w, 200, resp)
}

// layoutConfig is a page's layout for an editor.
type layoutConfig struct {
	Entries    []layoutOption `json:"entries"`
	Custom     bool           `json:"custom"`
	HasDefault bool           `json:"hasDefault"`
	Options    []layoutOption `json:"options"`
}

// layoutConfig reads uid's layout of a page ("" is the default) as r's
// viewer would be offered it.
func (s *Server) layoutConfig(ctx context.Context, r *http.Request, sc *pageScope, uid string) (layoutConfig, error) {
	if uid == "" {
		r = lookAt(r)
	}
	def, hasDefault, _ := s.DB.Layout(ctx, sc.key, "")
	entries, custom, err := s.DB.Layout(ctx, sc.key, uid)
	if err != nil {
		return layoutConfig{}, err
	}
	if !custom {
		// A user starts from the default; the default starts from the built-in.
		if uid != "" && hasDefault {
			entries = def
		} else {
			entries = s.builtinLayout(r, sc)
		}
	}
	// The default is everyone's: its editor lists collections whoever they're for.
	keep := func(c *db.Collection) bool { return rowCollection(r, c) }
	if uid == "" {
		keep = func(c *db.Collection) bool { return c.ActiveOn(time.Now()) && visibleCollection(r, c) }
	}
	entries = withNewCollections(entries, s.scopeCollections(ctx, r, sc, keep))
	options := s.layoutOptions(ctx, r, sc)
	byKey := map[string]layoutOption{}
	for _, o := range options {
		byKey[o.Type+"|"+o.Ref] = o
	}
	out := []layoutOption{}
	for _, e := range entries {
		o, ok := byKey[e.Type+"|"+e.Ref]
		if !ok {
			continue // gone: a deleted hub or collection
		}
		o.Hidden, o.Options = e.Hidden, e.Options
		out = append(out, o)
	}
	return layoutConfig{Entries: out, Custom: custom, HasDefault: hasDefault, Options: options}, nil
}

func (s *Server) layoutOptions(ctx context.Context, r *http.Request, sc *pageScope) []layoutOption {
	out := []layoutOption{}
	for _, sh := range builtinShelves {
		if s.shelfFits(r, sc, sh) {
			out = append(out, layoutOption{LayoutEntry: db.LayoutEntry{Type: "shelf", Ref: sh.ref}, Title: sh.title, Detail: "Shelf"})
		}
	}
	out = append(out, layoutOption{LayoutEntry: db.LayoutEntry{Type: "category", Ref: genresRef(sc)}, Title: "Genres", Detail: "One hub for each genre of this page's titles"})
	if cats, err := s.DB.ListHubCategories(ctx); err == nil {
		for _, c := range cats {
			out = append(out, layoutOption{LayoutEntry: db.LayoutEntry{Type: "category", Ref: c.ID}, Title: c.Name, Detail: fmt.Sprintf("Hub category: %d hubs", len(c.HubIDs))})
		}
	}
	if hubs, err := s.DB.ListHubs(ctx); err == nil {
		for _, h := range hubs {
			if s.hubAvailable(h) {
				out = append(out, layoutOption{LayoutEntry: db.LayoutEntry{Type: "hub", Ref: h.ID}, Title: h.Name, Detail: "Hub"})
			}
		}
	}
	if cs, err := s.DB.CollectionsFor(ctx, principal(r).User.ID); err == nil {
		for _, c := range cs {
			if visibleCollection(r, c) && (sc.home() || c.LibraryID == "" || containsStr(sc.ids, c.LibraryID)) {
				out = append(out, layoutOption{LayoutEntry: db.LayoutEntry{Type: "collection", Ref: c.ID}, Title: c.Name, Detail: "Collection"})
			}
		}
	}
	return out
}

var layoutTypes = map[string]bool{"shelf": true, "hub": true, "category": true, "collection": true}

// cleanEntries checks the rows of a layout being saved and drops repeats.
func cleanEntries(in []db.LayoutEntry) ([]db.LayoutEntry, error) {
	if len(in) > 100 {
		return nil, errors.New("too many rows")
	}
	seen := map[string]bool{}
	entries := []db.LayoutEntry{}
	for _, e := range in {
		e.Ref = strings.TrimSpace(e.Ref)
		if !layoutTypes[e.Type] || e.Ref == "" {
			return nil, errors.New("unknown row " + e.Type + ":" + e.Ref)
		}
		o, err := cleanRowOptions(e.Options)
		if err != nil {
			return nil, err
		}
		e.Options = o
		if k := e.Type + "|" + e.Ref; !seen[k] {
			seen[k] = true
			entries = append(entries, e)
		}
	}
	return entries, nil
}

// cleanRowOptions checks a row's rules. An empty set stays, as that's how
// an editor says to clear the rules a row had.
func cleanRowOptions(o *db.RowOptions) (*db.RowOptions, error) {
	if o == nil {
		return nil, nil
	}
	out := *o
	if a := out.Audience; a != nil {
		switch a.Mode {
		case "", "everyone":
			out.Audience = nil
		case "only", "except":
		default:
			return nil, errors.New(`an audience is "everyone", "only" or "except"`)
		}
	}
	if sc := out.Schedule; sc != nil {
		if (sc.From == "") != (sc.Until == "") {
			return nil, errors.New("set both schedule dates, or neither")
		}
		for _, d := range []string{sc.From, sc.Until} {
			if d != "" {
				if _, err := time.Parse("01-02", d); err != nil {
					return nil, errors.New("schedule dates must be MM-DD")
				}
			}
		}
		for _, d := range sc.Weekdays {
			if d < 0 || d > 6 {
				return nil, errors.New("weekdays run from 0 (Sunday) to 6")
			}
		}
		if sc.StartHour < 0 || sc.StartHour > 24 || sc.EndHour < 0 || sc.EndHour > 24 {
			return nil, errors.New("hours run from 0 to 24")
		}
	}
	out.MinItems = min(max(out.MinItems, 0), 100)
	out.Title = strings.TrimSpace(out.Title)
	if len([]rune(out.Title)) > 80 {
		return nil, errors.New("a row's title can be at most 80 characters")
	}
	return &out, nil
}

func (s *Server) handleSetLayout(w http.ResponseWriter, r *http.Request) {
	sc, ok := s.pageScope(w, r)
	if !ok {
		return
	}
	uid, ok := layoutTarget(w, r)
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
	// Older editors send rows without their rules; saving mustn't drop them.
	before, _, _ := s.DB.Layout(r.Context(), sc.key, uid)
	rules := rowOptions(before)
	for i, e := range entries {
		if e.Options == nil {
			entries[i].Options = rules[e.Type+"|"+e.Ref]
		}
	}
	if err := s.DB.SetLayout(r.Context(), sc.key, uid, entries); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleResetLayout(w http.ResponseWriter, r *http.Request) {
	sc, ok := s.pageScope(w, r)
	if !ok {
		return
	}
	uid, ok := layoutTarget(w, r)
	if !ok {
		return
	}
	if err := s.DB.ResetLayout(r.Context(), sc.key, uid); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- hubs ----------

func (s *Server) handleHubs(w http.ResponseWriter, r *http.Request) {
	hubs, err := s.DB.ListHubs(r.Context())
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	cats, err := s.DB.ListHubCategories(r.Context())
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"hubs": nonNil(hubs), "categories": nonNil(cats)})
}

// handleHub is a hub's page: its card and resolved shelves.
func (s *Server) handleHub(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	id, err := url.PathUnescape(chi.URLParam(r, "id"))
	if err != nil {
		writeErr(w, 400, "bad hub id")
		return
	}
	h, err := s.hubFor(ctx, r, id)
	if err != nil {
		writeErr(w, 404, "hub not found")
		return
	}
	rows := s.resolveHub(ctx, r, h)
	writeJSON(w, 200, map[string]any{"hub": s.cardOf(ctx, r, h), "rows": rows, "shelves": h.Shelves})
}

var hubKinds = map[string]bool{"genre": true, "service": true, "channel": true, "custom": true}
var shelfSources = map[string]bool{"discover": true, "chart": true, "library": true, "collection": true}

func validHub(h *db.Hub) string {
	h.Name = strings.TrimSpace(h.Name)
	if h.Name == "" {
		return "name required"
	}
	if h.Kind == "" {
		h.Kind = "custom"
	}
	if !hubKinds[h.Kind] {
		return "unknown kind " + h.Kind
	}
	for i := range h.Shelves {
		sh := &h.Shelves[i]
		if !shelfSources[sh.Source] {
			return "unknown shelf source " + sh.Source
		}
		if sh.ID == "" {
			sh.ID = db.NewID()
		}
	}
	return ""
}

func (s *Server) handleCreateHub(w http.ResponseWriter, r *http.Request) {
	var h db.Hub
	if err := decode(r, &h); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	h.ID = ""
	if msg := validHub(&h); msg != "" {
		writeErr(w, 400, msg)
		return
	}
	if err := s.DB.SaveHub(r.Context(), &h); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 201, h)
}

func (s *Server) handleUpdateHub(w http.ResponseWriter, r *http.Request) {
	h, err := s.DB.GetHub(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeErr(w, 404, "hub not found")
		return
	}
	id, created, shelves := h.ID, h.CreatedAt, h.Shelves
	// Decoding over the old rows would keep any field a new one leaves out.
	h.Shelves = nil
	if err := decode(r, h); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	h.ID, h.CreatedAt = id, created
	if h.Shelves == nil {
		h.Shelves = shelves
	}
	if msg := validHub(h); msg != "" {
		writeErr(w, 400, msg)
		return
	}
	if err := s.DB.SaveHub(r.Context(), h); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, h)
}

func (s *Server) handleDeleteHub(w http.ResponseWriter, r *http.Request) {
	if err := s.DB.DeleteHub(r.Context(), chi.URLParam(r, "id")); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func validCategory(c *db.HubCategory) string {
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" {
		return "name required"
	}
	if c.Style == "" {
		c.Style = "tiles"
	}
	if c.Style != "tiles" && c.Style != "logos" {
		return "style must be tiles or logos"
	}
	if c.HubIDs == nil {
		c.HubIDs = []string{}
	}
	return ""
}

func (s *Server) handleCreateHubCategory(w http.ResponseWriter, r *http.Request) {
	var c db.HubCategory
	if err := decode(r, &c); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	c.ID = ""
	if msg := validCategory(&c); msg != "" {
		writeErr(w, 400, msg)
		return
	}
	if err := s.DB.SaveHubCategory(r.Context(), &c); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 201, c)
}

func (s *Server) handleUpdateHubCategory(w http.ResponseWriter, r *http.Request) {
	c, err := s.DB.GetHubCategory(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeErr(w, 404, "category not found")
		return
	}
	id, created := c.ID, c.CreatedAt
	if err := decode(r, c); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	c.ID, c.CreatedAt = id, created
	if msg := validCategory(c); msg != "" {
		writeErr(w, 400, msg)
		return
	}
	if err := s.DB.SaveHubCategory(r.Context(), c); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, c)
}

func (s *Server) handleDeleteHubCategory(w http.ResponseWriter, r *http.Request) {
	if err := s.DB.DeleteHubCategory(r.Context(), chi.URLParam(r, "id")); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleWatchProviders lists TMDB's streaming services, for building a service hub.
func (s *Server) handleWatchProviders(w http.ResponseWriter, r *http.Request) {
	if !s.TMDB.Enabled() {
		writeJSON(w, 200, []any{})
		return
	}
	ps, err := s.TMDB.RegionProviders(r.Context())
	if err != nil {
		writeErr(w, 502, err.Error())
		return
	}
	writeJSON(w, 200, nonNil(ps))
}
