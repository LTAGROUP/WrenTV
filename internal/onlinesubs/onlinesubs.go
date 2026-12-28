// Package onlinesubs searches subtitle sites (OpenSubtitles, SubDL) for a
// title by IMDb id and fetches a pick as WebVTT, for files that came without
// the subtitles someone wants.
package onlinesubs

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/LTAGROUP/wrentv/internal/config"
)

// Query is the title subtitles are wanted for: a movie (Season and Episode
// < 0) or an episode by its show's IMDb id.
type Query struct {
	IMDBID    string
	Season    int
	Episode   int
	Languages []string // ISO 639-1, most wanted first; empty is any
	// The file the subtitles are for, when known: its release name and
	// OpenSubtitles hash pick out the subtitles timed for it.
	Release string
	Hash    string
}

func (q Query) episode() bool { return q.Season >= 0 && q.Episode >= 0 }

// Result is one subtitle a provider has. ID is what Fetch takes back.
type Result struct {
	Provider        string `json:"provider"`
	ID              string `json:"id"`
	Name            string `json:"name"`
	Language        string `json:"language"`
	Downloads       int    `json:"downloads,omitempty"`
	HearingImpaired bool   `json:"hearingImpaired,omitempty"`
	Machine         bool   `json:"machineTranslated,omitempty"`
	// MatchesFile is a subtitle made for the playing file's own release.
	MatchesFile bool `json:"matchesFile,omitempty"`

	score     int  // releaseScore against the playing file
	hashMatch bool // the provider has it for this exact file
}

type provider interface {
	name() string
	search(ctx context.Context, q Query) ([]Result, error)
	download(ctx context.Context, id string, q Query) ([]byte, error)
}

// ErrNone is returned when no provider has a key.
var ErrNone = errors.New("no subtitle providers are set up (Settings → Playback)")

// Service searches every provider that has a key. Cfg is read per call, so
// a key saved in Settings applies at once.
type Service struct {
	Cfg       func() config.SubtitlesConfig
	UserAgent string

	http *http.Client
	mu   sync.Mutex
	os   *openSubtitles // keeps its sign-in between calls
}

func New(cfg func() config.SubtitlesConfig, userAgent string) *Service {
	return &Service{Cfg: cfg, UserAgent: userAgent, http: &http.Client{Timeout: 20 * time.Second}}
}

// UseTransport sends the sites' requests through rt, for tests.
func (s *Service) UseTransport(rt http.RoundTripper) { s.http.Transport = rt }

func (s *Service) providers() []provider {
	if s == nil || s.Cfg == nil {
		return nil
	}
	c := s.Cfg()
	var out []provider
	if c.OpenSubtitles.APIKey != "" {
		s.mu.Lock()
		if s.os == nil || s.os.cfg != c.OpenSubtitles {
			s.os = &openSubtitles{cfg: c.OpenSubtitles, http: s.http, ua: s.UserAgent}
		}
		out = append(out, s.os)
		s.mu.Unlock()
	}
	if c.SubDL.APIKey != "" {
		out = append(out, &subDL{key: c.SubDL.APIKey, http: s.http, ua: s.UserAgent})
	}
	return out
}

// Enabled reports whether any provider has a key.
func (s *Service) Enabled() bool { return len(s.providers()) > 0 }

// Search asks every provider at once. Results come in the order of the
// wanted languages, then the site set to go first, then those timed for the
// playing file's release, then most downloaded; one provider failing only
// drops its results.
func (s *Service) Search(ctx context.Context, q Query) ([]Result, error) {
	ps := s.providers()
	if len(ps) == 0 {
		return nil, ErrNone
	}
	if !strings.HasPrefix(q.IMDBID, "tt") {
		return nil, errors.New("this title has no IMDb id to search by")
	}
	type answer struct {
		rs  []Result
		err error
	}
	answers := make([]answer, len(ps))
	var wg sync.WaitGroup
	for i, p := range ps {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rs, err := p.search(ctx, q)
			answers[i] = answer{rs, err}
		}()
	}
	wg.Wait()
	var out []Result
	var firstErr error
	failed := 0
	for _, a := range answers {
		if a.err != nil {
			failed++
			firstErr = cmpErr(firstErr, a.err)
			continue
		}
		out = append(out, a.rs...)
	}
	if failed == len(ps) {
		return nil, firstErr
	}
	return s.rank(out, q), nil
}

func (s *Service) rank(out []Result, q Query) []Result {
	for i := range out {
		r := &out[i]
		r.score = releaseScore(q.Release, r.Name)
		r.MatchesFile = r.hashMatch || r.score >= 7
	}
	rank := map[string]int{}
	for i, l := range q.Languages {
		if _, ok := rank[l]; !ok {
			rank[l] = i
		}
	}
	langRank := func(l string) int {
		if r, ok := rank[l]; ok {
			return r
		}
		return len(rank)
	}
	first := ""
	if s.Cfg != nil {
		first = s.Cfg().First
	}
	// Only what could fit goes ahead for its site: one timed for another cut,
	// or a machine's, waits behind the other site's good ones.
	ahead := func(r Result) bool {
		return first != "" && r.Provider == first && !r.Machine && (r.hashMatch || r.score >= 0)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if ra, rb := langRank(a.Language), langRank(b.Language); ra != rb {
			return ra < rb
		}
		if aa, ab := ahead(a), ahead(b); aa != ab {
			return aa
		}
		if a.hashMatch != b.hashMatch {
			return a.hashMatch
		}
		if a.score != b.score {
			return a.score > b.score
		}
		if a.Machine != b.Machine {
			return !a.Machine
		}
		return a.Downloads > b.Downloads
	})
	return out
}

// Turns puts at most n of each site's results at the front, in the order
// they came, with the rest after: tried one by one with few tries, a site
// with many that don't fit would keep the next from ever being asked.
func Turns(rs []Result, n int) []Result {
	out, rest := make([]Result, 0, len(rs)), []Result{}
	had := map[string]int{}
	for _, r := range rs {
		if had[r.Provider] < n {
			had[r.Provider]++
			out = append(out, r)
		} else {
			rest = append(rest, r)
		}
	}
	return append(out, rest...)
}

func cmpErr(have, err error) error {
	if have != nil {
		return have
	}
	return err
}

// Fetch downloads one search result as WebVTT.
func (s *Service) Fetch(ctx context.Context, providerName, id string, q Query) ([]byte, error) {
	ps := s.providers()
	if len(ps) == 0 {
		return nil, ErrNone
	}
	for _, p := range ps {
		if p.name() == providerName {
			b, err := p.download(ctx, id, q)
			if err != nil {
				return nil, err
			}
			return ToVTT(b)
		}
	}
	return nil, errors.New("unknown subtitle provider")
}
