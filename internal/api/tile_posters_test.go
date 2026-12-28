package api

import (
	"slices"
	"testing"

	"github.com/LTAGROUP/wrentv/internal/db"
)

func TestTilePosters(t *testing.T) {
	list := &db.Collection{Kind: "tmdb", Titles: []db.CollectionTitle{
		{TMDBID: 1, MediaType: "movie", PosterPath: "/1.jpg"}, {TMDBID: 2, MediaType: "movie"}, {TMDBID: 1, MediaType: "movie", PosterPath: "/1.jpg"},
		{TMDBID: 3, MediaType: "movie", PosterPath: "/3.jpg"}, {TMDBID: 4, MediaType: "movie", PosterPath: "/4.jpg"}, {TMDBID: 5, MediaType: "movie", PosterPath: "/5.jpg"}}}
	have := []*db.Item{{PosterPath: "/4.jpg"}, {PosterPath: ""}}
	if got := tilePosters(list, have, true); !slices.Equal(got, []string{"/1.jpg", "/3.jpg", "/4.jpg"}) {
		t.Errorf("someone who streams: %v", got)
	}
	// Someone who can't only sees what the library has.
	if got := tilePosters(list, have, false); !slices.Equal(got, []string{"/4.jpg"}) {
		t.Errorf("library only: %v", got)
	}
}
