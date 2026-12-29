package tmdb

import (
	"context"
	"errors"
	"testing"
)

type fixedCache map[string]string

func (f fixedCache) CacheGet(_ context.Context, key string, _ int64) ([]byte, bool) {
	for k, v := range f {
		if len(key) > len("tmdb:"+k) && key[:len("tmdb:"+k)+1] == "tmdb:"+k+"?" {
			return []byte(v), true
		}
	}
	return []byte(`{}`), true
}
func (fixedCache) CachePut(context.Context, string, []byte) {}

func TestAdultLeftOut(t *testing.T) {
	ctx := context.Background()
	on := false
	c := New("k", "en-US", fixedCache{
		"/search/multi":  `{"results":[{"id":1,"media_type":"movie","title":"Fine","adult":false},{"id":2,"media_type":"movie","title":"Blue","adult":true}]}`,
		"/search/person": `{"results":[{"id":5,"name":"A","adult":true,"known_for_department":"Acting"},{"id":6,"name":"B","adult":false}]}`,
		"/movie/2":       `{"id":2,"title":"Blue","adult":true}`,
		"/movie/1": `{"id":1,"title":"Fine","adult":false,"credits":{"cast":[{"id":5,"name":"A","adult":true,"known_for_department":"Acting"}]},
			"similar":{"results":[{"id":2,"title":"Blue","adult":true}]}}`,
		"/collection/9": `{"id":9,"name":"Blues","parts":[{"id":2,"title":"Blue","adult":true}]}`,
		"/person/5":     `{"id":5,"name":"A","adult":true,"combined_credits":{"cast":[{"id":1,"media_type":"movie","adult":false},{"id":2,"media_type":"movie","adult":true}]}}`,
		"/find/tt2":     `{"movie_results":[{"id":2,"adult":true}],"tv_results":[]}`,
	})
	c.AllowAdult = func() bool { return on }
	count := func() (titles, people, credits int, movie, coll error, found int) {
		ts, _ := c.SearchMulti(ctx, "x")
		ps, _ := c.SearchPeople(ctx, "x")
		p, err := c.Person(ctx, 5)
		if err != nil {
			t.Fatal(err)
		}
		_, movie = c.Movie(ctx, 2)
		_, coll = c.Collection(ctx, 9)
		found, _, _ = c.FindIMDB(ctx, "tt2")
		return len(ts), len(ps), len(p.CombinedCredits.Cast), movie, coll, found
	}
	if a, b, cr, m, co, f := count(); a != 1 || b != 1 || cr != 1 || !errors.Is(m, ErrAdult) || !errors.Is(m, ErrNotFound) || !errors.Is(co, ErrAdult) || f != 0 {
		t.Fatal("off:", a, b, cr, m, co, f)
	}
	// Someone in an ordinary film stays in its cast.
	if ex, err := c.MovieExtras(ctx, 1); err != nil || len(ex.Credits.Cast) != 1 || len(ex.Similar.Results) != 0 {
		t.Fatalf("extras: %+v %v", ex, err)
	}
	// Asked for by the scanner, whatever the setting.
	if m, err := c.Movie(WithAdult(ctx, true), 2); err != nil || !m.Adult {
		t.Fatal(m, err)
	}
	on = true
	if a, b, cr, m, co, f := count(); a != 2 || b != 2 || cr != 2 || m != nil || co != nil || f != 2 {
		t.Fatal("on:", a, b, cr, m, co, f)
	}
}
