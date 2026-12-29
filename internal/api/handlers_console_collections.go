package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
)

// What the console's collection editor needs beyond the collection itself.

// handleSearchPeople finds a director or actor, so a collection can be made
// of their work without knowing their TMDB number.
func (s *Server) handleSearchPeople(w http.ResponseWriter, r *http.Request) {
	if !s.TMDB.Enabled() {
		writeErr(w, 400, "add a TMDB key in Settings first")
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeJSON(w, 200, []any{})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	res, err := s.TMDB.SearchPeople(ctx, q)
	if err != nil {
		writeErr(w, 502, "TMDB didn't answer the search; try again shortly")
		return
	}
	writeJSON(w, 200, nonNil(res))
}

// excludedTitle is a title a collection leaves out, named so the editor can
// offer to put it back.
type excludedTitle struct {
	Key        string `json:"key"` // as it's saved in exclude.items
	Title      string `json:"title"`
	Year       int    `json:"year,omitempty"`
	PosterPath string `json:"posterPath,omitempty"`
}

// excludedTitles names what c leaves out. A key nothing can name keeps an
// empty title rather than being dropped, so it can still be put back.
func (s *Server) excludedTitles(ctx context.Context, r *http.Request, c *db.Collection) []excludedTitle {
	known := map[string]db.CollectionTitle{}
	for _, t := range c.Titles {
		if c.HideAdult && t.Adult {
			continue
		}
		known[t.MediaType+":"+strconv.Itoa(t.TMDBID)] = t
	}
	out := []excludedTitle{}
	for _, key := range excludeOf(c).Items {
		e := excludedTitle{Key: key}
		media, num, isTMDB := strings.Cut(key, ":")
		switch t, ok := known[key]; {
		case ok:
			e.Title, e.Year, e.PosterPath = t.Title, t.Year, t.PosterPath
		case isTMDB:
			if id, err := strconv.Atoi(num); err == nil {
				v := s.linkLibrary(ctx, r, []titleView{{MediaType: media, TMDBID: id}}, false)
				if len(v) == 1 && v[0].Item != nil {
					e.Title, e.Year, e.PosterPath = v[0].Item.Title, v[0].Item.Year, v[0].Item.PosterPath
				}
			}
		default:
			if it, err := s.DB.GetItem(ctx, key); err == nil && principal(r).CanAccess(it.LibraryID) {
				e.Title, e.Year, e.PosterPath = it.Title, it.Year, it.PosterPath
			}
		}
		out = append(out, e)
	}
	return out
}
