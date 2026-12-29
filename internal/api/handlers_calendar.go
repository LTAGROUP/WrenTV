package api

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/safe"
)

// The calendar is what airs and what comes out: episodes of the shows a
// viewer has or follows, and home releases of movies. One builder serves
// the apps (one viewer) and the console (the whole household).

// ArrRelease is something Sonarr or Radarr expects.
type ArrRelease struct {
	Kind          string // "episode" or "movie"
	Source        string // "sonarr" or "radarr"
	Title         string // the show's or movie's
	TMDBID        int    // the show's or movie's; 0 when unknown
	SeasonNumber  int
	EpisodeNumber int
	EpisodeTitle  string
	Overview      string
	Date          string    // YYYY-MM-DD, where no time is known
	AirAt         time.Time // zero when unknown
	HasFile       bool
}

type calendarViewer struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// calendarEntry is one episode or movie on the calendar. The fields up to
// UpNext are what shipped apps read, and keep their names.
type calendarEntry struct {
	Date          string   `json:"date"` // YYYY-MM-DD
	Show          *db.Item `json:"show,omitempty"`
	SeasonNumber  int      `json:"seasonNumber"`
	EpisodeNumber int      `json:"episodeNumber"`
	Title         string   `json:"title"`
	Overview      string   `json:"overview,omitempty"`
	StillPath     string   `json:"stillPath,omitempty"`
	// ItemID is the episode or movie in the library, when it's there.
	ItemID  string `json:"itemId,omitempty"`
	Watched bool   `json:"watched"`
	// Watching: the viewer has watched some of this show. UpNext: this is
	// the episode they're up to (as on Continue Watching).
	Watching bool `json:"watching"`
	UpNext   bool `json:"upNext"`

	Kind      string `json:"kind"`  // "episode" or "movie"
	State     string `json:"state"` // "available", "today", "upcoming" or "unavailable"
	TMDBID    int    `json:"tmdbId,omitempty"`
	ShowTitle string `json:"showTitle,omitempty"`
	// Badges: "seriesPremiere", "seasonPremiere", "finale".
	Badges []string `json:"badges,omitempty"`
	// Reasons: "watching", "watchlist", "library", "popular".
	Reasons []string `json:"reasons,omitempty"`
	// Viewers are who follows it; only admins are told.
	Viewers         []calendarViewer `json:"viewers,omitempty"`
	Backdrop        string           `json:"backdrop,omitempty"`
	Still           string           `json:"still,omitempty"`
	Poster          string           `json:"poster,omitempty"`
	Runtime         int              `json:"runtime,omitempty"` // minutes
	ContentRating   string           `json:"contentRating,omitempty"`
	Rating          float64          `json:"rating,omitempty"`
	AirAt           string           `json:"airAt,omitempty"` // RFC 3339
	CollectionNames []string         `json:"collectionNames,omitempty"`
	// Release is a movie's "digital", "physical" or "theatrical" date;
	// Theatrical marks that no home release date is known.
	Release    string `json:"release,omitempty"`
	Theatrical bool   `json:"theatrical,omitempty"`
	// Source is "sonarr" or "radarr" when one of them expects it.
	Source string `json:"source,omitempty"`
}

type calendarQuery struct {
	from, to time.Time
	loc      *time.Location
	shows    bool
	// movies is "library", "watchlist", "popular" or "none".
	movies string
	// extended adds what only newer callers ask for: watchlist shows, and
	// what Sonarr and Radarr expect that isn't in the library.
	extended bool
}

// calendarPerson is a viewer the calendar is built for; r carries their
// access, so every lookup is held to what they may see.
type calendarPerson struct {
	calendarViewer
	r     *http.Request
	admin bool
}

type calendarResult struct {
	entries []calendarEntry
	// truncated: something was left out, by a limit or a failed lookup.
	truncated bool
	// refreshed is when the oldest data used was fetched.
	refreshed time.Time
}

const (
	maxCalendarEntries = 3000
	maxCalendarShows   = 400
	maxCalendarMovies  = 300
	calendarWorkers    = 6
)

func calendarLocation(tz string) *time.Location {
	if tz == "" {
		return time.Local
	}
	if off, err := strconv.Atoi(tz); err == nil && off > -15*3600 && off < 15*3600 {
		return time.FixedZone("client", off)
	}
	if loc, err := time.LoadLocation(tz); err == nil {
		return loc
	}
	return time.Local
}

// calendarRange reads the shared query parameters.
func calendarRange(r *http.Request, maxDays int, movies string) (calendarQuery, string) {
	v := r.URL.Query()
	q := calendarQuery{loc: calendarLocation(v.Get("tz")), shows: true, movies: movies}
	today := time.Now().In(q.loc)
	day := func(key string, def time.Time) time.Time {
		if t, err := time.ParseInLocation(time.DateOnly, v.Get(key), q.loc); err == nil {
			return t
		}
		return def
	}
	q.from = day("from", today.AddDate(0, 0, -7))
	q.to = day("to", today.AddDate(0, 0, 30))
	// A day or so over for clock changes.
	if q.to.Before(q.from) || q.to.Sub(q.from) > time.Duration(maxDays)*24*time.Hour+2*time.Hour {
		return q, "from must be before to, at most " + strconv.Itoa(maxDays) + " days apart"
	}
	types := v.Get("types")
	switch types {
	case "", "all", "tv":
	case "movies":
		q.shows = false
		if q.movies == "none" {
			q.movies = "library"
		}
	default:
		return q, "types must be all, tv or movies"
	}
	switch m := v.Get("movies"); m {
	case "":
	case "library", "watchlist", "popular", "none":
		q.movies = m
	default:
		return q, "movies must be library, watchlist, popular or none"
	}
	if types == "tv" {
		q.movies = "none"
	}
	return q, ""
}

// handleCalendar lists what airs between ?from and ?to (YYYY-MM-DD; a week
// back to a month ahead by default) for the caller. "episodes" is as apps
// have always had it; "entries", with movies too, is sent when any of
// ?types, ?movies, ?viewer or ?tz is given.
func (s *Server) handleCalendar(w http.ResponseWriter, r *http.Request) {
	v := r.URL.Query()
	q, bad := calendarRange(r, 120, "none")
	if bad != "" {
		writeErr(w, 400, bad)
		return
	}
	q.extended = v.Has("types") || v.Has("movies") || v.Has("viewer") || v.Has("tz")
	people, ok := s.calendarPeople(w, r, v.Get("viewer"), "")
	if !ok {
		return
	}
	res, err := s.buildCalendar(r.Context(), people, q, v.Get("viewer") != "" && principal(r).IsAdmin())
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	episodes := []calendarEntry{}
	for _, e := range res.entries {
		// An app that knows nothing of movies needs every entry to have a show.
		if e.Kind == "episode" && e.Show != nil {
			episodes = append(episodes, e)
		}
	}
	out := map[string]any{"from": q.from.Format(time.DateOnly), "to": q.to.Format(time.DateOnly), "episodes": episodes}
	if q.extended {
		out["entries"] = res.entries
		out["today"] = time.Now().In(q.loc).Format(time.DateOnly)
		out["truncated"] = res.truncated
	}
	writeJSON(w, 200, out)
}

// calendarPeople is who a calendar is for: ?viewer ("all" or an ID) for
// admins, and always themselves for anyone else.
func (s *Server) calendarPeople(w http.ResponseWriter, r *http.Request, viewer, def string) ([]calendarPerson, bool) {
	p := principal(r)
	if viewer == "" {
		viewer = def
	}
	self := []calendarPerson{{calendarViewer: viewerOf(p.User), r: r, admin: p.IsAdmin()}}
	if !p.IsAdmin() || viewer == "" || viewer == p.User.ID {
		return self, true
	}
	users, err := s.DB.ListPeople(r.Context())
	if err != nil {
		writeErr(w, 500, err.Error())
		return nil, false
	}
	var out []calendarPerson
	for _, u := range users {
		if viewer != "all" && u.ID != viewer {
			continue
		}
		vr, err := s.asViewer(r, u)
		if err != nil {
			// Someone with no access to this server has no calendar.
			continue
		}
		out = append(out, calendarPerson{calendarViewer: viewerOf(u), r: vr, admin: principal(vr).IsAdmin()})
	}
	if len(out) == 0 {
		writeErr(w, 404, "viewer not found")
		return nil, false
	}
	return out, true
}

// viewerName leaves out the email address and ID that Label falls back to.
func viewerName(u *db.User) string {
	if u.DisplayName == "" && u.Username == "" {
		return ""
	}
	return u.Label()
}

func viewerOf(u *db.User) calendarViewer {
	return calendarViewer{ID: u.ID, Name: firstNonEmpty(viewerName(u), "Viewer")}
}

// calendarTitle is a show or movie that may be on the calendar, and what
// each viewer has to do with it.
type calendarTitle struct {
	item   *db.Item // nil for a movie the library doesn't have
	tmdbID int
	who    map[string]*calendarTie // by viewer ID
}

type calendarTie struct {
	item                *db.Item // the viewer's library item
	watching, watchlist bool
}

type calendarTitles struct {
	byKey map[string]*calendarTitle
	keys  []string // in the order found
}

func (c *calendarTitles) tie(key string, tmdbID int, viewer string, item *db.Item) *calendarTie {
	if c.byKey == nil {
		c.byKey = map[string]*calendarTitle{}
	}
	t := c.byKey[key]
	if t == nil {
		t = &calendarTitle{tmdbID: tmdbID, who: map[string]*calendarTie{}}
		c.byKey[key] = t
		c.keys = append(c.keys, key)
	}
	tie := t.who[viewer]
	if tie == nil {
		tie = &calendarTie{}
		t.who[viewer] = tie
	}
	if item != nil {
		if t.item == nil {
			t.item = item
		}
		if tie.item == nil {
			tie.item = item
		}
	}
	return tie
}

func (s *Server) calendarCandidates(ctx context.Context, people []calendarPerson, q calendarQuery) (shows, movies calendarTitles, truncated bool, err error) {
	since := q.from.AddDate(0, -18, 0).Format(time.DateOnly)
	for _, p := range people {
		_, ids, err := s.visibleLibraries(p.r)
		if err != nil {
			return shows, movies, false, err
		}
		watchlist := func(kind string) []*db.Item {
			if len(ids) == 0 {
				return nil
			}
			items, _, _ := s.DB.QueryItems(ctx, db.ItemQuery{LibraryIDs: ids, Kind: kind, WatchlistOf: p.ID, UserID: p.ID, Sort: "watchlist", Limit: maxCalendarMovies})
			return items
		}
		if q.shows {
			list, watching, err := s.DB.CalendarShows(ctx, p.ID, ids, since)
			if err != nil {
				return shows, movies, false, err
			}
			listed := map[string]bool{}
			if q.extended {
				for _, it := range watchlist("show") {
					listed[it.ID] = true
					list = append(list, it)
				}
			}
			for _, sh := range list {
				if sh.TMDBID <= 0 {
					continue
				}
				// One show in two libraries is one entry for the household.
				key := sh.ID
				if len(people) > 1 {
					key = strconv.Itoa(sh.TMDBID)
				}
				tie := shows.tie(key, sh.TMDBID, p.ID, sh)
				tie.watching = tie.watching || watching[sh.ID]
				tie.watchlist = tie.watchlist || listed[sh.ID]
			}
		}
		if q.movies == "none" {
			continue
		}
		if q.movies != "watchlist" {
			// Home releases trail cinemas by months.
			list, err := s.DB.CalendarMovies(ctx, ids, q.from.AddDate(-1, 0, 0).Format(time.DateOnly), maxCalendarMovies+1)
			if err != nil {
				return shows, movies, false, err
			}
			truncated = truncated || len(list) > maxCalendarMovies
			for _, m := range list[:min(len(list), maxCalendarMovies)] {
				movies.tie(strconv.Itoa(m.TMDBID), m.TMDBID, p.ID, m)
			}
		}
		for _, m := range watchlist("movie") {
			if m.TMDBID > 0 {
				movies.tie(strconv.Itoa(m.TMDBID), m.TMDBID, p.ID, m).watchlist = true
			}
		}
	}
	return shows, movies, truncated, nil
}

// calendarBuild gathers entries from several lookups at once.
type calendarBuild struct {
	mu        sync.Mutex
	entries   []calendarEntry
	truncated bool
	refreshed time.Time
}

func (b *calendarBuild) add(es ...calendarEntry) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.entries = append(b.entries, es...)
}

// used notes what one lookup gave: failed ones mean the calendar is partial.
func (b *calendarBuild) used(at int64, ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !ok {
		b.truncated = true
		return
	}
	if t := time.Unix(at, 0); t.Before(b.refreshed) {
		b.refreshed = t
	}
}

// each runs fn over n titles, a few at a time. One that panics is left out.
func each(n int, fn func(int)) {
	var wg sync.WaitGroup
	sem := make(chan struct{}, calendarWorkers)
	for i := range n {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			defer safe.Recover("calendar")
			fn(i)
		}()
	}
	wg.Wait()
}

func (s *Server) buildCalendar(ctx context.Context, people []calendarPerson, q calendarQuery, named bool) (calendarResult, error) {
	b := &calendarBuild{entries: []calendarEntry{}, refreshed: time.Now()}
	if s.TMDB.Enabled() {
		shows, movies, truncated, err := s.calendarCandidates(ctx, people, q)
		if err != nil {
			return calendarResult{}, err
		}
		b.truncated = truncated
		fetch, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		if len(shows.keys) > maxCalendarShows {
			shows.keys, b.truncated = shows.keys[:maxCalendarShows], true
		}
		each(len(shows.keys), func(i int) {
			b.add(s.showCalendar(fetch, ctx, b, shows.byKey[shows.keys[i]], people, q)...)
		})
		if q.movies == "popular" {
			s.popularMovies(fetch, b, &movies)
		}
		if len(movies.keys) > 2*maxCalendarMovies {
			movies.keys, b.truncated = movies.keys[:2*maxCalendarMovies], true
		}
		each(len(movies.keys), func(i int) {
			b.add(s.movieCalendar(fetch, b, movies.byKey[movies.keys[i]], people, q)...)
		})
	}
	s.addArrReleases(ctx, b, people, q)
	s.finishCalendar(ctx, b, people, q, named)
	return calendarResult{entries: b.entries, truncated: b.truncated, refreshed: b.refreshed}, nil
}

// showCalendar is one show's episodes airing in the range.
func (s *Server) showCalendar(fetch, ctx context.Context, b *calendarBuild, t *calendarTitle, people []calendarPerson, q calendarQuery) []calendarEntry {
	from, to := q.from.Format(time.DateOnly), q.to.Format(time.DateOnly)
	a, at, ok := s.airing(fetch, t.tmdbID)
	b.used(at, ok)
	if !ok {
		return nil
	}
	// Over before the window opens: nothing to show.
	if a.NextEpisode == nil && a.LastAirDate != "" && a.LastAirDate < from {
		return nil
	}
	seasons := map[int]bool{}
	if a.LastEpisode != nil {
		seasons[a.LastEpisode.SeasonNumber] = true
	}
	if a.NextEpisode != nil {
		seasons[a.NextEpisode.SeasonNumber] = true
	}

	var out []calendarEntry
	for n := range seasons {
		if n <= 0 {
			continue
		}
		season, at, ok := s.season(fetch, t.tmdbID, n)
		b.used(at, ok)
		if !ok {
			continue
		}
		last, dated := 0, true
		for _, e := range season.Episodes {
			last, dated = max(last, e.EpisodeNumber), dated && e.AirDate != ""
		}
		for _, e := range season.Episodes {
			if e.AirDate < from || e.AirDate > to {
				continue
			}
			var badges []string
			switch {
			case e.EpisodeNumber == 1 && e.SeasonNumber == 1:
				badges = append(badges, "seriesPremiere")
			case e.EpisodeNumber == 1:
				badges = append(badges, "seasonPremiere")
			// TMDB doesn't mark finales: the last of a fully dated season of
			// ordinary length is taken to be one.
			case e.EpisodeNumber == last && dated && len(season.Episodes) >= 4 && len(season.Episodes) <= 30:
				badges = append(badges, "finale")
			}
			out = append(out, calendarEntry{Kind: "episode", Date: e.AirDate, Show: t.item, ShowTitle: t.item.Title, TMDBID: t.tmdbID,
				SeasonNumber: e.SeasonNumber, EpisodeNumber: e.EpisodeNumber, Title: e.Name, Overview: e.Overview,
				StillPath: e.StillPath, Badges: badges, Runtime: e.Runtime, Rating: e.VoteAverage,
				ContentRating: t.item.ContentRating, Backdrop: t.item.BackdropPath, Poster: t.item.PosterPath})
		}
	}
	if len(out) > 0 {
		s.tieEpisodes(ctx, out, t, people)
	}
	return out
}

// tieEpisodes marks what the library has of a show's episodes and what each
// viewer has done with them.
func (s *Server) tieEpisodes(ctx context.Context, out []calendarEntry, t *calendarTitle, people []calendarPerson) {
	single := len(people) == 1
	watchedBy, followers := make([]int, len(out)), 0
	for _, p := range people {
		tie := t.who[p.ID]
		if tie == nil {
			continue
		}
		show := t.item
		if tie.item != nil {
			show = tie.item
		}
		// The library's episodes, for what's there and what's been watched.
		have := map[[2]int]*db.Item{}
		if items, _, err := s.DB.QueryItems(ctx, db.ItemQuery{ShowID: show.ID, Kind: "episode", UserID: p.ID}); err == nil {
			for _, e := range items {
				have[[2]int{e.SeasonNumber, e.EpisodeNumber}] = e
			}
		}
		var next [2]int
		if tie.watching && single {
			if e, err := s.DB.NextEpisode(ctx, p.ID, show.ID); err == nil {
				next = [2]int{e.SeasonNumber, e.EpisodeNumber}
			}
		}
		follows := tie.watching || tie.watchlist
		if follows {
			followers++
		}
		for i := range out {
			ce := &out[i]
			key := [2]int{ce.SeasonNumber, ce.EpisodeNumber}
			if it := have[key]; it != nil {
				ce.ItemID = it.ID
				ce.StillPath = firstNonEmpty(it.StillPath, ce.StillPath)
				watched := it.Progress != nil && it.Progress.Watched
				if single {
					ce.Watched = watched
				} else if watched && follows {
					watchedBy[i]++
				}
			}
			ce.Watching = ce.Watching || tie.watching
			ce.UpNext = ce.UpNext || (tie.watching && key == next)
			ce.addReasons(tie, p.calendarViewer)
		}
	}
	for i := range out {
		if !single {
			out[i].Watched = followers > 0 && watchedBy[i] == followers
		}
		out[i].Still = out[i].StillPath
	}
}

func (e *calendarEntry) addReason(reason string) {
	if !slices.Contains(e.Reasons, reason) {
		e.Reasons = append(e.Reasons, reason)
	}
}

func (e *calendarEntry) addReasons(tie *calendarTie, v calendarViewer) {
	if tie.watching {
		e.addReason("watching")
	}
	if tie.watchlist {
		e.addReason("watchlist")
	}
	if tie.item != nil {
		e.addReason("library")
	}
	if tie.watching || tie.watchlist {
		e.Viewers = append(e.Viewers, v)
	}
}

// popularMovies adds what's new and coming at the cinema, whose home
// releases are the ones worth waiting for.
func (s *Server) popularMovies(ctx context.Context, b *calendarBuild, movies *calendarTitles) {
	for _, chart := range []string{"now_playing", "upcoming"} {
		ts, err := s.TMDB.Chart(ctx, chart, "movie", 2)
		if err != nil {
			b.used(0, false)
			continue
		}
		for _, t := range ts {
			movies.tie(strconv.Itoa(t.ID), t.ID, "", nil) // "" marks it popular
		}
	}
}

func (s *Server) movieCalendar(ctx context.Context, b *calendarBuild, t *calendarTitle, people []calendarPerson, q calendarQuery) []calendarEntry {
	m, at, ok := s.movieRelease(ctx, t.tmdbID)
	b.used(at, ok)
	if m.Adult && db.AdultHidden(ctx) {
		return nil
	}
	if !ok || m.Date < q.from.Format(time.DateOnly) || m.Date > q.to.Format(time.DateOnly) {
		return nil
	}
	e := calendarEntry{Kind: "movie", Date: m.Date, TMDBID: t.tmdbID, Title: m.Title, Overview: m.Overview,
		Release: m.Release, Theatrical: m.Release == "theatrical", Runtime: m.Runtime, Rating: m.Rating,
		ContentRating: m.Certification, Backdrop: m.Backdrop, Poster: m.Poster}
	if _, popular := t.who[""]; popular {
		e.addReason("popular")
	}
	watched, followers := 0, 0
	for _, p := range people {
		tie := t.who[p.ID]
		if tie == nil {
			continue
		}
		e.addReasons(tie, p.calendarViewer)
		if tie.item == nil {
			continue
		}
		e.ItemID = tie.item.ID
		e.ContentRating = firstNonEmpty(tie.item.ContentRating, e.ContentRating)
		followers++
		if tie.item.Progress != nil && tie.item.Progress.Watched {
			watched++
		}
	}
	e.Watched = followers > 0 && watched == followers
	if l := db.RatingLimitFrom(ctx); l != nil && !l.Allows(firstNonEmpty(s.DB.RatingByTMDB(ctx, "movie", t.tmdbID), e.ContentRating)) {
		return nil
	}
	return []calendarEntry{e}
}

// addArrReleases adds what Sonarr and Radarr expect. An entry already there
// gains its air time; the rest go to admins, who run them.
func (s *Server) addArrReleases(ctx context.Context, b *calendarBuild, people []calendarPerson, q calendarQuery) {
	if s.ArrCalendar == nil {
		return
	}
	var releases []ArrRelease
	err := safe.Call("arr calendar", func() (err error) {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		releases, err = s.ArrCalendar(ctx, q.from, q.to.AddDate(0, 0, 1))
		return err
	})
	if err != nil {
		b.truncated = true // show what did arrive
	}
	admin := slices.ContainsFunc(people, func(p calendarPerson) bool { return p.admin })
	key := func(kind string, id int, title string, season, ep int) []string {
		tail := "|" + strconv.Itoa(season) + "|" + strconv.Itoa(ep)
		keys := []string{kind + "|t|" + searchKey(title) + tail}
		if id > 0 {
			keys = append(keys, kind+"|"+strconv.Itoa(id)+tail)
		}
		return keys
	}
	have := map[string]int{}
	for i, e := range b.entries {
		title := e.Title
		if e.Kind == "episode" {
			title = e.ShowTitle
		}
		for _, k := range key(e.Kind, e.TMDBID, title, e.SeasonNumber, e.EpisodeNumber) {
			have[k] = i
		}
	}
	for _, a := range releases {
		if (a.Kind == "episode" && !q.shows) || (a.Kind == "movie" && q.movies == "none") || (a.Kind != "episode" && a.Kind != "movie") {
			continue
		}
		date, airAt := a.Date, ""
		if !a.AirAt.IsZero() {
			date, airAt = a.AirAt.In(q.loc).Format(time.DateOnly), a.AirAt.UTC().Format(time.RFC3339)
		}
		keys := key(a.Kind, a.TMDBID, a.Title, a.SeasonNumber, a.EpisodeNumber)
		found := false
		for _, k := range keys {
			if i, ok := have[k]; ok {
				b.entries[i].AirAt, b.entries[i].Source, found = airAt, a.Source, true
				break
			}
		}
		if found || !q.extended || !admin || date < q.from.Format(time.DateOnly) || date > q.to.Format(time.DateOnly) {
			continue
		}
		if a.Kind == "movie" && a.TMDBID > 0 && db.AdultHidden(ctx) && s.TMDB.Enabled() {
			if m, _, _ := s.movieRelease(ctx, a.TMDBID); m.Adult {
				continue
			}
		}
		e := calendarEntry{Kind: a.Kind, Date: date, AirAt: airAt, TMDBID: a.TMDBID, Source: a.Source, Overview: a.Overview,
			Title: a.Title, SeasonNumber: a.SeasonNumber, EpisodeNumber: a.EpisodeNumber}
		if a.Kind == "episode" {
			e.ShowTitle, e.Title = a.Title, a.EpisodeTitle
		}
		for _, k := range keys {
			have[k] = len(b.entries)
		}
		b.entries = append(b.entries, e)
	}
}

// finishCalendar sets each entry's state and collections, hides who follows
// it from viewers, and sorts.
func (s *Server) finishCalendar(ctx context.Context, b *calendarBuild, people []calendarPerson, q calendarQuery, named bool) {
	today := time.Now().In(q.loc).Format(time.DateOnly)
	names := map[string][]string{}
	if q.extended {
		names = s.collectionNames(ctx, people)
	}
	for i := range b.entries {
		e := &b.entries[i]
		switch {
		case e.Date > today:
			e.State = "upcoming"
		case e.ItemID != "":
			e.State = "available"
		case e.Date == today:
			e.State = "today"
		default:
			e.State = "unavailable"
		}
		if !named {
			e.Viewers = nil
		}
		kind := e.Kind
		if kind == "episode" {
			kind = "show"
		}
		id := e.ItemID
		if e.Show != nil {
			id = e.Show.ID
		}
		for _, n := range append(slices.Clone(names[id]), names[kind+":"+strconv.Itoa(e.TMDBID)]...) {
			if !slices.Contains(e.CollectionNames, n) {
				e.CollectionNames = append(e.CollectionNames, n)
			}
		}
	}
	slices.SortStableFunc(b.entries, func(a, c calendarEntry) int {
		sortKey := func(e calendarEntry) string {
			if e.Show != nil {
				return e.Show.SortTitle
			}
			return db.SortTitle(firstNonEmpty(e.ShowTitle, e.Title))
		}
		return cmp.Or(strings.Compare(a.Date, c.Date), strings.Compare(sortKey(a), sortKey(c)),
			cmp.Compare(a.SeasonNumber, c.SeasonNumber), cmp.Compare(a.EpisodeNumber, c.EpisodeNumber))
	})
	if len(b.entries) > maxCalendarEntries {
		b.entries, b.truncated = b.entries[:maxCalendarEntries], true
	}
}

// collectionNames maps item IDs and "movie:<tmdbId>"/"show:<tmdbId>" to the
// collections they're in that these viewers can see.
func (s *Server) collectionNames(ctx context.Context, people []calendarPerson) map[string][]string {
	out := map[string][]string{}
	cs, err := s.DB.ListCollections(ctx)
	if err != nil {
		return out
	}
	members, _ := s.DB.ManualCollectionMembers(ctx)
	shown := map[string]*db.Collection{}
	for _, c := range cs {
		if slices.ContainsFunc(people, func(p calendarPerson) bool { return rowCollection(p.r, c) }) {
			shown[c.ID] = c
		}
	}
	for item, ids := range members {
		for _, id := range ids {
			if c := shown[id]; c != nil {
				out[item] = append(out[item], c.Name)
			}
		}
	}
	for _, c := range cs {
		if shown[c.ID] == nil || c.Kind != "tmdb" {
			continue
		}
		for _, t := range uniqueTitles(c) {
			key := t.MediaType + ":" + strconv.Itoa(t.TMDBID)
			out[key] = append(out[key], c.Name)
		}
	}
	for k := range out {
		slices.Sort(out[k])
	}
	return out
}
