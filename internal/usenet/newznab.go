package usenet

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Indexer is a Newznab indexer account (NZBGeek, DrunkenSlug, …).
type Indexer struct {
	Name   string
	URL    string // the API endpoint, …/api
	APIKey string
}

// Query is what to search for. IMDb ids are used where the indexer
// supports them; the title otherwise.
type Query struct {
	IMDB    string // tt…
	Title   string
	Year    int
	Season  int // 0 for movies
	Episode int
	// Original is a film's name in its own language, for a wide search.
	Original string
	// Wide looks for a film by name alone, without its year, and among TV
	// and concerts too: specials and documentaries are often posted there.
	Wide bool
}

// Result is one post an indexer found.
type Result struct {
	Indexer string
	Title   string
	Size    int64
	// NZB is the download link without the API key, safe to store.
	NZB     string
	PubDate time.Time
	Grabs   int
}

var httpClient = &http.Client{Timeout: 30 * time.Second}

// Endpoint returns the API URL for what an owner typed: the site or …/api.
func Endpoint(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", errors.New("enter the indexer's https:// address")
	}
	u.RawQuery, u.Fragment = "", ""
	p := strings.TrimRight(u.Path, "/")
	if !strings.HasSuffix(p, "/api") {
		p += "/api"
	}
	u.Path = p
	return u.String(), nil
}

// caps is which search parameters an indexer takes.
type caps struct {
	movieIMDB, tvIMDB, tvSearch, movieSearch bool
}

var (
	capsMu    sync.Mutex
	capsCache = map[string]caps{}
)

func (ix Indexer) get(ctx context.Context, params url.Values) ([]byte, error) {
	params.Set("apikey", ix.APIKey)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ix.URL+"?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "WrenTV/1.0")
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, ix.redact(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, ix.redact(err)
	}
	if err := ix.refusal(resp, b, ""); err != nil {
		return nil, err
	}
	return b, nil
}

// StatusError is an indexer refusing a request.
type StatusError struct {
	Status     int // HTTP status
	Code       int // Newznab error code, 0 when it gave none
	RetryAfter time.Duration
	msg        string
}

func (e *StatusError) Error() string { return e.msg }

// BadKey reports whether the indexer refused the account or its key.
func (e *StatusError) BadKey() bool {
	return e.Code >= 100 && e.Code < 200 || e.Status == http.StatusUnauthorized || e.Status == http.StatusForbidden
}

// Limited reports whether a request or download limit was reached.
func (e *StatusError) Limited() bool {
	return e.Code == 500 || e.Code == 501 || e.Status == http.StatusTooManyRequests
}

// Broken reports whether the indexer itself is failing, rather than not
// liking this one request.
func (e *StatusError) Broken() bool { return e.Status >= 500 || e.Code >= 900 }

func (ix Indexer) refusal(resp *http.Response, b []byte, what string) error {
	e := &StatusError{Status: resp.StatusCode}
	if v := resp.Header.Get("Retry-After"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			e.RetryAfter = time.Duration(n) * time.Second
		} else if at, err := http.ParseTime(v); err == nil {
			e.RetryAfter = time.Until(at)
		}
	}
	if code, err := apiError(b); err != nil {
		e.Code, e.msg = code, fmt.Sprintf("%s: %s", ix.Name, err)
	} else if resp.StatusCode != http.StatusOK {
		e.msg = fmt.Sprintf("%s: %s%s", ix.Name, what, resp.Status)
	} else {
		return nil
	}
	// Some indexers repeat the key back in their complaint.
	if ix.APIKey != "" {
		e.msg = strings.ReplaceAll(e.msg, ix.APIKey, "…")
	}
	return e
}

// redact keeps the API key out of errors.
func (ix Indexer) redact(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		host := ue.URL
		if u, perr := url.Parse(ue.URL); perr == nil {
			host = u.Host
		}
		return fmt.Errorf("%s: %s %s: %w", ix.Name, ue.Op, host, ue.Err)
	}
	return err
}

// apiError reads Newznab's <error code="…" description="…"/> reply.
func apiError(b []byte) (int, error) {
	head := b[:min(len(b), 512)]
	if !strings.Contains(string(head), "<error") {
		return 0, nil
	}
	var e struct {
		XMLName     xml.Name `xml:"error"`
		Code        string   `xml:"code,attr"`
		Description string   `xml:"description,attr"`
	}
	if xml.Unmarshal(b, &e) != nil || e.XMLName.Local != "error" {
		return 0, nil
	}
	code, _ := strconv.Atoi(e.Code)
	return code, fmt.Errorf("indexer error %s: %s", e.Code, e.Description)
}

func (ix Indexer) caps(ctx context.Context) (caps, error) {
	capsMu.Lock()
	c, ok := capsCache[ix.URL]
	capsMu.Unlock()
	if ok {
		return c, nil
	}
	b, err := ix.get(ctx, url.Values{"t": {"caps"}})
	if err != nil {
		return caps{}, err
	}
	var doc struct {
		Searching struct {
			Movie struct {
				Available string `xml:"available,attr"`
				Params    string `xml:"supportedParams,attr"`
			} `xml:"movie-search"`
			TV struct {
				Available string `xml:"available,attr"`
				Params    string `xml:"supportedParams,attr"`
			} `xml:"tv-search"`
		} `xml:"searching"`
	}
	if err := xml.Unmarshal(b, &doc); err != nil {
		return caps{}, fmt.Errorf("%s: couldn't read its capabilities", ix.Name)
	}
	has := func(params, p string) bool {
		for _, x := range strings.Split(params, ",") {
			if strings.TrimSpace(x) == p {
				return true
			}
		}
		return false
	}
	m, t := doc.Searching.Movie, doc.Searching.TV
	c = caps{movieSearch: m.Available == "yes", tvSearch: t.Available == "yes",
		movieIMDB: has(m.Params, "imdbid"), tvIMDB: has(t.Params, "imdbid")}
	capsMu.Lock()
	capsCache[ix.URL] = c
	capsMu.Unlock()
	return c, nil
}

// Check makes sure the address and key work, for the settings page.
func (ix Indexer) Check(ctx context.Context) error {
	capsMu.Lock()
	delete(capsCache, ix.URL)
	capsMu.Unlock()
	if _, err := ix.caps(ctx); err != nil {
		return err
	}
	_, err := ix.get(ctx, url.Values{"t": {"search"}, "q": {"test"}, "limit": {"1"}})
	return err
}

// Search asks the indexer for posts of a movie or episode.
func (ix Indexer) Search(ctx context.Context, q Query) ([]Result, error) {
	c, err := ix.caps(ctx)
	if err != nil {
		return nil, err
	}
	p := url.Values{"extended": {"1"}, "limit": {"100"}}
	if q.Wide {
		p.Set("t", "search")
		p.Set("q", searchText(q.Title))
		p.Set("cat", "2000,3020,5000")
		if p.Get("q") == "" {
			return nil, nil
		}
		b, err := ix.get(ctx, p)
		if err != nil {
			return nil, err
		}
		return ix.parse(b)
	}
	imdb := strings.TrimPrefix(q.IMDB, "tt")
	if q.Season > 0 {
		p.Set("t", "tvsearch")
		if !c.tvSearch {
			p.Set("t", "search")
		}
		p.Set("season", strconv.Itoa(q.Season))
		if q.Episode > 0 {
			p.Set("ep", strconv.Itoa(q.Episode))
		}
		if c.tvIMDB && imdb != "" {
			p.Set("imdbid", imdb)
		} else {
			p.Set("q", searchText(q.Title))
		}
		p.Set("cat", "5000")
	} else {
		p.Set("t", "movie")
		if !c.movieSearch {
			p.Set("t", "search")
		}
		if c.movieIMDB && imdb != "" {
			p.Set("imdbid", imdb)
		} else {
			p.Set("q", strings.TrimSpace(fmt.Sprintf("%s %d", searchText(q.Title), q.Year)))
		}
		p.Set("cat", "2000")
	}
	if p.Get("imdbid") == "" && strings.TrimSpace(p.Get("q")) == "" {
		return nil, nil
	}
	b, err := ix.get(ctx, p)
	if err != nil {
		return nil, err
	}
	return ix.parse(b)
}

// searchText is a title as posts are named: indexers find nothing for
// "Wonka's" when the posts say "Wonkas", so apostrophes are dropped and
// other punctuation becomes spaces.
func searchText(title string) string {
	title = strings.NewReplacer("'", "", "\u2019", "", "&", " and ").Replace(title)
	return strings.Join(strings.FieldsFunc(title, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ")
}

func (ix Indexer) parse(b []byte) ([]Result, error) {
	var doc struct {
		Items []struct {
			Title     string `xml:"title"`
			Link      string `xml:"link"`
			PubDate   string `xml:"pubDate"`
			Enclosure struct {
				URL    string `xml:"url,attr"`
				Length int64  `xml:"length,attr"`
			} `xml:"enclosure"`
			Attrs []struct {
				Name  string `xml:"name,attr"`
				Value string `xml:"value,attr"`
			} `xml:"attr"`
		} `xml:"channel>item"`
	}
	if err := xml.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("%s: couldn't read the results", ix.Name)
	}
	var out []Result
	for _, it := range doc.Items {
		r := Result{Indexer: ix.Name, Title: strings.TrimSpace(it.Title), Size: it.Enclosure.Length}
		link := it.Enclosure.URL
		if link == "" {
			link = it.Link
		}
		for _, a := range it.Attrs {
			switch a.Name {
			case "size":
				if n, err := strconv.ParseInt(a.Value, 10, 64); err == nil && n > 0 {
					r.Size = n
				}
			case "grabs":
				r.Grabs, _ = strconv.Atoi(a.Value)
			}
		}
		r.PubDate, _ = time.Parse(time.RFC1123Z, it.PubDate)
		r.NZB = stripKey(link)
		if r.Title == "" || r.NZB == "" {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

// stripKey drops the API key from an NZB link; FetchNZB puts it back.
func stripKey(link string) string {
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || u.Host == "" {
		return ""
	}
	q := u.Query()
	q.Del("apikey")
	q.Del("r")
	u.RawQuery = q.Encode()
	return u.String()
}

// FetchNZB downloads a post's NZB.
func (ix Indexer) FetchNZB(ctx context.Context, link string) ([]byte, error) {
	u, err := url.Parse(link)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("apikey", ix.APIKey)
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "WrenTV/1.0")
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, ix.redact(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, ix.redact(err)
	}
	if err := ix.refusal(resp, b, "NZB download: "); err != nil {
		return nil, err
	}
	return b, nil
}

// Owns reports whether an NZB link came from this indexer.
func (ix Indexer) Owns(link string) bool {
	a, err1 := url.Parse(ix.URL)
	b, err2 := url.Parse(link)
	if err1 != nil || err2 != nil {
		return false
	}
	// The key is sent there, so it must be the same site: the host itself,
	// give or take the usual "api." or "www." in front, or one under it, as
	// some keep their downloads on.
	site, host := siteHost(a.Hostname()), siteHost(b.Hostname())
	return site == host || (strings.Contains(site, ".") && strings.HasSuffix(host, "."+site))
}

// siteHost is a host without a leading "api." or "www.".
func siteHost(host string) string {
	host = strings.ToLower(host)
	if rest, ok := strings.CutPrefix(host, "api."); ok {
		return rest
	}
	return strings.TrimPrefix(host, "www.")
}
