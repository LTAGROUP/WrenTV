package streaming

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/LTAGROUP/wrentv/internal/breaker"
	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/safe"
	"github.com/LTAGROUP/wrentv/internal/usenet"
)

// usenetProvider names streams that play from the news servers.
const usenetProvider = "usenet"

// postTime is how long a lookup spends on Usenet posts before only
// torrents are tried.
const postTime = 40 * time.Second

// usenetState is the shared news server pool, rebuilt when servers change.
type usenetState struct {
	mu   sync.Mutex
	key  string
	pool *usenet.Pool
	// cache outlives pools, so changing servers keeps what's been read.
	cache    *usenet.Cache
	cacheKey string
	// nzbs keeps parsed NZBs of recent plays; fetching are those on the
	// way, so a post read while its NZB is fetched ahead waits for it.
	nzbs     map[string]*usenet.NZB
	fetching map[string]chan struct{}
	// packs are season searches for packs, by indexer and season, shared
	// by that season's episode lookups.
	packs map[string]*packSearch
}

// packSearch is one indexer's search of a season for packs.
type packSearch struct {
	done chan struct{}
	res  []usenet.Result
	at   time.Time
}

// packsFor is how long a season search for packs is reused: a season's
// episodes are looked up one after another, and each would ask again.
const packsFor = time.Hour

// packWait is how long an episode lookup waits for its season's packs
// once its own search is in, so a slow season search doesn't hold it up
// (what it finds is kept for the next episode).
const packWait = 2 * time.Second

// deadFor is how long a stream that failed a play stays skipped.
const deadFor = 7 * 24 * time.Hour

// missingFor is how long a post with articles gone stays skipped.
// Takedowns don't come back.
const missingFor = 3 * 24 * time.Hour

// newsPaused reports whether a news server that may have what the others
// lack is paused.
func (s *Service) newsPaused() bool {
	return slices.ContainsFunc(s.cfg().NewsServers, func(n config.NewsServerConfig) bool {
		return n.Enabled && n.Host != "" && s.health.isPaused(SourceID(KindUsenet, n.Host))
	})
}

// dropPost forgets a stored post that can't play and looks for another.
func (s *Service) dropPost(st *db.Stream, why error, by string) {
	slog.Warn("usenet post dropped", "stream", st.ID, "release", st.Release, "err", why)
	s.drop(st, BadCorrupt, "broke while it was read", by)
}

// Reject forgets a stored stream whose file isn't the title, such as a
// trailer or another film, and looks for another.
func (s *Service) Reject(streamID, why string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	st, err := s.DB.GetStream(ctx, streamID)
	if err != nil {
		return
	}
	slog.Warn("stream rejected", "stream", st.ID, "release", st.Release, "why", why)
	s.drop(st, BadWrongTitle, why, "")
}

// drop deletes a stored stream, skips its release for a while and looks
// for another.
func (s *Service) drop(st *db.Stream, class, why, by string) {
	s.markBad(st, class, why)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s.remove(ctx, st, by)
	if it, err := s.DB.GetItem(ctx, st.ItemID); err == nil {
		s.topUp(it)
	}
}

func (s *Service) newsPool() *usenet.Pool {
	var servers []usenet.Server
	var key, accounts strings.Builder
	for _, ns := range s.cfg().NewsServers {
		if !ns.Enabled || ns.Host == "" {
			continue
		}
		account := fmt.Sprintf("%s|%d|%v|%s|%s|%d|%v;", ns.Host, ns.Port, ns.TLS, ns.Username, ns.Password, ns.Connections, ns.Backup)
		accounts.WriteString(account)
		if s.health.isPaused(SourceID(KindUsenet, ns.Host)) {
			continue
		}
		servers = append(servers, usenet.Server{Host: ns.Host, Port: ns.Port, TLS: ns.TLS, User: ns.Username, Pass: ns.Password,
			MaxConns: max(ns.Connections, 1), Backup: ns.Backup})
		key.WriteString(account)
	}
	memMB, diskGB := s.cfg().UsenetCacheMB, s.cfg().UsenetDiskCacheGB
	if memMB <= 0 {
		memMB = 256
	}
	// What was missing from other accounts may be on these.
	s.bad.useServers(digest("", accounts.String()))
	u := &s.usenet
	u.mu.Lock()
	defer u.mu.Unlock()
	if ck := fmt.Sprintf("%d|%g", memMB, diskGB); u.cache == nil || u.cacheKey != ck {
		u.cache = usenet.NewCache(int64(memMB)<<20, filepath.Join(s.Cfg.DataDir, "cache", "articles"), int64(diskGB*(1<<30)))
		u.cacheKey, u.key = ck, "" // the pool picks up the new cache
		u.cache.Room = s.hasRoom
	}
	if u.pool == nil || u.key != key.String() {
		if u.pool != nil {
			u.pool.Close()
		}
		u.key, u.pool = key.String(), usenet.NewPool(servers).WithCache(u.cache)
		u.pool.OnFetch = s.fetched
		u.pool.OnDial = s.newsDialed
	}
	return u.pool
}

func (s *Service) indexers() []usenet.Indexer {
	var out []usenet.Indexer
	for _, ix := range s.cfg().Indexers {
		if ix.Enabled && ix.URL != "" && ix.APIKey != "" {
			out = append(out, usenet.Indexer{Name: ix.Name, URL: ix.URL, APIKey: ix.APIKey})
		}
	}
	return out
}

// usenetOn reports whether posts can be searched and played.
func (s *Service) usenetOn() bool {
	return s.usenetOff() == ""
}

// usenetOff says why Usenet isn't used, or "" when it is.
func (s *Service) usenetOff() string {
	c := s.cfg()
	if len(c.Indexers) == 0 && len(c.NewsServers) == 0 {
		return "not set up"
	}
	if len(s.indexers()) == 0 {
		for _, ix := range c.Indexers {
			if ix.Enabled && ix.APIKey == "" {
				return fmt.Sprintf("indexer %s has no API key", ix.Name)
			}
		}
		return "no indexer is turned on"
	}
	// Building the pool also forgets what other servers were missing, before
	// anything is ruled out for it.
	s.newsPool()
	// Paused servers still count as set up: pausing one mustn't hide the
	// streaming libraries.
	if !slices.ContainsFunc(c.NewsServers, func(n config.NewsServerConfig) bool { return n.Enabled && n.Host != "" }) {
		return "no news server is turned on"
	}
	return ""
}

// searchIndexers asks every indexer for posts of a title.
func (s *Service) searchIndexers(ctx context.Context, q usenet.Query) []Release {
	var out []Release
	for _, a := range s.gather(ctx, queryKey(q), s.usable(ctx, s.indexerJobs(q))) {
		out = append(out, a.rels...)
	}
	return out
}

func queryKey(q usenet.Query) string {
	return fmt.Sprint(q.IMDB, "|", q.Title, "|", q.Year, "|", q.Season, "|", q.Episode, "|", q.Wide)
}

// searchOneIndexer asks one indexer for a title's posts and packs.
func (s *Service) searchOneIndexer(ctx context.Context, ix usenet.Indexer, q usenet.Query) ([]Release, error) {
	// An episode search finds only that episode's posts, so the season is
	// searched as well for packs of it.
	var ps *packSearch
	if q.Season > 0 && q.Episode > 0 {
		ps = s.seasonPacks(ix, q)
	}
	began := time.Now()
	res, err := searchIndexer(ctx, ix, q)
	s.report(ctx, SourceID(KindIndexer, ix.Name), ix.Name, indexerFailure(err), began)
	var packs []usenet.Result
	if ps != nil {
		select {
		case <-ps.done:
			packs = ps.res
		case <-time.After(packWait):
			slog.Info("season pack search still going", "indexer", ix.Name, "title", q.Title, "season", q.Season)
		case <-ctx.Done():
		}
	}
	have := map[string]bool{}
	for _, r := range res {
		have[r.NZB] = true
	}
	for _, r := range packs {
		if !have[r.NZB] {
			have[r.NZB] = true
			res = append(res, r)
		}
	}
	var rels []Release
	for _, r := range res {
		rels = append(rels, Release{Name: r.Title, Text: r.Title, NZB: r.NZB, Indexer: ix.Name, Usenet: true,
			FileIdx: -1, Size: r.Size, Seeders: r.Grabs, Addon: ix.Name, Posted: r.PubDate})
	}
	return rels, err
}

// seasonPacks returns the search of a season for packs on one indexer,
// starting it unless one is under way or recent.
func (s *Service) seasonPacks(ix usenet.Indexer, q usenet.Query) *packSearch {
	key := fmt.Sprint(ix.URL, "|", q.IMDB, "|", q.Title, "|", q.Season)
	u := &s.usenet
	u.mu.Lock()
	defer u.mu.Unlock()
	if ps := u.packs[key]; ps != nil && time.Since(ps.at) < packsFor {
		return ps
	}
	if u.packs == nil {
		u.packs = map[string]*packSearch{}
	}
	for k, ps := range u.packs {
		if time.Since(ps.at) >= packsFor {
			delete(u.packs, k)
		}
	}
	ps := &packSearch{done: make(chan struct{}), at: time.Now()}
	u.packs[key] = ps
	safe.Go("season pack search", func() {
		defer close(ps.done)
		// Not the lookup's context: a lookup that ends early shouldn't
		// leave the season's other episodes a cancelled search.
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		sq := q
		sq.Episode = 0
		res, err := searchIndexer(ctx, ix, sq)
		if err != nil {
			u.mu.Lock()
			if u.packs[key] == ps {
				delete(u.packs, key) // try again next lookup
			}
			u.mu.Unlock()
		}
		for _, r := range res {
			if isPack(r.Title, q.Season) {
				ps.res = append(ps.res, r)
			}
		}
		slog.Info("indexer search for season packs", "indexer", ix.Name, "title", q.Title, "season", q.Season, "packs", len(ps.res))
	})
	return ps
}

// searchIndexer asks one indexer for a title's posts.
func searchIndexer(ctx context.Context, ix usenet.Indexer, q usenet.Query) ([]usenet.Result, error) {
	if q.Wide {
		return searchWide(ctx, ix, q)
	}
	t := time.Now()
	res, err := ix.Search(ctx, q)
	if err != nil {
		slog.Warn("indexer search failed", "indexer", ix.Name, "err", err)
	} else {
		slog.Info("indexer search", "indexer", ix.Name, "title", q.Title, "episode", q.Episode, "posts", len(res), "took", time.Since(t).Round(time.Millisecond))
	}
	if q.IMDB == "" {
		// Found by name alone, so nothing else says a post is this title's.
		res = slices.DeleteFunc(res, func(r usenet.Result) bool { return !namedFor(r.Title, q.Title, q.Year, q.Season) })
	} else {
		res = likelyFor(res, q.Title, q.Season)
	}
	if q.Season <= 0 && q.Episode <= 0 {
		// Every post agreeing on a name doesn't make it this film's: a sequel
		// with none of its own yet gets the last one's.
		f := film{title: q.Title, year: q.Year}
		res = slices.DeleteFunc(res, func(r usenet.Result) bool { _, other := f.names(r.Title); return other })
	}
	// New posts often aren't tagged with an IMDb ID yet, so a search
	// by ID finds few: search by name too, keeping posts named for
	// this title.
	// An indexer that is itself failing isn't asked a second time: its failure
	// is reported while the search still has time to.
	if q.IMDB != "" && len(res) < byNameBelow && indexerFailure(err) == nil && ctx.Err() == nil {
		byName := q
		byName.IMDB = ""
		more, err := ix.Search(ctx, byName)
		have := map[string]bool{}
		for _, r := range res {
			have[r.NZB] = true
		}
		added := 0
		for _, r := range more {
			if !have[r.NZB] && namedFor(r.Title, q.Title, q.Year, q.Season) {
				res = append(res, r)
				added++
			}
		}
		if err != nil {
			slog.Warn("indexer search by name failed", "indexer", ix.Name, "err", err)
		} else {
			slog.Info("indexer search by name", "indexer", ix.Name, "title", q.Title, "posts", len(more), "kept", added)
		}
	}
	return res, err
}

// searchWide looks for a film nothing was found for by its name alone, then
// by its original one, keeping only posts clearly named for it.
func searchWide(ctx context.Context, ix usenet.Indexer, q usenet.Query) ([]usenet.Result, error) {
	names := []string{q.Title}
	if len(titleWords(q.Original)) > 0 && !slices.Equal(titleWords(q.Original), titleWords(q.Title)) {
		names = append(names, q.Original)
	}
	for _, name := range names {
		ask := q
		ask.Title = name
		res, err := ix.Search(ctx, ask)
		if err != nil {
			slog.Warn("wider indexer search failed", "indexer", ix.Name, "err", err)
			return nil, err
		}
		posts := len(res)
		res = slices.DeleteFunc(res, func(r usenet.Result) bool { return !clearlyFor(r.Title, name, q.Year) })
		slog.Info("wider indexer search", "indexer", ix.Name, "title", name, "posts", posts, "kept", len(res))
		if len(res) > 0 {
			return res, nil
		}
	}
	return nil, nil
}

// broadcasterRE is a channel's name put before a special's.
var broadcasterRE = regexp.MustCompile(`^(pbs|bbc|itv)$`)

// releaseWordRE is a word that starts the technical part of a post's name.
var releaseWordRE = regexp.MustCompile(`^(\d{3,4}[pi]|4k|uhd|web|webdl|webrip|hdtv|pdtv|dvd|dvdrip|dvd5|dvd9|ntsc|pal|bluray|bdrip|brrip|remux|xvid|[xh]26[45]|hevc)$`)

// clearlyFor is namedFor for a film found by name alone. A post that gives no
// year at all also counts when the title is long enough to be only this one.
func clearlyFor(name, title string, year int) bool {
	words, want := titleWords(name), titleWords(title)
	if len(words) > 0 && len(want) > 0 && broadcasterRE.MatchString(words[0]) && words[0] != want[0] {
		words = words[1:]
	}
	if namedFor(strings.Join(words, " "), title, year, 0) {
		return true
	}
	if len(want) < 3 || len(words) <= len(want) || !hasWords(words, want) {
		return false
	}
	rest := words[len(want):]
	return releaseWordRE.MatchString(rest[0]) && !slices.ContainsFunc(rest, yearWordRE.MatchString)
}

// likelyFor drops posts an indexer returned that are named for another
// title. Some indexers ignore the IMDb ID of a TV search and answer with
// every show's S01E01, so a post is kept when its name starts with the
// title's words, or, when none does, when most of the posts agree on another
// name (the show is posted under a different one, as "Law.and.Order.SVU"). Names with no
// season or year, as obfuscated ones, are kept when the rest look right.
func likelyFor(res []usenet.Result, title string, season int) []usenet.Result {
	want := titleWords(title)
	if len(want) == 0 || len(res) == 0 {
		return res
	}
	named := make([]string, len(res)) // the name each was posted under; "" when unknown
	match := make([]bool, len(res))
	counts := map[string]int{}
	tagged := 0
	for i, r := range res {
		words := titleWords(r.Title)
		match[i] = hasWords(words, want)
		if n, ok := postedAs(words, season); ok {
			named[i] = n
			counts[n]++
			tagged++
		}
	}
	// Another name counts only when none of the posts uses the title's.
	anyMatch := false
	for i := range res {
		anyMatch = anyMatch || named[i] != "" && match[i]
	}
	keptTagged := 0
	keep := make([]bool, len(res))
	for i := range res {
		if named[i] == "" {
			continue
		}
		n := counts[named[i]]
		keep[i] = match[i] || !anyMatch && n >= 2 && n*2 > tagged
		if keep[i] {
			keptTagged++
		}
	}
	trusted := keptTagged*2 >= tagged
	var out []usenet.Result
	for i, r := range res {
		if keep[i] || named[i] == "" && (match[i] || trusted) {
			out = append(out, r)
		}
	}
	if dropped := len(res) - len(out); dropped > 0 {
		slog.Info("indexer posts for other titles dropped", "title", title, "dropped", dropped, "kept", len(out))
	}
	return out
}

// hasWords reports whether words starts with want.
func hasWords(words, want []string) bool {
	if len(words) < len(want) {
		return false
	}
	for i, w := range want {
		if words[i] != w {
			return false
		}
	}
	return true
}

// postedAs is the title a post name gives, its words before the season (or
// for a film the year); ok is false when it has neither.
func postedAs(words []string, season int) (string, bool) {
	for i := 1; i < len(words); i++ {
		if season > 0 && seasonWordRE.MatchString(words[i]) || season <= 0 && yearWordRE.MatchString(words[i]) {
			return strings.Join(words[:i], " "), true
		}
	}
	return "", false
}

// byNameBelow is how few posts a search by IMDb ID may find before the
// indexer is searched by name as well.
const byNameBelow = 3

// namedFor reports whether a post's name is for title: its words up to the
// year (for a film, within one of year) or the season and episode (for a
// show) are the title's.
func namedFor(name, title string, year, season int) bool {
	want := titleWords(title)
	words := titleWords(name)
	if len(want) == 0 || len(words) <= len(want) {
		return false
	}
	for i, w := range want {
		if words[i] != w {
			return false
		}
	}
	rest := words[len(want):]
	if season > 0 {
		// An optional year, then S01, S01E02 or 1x02.
		if len(rest) > 1 && yearWordRE.MatchString(rest[0]) {
			rest = rest[1:]
		}
		return seasonWordRE.MatchString(rest[0])
	}
	if !yearWordRE.MatchString(rest[0]) {
		return false
	}
	y, _ := strconv.Atoi(rest[0])
	return year <= 0 || y >= year-1 && y <= year+1
}

var (
	yearWordRE   = regexp.MustCompile(`^(19|20)\d\d$`)
	seasonWordRE = regexp.MustCompile(`^(s\d{1,2}(e\d{1,3})*|\d{1,2}x\d{1,3})$`)
)

// titleWords splits a title or post name into lower-case words, dropping
// punctuation ("Spider-Man: No Way Home" and "Spider.Man.No.Way.Home" match)
// and spelling "&" as "and".
func titleWords(s string) []string {
	s = strings.ToLower(strings.ReplaceAll(s, "&", " and "))
	s = strings.NewReplacer("'", "", "\u2019", "").Replace(s)
	return strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// usenetQuery is what indexers are asked for an item.
func (s *Service) usenetQuery(ctx context.Context, it *db.Item, imdb string, season, episode int) usenet.Query {
	q := usenet.Query{IMDB: imdb, Title: it.Title, Year: it.Year, Season: season, Episode: episode, Original: it.OriginalTitle}
	if it.Kind == "episode" {
		if show, err := s.DB.GetItem(ctx, it.ShowID); err == nil {
			q.Title, q.Year = show.Title, show.Year
		}
	}
	return q
}

// nzbPath is where a post's NZB is kept, so plays don't fetch it again.
func (s *Service) nzbPath(link string) string {
	h := sha1.Sum([]byte(link))
	return filepath.Join(s.Cfg.DataDir, "cache", "nzb", hex.EncodeToString(h[:])+".nzb")
}

// nzb returns a post's NZB: from memory, the disk, or the indexer.
func (s *Service) nzb(ctx context.Context, link string) (*usenet.NZB, error) {
	u := &s.usenet
	u.mu.Lock()
	for {
		if n := u.nzbs[link]; n != nil {
			u.mu.Unlock()
			return n, nil
		}
		ch := u.fetching[link]
		if ch == nil {
			break
		}
		u.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		u.mu.Lock()
		if u.nzbs[link] == nil {
			break // that fetch failed: try it here
		}
	}
	if u.fetching == nil {
		u.fetching = map[string]chan struct{}{}
	}
	ch := make(chan struct{})
	u.fetching[link] = ch
	u.mu.Unlock()
	defer func() {
		u.mu.Lock()
		delete(u.fetching, link)
		u.mu.Unlock()
		close(ch)
	}()
	path := s.nzbPath(link)
	data, err := os.ReadFile(path)
	if err == nil {
		now := time.Now() // pruning drops the longest unused first
		_ = os.Chtimes(path, now, now)
	} else {
		var ix *usenet.Indexer
		for _, x := range s.indexers() {
			if x.Owns(link) {
				ix = &x
				break
			}
		}
		if ix == nil {
			return nil, errors.New("the indexer this post came from isn't set up any more")
		}
		id := SourceID(KindIndexer, ix.Name)
		if s.health.isPaused(id) {
			return nil, fmt.Errorf("%s is paused: %w", ix.Name, errSourceDown)
		}
		if !s.health.breaker(id, ix.Name).Allow() && !userWaiting(ctx) {
			return nil, fmt.Errorf("%s: %w", ix.Name, errSourceDown)
		}
		began := time.Now()
		data, err = ix.FetchNZB(ctx, link)
		s.report(ctx, id, ix.Name, indexerFailure(err), began)
		if err != nil {
			return nil, err
		}
		s.keepNZB(path, data)
	}
	n, err := usenet.ParseNZB(data)
	if err != nil {
		_ = os.Remove(path)
		return nil, err
	}
	u.mu.Lock()
	if u.nzbs == nil || len(u.nzbs) > 64 {
		u.nzbs = map[string]*usenet.NZB{}
	}
	u.nzbs[link] = n
	u.mu.Unlock()
	return n, nil
}

// prefetchNZBs fetches posts' NZBs ahead of their being read, so the
// indexer's wait overlaps the reading of the posts before them.
func (s *Service) prefetchNZBs(ctx context.Context, posts []Release, season, episode int) {
	slots := make(chan struct{}, nzbFetches)
	for _, r := range posts {
		if r.NZB == "" || s.wasMissing(r, season, episode) || s.isDead(r) {
			continue
		}
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			return
		}
		link := r.NZB
		safe.Go("nzb prefetch", func() {
			defer func() { <-slots }()
			fctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			if _, err := s.nzb(fctx, link); err != nil {
				slog.Debug("nzb prefetch", "err", err)
			}
		})
	}
}

// addPost reads a post's files, picks the video and checks its articles
// are still on the news servers. tried is false when Usenet isn't set up.
func (s *Service) addPost(ctx context.Context, r Release, season, episode int, maxSize int64, want film) (*pick, bool) {
	pool := s.newsPool()
	if pool.Empty() {
		return nil, false
	}
	if ctx.Value(urgentKey{}) == nil {
		ctx = usenet.Background(ctx)
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	t := time.Now()
	var nzbTook time.Duration // fetching the NZB, part of took
	fail := func(step string, err error) (*pick, bool) {
		slog.Info("usenet post skipped", "release", r.Name, "step", step, "err", err, "took", time.Since(t).Round(time.Millisecond), "nzb", nzbTook.Round(time.Millisecond))
		return nil, true
	}
	if s.isDead(r) {
		return fail("check", errors.New("on the blocked list"))
	}
	nzb, err := s.nzb(ctx, r.NZB)
	nzbTook = time.Since(t)
	if err != nil {
		return fail("nzb", err)
	}
	// A season pack's other episodes are read too, so they can be stored
	// from it (see fillSeason).
	var keep func(string) bool
	pack := season > 0 && isPack(r.Name, season)
	if season > 0 {
		keep = func(name string) bool {
			s, e, ok := episodeIn(name, season)
			return !ok || (s == season && (e == episode || pack))
		}
	}
	// missing remembers a post found with articles gone, but not one a
	// server error or timeout stopped. A season pack's whole-post checks
	// rule it out for the season; a gap in one episode's file, for that
	// episode only.
	missing := func(step string, err error, whole bool) (*pick, bool) {
		if err == nil || errors.Is(err, usenet.ErrMissing) {
			ep := episode
			if pack && whole {
				ep = 0
			}
			s.markMissing(r, season, ep)
		}
		if err == nil {
			err = errors.New("articles missing from the news server")
		}
		return fail(step, err)
	}
	if ok, err := usenet.Alive(ctx, pool, nzb, keep, 24); !ok {
		return missing("check", err, true)
	}
	vids, err := usenet.Inspect(ctx, pool, nzb, keep)
	if err != nil {
		if ctx.Err() == nil && errors.Is(err, usenet.ErrMissing) {
			return missing("inspect", err, true)
		}
		return fail("inspect", err)
	}
	files := make([]RemoteFile, len(vids))
	layouts := map[string]*usenet.Layout{}
	for i, v := range vids {
		files[i] = RemoteFile{ID: v.Name, Name: v.Name, Size: v.Size}
		layouts[v.Name] = v.Layout
	}
	file, ok := pickPostFile(want.only(files), r.Name, season, episode)
	if !ok {
		return fail("pick", errors.New("no video for this title"))
	}
	if maxSize > 0 && file.Size > maxSize {
		return fail("pick", fmt.Errorf("%s is over the size limit", file.Name))
	}
	// A few articles from the middle are read, not just asked about.
	readable := make(chan bool, 1)
	safe.Go("usenet read check", func() {
		ok := true
		defer func() { readable <- ok }()
		var err error
		if ok, err = usenet.NewFile(pool, nzb, layouts[file.Name]).Readable(ctx, 3); err != nil {
			slog.Debug("usenet read check", "release", r.Name, "err", err)
		}
	})
	if ok, err := usenet.Available(ctx, pool, nzb, layouts[file.Name], 48); !ok {
		return missing("check", err, false)
	}
	if !<-readable {
		return missing("read", nil, false)
	}
	slog.Info("usenet post found", "release", r.Name, "file", file.Name, "size", file.Size, "took", time.Since(t).Round(time.Millisecond), "nzb", nzbTook.Round(time.Millisecond))
	return &pick{rel: r, tor: &Torrent{Files: files}, file: file, layouts: layouts}, true
}

// openPost opens a stored Usenet stream for reading.
func (s *Service) openPost(ctx context.Context, st *db.Stream) (*usenet.File, error) {
	var lay usenet.Layout
	if err := json.Unmarshal([]byte(st.ProviderRef), &lay); err != nil || len(lay.Pieces) == 0 {
		return nil, ErrUnavailable
	}
	pool := s.newsPool()
	if pool.Empty() {
		return nil, ErrDisabled
	}
	nzb, err := s.nzb(ctx, st.NZB)
	if err != nil {
		return nil, err
	}
	// Layouts saved before RAR sets with hidden names were read right
	// leave out most of the archive.
	if lay.Skips(nzb) {
		return nil, ErrUnavailable
	}
	return usenet.NewFile(pool, nzb, &lay), nil
}

// usenetSource plays a stored Usenet stream through the server.
type usenetSource struct {
	svc     *Service
	st      *db.Stream
	dropped atomic.Bool
	f       *usenet.File
	token   string
	name    string
	t       throttle
	release func()
	once    sync.Once
	ahead   readAheadState
}

func (s *usenetSource) Input() string {
	return fmt.Sprintf("http://127.0.0.1:%d/internal/stream/%s", s.svc.HTTPPort, s.token)
}

// BackgroundInput is Input for work that mustn't slow playback, such as
// seek thumbnails: it gets fewer connections and reads little ahead.
func (s *usenetSource) BackgroundInput() string { return s.Input() + "?bg=1" }

func (s *usenetSource) Size() int64           { return s.f.Size() }
func (s *usenetSource) ReaderAt() io.ReaderAt { return s.f }

func (s *usenetSource) Close() error {
	s.once.Do(func() {
		s.svc.closed(s.st.ID, s.token)
		s.ahead.close()
		if s.release != nil {
			s.release()
		}
	})
	return nil
}

// ReadAhead fetches the first n bytes into the article cache, so the
// player's first segments are read from memory.
func (s *usenetSource) ReadAhead(ctx context.Context, n int64) error {
	_, err := s.f.WriteRange(ctx, io.Discard, 0, min(n, s.f.Size()))
	return err
}

func (s *usenetSource) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	size := s.f.Size()
	start, end, ok := parseRange(r.Header.Get("Range"), size)
	if !ok {
		w.Header().Set("Content-Range", "bytes */"+strconv.FormatInt(size, 10))
		http.Error(w, "bad range", http.StatusRequestedRangeNotSatisfiable)
		return
	}
	w.Header().Set("Content-Type", contentType(s.name))
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Content-Length", strconv.FormatInt(end-start+1, 10))
	status := http.StatusOK
	if r.Header.Get("Range") != "" {
		status = http.StatusPartialContent
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, size))
	}
	w.WriteHeader(status)
	if r.Method == http.MethodHead {
		return
	}
	ctx := r.Context()
	if r.URL.Query().Get("bg") != "" {
		ctx = context.WithValue(usenet.Background(ctx), bgRead{}, true)
	}
	t0 := time.Now()
	fw := &firstWrite{w: &throttledWriter{ctx: ctx, w: w, t: s.t}}
	// A download of the same stream may be ahead of the player.
	if dl := s.svc.downloading(s.st.ID); dl != nil {
		n, err := dl.copyTo(ctx, w, start, end-start+1)
		if start += n; err != nil || start > end {
			return
		}
	}
	n, err := s.f.WriteRange(ctx, fw, start, end-start+1)
	if err != nil && r.Context().Err() == nil {
		slog.Warn("usenet stream failed", "file", s.name, "offset", start, "err", err)
		// More holes than can be filled: the next play gets another post.
		if errors.Is(err, usenet.ErrMissing) && !s.svc.newsPaused() && s.dropped.CompareAndSwap(false, true) {
			safe.Go("usenet drop", func() { s.svc.dropPost(s.st, err, s.token) })
		}
	}
	if ctx.Value(bgRead{}) == nil {
		s.ahead.read(start, n)
	}
	slog.Debug("usenet read", "offset", start, "bytes", n, "first", fw.at.Sub(t0).Round(time.Millisecond), "took", time.Since(t0).Round(time.Millisecond))
}

type bgRead struct{}

// firstWrite notes when the first bytes went out, for the debug log.
type firstWrite struct {
	w  io.Writer
	at time.Time
}

func (f *firstWrite) Write(p []byte) (int, error) {
	if f.at.IsZero() {
		f.at = time.Now()
	}
	return f.w.Write(p)
}

// parseRange reads a single "bytes=a-b" range; no header means everything.
func parseRange(h string, size int64) (start, end int64, ok bool) {
	if h == "" {
		return 0, size - 1, size > 0
	}
	spec, found := strings.CutPrefix(h, "bytes=")
	if !found || strings.Contains(spec, ",") {
		return 0, 0, false
	}
	a, b, _ := strings.Cut(spec, "-")
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	switch {
	case a == "":
		n, err := strconv.ParseInt(b, 10, 64)
		if err != nil || n <= 0 {
			return 0, 0, false
		}
		start, end = max(size-n, 0), size-1
	default:
		var err error
		if start, err = strconv.ParseInt(a, 10, 64); err != nil {
			return 0, 0, false
		}
		end = size - 1
		if b != "" {
			if end, err = strconv.ParseInt(b, 10, 64); err != nil {
				return 0, 0, false
			}
			end = min(end, size-1)
		}
	}
	return start, end, start >= 0 && start <= end && start < size
}

type throttledWriter struct {
	ctx context.Context
	w   io.Writer
	t   throttle
}

func (tw *throttledWriter) Write(p []byte) (int, error) {
	if err := tw.t.wait(tw.ctx, len(p)); err != nil {
		return 0, err
	}
	return tw.w.Write(p)
}

// usenetPlay opens a Usenet stream for playback. Posts that lost articles
// since they were found are dropped, and the play falls back to another.
func (s *Service) usenetPlay(ctx context.Context, st *db.Stream, release func()) (*usenetSource, error) {
	f, err := s.openPost(ctx, st)
	if err == nil {
		// A few missing articles play as a glitch; past that reads fail
		// with ErrMissing and the post is dropped.
		f.Fill = true
		// The first bytes and a spread of the rest, side by side: a post
		// with holes is caught here instead of partway through the movie.
		cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		alive := make(chan error, 1)
		safe.Go("usenet check", func() {
			err := errors.New("checking the post crashed")
			defer func() { alive <- err }()
			var ok bool
			ok, err = f.Available(cctx, 24)
			if err == nil && !ok {
				err = usenet.ErrMissing
			}
		})
		_, err = f.ReadAtContext(cctx, make([]byte, 1), 0)
		if aerr := <-alive; err == nil && errors.Is(aerr, usenet.ErrMissing) {
			err = aerr
		}
		cancel()
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		slog.Warn("usenet stream failed", "stream", st.ID, "file", st.FileName, "err", err)
		if errors.Is(err, ErrUnavailable) || errors.Is(err, usenet.ErrMissing) && !s.newsPaused() {
			s.dropPost(st, err, "")
			return nil, ErrUnavailable
		}
		return nil, err
	}
	global, _ := s.limiters()
	src := &usenetSource{svc: s, st: st, f: f, token: randToken(), name: st.FileName, release: release,
		t: throttle{global, newLimiter(s.cfg().Limits.PerStreamMbps)}}
	s.mu.Lock()
	s.sources[src.token] = src
	s.mu.Unlock()
	return src, nil
}

// CheckUsenet logs in to news servers and tries each indexer, for the
// settings page (before they're saved).
func CheckUsenet(ctx context.Context, servers []config.NewsServerConfig, indexers []config.IndexerConfig) error {
	var ss []usenet.Server
	for _, ns := range servers {
		if ns.Enabled && ns.Host != "" {
			ss = append(ss, usenet.Server{Host: ns.Host, Port: ns.Port, TLS: ns.TLS, User: ns.Username, Pass: ns.Password, MaxConns: 1})
		}
	}
	if len(ss) == 0 {
		return errors.New("add a news server, such as TorBox's")
	}
	pool := usenet.NewPool(ss)
	defer pool.Close()
	if err := pool.Check(ctx); err != nil {
		return err
	}
	n := 0
	for _, ix := range indexers {
		if !ix.Enabled || ix.URL == "" {
			continue
		}
		n++
		if ix.APIKey == "" {
			return fmt.Errorf("%s: enter its API key", ix.Name)
		}
		if err := (usenet.Indexer{Name: ix.Name, URL: ix.URL, APIKey: ix.APIKey}).Check(ctx); err != nil {
			return err
		}
	}
	if n == 0 {
		return errors.New("add a Newznab indexer")
	}
	return nil
}

// newsTally adds up what each news server sends, for stats, and writes it
// out about once a minute rather than on every article.
type newsTally struct {
	mu      sync.Mutex
	db      *db.DB
	pending map[[2]string]*[2]int64 // day, server → articles, bytes
	flushed time.Time
	writing bool
}

// fetched counts an article a news server sent.
func (s *Service) fetched(server string, n int, background bool) {
	s.newsUsage.add(server, n)
	id, purpose := SourceID(KindUsenet, server), PurposePlay
	if background {
		purpose = PurposeBackground
	}
	s.health.count(id, purpose, 1, 0, 0, int64(n))
	s.health.breaker(id, server).Success()
}

// newsDialed records how a login to a news server went. The pool itself
// decides when to try again; this is what the owner is shown.
func (s *Service) newsDialed(server string, err error) {
	id := SourceID(KindUsenet, server)
	b := s.health.breaker(id, server)
	if err == nil {
		b.Success()
		return
	}
	s.health.count(id, PurposeBackground, 0, 1, 0, 0)
	b.Fail(breaker.Failure{Message: err.Error(), Auth: errors.Is(err, usenet.ErrAuth)})
}

func (t *newsTally) add(server string, n int) {
	if t == nil || t.db == nil {
		return
	}
	day := time.Now().UTC().Format("2006-01-02")
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.pending == nil {
		t.pending, t.flushed = map[[2]string]*[2]int64{}, time.Now()
	}
	k := [2]string{day, server}
	c := t.pending[k]
	if c == nil {
		c = &[2]int64{}
		t.pending[k] = c
	}
	c[0]++
	c[1] += int64(n)
	if !t.writing && time.Since(t.flushed) >= time.Minute {
		batch := t.pending
		t.pending, t.flushed, t.writing = map[[2]string]*[2]int64{}, time.Now(), true
		safe.Go("news server usage", func() { t.write(batch) })
	}
}

func (t *newsTally) write(batch map[[2]string]*[2]int64) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for k, c := range batch {
		if err := t.db.AddNewsUsage(ctx, k[0], k[1], c[0], c[1]); err != nil {
			slog.Warn("news server usage", "err", err)
		}
	}
	t.mu.Lock()
	t.writing = false
	t.mu.Unlock()
}

// Flush writes what news servers sent that isn't saved yet, such as at
// shutdown.
func (t *newsTally) Flush() {
	if t == nil || t.db == nil {
		return
	}
	t.mu.Lock()
	batch := t.pending
	t.pending, t.flushed = map[[2]string]*[2]int64{}, time.Now()
	t.mu.Unlock()
	if len(batch) > 0 {
		t.write(batch)
	}
}
