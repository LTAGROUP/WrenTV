package streaming

import (
	"context"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
)

// film is what a release must be of when a movie is looked up. The zero
// value (an episode) accepts everything.
type film struct {
	title, original string
	year            int
	// early: it can't be watched at home yet, so nearly everything posted is
	// a camera copy, a fake or another film.
	early bool
}

func (f film) known() bool { return f.title != "" }

// Why a film's release is turned down.
const (
	reasonOtherFilm = "named for another film"
	reasonReadMe    = "its file is a readme, not a film"
	reasonNoSource  = "doesn't say what it was copied from, and the film isn't out at home yet"
)

// sourceRE is a release name saying it came from a proper source.
var sourceRE = regexp.MustCompile(`(?i)\b(web|web[ ._-]?(dl|rip)|blu[ ._-]?ray|bd[ ._-]?(rip|remux)|br[ ._-]?rip|remux|hd[ ._-]?dvd|dvd([ ._-]?rip|\d)?|hdtv|uhdtv|amzn|nf|dsnp|hmax|atvp|pcok|pmtp|itunes|hulu|ma)\b`)

// readMeRE is a file named for a note about a download: a fake dressed up as
// a video.
var readMeRE = regexp.MustCompile(`(?i)^read[ ._-]?me\b`)

// yearRangeRE is a collection's span of years, "2012-2015".
var yearRangeRE = regexp.MustCompile(`\b((?:19|20)\d\d)\s*[-–]\s*((?:19|20)\d\d)\b`)

// names says how sure a release or file name is to be the film's: named for
// it, or for another. Neither means the name doesn't tell.
func (f film) names(name string) (this, other bool) {
	if !f.known() {
		return false, false
	}
	words := titleWords(name)
	title := titleWords(f.title)
	after := []string(nil)
	for _, t := range []string{f.title, f.original} {
		if w := titleWords(t); len(w) > 0 && hasWords(words, w) {
			this, after = true, words[len(w):]
			break
		}
	}
	if !this {
		after = words
		// A year that belongs to the title says nothing about the release.
		after = slices.DeleteFunc(slices.Clone(after), func(w string) bool { return yearWordRE.MatchString(w) && slices.Contains(title, w) })
	}
	if f.year <= 0 {
		return this, false
	}
	for _, m := range yearRangeRE.FindAllStringSubmatch(name, -1) {
		lo, _ := strconv.Atoi(m[1])
		hi, _ := strconv.Atoi(m[2])
		if lo-1 <= f.year && f.year <= hi+1 {
			return this, false
		}
	}
	dated := false
	for _, w := range after {
		if !yearWordRE.MatchString(w) {
			continue
		}
		dated = true
		if y, _ := strconv.Atoi(w); y >= f.year-1 && y <= f.year+1 {
			return true, false
		}
	}
	// Named exactly for it: a festival year can be two out.
	if this && yearWordRE.MatchString(after0(after)) {
		if y, _ := strconv.Atoi(after[0]); y >= f.year-2 && y <= f.year+2 {
			return true, false
		}
	}
	if dated {
		return false, true
	}
	return this, false
}

func after0(words []string) string {
	if len(words) == 0 {
		return ""
	}
	return words[0]
}

// turnsDown says why a release isn't wanted for the film, or "".
func (f film) turnsDown(name, fileName string) string {
	if !f.known() {
		return ""
	}
	this, other := f.names(name)
	if other {
		return reasonOtherFilm
	}
	if _, fileOther := f.names(path.Base(fileName)); fileName != "" && fileOther {
		return reasonOtherFilm
	}
	if readMeRE.MatchString(path.Base(fileName)) && !readMeRE.MatchString(f.title) {
		return reasonReadMe
	}
	if f.early {
		if !this {
			return reasonOtherFilm
		}
		if !sourceRE.MatchString(strings.ReplaceAll(name+" "+fileName, "_", " ")) {
			return reasonNoSource
		}
	}
	return ""
}

// only keeps a torrent's or post's files that could be the film: a franchise
// pack has the others too, and the largest isn't the one wanted.
func (f film) only(files []RemoteFile) []RemoteFile {
	if !f.known() {
		return files
	}
	var mine, unsure []RemoteFile
	for _, x := range files {
		this, other := f.names(path.Base(x.Name))
		switch {
		case other:
		case this:
			mine = append(mine, x)
		default:
			unsure = append(unsure, x)
		}
	}
	if slices.ContainsFunc(mine, func(x RemoteFile) bool { return isVideoName(x.Name) && !isJunk(path.Base(x.Name)) }) {
		return mine
	}
	return append(mine, unsure...)
}

// filmOf is what to hold a movie's releases to.
func (s *Service) filmOf(ctx context.Context, it *db.Item) film {
	if it.Kind != "movie" {
		return film{}
	}
	out, _ := s.OutAtHome(ctx, it)
	return film{title: it.Title, original: it.OriginalTitle, year: it.Year, early: !out}
}

// OutAtHome reports whether a movie can be watched at home by now, and the
// day it can ("" when unknown). Anything that can't be checked counts as out.
func (s *Service) OutAtHome(ctx context.Context, it *db.Item) (out bool, date string) {
	if it.Kind != "movie" || it.TMDBID <= 0 || s.TMDB == nil || !s.TMDB.Enabled() {
		return true, ""
	}
	// Only recent films need asking about.
	if it.Year > 0 && it.Year < time.Now().Year()-1 {
		return true, ""
	}
	m, err := s.TMDB.Movie(ctx, it.TMDBID)
	if err != nil {
		return true, ""
	}
	return m.OutAtHome(time.Now()), m.HomeDate()
}

// unfit says why a stored stream isn't a proper copy of its title: a camera
// copy or another film kept from before those were told apart. It stays
// stored, but isn't offered or counted. "" means it's fine.
func (s *Service) unfit(ctx context.Context, f film, st *db.Stream) string {
	if s.isLeaving(st.ID) {
		return "being dropped"
	}
	why := ""
	switch {
	case isCam(st.Release) || isCam(path.Base(st.FileName)):
		why = "a camera copy or screener"
	default:
		why = f.turnsDown(st.Release, st.FileName)
	}
	if why == "" {
		return ""
	}
	// The owner's own choice stands.
	if p := s.pinFor(ctx, st.ItemID); p != nil && p.matches(StreamDigest(st), st.Release) {
		return ""
	}
	return why
}

// Fit is an item's stored streams that are proper copies of it.
func (s *Service) Fit(ctx context.Context, it *db.Item) ([]*db.Stream, error) {
	all, err := s.DB.StreamsForItem(ctx, it.ID)
	if err != nil || len(all) == 0 {
		return nil, err
	}
	f := s.filmOf(ctx, it)
	return slices.DeleteFunc(all, func(st *db.Stream) bool { return s.unfit(ctx, f, st) != "" }), nil
}
