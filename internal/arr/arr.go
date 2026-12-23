// Package arr talks to Sonarr, Radarr and Seerr: what's coming, what's
// downloading, and (when the owner allows it) adding titles.
package arr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/netguard"
	"github.com/LTAGROUP/wrentv/internal/redact"
	"github.com/LTAGROUP/wrentv/internal/safe"
)

// Kinds.
const (
	Sonarr = "sonarr"
	Radarr = "radarr"
	Seerr  = "seerr"
)

func ValidKind(k string) bool { return k == Sonarr || k == Radarr || k == Seerr }

var (
	ErrNotFound    = errors.New("no such integration")
	ErrCannotAdd   = errors.New("adding is turned off for this server")
	ErrExists      = errors.New("that title is already there")
	ErrUnsupported = errors.New("that server doesn't do this")
)

const (
	// Pages wait on these, so a slow server is given up on quickly.
	timeout  = 3 * time.Second
	freshFor = time.Minute
	// A server that failed is left alone, longer each time.
	firstCooldown = 30 * time.Second
	maxCooldown   = 5 * time.Minute
	maxBody       = 16 << 20
)

// Service reads the configured servers.
type Service struct {
	cfg    func() []config.ArrConfig
	client *http.Client
	now    func() time.Time

	mu    sync.Mutex
	cache map[string]cached
	down  map[string]*breaker
}

type cached struct {
	at   time.Time
	body []byte
}

type breaker struct {
	until time.Time
	wait  time.Duration
	err   error
}

func New(cfg func() []config.ArrConfig) *Service {
	return &Service{cfg: cfg, client: netguard.Client(timeout), now: time.Now, cache: map[string]cached{}, down: map[string]*breaker{}}
}

func (s *Service) server(id string) (config.ArrConfig, error) {
	for _, c := range s.cfg() {
		if c.ID == id {
			return c, nil
		}
	}
	return config.ArrConfig{}, ErrNotFound
}

type statusError int

func (e statusError) Error() string {
	switch e {
	case 401, 403:
		return "the API key was refused"
	case 404:
		return "nothing answered at that address (check the URL base)"
	}
	return fmt.Sprintf("the server answered %d", int(e))
}

// call makes one request. Errors never hold the address or the key.
func (s *Service) call(ctx context.Context, c config.ArrConfig, method, path string, in any) ([]byte, error) {
	u, err := netguard.CheckURL(strings.TrimRight(c.URL, "/") + path)
	if err != nil {
		return nil, err
	}
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, redact.URL(err)
	}
	req.Header.Set("X-Api-Key", c.APIKey)
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, redact.URL(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, redact.URL(err)
	}
	if resp.StatusCode >= 300 {
		return nil, statusError(resp.StatusCode)
	}
	return b, nil
}

// get reads through the cache. A server that just failed answers with that
// failure at once, so pages aren't slowed by a dead one.
func (s *Service) get(ctx context.Context, c config.ArrConfig, path string, out any) error {
	key := c.ID + "\x00" + c.URL + "\x00" + c.APIKey
	now := s.now()
	s.mu.Lock()
	hit, ok := s.cache[key+path]
	b := s.down[key]
	s.mu.Unlock()
	if ok && now.Sub(hit.at) < freshFor {
		return json.Unmarshal(hit.body, out)
	}
	if b != nil && now.Before(b.until) {
		return b.err
	}
	body, err := s.call(ctx, c, http.MethodGet, path, nil)
	if err == nil {
		if jerr := json.Unmarshal(body, out); jerr != nil {
			err = errors.New("the answer wasn't understood: is that the right kind of server?")
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		// A caller that hung up says nothing about the server.
		var se statusError
		if errors.Is(ctx.Err(), context.Canceled) || (errors.As(err, &se) && se == 404) {
			return err
		}
		wait := firstCooldown
		if b != nil {
			wait = min(b.wait*2, maxCooldown)
		}
		s.down[key] = &breaker{until: now.Add(wait), wait: wait, err: err}
		return err
	}
	delete(s.down, key)
	if len(s.cache) > 200 {
		clear(s.cache)
	}
	s.cache[key+path] = cached{now, body}
	return nil
}

func (s *Service) forget() {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.cache)
	clear(s.down)
}

func api(kind string) string {
	if kind == Seerr {
		return "/api/v1"
	}
	return "/api/v3"
}

// Test tries a server now, ignoring the cache, and returns its version.
func (s *Service) Test(ctx context.Context, c config.ArrConfig) (string, error) {
	var status struct {
		Version string `json:"version"`
		AppName string `json:"appName"`
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	// Seerr's status needs no key, so ask who the key belongs to first.
	paths := []string{api(c.Kind) + "/system/status"}
	if c.Kind == Seerr {
		paths = []string{"/api/v1/auth/me", "/api/v1/status"}
	}
	for _, p := range paths {
		b, err := s.call(ctx, c, http.MethodGet, p, nil)
		if err != nil {
			return "", err
		}
		if err := json.Unmarshal(b, &status); err != nil {
			return "", errors.New("the answer wasn't understood: is that the right kind of server?")
		}
	}
	if c.Kind != Seerr && status.AppName != "" && !strings.EqualFold(status.AppName, c.Kind) {
		return "", fmt.Errorf("that address is %s, not %s", status.AppName, c.Kind)
	}
	s.forget()
	return status.Version, nil
}

// ServerStatus is one server's line on the integrations page.
type ServerStatus struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	State   string `json:"state"` // ok, down, off
	Version string `json:"version,omitempty"`
	Error   string `json:"error,omitempty"`
	Queue   int    `json:"queue"`
	Wanted  int    `json:"wanted"` // missing titles; for Seerr, requests waiting
	CanAdd  bool   `json:"canAdd"`
}

type page[T any] struct {
	Total   int `json:"totalRecords"`
	Records []T `json:"records"`
}

// Status asks every server, together.
func (s *Service) Status(ctx context.Context) []ServerStatus {
	servers := s.cfg()
	out := make([]ServerStatus, len(servers))
	s.each(ctx, servers, func(i int, c config.ArrConfig) {
		st := ServerStatus{ID: c.ID, Kind: c.Kind, Name: c.Name, State: "ok", CanAdd: c.CanAdd}
		defer func() { out[i] = st }()
		if !c.Enabled {
			st.State = "off"
			return
		}
		var v struct {
			Version string `json:"version"`
		}
		path := api(c.Kind) + "/system/status"
		if c.Kind == Seerr {
			path = "/api/v1/status"
		}
		if err := s.get(ctx, c, path, &v); err != nil {
			st.State, st.Error = "down", err.Error()
			return
		}
		st.Version = v.Version
		var err error
		if c.Kind == Seerr {
			var counts struct {
				Pending int `json:"pending"`
			}
			err = s.get(ctx, c, "/api/v1/request/count", &counts)
			st.Wanted = counts.Pending
		} else {
			var queue, wanted page[struct{}]
			if err = s.get(ctx, c, "/api/v3/queue?page=1&pageSize=1", &queue); err == nil {
				err = s.get(ctx, c, "/api/v3/wanted/missing?page=1&pageSize=1&monitored=true", &wanted)
			}
			st.Queue, st.Wanted = queue.Total, wanted.Total
		}
		if err != nil {
			st.State, st.Error = "down", err.Error()
		}
	})
	return out
}

// each runs fn for every server at once; a panic in one doesn't lose the rest.
func (s *Service) each(ctx context.Context, servers []config.ArrConfig, fn func(int, config.ArrConfig)) {
	var wg sync.WaitGroup
	for i, c := range servers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer safe.Recover("integration")
			fn(i, c)
		}()
	}
	wg.Wait()
}

// QueueItem is one download in progress.
type QueueItem struct {
	ServerID string  `json:"serverId"`
	Server   string  `json:"server"`
	Title    string  `json:"title"`
	Release  string  `json:"release,omitempty"`
	Status   string  `json:"status"`
	Progress float64 `json:"progress"` // 0 to 1
	Size     int64   `json:"size"`
	ETA      string  `json:"eta,omitempty"`
}

type named struct {
	Title  string `json:"title"`
	TMDBID int    `json:"tmdbId"`
	TVDBID int    `json:"tvdbId"`
	IMDBID string `json:"imdbId"`
}

// downloaders are the enabled Sonarr and Radarr servers.
func (s *Service) downloaders() []config.ArrConfig {
	return slices.DeleteFunc(slices.Clone(s.cfg()), func(c config.ArrConfig) bool { return !c.Enabled || c.Kind == Seerr })
}

// Queue is what every Sonarr and Radarr is downloading. Servers that don't
// answer are left out: Status says which.
func (s *Service) Queue(ctx context.Context) []QueueItem {
	servers := s.downloaders()
	lists := make([][]QueueItem, len(servers))
	s.each(ctx, servers, func(i int, c config.ArrConfig) {
		var p page[struct {
			Title    string  `json:"title"`
			Status   string  `json:"status"`
			State    string  `json:"trackedDownloadState"`
			Size     float64 `json:"size"`
			SizeLeft float64 `json:"sizeleft"`
			ETA      string  `json:"estimatedCompletionTime"`
			Series   named   `json:"series"`
			Movie    named   `json:"movie"`
		}]
		if s.get(ctx, c, "/api/v3/queue?page=1&pageSize=100&includeSeries=true&includeMovie=true", &p) != nil {
			return
		}
		for _, r := range p.Records {
			q := QueueItem{ServerID: c.ID, Server: c.Name, Title: cmpOr(r.Series.Title, cmpOr(r.Movie.Title, r.Title)), Release: r.Title,
				Status: cmpOr(r.State, r.Status), Size: int64(r.Size), ETA: r.ETA}
			if r.Size > 0 {
				q.Progress = max(0, min(1, 1-r.SizeLeft/r.Size))
			}
			lists[i] = append(lists[i], q)
		}
	})
	return flatten(lists)
}

// WantedItem is a monitored title with no file yet.
type WantedItem struct {
	ServerID string `json:"serverId"`
	Server   string `json:"server"`
	Kind     string `json:"kind"` // movie, episode
	Title    string `json:"title"`
	Episode  string `json:"episodeTitle,omitempty"`
	Season   int    `json:"season,omitempty"`
	Number   int    `json:"episode,omitempty"`
	TMDBID   int    `json:"tmdbId,omitempty"`
	Date     string `json:"date,omitempty"`
}

type episode struct {
	Title      string `json:"title"`
	Season     int    `json:"seasonNumber"`
	Number     int    `json:"episodeNumber"`
	AirDate    string `json:"airDate"`
	AirDateUTC string `json:"airDateUtc"`
	HasFile    bool   `json:"hasFile"`
	Monitored  bool   `json:"monitored"`
	Series     named  `json:"series"`
}

type movie struct {
	named
	InCinemas string `json:"inCinemas"`
	Digital   string `json:"digitalRelease"`
	Physical  string `json:"physicalRelease"`
	HasFile   bool   `json:"hasFile"`
	Monitored bool   `json:"monitored"`
}

// Wanted is the latest missing titles.
func (s *Service) Wanted(ctx context.Context) []WantedItem {
	servers := s.downloaders()
	lists := make([][]WantedItem, len(servers))
	s.each(ctx, servers, func(i int, c config.ArrConfig) {
		if c.Kind == Sonarr {
			var p page[episode]
			if s.get(ctx, c, "/api/v3/wanted/missing?page=1&pageSize=50&includeSeries=true&monitored=true&sortKey=airDateUtc&sortDirection=descending", &p) != nil {
				return
			}
			for _, e := range p.Records {
				lists[i] = append(lists[i], WantedItem{ServerID: c.ID, Server: c.Name, Kind: "episode", Title: e.Series.Title, Episode: e.Title,
					Season: e.Season, Number: e.Number, TMDBID: e.Series.TMDBID, Date: e.AirDate})
			}
			return
		}
		var p page[movie]
		if s.get(ctx, c, "/api/v3/wanted/missing?page=1&pageSize=50&monitored=true", &p) != nil {
			return
		}
		for _, m := range p.Records {
			lists[i] = append(lists[i], WantedItem{ServerID: c.ID, Server: c.Name, Kind: "movie", Title: m.Title, TMDBID: m.TMDBID,
				Date: day(cmpOr(m.Digital, cmpOr(m.Physical, m.InCinemas)))})
		}
	})
	return flatten(lists)
}

// Entry is one release on the calendar.
type Entry struct {
	ServerID string `json:"serverId"`
	Source   string `json:"source"` // sonarr, radarr
	Server   string `json:"server"`
	Kind     string `json:"kind"` // movie, episode
	Title    string `json:"title"`
	Episode  string `json:"episodeTitle,omitempty"`
	Season   int    `json:"season"`
	Number   int    `json:"episode"`
	TMDBID   int    `json:"tmdbId,omitempty"`
	TVDBID   int    `json:"tvdbId,omitempty"`
	IMDBID   string `json:"imdbId,omitempty"`
	Date     string `json:"date"`             // 2026-03-01
	AirsAt   int64  `json:"airsAt,omitempty"` // episodes, when known
	// Downloaded means Sonarr or Radarr already has the file.
	Downloaded bool `json:"downloaded"`
	Monitored  bool `json:"monitored"`
}

func day(s string) string {
	if len(s) >= 10 {
		return s[:10]
	}
	return ""
}

// Calendar is what every Sonarr and Radarr expects between two days, both
// included, by date. It fails only when every server did.
func (s *Service) Calendar(ctx context.Context, from, to time.Time) ([]Entry, error) {
	servers := s.downloaders()
	lists := make([][]Entry, len(servers))
	errs := make([]error, len(servers))
	first, last := from.Format("2006-01-02"), to.Format("2006-01-02")
	query := "/api/v3/calendar?unmonitored=false&start=" + first + "&end=" + to.AddDate(0, 0, 1).Format("2006-01-02")
	s.each(ctx, servers, func(i int, c config.ArrConfig) {
		within := func(d string) bool { return d >= first && d <= last }
		if c.Kind == Sonarr {
			var eps []episode
			if errs[i] = s.get(ctx, c, query+"&includeSeries=true", &eps); errs[i] != nil {
				return
			}
			for _, e := range eps {
				d := cmpOr(e.AirDate, day(e.AirDateUTC))
				if !within(d) {
					continue
				}
				x := Entry{ServerID: c.ID, Source: c.Kind, Server: c.Name, Kind: "episode", Title: e.Series.Title, Episode: e.Title,
					Season: e.Season, Number: e.Number, TMDBID: e.Series.TMDBID, TVDBID: e.Series.TVDBID, IMDBID: e.Series.IMDBID,
					Date: d, Downloaded: e.HasFile, Monitored: e.Monitored}
				if at, err := time.Parse(time.RFC3339, e.AirDateUTC); err == nil {
					x.AirsAt = at.Unix()
				}
				lists[i] = append(lists[i], x)
			}
			return
		}
		var movies []movie
		if errs[i] = s.get(ctx, c, query, &movies); errs[i] != nil {
			return
		}
		for _, m := range movies {
			// The date it can be had: online first, then disc, then cinemas.
			for _, d := range []string{day(m.Digital), day(m.Physical), day(m.InCinemas)} {
				if within(d) {
					lists[i] = append(lists[i], Entry{ServerID: c.ID, Source: c.Kind, Server: c.Name, Kind: "movie", Title: m.Title,
						TMDBID: m.TMDBID, IMDBID: m.IMDBID, Date: d, Downloaded: m.HasFile, Monitored: m.Monitored})
					break
				}
			}
		}
	})
	out := flatten(lists)
	slices.SortStableFunc(out, func(a, b Entry) int { return strings.Compare(a.Date, b.Date) })
	if len(out) == 0 && len(servers) > 0 && !slices.Contains(errs, nil) {
		return out, errors.Join(errs...)
	}
	return out, nil
}

// Request is a Seerr request waiting for approval.
type Request struct {
	ServerID  string `json:"serverId"`
	Server    string `json:"server"`
	Kind      string `json:"kind"` // movie, show
	TMDBID    int    `json:"tmdbId"`
	CreatedAt string `json:"createdAt"`
	// Title is filled in by the server: Seerr only sends the TMDB id.
	Title string `json:"title,omitempty"`
}

func (s *Service) Requests(ctx context.Context) []Request {
	servers := slices.DeleteFunc(slices.Clone(s.cfg()), func(c config.ArrConfig) bool { return !c.Enabled || c.Kind != Seerr })
	lists := make([][]Request, len(servers))
	s.each(ctx, servers, func(i int, c config.ArrConfig) {
		var p struct {
			Results []struct {
				Type      string `json:"type"`
				CreatedAt string `json:"createdAt"`
				Media     struct {
					TMDBID int    `json:"tmdbId"`
					Type   string `json:"mediaType"`
				} `json:"media"`
			} `json:"results"`
		}
		if s.get(ctx, c, "/api/v1/request?take=50&filter=pending&sort=added", &p) != nil {
			return
		}
		for _, r := range p.Results {
			kind := "movie"
			if cmpOr(r.Type, r.Media.Type) == "tv" {
				kind = "show"
			}
			lists[i] = append(lists[i], Request{ServerID: c.ID, Server: c.Name, Kind: kind, TMDBID: r.Media.TMDBID, CreatedAt: r.CreatedAt})
		}
	})
	return flatten(lists)
}

// Options are what adding a title needs choosing.
type Options struct {
	Profiles    []Profile    `json:"profiles"`
	RootFolders []RootFolder `json:"rootFolders"`
}

type Profile struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type RootFolder struct {
	Path      string `json:"path"`
	FreeSpace int64  `json:"freeSpace"`
}

// Options lists a Sonarr's or Radarr's quality profiles and folders. Seerr
// has its own defaults, so it has none.
func (s *Service) Options(ctx context.Context, id string) (Options, error) {
	o := Options{Profiles: []Profile{}, RootFolders: []RootFolder{}}
	c, err := s.server(id)
	if err != nil || c.Kind == Seerr {
		return o, err
	}
	if err := s.get(ctx, c, "/api/v3/qualityprofile", &o.Profiles); err != nil {
		return o, err
	}
	return o, s.get(ctx, c, "/api/v3/rootfolder", &o.RootFolders)
}

// AddRequest is a title to add.
type AddRequest struct {
	Kind             string `json:"kind"` // movie, show
	TMDBID           int    `json:"tmdbId"`
	TVDBID           int    `json:"tvdbId"`
	QualityProfileID int    `json:"qualityProfileId"`
	RootFolder       string `json:"rootFolder"`
	Search           bool   `json:"search"` // look for it straight away
}

// Add adds a title, only where the owner has allowed adding.
func (s *Service) Add(ctx context.Context, id string, r AddRequest) error {
	c, err := s.server(id)
	switch {
	case err != nil:
		return err
	case !c.CanAdd || !c.Enabled:
		return ErrCannotAdd
	case r.TMDBID <= 0 && r.TVDBID <= 0:
		return errors.New("say which title to add")
	case c.Kind == Radarr && (r.Kind == "show" || r.TMDBID <= 0), c.Kind == Sonarr && r.Kind == "movie":
		return ErrUnsupported
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	defer s.forget()
	if c.Kind == Seerr {
		in := map[string]any{"mediaType": "movie", "mediaId": r.TMDBID}
		if r.Kind == "show" {
			in["mediaType"], in["seasons"] = "tv", "all"
		}
		_, err := s.call(ctx, c, http.MethodPost, "/api/v1/request", in)
		var se statusError
		if errors.As(err, &se) && se == 409 {
			return ErrExists
		}
		return err
	}
	if r.QualityProfileID <= 0 || r.RootFolder == "" {
		return errors.New("choose a quality profile and a folder")
	}
	path, endpoint := fmt.Sprintf("/api/v3/movie/lookup/tmdb?tmdbId=%d", r.TMDBID), "/api/v3/movie"
	if c.Kind == Sonarr {
		term := fmt.Sprintf("tmdb:%d", r.TMDBID)
		if r.TVDBID > 0 {
			term = fmt.Sprintf("tvdb:%d", r.TVDBID)
		}
		path, endpoint = "/api/v3/series/lookup?term="+term, "/api/v3/series"
	}
	body, err := s.call(ctx, c, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	// The lookup's own record is sent back with the choices filled in.
	var found map[string]any
	if c.Kind == Sonarr {
		var list []map[string]any
		if err := json.Unmarshal(body, &list); err != nil || len(list) == 0 {
			return errors.New("that title wasn't found")
		}
		found = list[0]
	} else if err := json.Unmarshal(body, &found); err != nil || found == nil {
		return errors.New("that title wasn't found")
	}
	if n, _ := found["id"].(float64); n > 0 {
		return ErrExists
	}
	found["qualityProfileId"], found["rootFolderPath"], found["monitored"] = r.QualityProfileID, r.RootFolder, true
	if c.Kind == Sonarr {
		found["seasonFolder"], found["addOptions"] = true, map[string]any{"searchForMissingEpisodes": r.Search}
	} else {
		found["addOptions"] = map[string]any{"searchForMovie": r.Search}
	}
	_, err = s.call(ctx, c, http.MethodPost, endpoint, found)
	return err
}

func flatten[T any](lists [][]T) []T {
	out := []T{}
	for _, l := range lists {
		out = append(out, l...)
	}
	return out
}

func cmpOr(a, b string) string {
	if a == "" {
		return b
	}
	return a
}
