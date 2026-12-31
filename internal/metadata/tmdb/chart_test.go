package tmdb

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// Old films shown again at the cinema aren't coming soon.
func TestUpcomingLeavesOutReleasedFilms(t *testing.T) {
	day := func(n int) string { return time.Now().AddDate(0, 0, n).Format(time.DateOnly) }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/discover/movie" || q.Get("primary_release_date.gte") != day(1) || q.Get("primary_release_date.lte") <= day(60) {
			t.Errorf("asked for %s", r.URL)
		}
		fmt.Fprintf(w, `{"results":[{"id":1,"title":"Next month","release_date":%q},{"id":2,"title":"Shown again","release_date":"1986-05-16"},
			{"id":3,"title":"Out today","release_date":%q},{"id":4,"title":"Tomorrow","release_date":%q}]}`, day(30), day(0), day(1))
	}))
	defer srv.Close()
	old := base
	base = srv.URL
	defer func() { base = old }()
	c := New("key", "en-US", noCache{})
	ts, err := c.Chart(context.Background(), "upcoming", "movie", 1)
	if err != nil || len(ts) != 2 || ts[0].ID != 1 || ts[1].ID != 4 || ts[0].MediaType != "movie" {
		t.Fatalf("%v %+v", err, ts)
	}
}
