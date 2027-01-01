package streaming

import (
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

var (
	q2160RE = regexp.MustCompile(`(?i)\b(2160p|4k|uhd)\b`)
	q1080RE = regexp.MustCompile(`(?i)\b(1080p|fhd)\b`)
	q720RE  = regexp.MustCompile(`(?i)\b720p\b`)
	qSDRE   = regexp.MustCompile(`(?i)\b(480|540|576)[pi]\b`)
	// Releases nobody wants to watch: camcorder/telesync copies, screeners, samples.
	junkRE = regexp.MustCompile(`(?i)\b(cam|camrip|hdcam|ts|hdts|telesync|tc|telecine|scr|screener|dvdscr|workprint|sample|trailer|tlr|teaser|promo|featurette|prologue|making[ ._-]of|upscaled?|ai[ ._-]upscale[d]?)\b`)
	// camRE is a copy filmed in a cinema, or a screener. Names often run the
	// words together or into others ("HDCAMRip", "1080pHDTS"), so only the
	// end is held to a word's edge.
	camRE = regexp.MustCompile(`(?i)hd[ ._-]?cam([ ._-]?rip)?\b|cam[ ._-]?rip\b|\b(new|hq|clean)?[ ._-]?cam\b|hd[ ._-]?ts([ ._-]?rip)?\b|\bts[ ._-]?rip\b|\bhq?ts\b|hd[ ._-]?tc([ ._-]?rip)?\b|tele[ ._-]?(sync|cine)|(dvd|bd|hd|web)[ ._-]?scr\b|screener|pre[ ._-]?dvd([ ._-]?rip)?\b`)
	// S01E02, s1e2, 1x02
	episodeRE     = regexp.MustCompile(`(?i)\bs(\d{1,2})[ ._-]*e(\d{1,3})\b|\b(\d{1,2})x(\d{2,3})\b`)
	multiSeasonRE = regexp.MustCompile(`(?i)\bs(\d{1,2})\s*-\s*s?(\d{1,2})\b|\bseasons?[ ._-]*(\d{1,2})\s*-\s*(\d{1,2})\b`)
	// Season 01 Episode 02
	episodeWordsRE = regexp.MustCompile(`(?i)\bseason[ ._-]*(\d{1,2})\W*episode[ ._-]*(\d{1,3})\b`)
	seasonRE       = regexp.MustCompile(`(?i)\b(?:s(\d{1,2})|season[ ._-]*(\d{1,2}))\b`)
	completeRE     = regexp.MustCompile(`(?i)\b(complete|season[ ._-]*pack|all[ ._-]*seasons)\b`)
	// Releases players can't handle: H.266 video, Blu-ray disc folders
	// whose numbered clips may not be the film, and programs posing as
	// films.
	unplayableRE = regexp.MustCompile(`(?i)\b(vvc|vvenc|h\.?266|x266)\b|(^|/)bdmv/|\.iso$|[ ._-]exe$|\.(exe|scr|lnk|msi)$`)
	// Subtitles burned into the picture.
	hardsubRE = regexp.MustCompile(`(?i)\b(hc|hardsub(bed|s)?|hard[ ._-]?coded|[a-z]{2,3}sub(bed|s)?)\b`)
	// Dubbed or foreign-language releases.
	foreignRE = regexp.MustCompile(`(?i)\b(\d+x[ ._-]?dub|dub(bed)?|mvo|dvo|multi|dual[ ._-]?audio|vf[fiq]?|vostfr|truefrench|french|german|deutsch|ita|italian|spanish|castellano|latino|rus|russian|ukr|hindi|tamil|telugu|korean|kor|japanese|chinese|chs|cht|polish|pl|turkish|portuguese|dublado|nordic|czech|hun)\b`)
)

// foreignPenalty pushes releases that aren't plainly in English below the
// ones that are: burned-in subtitles first, then dubs, language tags and
// titles written in another script.
func foreignPenalty(text string) int {
	if hardsubRE.MatchString(text) {
		return 5000
	}
	if foreignRE.MatchString(text) {
		return 2500
	}
	for _, r := range text {
		if r > unicode.MaxLatin1 && unicode.IsLetter(r) && !unicode.In(r, unicode.Latin) {
			return 2500
		}
	}
	return 0
}

// qualitySD stands for standard definition of any height.
const qualitySD = "480p"

// fallbackQualities are used, best first, when a title has nothing in the
// qualities the owner selected. 4K isn't among them: leaving it out is usually
// about what the connection or the screens can take.
var fallbackQualities = []string{"1080p", "720p", qualitySD}

// releaseQuality is the quality a release is looked up under. Old shows are
// posted as "DVDRip", "TVRip" or nothing at all, so a name that gives no
// resolution counts as standard definition.
func releaseQuality(text string) string {
	if q := QualityOf(text); q != "" {
		return q
	}
	return qualitySD
}

// QualityOf reads the resolution tag of a release ("2160p", "1080p", "720p",
// "480p" for any standard definition, or "" when it has none).
func QualityOf(text string) string {
	switch {
	case q2160RE.MatchString(text):
		return "2160p"
	case q1080RE.MatchString(text):
		return "1080p"
	case q720RE.MatchString(text):
		return "720p"
	case qSDRE.MatchString(text):
		return qualitySD
	}
	return ""
}

// HeightOf is the frame height for a quality tag.
func HeightOf(quality string) int {
	switch quality {
	case "2160p":
		return 2160
	case "1080p":
		return 1080
	case "720p":
		return 720
	case qualitySD:
		return 480
	}
	return 0
}

// EpisodeOf finds a season/episode marker in a file name, preferring the
// file over its folders (a pack folder can itself say S01E01-E10).
func EpisodeOf(name string) (season, episode int, ok bool) {
	parts := strings.Split(strings.ReplaceAll(name, `\`, "/"), "/")
	for i := len(parts) - 1; i >= 0; i-- {
		if m := episodeRE.FindStringSubmatch(parts[i]); m != nil {
			if m[1] != "" {
				season, _ = strconv.Atoi(m[1])
				episode, _ = strconv.Atoi(m[2])
			} else {
				season, _ = strconv.Atoi(m[3])
				episode, _ = strconv.Atoi(m[4])
			}
			return season, episode, true
		}
		if m := episodeWordsRE.FindStringSubmatch(parts[i]); m != nil {
			season, _ = strconv.Atoi(m[1])
			episode, _ = strconv.Atoi(m[2])
			return season, episode, true
		}
	}
	return 0, 0, false
}

// compactEpisodeRE is S0601 for season 6, episode 1.
var compactEpisodeRE = regexp.MustCompile(`(?i)\bs(\d{2})(\d{2})\b`)

// episodeIn is EpisodeOf for a file when the season looked for is known. Some
// packs name their files "Show S0601.avi"; that is only read as an episode
// when it's of that season, as "S2024" can also be a year.
func episodeIn(name string, season int) (s, e int, ok bool) {
	base := path.Base(strings.ReplaceAll(name, `\`, "/"))
	if s, e, ok = EpisodeOf(base); ok {
		return s, e, true
	}
	if m := compactEpisodeRE.FindStringSubmatch(base); m != nil {
		s, _ = strconv.Atoi(m[1])
		e, _ = strconv.Atoi(m[2])
		if s == season {
			return s, e, true
		}
	}
	return EpisodeOf(name)
}

// isJunk checks a release or file name (a .ts extension is a container, not a telesync).
func isJunk(name string) bool {
	if isVideoName(name) {
		name = strings.TrimSuffix(name, path.Ext(name))
	}
	// \b counts "_" as part of a word, so "Movie_TS_" would get through.
	return junkRE.MatchString(strings.ReplaceAll(name, "_", " ")) || isCam(name)
}

// isCam reports whether a name says it's a camera copy or a screener.
func isCam(name string) bool {
	if isVideoName(name) {
		name = strings.TrimSuffix(name, path.Ext(name))
	}
	return camRE.MatchString(strings.ReplaceAll(name, "_", " "))
}

// isPack reports whether a release name looks like a whole season: the
// season itself, a range of seasons that takes it in, or a complete series
// that names no season.
func isPack(name string, season int) bool {
	if season <= 0 {
		return false
	}
	if _, _, ok := EpisodeOf(name); ok {
		return false
	}
	if m := multiSeasonRE.FindStringSubmatch(name); m != nil {
		lo, _ := strconv.Atoi(m[1] + m[3])
		hi, _ := strconv.Atoi(m[2] + m[4])
		return lo <= season && season <= hi
	}
	if ms := seasonRE.FindAllStringSubmatch(name, -1); ms != nil {
		for _, m := range ms {
			if n, _ := strconv.Atoi(m[1] + m[2]); n == season {
				return true
			}
		}
		return false // another season's pack, "complete" or not
	}
	return completeRE.MatchString(name)
}

// minMBPerMin is the least a real copy of a film takes per minute at each
// quality: well under the smallest encodes, well over fakes and trailers.
var minMBPerMin = map[string]int64{"2160p": 15, "1080p": 5, "720p": 2, qualitySD: 2}

// bigEnough drops a film's releases too small to be the whole film at
// their quality, such as trailers and fakes. runtime is in minutes; 0 keeps
// everything.
func bigEnough(rels []Release, runtime int) []Release {
	if runtime <= 0 {
		return rels
	}
	out := rels[:0:0]
	for _, r := range rels {
		if !tooShort(r, runtime) {
			out = append(out, r)
		}
	}
	return out
}

// reasonTooShort is why bigEnough drops a release.
const reasonTooShort = "too small to be the whole film"

func tooShort(r Release, runtime int) bool {
	per := minMBPerMin[releaseQuality(r.Text)]
	return runtime > 0 && r.Size > 0 && r.Size < per*int64(runtime)<<20
}

// RankOptions are the owner's choices that Rank applies.
type RankOptions struct {
	MaxSize, MinSize int64 // bytes; 0 = no limit
	Season           int
	// Prefer scores a release name by the owner's preferred words (0 = none).
	Prefer func(string) int
	// Indexer ranks a Usenet post by the indexer it came from, 0 first; nil
	// or 0 for every release when the owner has no order.
	Indexer func(name string) int
}

// Rank orders an addon's releases for one quality: matching quality only,
// junk, unplayable and oversized releases dropped, then English releases
// before dubbed or hard-subbed ones, then (for episodes) season packs before
// single episodes whatever their seeders, so the rest of the season can come
// from the same torrent, then quality markers and seeders.
func Rank(rels []Release, quality string, maxSize int64, season int) []Release {
	return RankWith(rels, quality, RankOptions{MaxSize: maxSize, Season: season})
}

// RankWith is Rank with the owner's size floor, indexer order and preferred
// words: posts from a higher indexer, then releases with preferred words, go
// ahead of others in the same language and pack standing.
func RankWith(rels []Release, quality string, o RankOptions) []Release {
	list, _ := explain(rels, quality, o)
	return releasesOf(list)
}

// scored is a release with what it's ordered by.
type scored struct {
	r       Release
	foreign int
	pack    bool
	prefer  int
	indexer int
	score   int
}

// rejected is a release of the right quality that a filter turned down.
type rejected struct {
	r      Release
	reason string
}

func releasesOf(list []scored) []Release {
	out := make([]Release, len(list))
	for i, s := range list {
		out[i] = s.r
	}
	return out
}

func gb(n int64) string { return strconv.FormatFloat(float64(n)/(1<<30), 'f', -1, 64) + " GB" }

// explain is RankWith that also says what it turned down and why. Releases
// of other qualities are neither.
func explain(rels []Release, quality string, o RankOptions) (list []scored, out []rejected) {
	maxSize, season := o.MaxSize, o.Season
	for _, r := range rels {
		if releaseQuality(r.Text) != quality {
			continue
		}
		drop := func(reason string) { out = append(out, rejected{r, reason}) }
		if isJunk(r.Name) || isJunk(r.FileName) {
			drop("a camera copy, screener, sample or trailer")
			continue
		}
		if unplayableRE.MatchString(r.Name) || unplayableRE.MatchString(r.FileName) {
			drop("a format players can't play")
			continue
		}
		pack := isPack(r.Name, season)
		// Packs report the whole torrent's size; their file is checked once picked.
		whole := pack || multiSeasonRE.MatchString(r.Name)
		if maxSize > 0 && r.Size > maxSize && !whole {
			drop("over the " + gb(maxSize) + " size limit")
			continue
		}
		if o.MinSize > 0 && r.Size > 0 && r.Size < o.MinSize && !whole {
			drop("under the " + gb(o.MinSize) + " minimum size")
			continue
		}
		t := strings.ToLower(r.Text)
		score := min(max(r.Seeders, 0), 500) * 4
		for _, b := range []struct {
			tag string
			pts int
		}{{"remux", 400}, {"bluray", 250}, {"blu-ray", 250}, {"web-dl", 300}, {"webrip", 150}, {"x265", 100}, {"hevc", 100},
			{"dolby vision", 300}, {" dv ", 300}, {"hdr10", 200}, {"hdr", 150}, {"atmos", 150}} {
			if strings.Contains(t, b.tag) {
				score += b.pts
			}
		}
		if quality != "2160p" && (strings.Contains(t, "hdr") || strings.Contains(t, "dolby vision")) {
			score -= 300 // HDR at 1080p is rarer to play back well
		}
		prefer := 0
		if o.Prefer != nil {
			prefer = max(o.Prefer(r.Name), o.Prefer(r.FileName), o.Prefer(r.Text))
		}
		indexer := 0
		if o.Indexer != nil && r.Indexer != "" {
			indexer = o.Indexer(r.Indexer)
		}
		list = append(list, scored{r, foreignPenalty(r.Text), pack, prefer, indexer, score})
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if a.foreign != b.foreign {
			return a.foreign < b.foreign
		}
		if a.pack != b.pack {
			return a.pack
		}
		if a.indexer != b.indexer {
			return a.indexer < b.indexer
		}
		if a.prefer != b.prefer {
			return a.prefer > b.prefer
		}
		return a.score > b.score
	})
	return list, out
}

// PickFile finds the video for a movie (season 0) or one episode in a
// provider's file list, using the addon's file name when it gave one.
func PickFile(files []RemoteFile, fileName string, season, episode int) (RemoteFile, bool) {
	if fileName != "" {
		want := strings.ToLower(path.Base(fileName))
		for _, f := range files {
			if strings.ToLower(path.Base(f.Name)) == want && isVideoName(f.Name) {
				return f, true
			}
		}
	}
	var best RemoteFile
	found := false
	for _, f := range files {
		if !isVideoName(f.Name) || isJunk(path.Base(f.Name)) {
			continue
		}
		if season > 0 {
			s, e, ok := episodeIn(f.Name, season)
			if !ok || s != season || e != episode {
				continue
			}
		}
		if !found || f.Size > best.Size {
			best, found = f, true
		}
	}
	return best, found
}

// pickPostFile is PickFile for a Usenet post. Posts often hide their file
// names, so a post named for the episode wanted plays its largest video
// whose name doesn't say it's some other episode.
func pickPostFile(files []RemoteFile, release string, season, episode int) (RemoteFile, bool) {
	if f, ok := PickFile(files, "", season, episode); ok || season <= 0 {
		return f, ok
	}
	if s, e, ok := EpisodeOf(release); !ok || s != season || e != episode {
		return RemoteFile{}, false
	}
	var untagged []RemoteFile
	for _, f := range files {
		if _, _, ok := episodeIn(f.Name, season); !ok {
			untagged = append(untagged, f)
		}
	}
	return PickFile(untagged, "", 0, 0)
}

// EpisodeFiles maps each episode of a season found in a pack to its file.
func EpisodeFiles(files []RemoteFile, season int) map[int]RemoteFile {
	out := map[int]RemoteFile{}
	for _, f := range files {
		if !isVideoName(f.Name) {
			continue
		}
		if s, e, ok := episodeIn(f.Name, season); ok && s == season {
			if old, dup := out[e]; !dup || f.Size > old.Size {
				out[e] = f
			}
		}
	}
	return out
}

var nonAlnumRE = regexp.MustCompile(`[^a-z0-9]+`)

// sameRelease normalizes a release name, so one release found both on
// Usenet and as a torrent is offered once.
func sameRelease(name string) string {
	if n := nonAlnumRE.ReplaceAllString(strings.ToLower(name), ""); n != "" {
		return "name:" + n
	}
	return ""
}

// ReleaseTag describes where a stream comes from for version pickers:
// "Usenet · Remux", "Torrent · WEB-DL".
func ReleaseTag(kind, name string) string {
	tag := "Torrent"
	if kind == "usenet" {
		tag = "Usenet"
	}
	t := strings.ToLower(name)
	for _, s := range []struct{ marker, label string }{{"remux", "Remux"}, {"bluray", "BluRay"}, {"blu-ray", "BluRay"},
		{"web-dl", "WEB-DL"}, {"webdl", "WEB-DL"}, {"webrip", "WEBRip"}, {"hdtv", "HDTV"}} {
		if strings.Contains(t, s.marker) {
			return tag + " · " + s.label
		}
	}
	return tag
}
