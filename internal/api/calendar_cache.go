package api

import (
	"context"
	"encoding/json"
	"strconv"
	"sync"
	"time"

	"github.com/LTAGROUP/wrentv/internal/metadata/tmdb"
	"github.com/LTAGROUP/wrentv/internal/safe"
)

// The calendar asks about hundreds of titles at once, so what it learns is
// kept in the metadata cache. Data over 12 hours old is still served, and
// refreshed behind the request.

const (
	calendarFresh = 12 * time.Hour
	calendarKeep  = 30 * 24 * time.Hour
)

type calendarCached[T any] struct {
	At   int64 `json:"at"`
	Data T     `json:"data"`
}

var (
	calendarRefreshing sync.Map // keys being refreshed
	calendarRefreshes  = make(chan struct{}, 3)
)

// cachedLookup returns a remembered answer, or fetches one. ok is false
// when there's neither.
func cachedLookup[T any](s *Server, ctx context.Context, key string, fetch func(context.Context) (T, error)) (data T, at int64, ok bool) {
	store := func(ctx context.Context, data T) int64 {
		at := time.Now().Unix()
		if b, err := json.Marshal(calendarCached[T]{At: at, Data: data}); err == nil {
			s.DB.CachePut(ctx, key, b)
		}
		return at
	}
	if b, found := s.DB.CacheGet(ctx, key, int64(calendarKeep.Seconds())); found {
		var c calendarCached[T]
		if json.Unmarshal(b, &c) == nil {
			if time.Since(time.Unix(c.At, 0)) >= calendarFresh {
				if _, busy := calendarRefreshing.LoadOrStore(key, true); !busy {
					safe.Go("calendar refresh", func() {
						defer calendarRefreshing.Delete(key)
						calendarRefreshes <- struct{}{}
						defer func() { <-calendarRefreshes }()
						ctx, cancel := context.WithTimeout(tmdb.Prefetch(context.Background()), time.Minute)
						defer cancel()
						if fresh, err := fetch(ctx); err == nil {
							store(ctx, fresh)
						}
					})
				}
			}
			return c.Data, c.At, true
		}
	}
	data, err := fetch(ctx)
	if err != nil {
		return data, 0, false
	}
	return data, store(ctx, data), true
}

func (s *Server) airing(ctx context.Context, show int) (*tmdb.Airing, int64, bool) {
	return cachedLookup(s, ctx, "cal:airing:"+strconv.Itoa(show), func(ctx context.Context) (*tmdb.Airing, error) {
		return s.TMDB.Airing(ctx, show)
	})
}

func (s *Server) season(ctx context.Context, show, n int) (*tmdb.Season, int64, bool) {
	return cachedLookup(s, ctx, "cal:season:"+strconv.Itoa(show)+":"+strconv.Itoa(n), func(ctx context.Context) (*tmdb.Season, error) {
		return s.TMDB.Season(ctx, show, n)
	})
}

// movieDates is what the calendar needs of a movie.
type movieDates struct {
	Title         string  `json:"title"`
	Overview      string  `json:"overview"`
	Poster        string  `json:"poster"`
	Backdrop      string  `json:"backdrop"`
	Certification string  `json:"certification"`
	Runtime       int     `json:"runtime"`
	Rating        float64 `json:"rating"`
	Date          string  `json:"date"`
	Release       string  `json:"release"` // "digital", "physical" or "theatrical"
	Adult         bool    `json:"adult,omitempty"`
}

func (s *Server) movieRelease(ctx context.Context, id int) (movieDates, int64, bool) {
	region := s.TMDB.Region()
	return cachedLookup(s, ctx, "cal:film:"+region+":"+strconv.Itoa(id), func(ctx context.Context) (movieDates, error) {
		// Remembered whatever the setting is now, and left out by it later.
		m, err := s.TMDB.Movie(tmdb.WithAdult(ctx, true), id)
		if err != nil {
			return movieDates{}, err
		}
		return datesOf(m, region), nil
	})
}

// datesOf picks a movie's first home release in the server's region (else
// the US), or says only its cinema date is known.
func datesOf(m *tmdb.Movie, region string) movieDates {
	out := movieDates{Title: m.Title, Overview: m.Overview, Poster: m.PosterPath, Backdrop: m.BackdropPath,
		Runtime: m.Runtime, Rating: m.VoteAverage, Adult: m.Adult}
	for _, want := range []string{region, "US"} {
		first := map[int]string{}
		for _, r := range m.ReleaseDates.Results {
			if r.ISO31661 != want {
				continue
			}
			for _, d := range r.ReleaseDates {
				if out.Certification == "" {
					out.Certification = d.Certification
				}
				if len(d.ReleaseDate) < 10 {
					continue
				}
				if day := d.ReleaseDate[:10]; first[d.Type] == "" || day < first[d.Type] {
					first[d.Type] = day
				}
			}
		}
		digital, physical, cinema := first[4], first[5], firstNonEmpty(first[3], first[2])
		switch {
		case out.Date != "":
		case digital != "" && (physical == "" || digital <= physical):
			out.Date, out.Release = digital, "digital"
		case physical != "":
			out.Date, out.Release = physical, "physical"
		case cinema != "":
			out.Date, out.Release = cinema, "theatrical"
		}
	}
	if out.Date == "" {
		out.Date, out.Release = m.ReleaseDate, "theatrical"
	}
	return out
}
