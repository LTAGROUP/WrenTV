package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/metadata/tmdb"
	"github.com/LTAGROUP/wrentv/internal/safe"
	"github.com/LTAGROUP/wrentv/internal/simkl"
	"github.com/LTAGROUP/wrentv/internal/trakt"
)

// Lists from outside TMDB (MDBList, Simkl, Trakt) name their titles by TMDB ID;
// posters come from TMDB. A list keeps up to the collection's "show at most"
// count of titles, or all of them when that's unset.

// chartDefault is how many titles a chart keeps when "show at most" is unset.
const chartDefault = 100

// titleCap is how many titles a synced collection keeps; 0 keeps them all.
func titleCap(c *db.Collection, fallback int) int {
	if c.ItemLimit > 0 {
		return c.ItemLimit
	}
	return fallback
}

// mdblistBase is where public MDBList lists are read (tests override it).
var mdblistBase = "https://mdblist.com"

var mdblistRef = regexp.MustCompile(`^(?:https?://(?:www\.)?mdblist\.com)?/?(?:lists/)?([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+)/?(?:json/?)?$`)

// mdblistPath turns "user/list" or a list's URL into its path.
func mdblistPath(ref string) (string, error) {
	m := mdblistRef.FindStringSubmatch(strings.TrimSpace(ref))
	if m == nil {
		return "", errors.New(`an MDBList list is "user/list" or its mdblist.com/lists/… link`)
	}
	return "/lists/" + m[1] + "/" + m[2], nil
}

// mdblistTitles reads a public MDBList list; no API key is needed.
func mdblistTitles(ctx context.Context, ref string) (name string, out []db.CollectionTitle, err error) {
	p, err := mdblistPath(ref)
	if err != nil {
		return "", nil, err
	}
	body, status, err := fetchSource(ctx, http.MethodGet, mdblistBase+p+"/json", "", nil)
	if err != nil {
		return "", nil, fmt.Errorf("MDBList: %w", err)
	}
	if status != http.StatusOK {
		return "", nil, fmt.Errorf("MDBList answered %d (is the list public?)", status)
	}
	var rows []struct {
		ID        int    `json:"id"`
		Title     string `json:"title"`
		MediaType string `json:"mediatype"`
		Year      int    `json:"release_year"`
	}
	if err := json.Unmarshal(body, &rows); err != nil {
		return "", nil, fmt.Errorf("MDBList: %w", err)
	}
	for _, r := range rows {
		mt := r.MediaType
		if mt == "tv" {
			mt = "show"
		}
		if r.ID > 0 && (mt == "movie" || mt == "show") {
			out = append(out, db.CollectionTitle{TMDBID: r.ID, MediaType: mt, Title: r.Title, Year: r.Year})
		}
	}
	// "user/top-watched-movies" → "Top Watched Movies"
	slug := p[strings.LastIndex(p, "/")+1:]
	words := strings.Fields(strings.NewReplacer("-", " ", "_", " ").Replace(slug))
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " "), out, nil
}

// simklTitles reads a Simkl trending chart ("trending/movies/week") or
// the linked account's watchlist ("watchlist/plantowatch").
func (s *Server) simklTitles(ctx context.Context, ref, userID string) (name string, out []db.CollectionTitle, err error) {
	parts := strings.Split(strings.Trim(ref, "/"), "/")
	add := func(m *simkl.Media, mt string) {
		if id, _ := strconv.Atoi(m.ID("tmdb")); id > 0 {
			out = append(out, db.CollectionTitle{TMDBID: id, MediaType: mt, Title: m.Title, Year: m.Year})
		}
	}
	switch {
	case len(parts) == 3 && parts[0] == "trending":
		kind, interval := parts[1], parts[2]
		if (kind != "movies" && kind != "tv" && kind != "anime") || (interval != "today" && interval != "week" && interval != "month") {
			return "", nil, errors.New("unknown Simkl chart")
		}
		ts, err := s.simkl().Trending(ctx, kind, interval)
		if err != nil {
			return "", nil, err
		}
		for _, t := range ts {
			mt := "show"
			if kind == "movies" || t.AnimeType == "movie" {
				mt = "movie"
			}
			add(&simkl.Media{Title: t.Title, IDs: t.IDs}, mt)
		}
		label := map[string]string{"movies": "Movies", "tv": "Shows", "anime": "Anime"}[kind]
		when := map[string]string{"today": "Today", "week": "This Week", "month": "This Month"}[interval]
		return "Trending " + label + " " + when, out, nil
	case len(parts) == 2 && parts[0] == "watchlist":
		if s.Tracking == nil || userID == "" {
			return "", nil, errors.New("link a Simkl account first (Account settings)")
		}
		l, err := s.Tracking.SimklWatchlist(ctx, userID, parts[1])
		if err != nil {
			return "", nil, err
		}
		for _, it := range l.Movies {
			if it.Movie != nil {
				add(it.Movie, "movie")
			}
		}
		for _, it := range append(l.Shows, l.Anime...) {
			switch {
			case it.Show != nil:
				add(it.Show, "show")
			case it.Movie != nil:
				add(it.Movie, "movie")
			}
		}
		label := map[string]string{"plantowatch": "Plan to Watch", "watching": "Watching", "completed": "Completed",
			"hold": "On Hold", "dropped": "Dropped"}[parts[1]]
		if label == "" {
			return "", nil, errors.New("unknown Simkl watchlist")
		}
		return "Simkl " + label, out, nil
	}
	return "", nil, errors.New(`a Simkl source is "trending/<movies|tv|anime>/<today|week|month>" or "watchlist/<status>"`)
}

// traktTitles reads a Trakt chart ("trending/movies", "popular/shows",
// "anticipated/movies") or the linked account's watchlist ("watchlist").
func (s *Server) traktTitles(ctx context.Context, ref, userID string) (name string, out []db.CollectionTitle, err error) {
	if s.Tracking == nil || !s.Tracking.Trakt.Enabled() {
		return "", nil, errors.New("Trakt needs a client ID (Settings)")
	}
	add := func(li trakt.ListItem) {
		switch {
		case li.Movie != nil && li.Movie.IDs.TMDB > 0:
			out = append(out, db.CollectionTitle{TMDBID: li.Movie.IDs.TMDB, MediaType: "movie", Title: li.Movie.Title, Year: li.Movie.Year})
		case li.Show != nil && li.Show.IDs.TMDB > 0:
			out = append(out, db.CollectionTitle{TMDBID: li.Show.IDs.TMDB, MediaType: "show", Title: li.Show.Title, Year: li.Show.Year})
		}
	}
	parts := strings.Split(strings.Trim(ref, "/"), "/")
	switch {
	case len(parts) == 2 && (parts[0] == "trending" || parts[0] == "popular" || parts[0] == "anticipated"):
		if parts[1] != "movies" && parts[1] != "shows" {
			return "", nil, errors.New("unknown Trakt chart")
		}
		ls, err := s.Tracking.Trakt.Chart(ctx, parts[1], parts[0], chartDefault)
		if err != nil {
			return "", nil, err
		}
		for _, li := range ls {
			add(li)
		}
		chart := map[string]string{"trending": "Trending", "popular": "Popular", "anticipated": "Most Anticipated"}[parts[0]]
		return chart + " " + map[string]string{"movies": "Movies", "shows": "Shows"}[parts[1]] + " on Trakt", out, nil
	case len(parts) == 1 && parts[0] == "watchlist":
		if userID == "" {
			return "", nil, errors.New("link a Trakt account first (Account settings)")
		}
		ls, err := s.Tracking.TraktWatchlist(ctx, userID)
		if err != nil {
			return "", nil, err
		}
		for _, li := range ls {
			add(li)
		}
		return "Trakt Watchlist", out, nil
	}
	return "", nil, errors.New(`a Trakt source is "<trending|popular|anticipated>/<movies|shows>" or "watchlist"`)
}

func (s *Server) simkl() *simkl.Client {
	if s.Tracking != nil && s.Tracking.Simkl != nil {
		return s.Tracking.Simkl
	}
	return simkl.New(nil, "")
}

// withPosters fills each title's poster from TMDB, a few at a time.
func (s *Server) withPosters(ctx context.Context, ts []db.CollectionTitle) {
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for i := range ts {
		t := &ts[i]
		if t.PosterPath != "" {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			defer safe.Recover("collection posters")
			var genres []tmdb.Genre
			if t.MediaType == "movie" {
				if m, err := s.TMDB.Movie(ctx, t.TMDBID); err == nil {
					t.PosterPath, t.Title, genres, t.Adult = m.PosterPath, firstNonEmpty(m.Title, t.Title), m.Genres, m.Adult
				}
			} else if sh, err := s.TMDB.Show(ctx, t.TMDBID); err == nil {
				t.PosterPath, t.Title, genres, t.Adult = sh.PosterPath, firstNonEmpty(sh.Name, t.Title), sh.Genres, sh.Adult
			}
			if len(t.GenreIDs) == 0 {
				for _, g := range genres {
					t.GenreIDs = append(t.GenreIDs, g.ID)
				}
			}
		}()
	}
	wg.Wait()
}

// externalRef checks a source's reference before anything is saved.
func externalRef(ru db.CollectionRules) error {
	if ru.IsWatchlist() && ru.Source != "simkl" {
		return nil // one the linked account offered
	}
	switch ru.Source {
	case db.Bingecat:
		return errors.New("pick one of the BingeCat account's lists")
	case "mdblist":
		_, err := mdblistPath(ru.SourceRef)
		return err
	case "letterboxd":
		_, err := letterboxdPath(ru.SourceRef)
		return err
	case "anilist":
		return anilistRef(ru.SourceRef)
	case "stremio":
		if strings.Contains(ru.SourceRef, "…") {
			return nil // the masked form of one already saved
		}
		_, err := addonURL(ru.SourceRef)
		return err
	case "simkl":
		if ru.SourceRef == "" {
			return errors.New("pick a Simkl chart or watchlist")
		}
	case "trakt":
		if ru.SourceRef == "" {
			return errors.New("pick a Trakt chart or the watchlist")
		}
	case "person":
		if ru.SourceID <= 0 {
			return errors.New("pick a person")
		}
		if ru.SourceRef != "directing" && ru.SourceRef != "acting" {
			return errors.New(`a person source is "directing" or "acting"`)
		}
	case "collection", "list":
		if ru.SourceID <= 0 {
			return errors.New("a TMDB ID is required")
		}
	case "trending", "popular", "top_rated", "now_playing", "upcoming", "airing":
	default:
		return errors.New("unknown source")
	}
	return nil
}
