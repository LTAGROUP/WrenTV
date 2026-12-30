package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/go-chi/chi/v5"

	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/livetv"
	"github.com/LTAGROUP/wrentv/internal/metadata/tmdb"
	"github.com/LTAGROUP/wrentv/internal/redact"
	"github.com/LTAGROUP/wrentv/internal/safe"
)

// ---------- viewers ----------

func (s *Server) handleLiveChannels(w http.ResponseWriter, r *http.Request) {
	uid := principal(r).User.ID
	favs, _ := s.DB.LiveFavorites(r.Context(), uid)
	recents, _ := s.DB.LiveRecents(r.Context(), uid)
	shows, _ := s.DB.LiveShows(r.Context(), uid)
	chs := []livetv.ChannelView{}
	providers := []livetv.Provider{}
	if s.LiveTV.Active() {
		chs = s.LiveTV.Channels()
		providers = s.LiveTV.Providers()
	}
	writeJSON(w, 200, map[string]any{"channels": chs, "providers": providers, "favorites": nonNil(favs), "recents": nonNil(recents), "shows": nonNil(shows)})
}

// handleLiveGuide is every channel's programmes for a few hours, from now
// or from "from" (Unix seconds): the guide pages forward a few hours at a time.
func (s *Server) handleLiveGuide(w http.ResponseWriter, r *http.Request) {
	hours := min(max(queryInt(r, "hours", 6), 1), 36)
	from, _ := strconv.ParseInt(r.URL.Query().Get("from"), 10, 64)
	writeJSON(w, 200, map[string]any{"channels": s.LiveTV.Schedule(from, hours)})
}

// handleLiveSearch finds channels and the programmes coming up on them.
func (s *Server) handleLiveSearch(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, s.LiveTV.Search(r.URL.Query().Get("q"), min(max(queryInt(r, "limit", 40), 1), 200)))
}

// handleLiveOverview is Live TV's home: games on now and coming up, the
// viewer's channels, and what's on by kind, with pictures for programmes.
func (s *Server) handleLiveOverview(w http.ResponseWriter, r *http.Request) {
	shelves := []livetv.Shelf{}
	if s.LiveTV.Active() {
		uid := principal(r).User.ID
		favs, _ := s.DB.LiveFavorites(r.Context(), uid)
		recents, _ := s.DB.LiveRecents(r.Context(), uid)
		shows, _ := s.DB.LiveShows(r.Context(), uid)
		shelves = s.LiveTV.Overview(favs, recents, shows)
		s.liveArt(r.Context(), shelves)
	}
	writeJSON(w, 200, map[string]any{"shelves": shelves})
}

// liveArt gives programmes the guide has no picture for a backdrop from
// TMDB, when one has exactly their title. It waits a moment for TMDB, no
// longer: lookups still running finish into TMDB's cache for next time.
func (s *Server) liveArt(ctx context.Context, shelves []livetv.Shelf) {
	if s.TMDB == nil || !s.TMDB.Enabled() {
		return
	}
	type want struct {
		title string
		movie bool
	}
	need := map[want][]*livetv.Tile{}
	for i := range shelves {
		// News and sport titles name a broadcast, not a show TMDB has.
		if id := shelves[i].ID; id == "news" || id == "live-sports" || id == "upcoming-sports" {
			continue
		}
		for j := range shelves[i].Tiles {
			t := &shelves[i].Tiles[j]
			if t.Art == "" && t.Matchup == nil && t.Program != nil {
				k := want{t.Program.Title, shelves[i].ID == "movies"}
				need[k] = append(need[k], t)
			}
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()
	var mu sync.Mutex
	var wg sync.WaitGroup
	gate := make(chan struct{}, 6)
	for k, tiles := range need {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer safe.Recover("live TV art")
			select {
			case gate <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-gate }()
			if art := s.programArt(ctx, k.title, k.movie); art != "" {
				mu.Lock()
				for _, t := range tiles {
					t.Art = art
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
}

var titleYear = regexp.MustCompile(`\s*\((\d{4})\)$`)

// programArt is the TMDB backdrop of the show or movie titled [title].
func (s *Server) programArt(ctx context.Context, title string, movie bool) string {
	title = strings.TrimSpace(strings.TrimSuffix(title, "24/7"))
	year := 0
	if m := titleYear.FindStringSubmatch(title); m != nil {
		year, _ = strconv.Atoi(m[1])
		title = strings.TrimSpace(title[:len(title)-len(m[0])])
	}
	key := func(s string) string {
		return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ")
	}
	wanted := key(title)
	if wanted == "" {
		return ""
	}
	searches := []func(context.Context, string, int) ([]tmdb.SearchResult, error){s.TMDB.SearchTV, s.TMDB.SearchMovie}
	if movie {
		searches[0], searches[1] = searches[1], searches[0]
	}
	for _, search := range searches {
		results, err := search(ctx, title, year)
		if err != nil {
			return ""
		}
		best := tmdb.SearchResult{}
		for _, r := range results {
			if r.BackdropPath != "" && key(r.DisplayTitle()) == wanted && r.Popularity > best.Popularity {
				best = r
			}
		}
		if best.BackdropPath != "" {
			return "/api/images/w780" + best.BackdropPath
		}
	}
	return ""
}

// handleLiveShow follows ({"title": ..., "on": true}) or unfollows a show.
func (s *Server) handleLiveShow(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Title string `json:"title"`
		On    bool   `json:"on"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil || strings.TrimSpace(req.Title) == "" {
		writeErr(w, 400, "title required")
		return
	}
	if err := s.DB.SetLiveShow(r.Context(), principal(r).User.ID, strings.TrimSpace(req.Title), req.On); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleLiveFavorite stars (PUT) or unstars (DELETE) a channel.
func (s *Server) handleLiveFavorite(w http.ResponseWriter, r *http.Request) {
	if err := s.DB.SetLiveFavorite(r.Context(), principal(r).User.ID, chi.URLParam(r, "id"), r.Method == http.MethodPut); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleLivePlay(w http.ResponseWriter, r *http.Request) {
	if !s.LiveTV.Active() {
		writeErr(w, 404, "live TV is off")
		return
	}
	// Apple's players ask for HLS: they can't read a plain TS stream.
	// A preview is the guide playing the picked channel muted: not watched.
	var req struct {
		HLS     bool `json:"hls"`
		Preview bool `json:"preview"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req)
	p := principal(r)
	if why := s.allowedNow(s.rulesFor(r.Context(), p), s.clientIP(r)); why != "" {
		writeErr(w, http.StatusForbidden, why)
		return
	}
	// A player that retunes after an admin stopped it mustn't just start again.
	if msg, stopped := s.act().refused(principal(r).User.ID, "live:"+chi.URLParam(r, "id")); stopped {
		writeErr(w, http.StatusForbidden, msg)
		return
	}
	sess, err := s.LiveTV.Play(r.Context(), livetv.Viewer{UserID: p.User.ID, Account: p.User.AccountKey(),
		Device: clip(strings.TrimSpace(r.Header.Get("X-WrenTV-Device")), 128), Client: clientName(r) + " " + s.clientIP(r),
		Preview: req.Preview}, chi.URLParam(r, "id"), req.HLS)
	switch {
	case errors.Is(err, livetv.ErrBusy):
		writeErr(w, 429, err.Error())
		return
	case err != nil:
		writeErr(w, 404, err.Error())
		return
	}
	if !req.Preview {
		_ = s.DB.WatchedChannel(r.Context(), principal(r).User.ID, chi.URLParam(r, "id"))
	}
	writeJSON(w, 200, map[string]any{"url": sess.URL(), "type": sess.Type(), "sessionId": sess.ID})
}

// ---------- admins ----------

const maskedPassword = "••••••"

type liveTVView struct {
	Enabled      bool                  `json:"enabled"`
	Active       bool                  `json:"active"`
	Sources      []config.LiveTVSource `json:"sources"`
	HiddenGroups []string              `json:"hiddenGroups"`
	MaxStreams   int                   `json:"maxStreams"`
	Priority     map[string]int        `json:"priority"`
	Status       livetv.Status         `json:"status"`
	Playing      int                   `json:"playing"`

	HiddenChannels []string          `json:"hiddenChannels"`
	TopChannels    []string          `json:"topChannels"`
	GuideMap       map[string]string `json:"guideMap"`
}

func (s *Server) liveTVView() liveTVView {
	c := s.Cfg.Snapshot().LiveTV
	if c.Priority == nil {
		c.Priority = map[string]int{}
	}
	v := liveTVView{Enabled: c.Enabled, Active: s.LiveTV.Active(), Sources: []config.LiveTVSource{}, HiddenGroups: nonNil(c.HiddenGroups),
		MaxStreams: c.MaxStreams, Priority: c.Priority, Status: s.LiveTV.Status(), Playing: s.LiveTV.Playing(),
		HiddenChannels: nonNil(c.HiddenChannels), TopChannels: nonNil(c.TopChannels), GuideMap: nonNilMap(c.GuideMap)}
	for _, src := range c.Sources {
		if src.Password != "" {
			src.Password = maskedPassword
		}
		v.Sources = append(v.Sources, src)
	}
	return v
}

type liveTVPatch struct {
	Enabled      *bool                  `json:"enabled"`
	Sources      *[]config.LiveTVSource `json:"sources"`
	HiddenGroups *[]string              `json:"hiddenGroups"`
	MaxStreams   *int                   `json:"maxStreams"`
	Priority     *map[string]int        `json:"priority"`

	HiddenChannels *[]string          `json:"hiddenChannels"`
	TopChannels    *[]string          `json:"topChannels"`
	GuideMap       *map[string]string `json:"guideMap"`
}

// checkPriority refuses to promise more streams than the provider allows: that
// is what lets a priority viewer always find a connection to take.
func checkPriority(c *config.LiveTVConfig) error {
	sum := 0
	for _, n := range c.Priority {
		if n > c.MaxStreams {
			sum = n // enough to refuse, and can't overflow
			break
		}
		sum += n
	}
	switch {
	case sum == 0 || sum <= c.MaxStreams:
		return nil
	case c.MaxStreams == 0:
		return errors.New("set how many channels can play at once before giving anyone priority")
	}
	return fmt.Errorf("priority streams can't add up to more than the %d channels that can play at once", c.MaxStreams)
}

// applyLiveTV validates and applies a live TV patch. It reports whether the
// playlists need fetching again, and whether only the arrangement changed.
func applyLiveTV(c *config.LiveTVConfig, p *liveTVPatch) (refetch, regroup bool, err error) {
	if p.Enabled != nil && *p.Enabled != c.Enabled {
		c.Enabled = *p.Enabled
		refetch = true
	}
	if p.MaxStreams != nil {
		if *p.MaxStreams < 0 {
			return false, false, errors.New("streams at once can't be negative")
		}
		c.MaxStreams = *p.MaxStreams
	}
	if p.Priority != nil {
		c.Priority = map[string]int{}
		for id, n := range *p.Priority {
			if n < 0 {
				return false, false, errors.New("priority streams can't be negative")
			}
			if n > 0 {
				c.Priority[id] = n
			}
		}
	}
	if p.Priority != nil || p.MaxStreams != nil {
		if err := checkPriority(c); err != nil {
			return false, false, err
		}
	}
	if p.HiddenGroups != nil && !slices.Equal(*p.HiddenGroups, c.HiddenGroups) {
		c.HiddenGroups = *p.HiddenGroups
		regroup = true
	}
	if p.HiddenChannels != nil && !slices.Equal(*p.HiddenChannels, c.HiddenChannels) {
		c.HiddenChannels = *p.HiddenChannels
		regroup = true
	}
	if p.TopChannels != nil && !slices.Equal(*p.TopChannels, c.TopChannels) {
		c.TopChannels = *p.TopChannels
		regroup = true
	}
	if p.GuideMap != nil && !maps.Equal(*p.GuideMap, c.GuideMap) {
		c.GuideMap = *p.GuideMap
		maps.DeleteFunc(c.GuideMap, func(_, guide string) bool { return guide == "" })
		regroup = true
	}
	if p.Sources != nil {
		old := map[string]config.LiveTVSource{}
		for _, src := range c.Sources {
			old[src.ID] = src
		}
		var out []config.LiveTVSource
		for _, src := range *p.Sources {
			src, err := cleanSource(src, old[src.ID])
			if err != nil {
				return false, false, err
			}
			out = append(out, src)
		}
		if !slices.Equal(out, c.Sources) {
			refetch = true
		}
		c.Sources = out
	}
	return refetch, regroup, nil
}

// sameHost reports whether two addresses, as typed for a source, are at the
// very same host and port.
func sameHost(a, b string) bool {
	host := func(raw string) string {
		raw = strings.TrimSpace(raw)
		if !strings.Contains(raw, "://") {
			raw = "http://" + raw // as it's read when used
		}
		return hostOf(raw)
	}
	return strings.EqualFold(host(a), host(b))
}

func cleanSource(src, old config.LiveTVSource) (config.LiveTVSource, error) {
	src.Name = strings.TrimSpace(src.Name)
	src.URL = strings.TrimSpace(src.URL)
	src.Username = strings.TrimSpace(src.Username)
	src.EPGURL = strings.TrimSpace(src.EPGURL)
	src.UserAgent = strings.TrimSpace(src.UserAgent)
	if src.ID == "" {
		src.ID = db.NewID()[:8]
	}
	if src.Password == maskedPassword {
		// A saved password must not be sent somewhere else.
		if src.Kind == "xtream" && old.Password != "" && !sameHost(old.URL, src.URL) {
			return src, errors.New("enter the password again for the new address")
		}
		src.Password = old.Password
	}
	switch src.Kind {
	case "", "m3u":
		src.Kind = "m3u"
		if !strings.HasPrefix(src.URL, "http://") && !strings.HasPrefix(src.URL, "https://") {
			return src, errors.New("a playlist link starts with http:// or https://")
		}
		src.Username, src.Password = "", ""
	case "stremio":
		if !strings.HasPrefix(src.URL, "http://") && !strings.HasPrefix(src.URL, "https://") && !strings.HasPrefix(src.URL, "stremio://") {
			return src, errors.New("an addon link starts with https:// or stremio://")
		}
		src.Username, src.Password = "", ""
	case "xtream":
		if src.URL == "" || src.Username == "" || src.Password == "" {
			return src, errors.New("an Xtream Codes login needs the server, a username and a password")
		}
	default:
		return src, errors.New("unknown source type")
	}
	if src.Name == "" {
		src.Name = "IPTV"
	}
	return src, nil
}

func (s *Server) handleLiveTVAdmin(w http.ResponseWriter, r *http.Request) {
	type person struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	users, err := s.DB.ListUsers(r.Context())
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	people := []person{} // who can be given priority streams
	for _, u := range users {
		people = append(people, person{u.ID, u.Label()})
	}
	writeJSON(w, 200, map[string]any{"liveTv": s.liveTVView(), "groups": s.LiveTV.Groups(), "people": people})
}

// handleLiveTVChannels lists every channel, hidden ones too, for arranging.
func (s *Server) handleLiveTVChannels(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"channels": s.LiveTV.Arrange()})
}

// handleLiveTVGuideChannels searches the guide entries a channel can be matched to.
func (s *Server) handleLiveTVGuideChannels(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"channels": s.LiveTV.GuideChannels(r.URL.Query().Get("q"), 50)})
}

func (s *Server) handleLiveTVRefresh(w http.ResponseWriter, r *http.Request) {
	s.LiveTV.Refresh(true)
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) handleLiveTVCheck(w http.ResponseWriter, r *http.Request) {
	var src config.LiveTVSource
	if err := decode(r, &src); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	var old config.LiveTVSource
	for _, x := range s.Cfg.Snapshot().LiveTV.Sources {
		if x.ID == src.ID {
			old = x
		}
	}
	src, err := cleanSource(src, old)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	n, guides, err := s.LiveTV.Check(r.Context(), src)
	if err != nil {
		writeErr(w, 422, scrub(redact.Plain(err)))
		return
	}
	writeJSON(w, 200, map[string]any{"channels": n, "guide": len(guides) > 0})
}
