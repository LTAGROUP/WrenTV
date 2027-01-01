package streaming

import (
	"context"
	"path"
	"regexp"
	"strings"

	"github.com/LTAGROUP/wrentv/internal/db"
)

// Telling whether two releases are the same, or of a kind: what a viewer
// watched last is looked for again, and the next episode in the same release
// group and quality.

var (
	reVideoExt  = regexp.MustCompile(`(?i)\.(mkv|mp4|m4v|avi|ts|m2ts|mov|wmv|webm|nzb|torrent)$`)
	reTrailTags = regexp.MustCompile(`(?:\s*[\[({][^\])}]*[\])}])+\s*$`)
	reGroup     = regexp.MustCompile(`-\s*([A-Za-z0-9][A-Za-z0-9_.@]*)$`)
	reFansub    = regexp.MustCompile(`^\s*\[([^\]]{2,40})\]`)
)

// notGroups are the ends of a release name's words that follow a dash.
var notGroups = map[string]bool{"dl": true, "ray": true, "hd": true, "hdma": true, "ma": true, "rip": true, "x": true, "es": true, "264": true, "265": true,
	"10bit": true, "8bit": true, "1080p": true, "2160p": true, "720p": true, "480p": true}

// GroupOf is the release group a release name ends with ("NTb"), lower case,
// or "" when it names none.
func GroupOf(name string) string {
	name = reVideoExt.ReplaceAllString(strings.TrimSpace(path.Base(name)), "")
	bare := reTrailTags.ReplaceAllString(name, "")
	if m := reGroup.FindStringSubmatch(bare); m != nil {
		g := strings.ToLower(m[1])
		// "WEB-DL.1080p.H264" has a dash but no group after it.
		// Nor is an episode number one.
		if first, _, _ := strings.Cut(g, "."); !notGroups[first] && !strings.Contains(g, ".") && strings.Trim(g, "0123456789") != "" {
			return g
		}
	}
	if m := reFansub.FindStringSubmatch(name); m != nil {
		return strings.ToLower(strings.TrimSpace(m[1]))
	}
	return ""
}

// sourceType is what a release was made from ("WEB-DL", "Remux"), or "".
func sourceType(name string) string {
	_, t, _ := strings.Cut(ReleaseTag("", name), " · ")
	return t
}

// SameSource reports whether two references are the same release.
func SameSource(a, b db.SourceRef) bool {
	if a.Key == "" || b.Key == "" {
		return false
	}
	return a.Key == b.Key || a.Quality == b.Quality && sameRelease(a.Name) != "" && sameRelease(a.Name) == sameRelease(b.Name)
}

// How alike a release is to one watched before, for another episode.
const (
	LikeQuality = 1 // the same quality
	LikeType    = 2 // and made from the same thing, a WEB-DL say
	LikeGroup   = 3 // the same quality and release group
	LikeExact   = 4 // and made from the same thing
	LikeSame    = 5 // the very same release: a season pack
)

// Likeness is how alike two releases are, 0 for not at all.
func Likeness(a, b db.SourceRef) int {
	if SameSource(a, b) {
		return LikeSame
	}
	if a.Quality == "" || a.Quality != b.Quality {
		return 0
	}
	group := GroupOf(a.Name) != "" && GroupOf(a.Name) == GroupOf(b.Name)
	typ := sourceType(a.Name) == sourceType(b.Name)
	switch {
	case group && typ:
		return LikeExact
	case group:
		return LikeGroup
	case typ && sourceType(a.Name) != "":
		return LikeType
	}
	return LikeQuality
}

// wanted is what people already played of a title, or of its show.
type wanted struct{ same, show []db.SourceRef }

func (s *Service) wantedFor(ctx context.Context, it *db.Item) *wanted {
	if s.DB == nil {
		return nil
	}
	same, show, err := s.DB.WantedSources(ctx, it.ID, it.ShowID)
	if err != nil || len(same)+len(show) == 0 {
		return nil
	}
	return &wanted{same, show}
}

// has reports whether r is a release someone would have again: the one they
// played, or for a new episode the same group's in the same quality.
func (w *wanted) has(r Release) bool {
	if w == nil {
		return false
	}
	ref := db.SourceRef{Key: ReleaseDigest(r), Name: r.Name, Quality: releaseQuality(r.Text)}
	for _, x := range w.same {
		if SameSource(ref, x) {
			return true
		}
	}
	for _, x := range w.show {
		if Likeness(ref, x) >= LikeGroup {
			return true
		}
	}
	return false
}

// first puts the releases someone would have again ahead of the rest.
func (w *wanted) first(ranked []Release) []Release {
	if w == nil {
		return ranked
	}
	var lead, rest []Release
	for _, r := range ranked {
		if w.has(r) {
			lead = append(lead, r)
		} else {
			rest = append(rest, r)
		}
	}
	return append(lead, rest...)
}
