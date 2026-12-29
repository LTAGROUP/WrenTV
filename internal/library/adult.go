package library

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/metadata/tmdb"
)

// Adult files are scanned and matched like any others whatever the setting,
// and marked. Reads leave the marked ones out while it's off, so turning it
// on needs no rescan and turning it off removes nothing.

func adultMark(adult bool) int {
	if adult {
		return db.AdultYes
	}
	return db.AdultNo
}

// searchID is the TMDB id of the movie or show an item's name means. An adult
// title is only taken when it has exactly that name and nothing else does, so
// an ordinary file is never matched to one by a near miss.
func searchID(ctx context.Context, it *db.Item, search func(context.Context, string, int) ([]tmdb.SearchResult, error)) (int, error) {
	clean := tmdb.WithAdult(ctx, false)
	res, err := search(clean, it.Title, it.Year)
	if err != nil {
		return 0, err
	}
	best := tmdb.BestMatch(res, it.Title, it.Year)
	if best == nil && it.Year > 0 {
		// Year in the filename is sometimes off by one or wrong entirely.
		if res, err = search(clean, it.Title, 0); err == nil {
			best = tmdb.BestMatch(res, it.Title, it.Year)
		}
	}
	if best != nil && (it.Year == 0 || best.Named(it.Title)) {
		return best.ID, nil
	}
	if res, err = search(tmdb.WithAdult(ctx, true), it.Title, it.Year); err == nil {
		for _, r := range res {
			d := r.Year() - it.Year
			if r.Adult && r.Named(it.Title) && (it.Year == 0 || (d >= -1 && d <= 1)) {
				return r.ID, nil
			}
		}
	}
	if best == nil {
		return 0, tmdb.ErrNotFound
	}
	return best.ID, nil
}

// reAdultTag is the scene's tag for adult releases. It's upper case and never
// comes first, unlike the film "xXx (2002)".
var reAdultTag = regexp.MustCompile(`[\s.\[(_-]XXX(?:[\s.\])_-]|$)`)

// taggedAdult says whether a file TMDB doesn't know is named as adult.
func taggedAdult(path string) bool {
	if path == "" {
		return false
	}
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	return reAdultTag.MatchString(name) || reAdultTag.MatchString(filepath.Base(filepath.Dir(path)))
}

// checkAdult looks up titles matched before adult ones were marked. It runs
// once over a library; what TMDB can't answer now is tried again later.
func (s *Scanner) checkAdult(ctx context.Context) {
	for ctx.Err() == nil {
		items, err := s.db.UncheckedAdult(ctx, 200)
		if err != nil || len(items) == 0 {
			return
		}
		var done, found atomic.Int32
		s.parallel(ctx, items, func(it *db.Item) {
			ctx := tmdb.WithAdult(ctx, true)
			var adult bool
			var err error
			if it.Kind == "movie" {
				var m *tmdb.Movie
				if m, err = s.tmdb.Movie(ctx, it.TMDBID); err == nil {
					adult = m.Adult
				}
			} else {
				var sh *tmdb.Show
				if sh, err = s.tmdb.Show(ctx, it.TMDBID); err == nil {
					adult = sh.Adult
				}
			}
			if err != nil && !errors.Is(err, tmdb.ErrNotFound) {
				return
			}
			if s.db.SetAdult(ctx, it.ID, adultMark(adult)) != nil {
				return
			}
			done.Add(1)
			if adult {
				found.Add(1)
				s.hub.Publish(Event{Type: "item.updated", LibraryID: it.LibraryID, ItemID: it.ID})
			}
		})
		if n := found.Load(); n > 0 {
			slog.Info("marked adult titles", "titles", n)
		}
		if done.Load() < int32(len(items)) {
			return
		}
	}
}
