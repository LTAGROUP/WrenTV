package api

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
)

// What a collection's options mean when it's served: who may see it, what
// it leaves out, and what of its settings a viewer is told.

// rowCollection reports whether a collection shows as a row for the caller
// now. Unlike visibleCollection, an admin gets no pass: their own pages
// follow the schedule and audience like anyone's.
func rowCollection(r *http.Request, c *db.Collection) bool {
	return c.ActiveOn(time.Now()) && c.For(principal(r).User.ID, principal(r).User.AccountID) && visibleCollection(r, c)
}

// shownCollection is a collection as the caller is sent it. Viewers aren't
// told who it's for or how it's built, and nobody is sent an addon address
// that carries a key.
func shownCollection(r *http.Request, c *db.Collection) *db.Collection {
	out := *c
	admin := principal(r).IsAdmin()
	hide := func(source, ref string) string {
		switch {
		case source != "stremio":
			return ref
		case admin:
			return maskAddonRef(ref)
		}
		return ""
	}
	out.Rules.SourceRef = hide(out.Rules.Source, out.Rules.SourceRef)
	if !admin {
		out.Options, out.SyncError = nil, ""
	} else if out.Options != nil {
		o := *out.Options
		o.Sources = slices.Clone(o.Sources)
		for i := range o.Sources {
			o.Sources[i].SourceRef = hide(o.Sources[i].Source, o.Sources[i].SourceRef)
		}
		out.Options = &o
	}
	return &out
}

func excludeOf(c *db.Collection) db.CollectionExclude {
	if e := c.Opts().Exclude; e != nil {
		return *e
	}
	return db.CollectionExclude{}
}

// filtersItems reports whether items must be checked one by one after the
// library query, which can't express these rules.
func filtersItems(c *db.Collection) bool {
	return len(excludeOf(c).Items) > 0 || c.Rules.MaxMinutes > 0 || (c.Kind == "tmdb" && len(excludeOf(c).Genres) > 0)
}

func keepItem(c *db.Collection, it *db.Item) bool {
	e := excludeOf(c)
	if slices.Contains(e.Items, it.ID) || slices.Contains(e.Items, it.Kind+":"+strconv.Itoa(it.TMDBID)) {
		return false
	}
	for _, g := range it.Genres {
		if slices.ContainsFunc(e.Genres, func(x string) bool { return strings.EqualFold(x, g) }) {
			return false
		}
	}
	if m := c.Rules.MaxMinutes; m > 0 && (it.Kind != "movie" || it.RuntimeMin <= 0 || it.RuntimeMin > m) {
		return false
	}
	return true
}

func keepTitle(e db.CollectionExclude, t db.CollectionTitle) bool {
	if slices.Contains(e.Items, t.MediaType+":"+strconv.Itoa(t.TMDBID)) {
		return false
	}
	return !slices.ContainsFunc(t.GenreIDs, func(g int) bool { return slices.Contains(e.GenreIDs, g) })
}

// startAtUpNext turns a watch-order row so it begins at the first title the
// viewer hasn't watched; what they have watched goes to the end.
func startAtUpNext(c *db.Collection, items []*db.Item) []*db.Item {
	if !c.Opts().WatchOrder {
		return items
	}
	at := slices.IndexFunc(items, func(it *db.Item) bool { return it.Progress == nil || !it.Progress.Watched })
	if at <= 0 {
		return items
	}
	return append(slices.Clone(items[at:]), items[:at]...)
}

// resolveExclude fills in TMDB's IDs for the excluded genre names, so
// titles the library doesn't have can be left out too.
func (s *Server) resolveExclude(ctx context.Context, c *db.Collection) {
	if c.Options == nil || c.Options.Exclude == nil {
		return
	}
	e := c.Options.Exclude
	e.GenreIDs = nil
	if !s.TMDB.Enabled() {
		return
	}
	for _, name := range e.Genres {
		for _, mt := range []string{"movie", "tv"} {
			if id := s.tmdbGenreID(ctx, mt, name); id > 0 && !slices.Contains(e.GenreIDs, id) {
				e.GenreIDs = append(e.GenreIDs, id)
			}
		}
	}
}

var tmdbImagePath = regexp.MustCompile(`^/[A-Za-z0-9_-]+\.(?:jpg|jpeg|png|svg|webp)$`)

const maxSources = 10

// cleanOptions checks a collection's options and tidies them, returning nil
// when there's nothing set.
func cleanOptions(kind string, o *db.CollectionOptions) (*db.CollectionOptions, error) {
	if o == nil {
		return nil, nil
	}
	out := *o
	if a := out.Audience; a != nil {
		switch a.Mode {
		case "", "everyone":
			out.Audience = nil
		case "only", "except":
		default:
			return nil, errors.New(`an audience is "everyone", "only" or "except"`)
		}
	}
	if out.RefreshHours < 0 || out.RefreshHours > 720 {
		return nil, errors.New("refresh every 1 to 720 hours, or 0 for the usual 12")
	}
	if len(out.Sources) > 0 && kind != "tmdb" {
		return nil, errors.New("extra sources only work in a list collection")
	}
	if len(out.Sources) > maxSources {
		return nil, errors.New("a collection can combine at most 10 extra sources")
	}
	for _, src := range out.Sources {
		if err := externalRef(rulesOf(src)); err != nil {
			return nil, err
		}
	}
	if e := out.Exclude; e != nil && len(e.Items) == 0 && len(e.Genres) == 0 {
		out.Exclude = nil
	}
	if out.Audience == nil && out.Exclude == nil && len(out.Sources) == 0 && out.RefreshHours == 0 && !out.WatchOrder {
		return nil, nil
	}
	return &out, nil
}

func rulesOf(s db.CollectionSource) db.CollectionRules {
	return db.CollectionRules{Source: s.Source, SourceID: s.SourceID, SourceRef: s.SourceRef, MediaType: s.MediaType, SimklUser: s.SimklUser}
}

func sourceOf(ru db.CollectionRules) db.CollectionSource {
	return db.CollectionSource{Source: ru.Source, SourceID: ru.SourceID, SourceRef: ru.SourceRef, MediaType: ru.MediaType, SimklUser: ru.SimklUser}
}

// allSources is the collection's main source and any combined with it.
func allSources(c *db.Collection) []db.CollectionSource {
	var out []db.CollectionSource
	if c.Rules.Source != "" {
		out = append(out, sourceOf(c.Rules))
	}
	return append(out, c.Opts().Sources...)
}

// restoreRefs puts back addon addresses that came in as the masked form the
// server sent out, so saving an edit form keeps them.
func restoreRefs(c *db.Collection, before []db.CollectionSource) error {
	restore := func(source string, ref *string) error {
		if source != "stremio" || !strings.Contains(*ref, "…") {
			return nil
		}
		for _, b := range before {
			if b.Source == "stremio" && maskAddonRef(b.SourceRef) == *ref {
				*ref = b.SourceRef
				return nil
			}
		}
		return errors.New("paste the addon's whole address again")
	}
	if err := restore(c.Rules.Source, &c.Rules.SourceRef); err != nil {
		return err
	}
	if c.Options != nil {
		for i := range c.Options.Sources {
			if err := restore(c.Options.Sources[i].Source, &c.Options.Sources[i].SourceRef); err != nil {
				return err
			}
		}
	}
	return nil
}
