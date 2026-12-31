package api

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/netguard"
	"github.com/LTAGROUP/wrentv/internal/safe"
)

// Personal catalogs: lists from Stremio addons, MDBList, Letterboxd and the
// like, or from a linked account, that a viewer puts on their own pages.
// Each is a collection with an owner, so rows, pages and refreshing are the
// collections'; only its owner ever sees it. Kids' profiles have none.

const (
	maxCatalogs = 30
	// catalogTitles is how many titles each keeps.
	catalogTitles = 200
)

func (s *Server) routesCatalogs(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(onlyPeople, noKidsCatalogs)
		r.Get("/api/me/catalogs", s.handleCatalogs)
		r.Post("/api/me/catalogs", s.handleAddCatalogs)
		r.Get("/api/me/catalogs/lists", s.handleCatalogLists)
		r.Post("/api/me/catalogs/find", s.handleFindCatalogs)
		r.Put("/api/me/catalogs/order", s.handleCatalogOrder)
		r.Patch("/api/me/catalogs/{id}", s.handleUpdateCatalog)
		r.Delete("/api/me/catalogs/{id}", s.handleDeleteCatalog)
		r.Post("/api/me/catalogs/{id}/refresh", s.handleRefreshCatalog)
	})
}

func noKidsCatalogs(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if principal(r).User.Kids {
			writeErr(w, http.StatusForbidden, "Kids' profiles can't add catalogs")
			return
		}
		next.ServeHTTP(w, r)
	})
}

type lookingKey struct{}

// lookAt marks a request made to look at someone's pages for an admin, or at
// everyone's: nobody's personal catalogs are in it.
func lookAt(r *http.Request) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), lookingKey{}, true))
}

func lookingIn(r *http.Request) bool { return r.Context().Value(lookingKey{}) != nil }

// catalogView is one of the viewer's catalogs as its settings show it.
type catalogView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// From says where it comes from ("MDBList", "v3.example.com").
	From       string `json:"from"`
	ShowOnHome bool   `json:"showOnHome"`
	Titles     int    `json:"titles"`
	// Loading: its titles haven't been read for the first time yet.
	Loading  bool   `json:"loading,omitempty"`
	Error    string `json:"error,omitempty"`
	SyncedAt int64  `json:"syncedAt,omitempty"`
}

var sourceLabels = map[string]string{"mdblist": "MDBList", "bingecat": "BingeCat", "simkl": "Simkl", "trakt": "Trakt",
	"letterboxd": "Letterboxd", "anilist": "AniList", "list": "TMDB", "collection": "TMDB"}

func catalogFrom(ru db.CollectionRules) string {
	if ru.Source == "stremio" {
		if u, err := addonURL(ru.SourceRef); err == nil {
			return u.Hostname()
		}
		return "Addon"
	}
	return firstNonEmpty(sourceLabels[ru.Source], ru.Source)
}

func viewCatalog(c *db.Collection) catalogView {
	return catalogView{ID: c.ID, Name: c.Name, From: catalogFrom(c.Rules), ShowOnHome: c.ShowOnHome, Titles: len(uniqueTitles(c)),
		Loading: c.SyncedAt == 0 && c.SyncError == "", Error: c.SyncError, SyncedAt: c.SyncedAt}
}

func (s *Server) handleCatalogs(w http.ResponseWriter, r *http.Request) {
	cs, err := s.DB.CatalogsOf(r.Context(), principal(r).User.ID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	out := make([]catalogView, 0, len(cs))
	for _, c := range cs {
		out = append(out, viewCatalog(c))
	}
	writeJSON(w, 200, map[string]any{"catalogs": out, "max": maxCatalogs})
}

// foundCatalog is something that can be added.
type foundCatalog struct {
	Source   string `json:"source"`
	Ref      string `json:"ref,omitempty"`
	SourceID int    `json:"sourceId,omitempty"`
	Name     string `json:"name"`
	// Detail tells ones of the same name apart ("Movies").
	Detail string `json:"detail,omitempty"`
	Count  int    `json:"count,omitempty"`
	// Added: the viewer has it already.
	Added bool `json:"added,omitempty"`
}

func (f foundCatalog) rules(userID string) db.CollectionRules {
	ru := db.CollectionRules{Source: f.Source, SourceRef: strings.TrimSpace(f.Ref), SourceID: f.SourceID}
	if ru.IsWatchlist() {
		ru.SimklUser = userID
	}
	return ru
}

// markAdded notes which of the found catalogs the viewer has.
func markAdded(found []foundCatalog, have []*db.Collection) {
	for i, f := range found {
		found[i].Added = slices.ContainsFunc(have, func(c *db.Collection) bool {
			return c.Rules.Source == f.Source && c.Rules.SourceRef == f.Ref && c.Rules.SourceID == f.SourceID
		})
	}
}

var (
	anilistLink = regexp.MustCompile(`^https?://(?:www\.)?anilist\.co/user/([A-Za-z0-9_]{2,30})(?:/animelist(?:/([A-Za-z]+))?)?/?$`)
	tmdbLink    = regexp.MustCompile(`^https?://(?:www\.)?themoviedb\.org/(list|collection)/(\d+)`)
)

// refuse answers with why something can't be done, written to be shown to the
// viewer as it stands.
func refuse(w http.ResponseWriter, status int, why string) {
	if why != "" {
		why = strings.ToUpper(why[:1]) + why[1:]
	}
	writeErr(w, status, why)
}

// handleFindCatalogs says what an address holds: every catalog of an addon's
// manifest, or the one list it is.
func (s *Server) handleFindCatalogs(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL string `json:"url"`
	}
	if err := decode(r, &req); err != nil {
		refuse(w, 400, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if !s.homeOwner(ctx, principal(r).User.ID) {
		ctx = publicOnly(ctx)
	}
	name, found, err := findCatalogs(ctx, strings.TrimSpace(req.URL))
	if err != nil {
		refuse(w, 422, err.Error())
		return
	}
	have, err := s.DB.CatalogsOf(ctx, principal(r).User.ID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	markAdded(found, have)
	writeJSON(w, 200, map[string]any{"name": name, "catalogs": found})
}

func findCatalogs(ctx context.Context, link string) (name string, out []foundCatalog, err error) {
	one := func(f foundCatalog, entries int, err error) (string, []foundCatalog, error) {
		if err != nil {
			return "", nil, err
		}
		f.Count = entries
		return f.Name, []foundCatalog{f}, nil
	}
	if link == "" {
		return "", nil, errors.New("paste an address first")
	}
	if !strings.Contains(link, "://") && strings.Contains(link, ".") {
		link = "https://" + link
	}
	if m := anilistLink.FindStringSubmatch(link); m != nil {
		ref := "user/" + m[1]
		if st := strings.ToLower(m[2]); st == "watching" {
			ref += "/current"
		} else if st != "" {
			ref += "/" + st
		}
		n, es, err := anilistList(ctx, ref, catalogTitles)
		return one(foundCatalog{Source: "anilist", Ref: ref, Name: n}, len(es), err)
	}
	if m := tmdbLink.FindStringSubmatch(link); m != nil {
		id, _ := strconv.Atoi(m[2])
		return one(foundCatalog{Source: m[1], SourceID: id, Name: "TMDB " + m[1] + " " + m[2]}, 0, nil)
	}
	if u, err := url.Parse(link); err == nil {
		switch strings.TrimPrefix(u.Hostname(), "www.") {
		case "mdblist.com":
			n, ts, err := mdblistTitles(ctx, link)
			return one(foundCatalog{Source: "mdblist", Ref: link, Name: n}, len(ts), err)
		case "letterboxd.com":
			n, es, err := letterboxdList(ctx, link)
			return one(foundCatalog{Source: "letterboxd", Ref: link, Name: n}, len(es), err)
		}
	}
	u, err := addonURL(link)
	if err != nil {
		return "", nil, errors.New("that isn't a link this can read. Paste an addon's manifest.json address, or a list from MDBList, Letterboxd, AniList or TMDB")
	}
	if !strings.HasSuffix(u.EscapedPath(), "/manifest.json") {
		n, es, err := addonList(ctx, link, catalogTitles)
		return one(foundCatalog{Source: "stremio", Ref: link, Name: n}, len(es), err)
	}
	u.Fragment = ""
	var m addonManifest
	if err := addonGet(ctx, u.String(), &m); err != nil {
		return "", nil, err
	}
	for _, c := range m.Catalogs {
		if c.Type == "tv" || c.Type == "channel" || c.Type == "events" || c.ID == "" ||
			slices.ContainsFunc(c.Extra, func(e addonExtra) bool { return e.IsRequired }) {
			continue // live channels, or a search box
		}
		at := *u
		at.Fragment = c.Type + "/" + c.ID
		detail := map[string]string{"movie": "Movies", "series": "Series"}[c.Type]
		if detail == "" {
			detail = slugName(c.Type)
		}
		out = append(out, foundCatalog{Source: "stremio", Ref: at.String(), Name: firstNonEmpty(c.Name, slugName(c.ID)), Detail: detail})
	}
	// "Popular" for movies and again for series: told apart once added, too.
	names := map[string]int{}
	for _, f := range out {
		names[f.Name]++
	}
	for i, f := range out {
		if names[f.Name] > 1 {
			out[i].Name += " " + f.Detail
		}
	}
	if len(out) == 0 {
		return "", nil, errors.New("that addon has no catalogs that can be listed")
	}
	return m.Name, out, nil
}

// catalogAccount is a linked account and what it offers.
type catalogAccount struct {
	Tracker string         `json:"tracker"`
	Label   string         `json:"label"`
	Lists   []foundCatalog `json:"lists"`
	Error   string         `json:"error,omitempty"`
}

// handleCatalogLists names the lists of the viewer's linked accounts.
func (s *Server) handleCatalogLists(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	uid := principal(r).User.ID
	have, err := s.DB.CatalogsOf(ctx, uid)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	got := make([]*catalogAccount, len(db.Trackers))
	var wg sync.WaitGroup
	for i, id := range db.Trackers {
		if s.Tracking == nil || !s.Tracking.On(id) {
			continue
		}
		if a, err := s.DB.GetTracker(ctx, id, uid); err != nil || a == nil {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer safe.Recover("account lists")
			a := &catalogAccount{Tracker: id, Label: s.Tracking.Label(id), Lists: []foundCatalog{}}
			ls, err := s.Tracking.Lists(ctx, id, uid)
			if err != nil {
				a.Error = err.Error()
			}
			for _, l := range ls {
				a.Lists = append(a.Lists, foundCatalog{Source: id, Ref: l.Ref, Name: l.Name, Count: l.Count})
			}
			markAdded(a.Lists, have)
			got[i] = a
		}()
	}
	wg.Wait()
	out := []*catalogAccount{}
	for _, a := range got {
		if a != nil {
			out = append(out, a)
		}
	}
	writeJSON(w, 200, map[string]any{"accounts": out})
}

// handleAddCatalogs adds catalogs that were found. Their titles are read in
// the background: some take a minute.
func (s *Server) handleAddCatalogs(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Catalogs   []foundCatalog `json:"catalogs"`
		ShowOnHome *bool          `json:"showOnHome"`
	}
	if err := decode(r, &req); err != nil {
		refuse(w, 400, err.Error())
		return
	}
	ctx, uid := r.Context(), principal(r).User.ID
	if !s.TMDB.Enabled() {
		refuse(w, 409, "catalogs need the server's TMDB key, which its owner hasn't added")
		return
	}
	have, err := s.DB.CatalogsOf(ctx, uid)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	markAdded(req.Catalogs, have)
	var add []*db.Collection
	last := 0
	for _, c := range have {
		last = max(last, c.HomeOrder)
	}
	for _, f := range req.Catalogs {
		if f.Added {
			continue
		}
		ru := f.rules(uid)
		if err := catalogRef(ru); err != nil {
			refuse(w, 400, err.Error())
			return
		}
		last++
		name := strings.TrimSpace(f.Name)
		if name == "" {
			name = catalogFrom(ru)
		}
		add = append(add, &db.Collection{Kind: "tmdb", Name: clip(name, 120), Rules: ru, OwnerID: uid, ItemLimit: catalogTitles,
			ShowOnHome: req.ShowOnHome == nil || *req.ShowOnHome, HomeOrder: last, ShowMissing: true})
	}
	if len(have)+len(add) > maxCatalogs {
		refuse(w, 409, "you can have up to "+strconv.Itoa(maxCatalogs)+" catalogs")
		return
	}
	for _, c := range add {
		if err := s.DB.SaveCollection(ctx, c); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
	}
	s.readCatalogs(add)
	s.handleCatalogs(w, r)
}

// readCatalogs reads catalogs' titles, one after another.
func (s *Server) readCatalogs(cs []*db.Collection) {
	safe.Go("reading catalogs", func() {
		for _, c := range cs {
			s.refreshNow(context.Background(), c)
		}
	})
}

// catalogRef checks a source may be somebody's personal catalog.
func catalogRef(ru db.CollectionRules) error {
	if sourceLabels[ru.Source] == "" && ru.Source != "stremio" {
		return errors.New("that can't be added as a catalog")
	}
	if strings.Contains(ru.SourceRef, "…") {
		return errors.New("paste the addon's whole address again")
	}
	return externalRef(ru)
}

// catalog is the viewer's own catalog a request names.
func (s *Server) catalog(w http.ResponseWriter, r *http.Request) (*db.Collection, bool) {
	c, err := s.DB.GetCollection(r.Context(), chi.URLParam(r, "id"))
	if err != nil || c.OwnerID == "" || c.OwnerID != principal(r).User.ID {
		refuse(w, 404, "catalog not found")
		return nil, false
	}
	return c, true
}

func (s *Server) handleUpdateCatalog(w http.ResponseWriter, r *http.Request) {
	c, ok := s.catalog(w, r)
	if !ok {
		return
	}
	var req struct {
		Name       *string `json:"name"`
		ShowOnHome *bool   `json:"showOnHome"`
	}
	if err := decode(r, &req); err != nil {
		refuse(w, 400, err.Error())
		return
	}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" || len(name) > 120 {
			refuse(w, 400, "give it a name of up to 120 letters")
			return
		}
		c.Name = name
	}
	moved := req.ShowOnHome != nil && *req.ShowOnHome != c.ShowOnHome
	if moved {
		c.ShowOnHome = *req.ShowOnHome
	}
	if err := s.DB.SetCatalog(r.Context(), c); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if moved {
		// A home page they arranged themselves may have it, shown or hidden:
		// taken out, it's there when it's on and gone when it's off.
		if own, custom, _ := s.DB.Layout(r.Context(), "home", c.OwnerID); custom {
			own = slices.DeleteFunc(own, func(e db.LayoutEntry) bool { return e.Type == "collection" && e.Ref == c.ID })
			if err := s.DB.SetLayout(r.Context(), "home", c.OwnerID, own); err != nil {
				writeErr(w, 500, err.Error())
				return
			}
		}
	}
	writeJSON(w, 200, viewCatalog(c))
}

func (s *Server) handleDeleteCatalog(w http.ResponseWriter, r *http.Request) {
	c, ok := s.catalog(w, r)
	if !ok {
		return
	}
	if err := s.DB.DeleteCollection(r.Context(), c.ID); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRefreshCatalog(w http.ResponseWriter, r *http.Request) {
	c, ok := s.catalog(w, r)
	if !ok {
		return
	}
	// Pressing it over and over mustn't read the source over and over.
	if t, ok := syncTries.Load(c.ID); !ok || time.Since(t.(time.Time)) > 30*time.Second {
		s.refreshNow(r.Context(), c)
	}
	writeJSON(w, 200, viewCatalog(c))
}

// handleCatalogOrder puts the viewer's catalogs in the order named.
func (s *Server) handleCatalogOrder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := decode(r, &req); err != nil {
		refuse(w, 400, err.Error())
		return
	}
	cs, err := s.DB.CatalogsOf(r.Context(), principal(r).User.ID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	for i, c := range cs {
		at := slices.Index(req.IDs, c.ID)
		if at < 0 {
			at = len(req.IDs) + i
		}
		c.HomeOrder = at + 1
		if err := s.DB.SetCatalog(r.Context(), c); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
	}
	s.handleCatalogs(w, r)
}

// keepCatalogs puts a viewer's own catalogs back in a layout of theirs that
// an admin, who isn't shown them, saves.
func (s *Server) keepCatalogs(ctx context.Context, scope, userID string, entries []db.LayoutEntry) []db.LayoutEntry {
	cs, _ := s.DB.CatalogsOf(ctx, userID)
	before, _, _ := s.DB.Layout(ctx, scope, userID)
	for i, e := range before {
		if e.Type == "collection" && slices.ContainsFunc(cs, func(c *db.Collection) bool { return c.ID == e.Ref }) &&
			!slices.ContainsFunc(entries, func(x db.LayoutEntry) bool { return x.Type == e.Type && x.Ref == e.Ref }) {
			entries = slices.Insert(entries, min(i, len(entries)), e)
		}
	}
	return entries
}

// trackerList reads a linked MDBList or BingeCat account's list.
func (s *Server) trackerList(ctx context.Context, src db.CollectionSource, limit int) (name string, out []listEntry, err error) {
	if s.Tracking == nil || src.SimklUser == "" {
		return "", nil, errors.New("link a " + firstNonEmpty(sourceLabels[src.Source], src.Source) + " account first (Account settings)")
	}
	ts, err := s.Tracking.ListTitles(ctx, src.Source, src.SimklUser, src.SourceRef, limit)
	if err != nil {
		return "", nil, err
	}
	if len(ts) == 0 {
		return "", nil, errors.New("that list is empty")
	}
	for _, t := range ts {
		out = append(out, listEntry{names: []string{t.Title}, year: t.Year, movie: t.Movie, tmdbID: t.TMDBID, imdbID: t.IMDBID})
	}
	return sourceLabels[src.Source] + " list", out, nil
}

// ---------- addresses viewers give the server ----------

type publicOnlyKey struct{}

// publicOnly keeps reads of outside lists to the internet. A viewer's
// catalog is read by the server, which can reach things at home they can't.
func publicOnly(ctx context.Context) context.Context {
	return context.WithValue(ctx, publicOnlyKey{}, true)
}

// homeOwner reports whether a user is on an admin's account, whose catalogs
// may come from addons running at home.
func (s *Server) homeOwner(ctx context.Context, userID string) bool {
	u, err := s.DB.UserByID(ctx, s.DB.AccountOf(ctx, userID))
	return err == nil && u.IsAdmin
}

var errHomeAddress = errors.New("that address is on the server's own network")

// publicHTTP only connects to public addresses, checked once the name has
// been looked up, and again for every redirect.
var publicHTTP = func() *http.Client {
	d := &net.Dialer{Timeout: 10 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil || !publicAddr(ap.Addr()) {
			return errHomeAddress
		}
		return nil
	}}
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy, t.DialContext = nil, d.DialContext
	return &http.Client{Timeout: 20 * time.Second, Transport: t}
}()

// nat64 addresses hold an IPv4 one, which may be private.
var nat64 = netip.MustParsePrefix("64:ff9b::/16")

func publicAddr(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsGlobalUnicast() && !a.IsPrivate() && !cgnat.Contains(a) && !nat64.Contains(a) && !netguard.Blocked(a)
}

func sourceClient(ctx context.Context) *http.Client {
	if ctx.Value(publicOnlyKey{}) != nil {
		return publicHTTP
	}
	return sourceHTTP
}
