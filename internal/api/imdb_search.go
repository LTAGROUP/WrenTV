package api

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
)

// reIMDB is an IMDb ID on its own, or in a link to its page.
var reIMDB = regexp.MustCompile(`(?i)^(?:(?:https?://)?(?:www\.|m\.)?imdb\.com/(?:[a-z]{2}/)?title/)?(tt\d{5,10})(?:[/?#].*)?$`)

// imdbQuery is the IMDb ID a search asks for, or "" when it's a name.
func imdbQuery(q string) string {
	if m := reIMDB.FindStringSubmatch(strings.TrimSpace(q)); m != nil {
		return strings.ToLower(m[1])
	}
	return ""
}

// itemsByIMDB are the library's movies and shows with an IMDb ID. Items that
// don't have theirs stored are found through TMDB.
func (s *Server) itemsByIMDB(ctx context.Context, r *http.Request, libs []string, imdb string) ([]*db.Item, error) {
	q := db.ItemQuery{LibraryIDs: libs, Kind: "movie,show", IMDBID: imdb, Limit: 60, UserID: principal(r).User.ID}
	items, _, err := s.DB.QueryItems(ctx, q)
	if err != nil || len(items) > 0 || !s.TMDB.Enabled() {
		return items, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ts, err := s.TMDB.TitlesByIMDB(ctx, imdb)
	if err != nil {
		return nil, nil // the library simply has no match to show
	}
	for _, t := range ts {
		v := viewOf(t, "")
		q.Kind, q.IMDBID, q.TMDBIDs = v.MediaType, "", []int{t.ID}
		found, _, err := s.DB.QueryItems(ctx, q)
		if err != nil {
			return nil, err
		}
		items = append(items, found...)
	}
	return items, nil
}
