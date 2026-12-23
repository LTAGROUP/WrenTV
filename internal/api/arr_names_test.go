package api

import (
	"context"
	"strings"
	"testing"

	"github.com/LTAGROUP/wrentv/internal/arr"
	"github.com/LTAGROUP/wrentv/internal/metadata/tmdb"
)

type requestTMDB struct{}

func (requestTMDB) CacheGet(_ context.Context, key string, _ int64) ([]byte, bool) {
	if strings.HasPrefix(key, "tmdb:/tv/") {
		return []byte(`{"id":2,"name":"A Show"}`), true
	}
	return []byte(`{"id":1,"title":"A Film"}`), true
}

func (requestTMDB) CachePut(context.Context, string, []byte) {}

// Seerr only sends ids, so the server names what was asked for.
func TestRequestsAreNamed(t *testing.T) {
	s := &Server{TMDB: tmdb.New("key", "en-US", requestTMDB{})}
	requests := []arr.Request{{Kind: "movie", TMDBID: 1}, {Kind: "show", TMDBID: 2}, {Kind: "movie"}}
	s.nameRequests(context.Background(), requests)
	for i, want := range []string{"A Film", "A Show", ""} {
		if requests[i].Title != want {
			t.Errorf("request %d is named %q, want %q", i, requests[i].Title, want)
		}
	}
}
