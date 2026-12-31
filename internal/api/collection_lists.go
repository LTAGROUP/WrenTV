package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/metadata/tmdb"
	"github.com/LTAGROUP/wrentv/internal/safe"
)

// Lists from Letterboxd, AniList and Stremio addons don't all name their
// titles by TMDB ID, so the rest are matched by name and year. What can't
// be matched is left out and counted.

var (
	// letterboxdBase and anilistURL are where those services are read
	// (tests override them).
	letterboxdBase = "https://letterboxd.com"
	anilistURL     = "https://graphql.anilist.co"
	// letterboxdPause spaces page reads out, to be a polite visitor.
	letterboxdPause = 700 * time.Millisecond
)

const (
	maxListTitles  = 300
	maxSourceBytes = 4 << 20
)

var sourceHTTP = &http.Client{Timeout: 20 * time.Second}

// fetchSource reads an outside list, bounded in time and size. Its errors
// never carry the address, which may hold a key.
func fetchSource(ctx context.Context, method, address, contentType string, body []byte) ([]byte, int, error) {
	u, err := url.Parse(address)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, 0, errors.New("the address must start with http:// or https://")
	}
	req, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(body))
	if err != nil {
		return nil, 0, errors.New("that address can't be read")
	}
	req.Header.Set("User-Agent", "WrenTV")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
		req.Header.Set("Accept", "application/json")
	}
	resp, err := sourceClient(ctx).Do(req)
	if errors.Is(err, errHomeAddress) {
		return nil, 0, fmt.Errorf("%s isn't on the internet, and only the server's owner can add addresses at home", u.Host)
	}
	if err != nil {
		return nil, 0, fmt.Errorf("couldn't reach %s", u.Host)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxSourceBytes+1))
	if err != nil {
		return nil, resp.StatusCode, fmt.Errorf("reading from %s stopped partway", u.Host)
	}
	if len(b) > maxSourceBytes {
		return nil, resp.StatusCode, fmt.Errorf("%s sent more than 4 MB", u.Host)
	}
	return b, resp.StatusCode, nil
}

// listEntry is a title as an outside list names it.
type listEntry struct {
	names  []string // best first
	year   int
	movie  bool
	tmdbID int
	imdbID string
}

// matchEntries finds each entry on TMDB, a few at a time, keeping the
// list's order. unmatched counts the ones it couldn't find.
func (s *Server) matchEntries(ctx context.Context, entries []listEntry) (out []db.CollectionTitle, unmatched int) {
	found := make([]db.CollectionTitle, len(entries))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for i, e := range entries {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			defer safe.Recover("list matching")
			found[i] = s.matchEntry(ctx, e)
		}()
	}
	wg.Wait()
	seen := map[string]bool{}
	for _, t := range found {
		key := t.MediaType + strconv.Itoa(t.TMDBID)
		switch {
		case t.TMDBID <= 0:
			unmatched++
		case !seen[key]:
			seen[key] = true
			out = append(out, t)
		}
	}
	return out, unmatched
}

func (s *Server) matchEntry(ctx context.Context, e listEntry) db.CollectionTitle {
	t := db.CollectionTitle{MediaType: "show", Year: e.year}
	if e.movie {
		t.MediaType = "movie"
	}
	if len(e.names) > 0 {
		t.Title = e.names[0]
	}
	if e.tmdbID > 0 {
		t.TMDBID = e.tmdbID
		return t
	}
	if e.imdbID != "" {
		movie, show, err := s.TMDB.FindIMDB(ctx, e.imdbID)
		if err == nil && (movie > 0 || show > 0) {
			if e.movie && movie > 0 || show == 0 {
				t.MediaType, t.TMDBID = "movie", movie
			} else {
				t.MediaType, t.TMDBID = "show", show
			}
			return t
		}
	}
	// A name alone never stands for an adult title.
	ctx = tmdb.WithAdult(ctx, false)
	for _, name := range e.names {
		var res []tmdb.SearchResult
		var err error
		if e.movie {
			res, err = s.TMDB.SearchMovie(ctx, name, e.year)
		} else {
			res, err = s.TMDB.SearchTV(ctx, name, e.year)
		}
		if err != nil {
			continue
		}
		if m := closeMatch(res, name, e.year); m != nil {
			t.TMDBID, t.Title, t.Year = m.ID, m.DisplayTitle(), m.Year()
			return t
		}
	}
	return t
}

// closeMatch is the search result that is this title: the same name within
// a year, else TMDB's best guess when that's within a year too.
func closeMatch(res []tmdb.SearchResult, name string, year int) *tmdb.SearchResult {
	near := func(r *tmdb.SearchResult) bool {
		d := r.Year() - year
		return year == 0 || r.Year() == 0 || (d >= -1 && d <= 1)
	}
	for i := range res {
		if searchKey(res[i].DisplayTitle()) == searchKey(name) && near(&res[i]) {
			return &res[i]
		}
	}
	if m := tmdb.BestMatch(res, name, year); m != nil && near(m) {
		return m
	}
	return nil
}

func slugName(slug string) string {
	words := strings.Fields(strings.NewReplacer("-", " ", "_", " ").Replace(slug))
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}

// ---------- Letterboxd ----------

var letterboxdRef = regexp.MustCompile(`^(?:https?://(?:www\.)?letterboxd\.com)?/?([A-Za-z0-9_]+)/(?:(?:list/)?([A-Za-z0-9-]+))/?(?:detail/?)?$`)

// letterboxdPath turns "user/list", "user/watchlist" or a list's URL into
// its path.
func letterboxdPath(ref string) (string, error) {
	m := letterboxdRef.FindStringSubmatch(strings.TrimSpace(ref))
	if m == nil {
		return "", errors.New(`a Letterboxd list is its letterboxd.com/<name>/list/<list> link, or "<name>/watchlist"`)
	}
	if m[2] == "watchlist" {
		return "/" + m[1] + "/watchlist/", nil
	}
	return "/" + m[1] + "/list/" + m[2] + "/", nil
}

var (
	lbItemName = regexp.MustCompile(`data-(?:item|film)-name="([^"]+)"(?:[^>]*?data-film-release-year="(\d{4})")?`)
	lbSlugAlt  = regexp.MustCompile(`data-film-slug="[^"]+"[^>]*>\s*(?:<div[^>]*>\s*)*<img[^>]*\balt="([^"]+)"`)
	lbNext     = regexp.MustCompile(`class="next"\s+href=`)
	lbYear     = regexp.MustCompile(`^(.*?)\s*\((\d{4})\)$`)
)

// letterboxdPage is the films on one page of a list.
func letterboxdPage(page []byte) []listEntry {
	matches := lbItemName.FindAllSubmatch(page, -1)
	if matches == nil {
		matches = lbSlugAlt.FindAllSubmatch(page, -1)
	}
	var out []listEntry
	for _, m := range matches {
		name := strings.TrimSpace(html.UnescapeString(string(m[1])))
		year := 0
		if len(m) > 2 {
			year, _ = strconv.Atoi(string(m[2]))
		}
		if y := lbYear.FindStringSubmatch(name); y != nil {
			name = y[1]
			year, _ = strconv.Atoi(y[2])
		}
		if name != "" {
			out = append(out, listEntry{names: []string{name}, year: year, movie: true})
		}
	}
	return out
}

// letterboxdList reads a public list's pages; Letterboxd has no open API.
func letterboxdList(ctx context.Context, ref string) (name string, out []listEntry, err error) {
	p, err := letterboxdPath(ref)
	if err != nil {
		return "", nil, err
	}
	for n := 1; n <= 5 && len(out) < maxListTitles; n++ {
		address := letterboxdBase + p
		if n > 1 {
			address += "page/" + strconv.Itoa(n) + "/"
			select {
			case <-ctx.Done():
				return "", nil, errors.New("Letterboxd took too long")
			case <-time.After(letterboxdPause):
			}
		}
		page, status, err := fetchSource(ctx, http.MethodGet, address, "", nil)
		if err != nil {
			return "", nil, fmt.Errorf("Letterboxd: %w", err)
		}
		if status != http.StatusOK {
			return "", nil, fmt.Errorf("Letterboxd answered %d: the list may be private or gone, or Letterboxd is refusing this server", status)
		}
		films := letterboxdPage(page)
		if len(films) == 0 {
			if n == 1 {
				return "", nil, errors.New("no films found on that Letterboxd page: the list is empty or private, or Letterboxd changed its layout")
			}
			break
		}
		out = append(out, films...)
		if !lbNext.Match(page) {
			break
		}
	}
	parts := strings.Split(strings.Trim(p, "/"), "/")
	name = slugName(parts[len(parts)-1])
	if parts[len(parts)-1] == "watchlist" {
		name = parts[0] + "'s Watchlist"
	}
	return name, out[:min(len(out), maxListTitles)], nil
}

// ---------- AniList ----------

var anilistUser = regexp.MustCompile(`^user/([A-Za-z0-9_]{2,30})(?:/(current|planning|completed|paused|dropped))?$`)

func anilistRef(ref string) error {
	switch ref {
	case "trending", "popular", "top_rated", "season":
		return nil
	}
	if anilistUser.MatchString(ref) {
		return nil
	}
	return errors.New(`an AniList source is "trending", "popular", "top_rated", "season" or "user/<name>[/<status>]"`)
}

type anilistMedia struct {
	Title struct {
		English string `json:"english"`
		Romaji  string `json:"romaji"`
	} `json:"title"`
	Format    string `json:"format"`
	StartDate struct {
		Year int `json:"year"`
	} `json:"startDate"`
	IsAdult bool `json:"isAdult"`
}

// seasonSuffix is what AniList adds for a show's later runs, which TMDB
// keeps under one title.
var seasonSuffix = regexp.MustCompile(`(?i)\s*[:\-]?\s*\b(?:the\s+)?(?:final\s+season|season\s*\d+|\d+(?:st|nd|rd|th)\s+season|part\s*\d+|cour\s*\d+|II|III|IV)\s*$`)

func (m anilistMedia) entry() listEntry {
	e := listEntry{movie: m.Format == "MOVIE"}
	for _, n := range []string{m.Title.English, m.Title.Romaji} {
		if n == "" {
			continue
		}
		if !e.movie {
			n = strings.TrimSpace(seasonSuffix.ReplaceAllString(n, ""))
		}
		if n != "" && !slices.Contains(e.names, n) {
			e.names = append(e.names, n)
		}
	}
	// A later season's year isn't the year the show began.
	if e.movie {
		e.year = m.StartDate.Year
	}
	return e
}

func anilistQuery(ctx context.Context, query string, vars map[string]any, out any) error {
	body, _ := json.Marshal(map[string]any{"query": query, "variables": vars})
	b, status, err := fetchSource(ctx, http.MethodPost, anilistURL, "application/json", body)
	if err != nil {
		return fmt.Errorf("AniList: %w", err)
	}
	if status != http.StatusOK {
		return fmt.Errorf("AniList answered %d (is the user's list public?)", status)
	}
	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("AniList: %w", err)
	}
	return nil
}

const anilistFields = `title{english romaji} format startDate{year} isAdult`

// anilistList reads a chart or a user's public list from AniList.
func anilistList(ctx context.Context, ref string, limit int) (name string, out []listEntry, err error) {
	if err := anilistRef(ref); err != nil {
		return "", nil, err
	}
	add := func(m anilistMedia) {
		if e := m.entry(); !m.IsAdult && len(e.names) > 0 && len(out) < limit {
			out = append(out, e)
		}
	}
	if u := anilistUser.FindStringSubmatch(ref); u != nil {
		var res struct {
			Data struct {
				Collection struct {
					Lists []struct {
						Entries []struct {
							Media anilistMedia `json:"media"`
						} `json:"entries"`
					} `json:"lists"`
				} `json:"MediaListCollection"`
			} `json:"data"`
		}
		vars := map[string]any{"name": u[1]}
		if u[2] != "" {
			vars["status"] = strings.ToUpper(u[2])
		}
		q := `query($name:String,$status:MediaListStatus){MediaListCollection(userName:$name,type:ANIME,status:$status){lists{entries{media{` + anilistFields + `}}}}}`
		if err := anilistQuery(ctx, q, vars, &res); err != nil {
			return "", nil, err
		}
		for _, l := range res.Data.Collection.Lists {
			for _, e := range l.Entries {
				add(e.Media)
			}
		}
		return u[1] + "'s Anime", out, nil
	}
	vars := map[string]any{"sort": []string{map[string]string{"trending": "TRENDING_DESC", "popular": "POPULARITY_DESC",
		"top_rated": "SCORE_DESC", "season": "POPULARITY_DESC"}[ref]}}
	if ref == "season" {
		now := time.Now()
		vars["season"] = []string{"WINTER", "SPRING", "SUMMER", "FALL"}[(int(now.Month())-1)/3]
		vars["year"] = now.Year()
	}
	q := `query($page:Int,$sort:[MediaSort],$season:MediaSeason,$year:Int){Page(page:$page,perPage:50){pageInfo{hasNextPage} media(type:ANIME,isAdult:false,sort:$sort,season:$season,seasonYear:$year){` + anilistFields + `}}}`
	for page := 1; page <= 6 && len(out) < limit; page++ {
		var res struct {
			Data struct {
				Page struct {
					PageInfo struct {
						HasNextPage bool `json:"hasNextPage"`
					} `json:"pageInfo"`
					Media []anilistMedia `json:"media"`
				} `json:"Page"`
			} `json:"data"`
		}
		vars["page"] = page
		if err := anilistQuery(ctx, q, vars, &res); err != nil {
			return "", nil, err
		}
		for _, m := range res.Data.Page.Media {
			add(m)
		}
		if !res.Data.Page.PageInfo.HasNextPage {
			break
		}
	}
	label := map[string]string{"trending": "Trending Anime", "popular": "Popular Anime", "top_rated": "Top Rated Anime", "season": "This Season's Anime"}
	return label[ref], out, nil
}

// ---------- Stremio addon catalogs ----------

// addonURL checks an addon's catalog or manifest address.
func addonURL(ref string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(strings.Replace(ref, "stremio://", "https://", 1)))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("an addon catalog is an http:// or https:// address")
	}
	path := u.EscapedPath()
	if strings.HasSuffix(path, "/manifest.json") || (strings.Contains(path, "/catalog/") && strings.HasSuffix(path, ".json")) {
		return u, nil
	}
	return nil, errors.New(`paste the addon's manifest.json address, or one catalog's ".../catalog/<type>/<id>.json"`)
}

// maskAddonRef is an addon address with its private part (configuration and
// keys live in the path) left out.
func maskAddonRef(ref string) string {
	u, err := addonURL(ref)
	if err != nil {
		return "…"
	}
	path := u.EscapedPath()
	at := strings.LastIndex(path, "/catalog/")
	if at < 0 {
		at = strings.LastIndex(path, "/manifest.json")
	}
	if at <= 0 && u.RawQuery == "" && u.User == nil {
		return ref
	}
	out := u.Scheme + "://" + u.Host + "/…" + path[max(at, 0):]
	if u.Fragment != "" {
		out += "#" + u.Fragment
	}
	return out
}

type addonManifest struct {
	Name     string `json:"name"`
	Catalogs []struct {
		Type  string       `json:"type"`
		ID    string       `json:"id"`
		Name  string       `json:"name"`
		Extra []addonExtra `json:"extra"`
	} `json:"catalogs"`
}

type addonExtra struct {
	Name       string `json:"name"`
	IsRequired bool   `json:"isRequired"`
}

func addonGet(ctx context.Context, address string, out any) error {
	b, status, err := fetchSource(ctx, http.MethodGet, address, "", nil)
	if err != nil {
		return fmt.Errorf("addon: %w", err)
	}
	if status != http.StatusOK {
		return fmt.Errorf("the addon answered %d", status)
	}
	if err := json.Unmarshal(b, out); err != nil {
		return errors.New("the addon didn't send a catalog")
	}
	return nil
}

// addonCatalog finds the catalog address a manifest names: the one after
// "#type/id", or the first of movies or series.
func addonCatalog(ctx context.Context, u *url.URL) (address, name string, err error) {
	path := u.EscapedPath()
	if !strings.HasSuffix(path, "/manifest.json") {
		id := strings.TrimSuffix(path[strings.LastIndex(path, "/")+1:], ".json")
		return u.Scheme + "://" + u.Host + path, slugName(id), nil
	}
	want := u.Fragment
	root := u.Scheme + "://" + u.Host
	var m addonManifest
	if err := addonGet(ctx, root+path, &m); err != nil {
		return "", "", err
	}
	for _, c := range m.Catalogs {
		needs := false
		for _, e := range c.Extra {
			needs = needs || e.IsRequired
		}
		if needs || (want != "" && want != c.Type+"/"+c.ID) || (want == "" && c.Type != "movie" && c.Type != "series") {
			continue
		}
		return root + strings.TrimSuffix(path, "manifest.json") + "catalog/" + url.PathEscape(c.Type) + "/" + url.PathEscape(c.ID) + ".json",
			firstNonEmpty(c.Name, m.Name), nil
	}
	return "", "", errors.New("the addon has no catalog that can be listed")
}

// addonList reads a Stremio addon's catalog, a page at a time.
func addonList(ctx context.Context, ref string, limit int) (name string, out []listEntry, err error) {
	u, err := addonURL(ref)
	if err != nil {
		return "", nil, err
	}
	address, name, err := addonCatalog(ctx, u)
	if err != nil {
		return "", nil, err
	}
	seen := map[string]bool{}
	for skip, page := 0, 0; page < 3 && len(out) < limit; page++ {
		at := address
		if skip > 0 {
			at = strings.TrimSuffix(address, ".json") + "/skip=" + strconv.Itoa(skip) + ".json"
		}
		var res struct {
			Metas []struct {
				ID          string `json:"id"`
				Type        string `json:"type"`
				Name        string `json:"name"`
				ReleaseInfo any    `json:"releaseInfo"`
				TMDB        any    `json:"moviedb_id"`
			} `json:"metas"`
		}
		if err := addonGet(ctx, at, &res); err != nil {
			if page > 0 {
				break
			}
			return "", nil, err
		}
		added := 0
		for _, m := range res.Metas {
			if seen[m.ID] || (m.Type != "movie" && m.Type != "series") || len(out) >= limit {
				continue
			}
			seen[m.ID] = true
			added++
			e := listEntry{names: []string{m.Name}, movie: m.Type == "movie"}
			e.tmdbID, _ = strconv.Atoi(strings.TrimSuffix(fmt.Sprint(m.TMDB), ".0"))
			if f, ok := m.TMDB.(float64); ok {
				e.tmdbID = int(f)
			}
			if id, ok := strings.CutPrefix(m.ID, "tmdb:"); ok {
				e.tmdbID, _ = strconv.Atoi(id)
			} else if strings.HasPrefix(m.ID, "tt") {
				e.imdbID, _, _ = strings.Cut(m.ID, ":")
			}
			if info := fmt.Sprint(m.ReleaseInfo); len(info) >= 4 {
				e.year, _ = strconv.Atoi(info[:4])
			}
			out = append(out, e)
		}
		if added == 0 || len(res.Metas) < 100 {
			break
		}
		skip += len(res.Metas)
	}
	if len(out) == 0 {
		return "", nil, errors.New("that addon catalog is empty")
	}
	return name, out, nil
}

// ---------- one person's work ----------

func (s *Server) personTitles(ctx context.Context, id int, role, mediaType string) (name string, out []db.CollectionTitle, err error) {
	p, err := s.TMDB.Person(ctx, id)
	if err != nil {
		return "", nil, err
	}
	var credits []tmdb.Credit
	if role == "directing" {
		for _, c := range p.CombinedCredits.Crew {
			if c.Job == "Director" {
				credits = append(credits, c)
			}
		}
		name = "Directed by " + p.Name
	} else {
		for _, c := range p.CombinedCredits.Cast {
			// Chat show appearances aren't an actor's work.
			if !strings.HasPrefix(c.Character, "Self") && !strings.HasPrefix(c.Character, "Himself") && !strings.HasPrefix(c.Character, "Herself") {
				credits = append(credits, c)
			}
		}
		name = p.Name
	}
	slices.SortStableFunc(credits, func(a, b tmdb.Credit) int {
		switch {
		case a.Popularity > b.Popularity:
			return -1
		case a.Popularity < b.Popularity:
			return 1
		}
		return 0
	})
	seen := map[string]bool{}
	for _, c := range credits {
		v := viewOf(c.Title, "")
		key := v.MediaType + strconv.Itoa(v.TMDBID)
		if seen[key] || v.PosterPath == "" || (v.MediaType != "movie" && v.MediaType != "show") || (mediaType != "" && v.MediaType != mediaType) {
			continue
		}
		seen[key] = true
		out = append(out, db.CollectionTitle{TMDBID: v.TMDBID, MediaType: v.MediaType, Title: v.Title, Year: v.Year,
			PosterPath: v.PosterPath, BackdropPath: v.BackdropPath, GenreIDs: c.GenreIDs, Adult: c.Adult})
	}
	return name, out, nil
}
