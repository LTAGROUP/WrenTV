// Package mdblist talks to the MDBList API (api.mdblist.com): device
// sign-in, scrobbling, watch history, the watchlist and a user's own lists.
package mdblist

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const appName = "wrentv"

var (
	// ErrPending means the user hasn't approved the device code yet.
	ErrPending = errors.New("authorization pending")
	// ErrSlowDown asks the poller to wait longer between polls.
	ErrSlowDown = errors.New("slow down")
	// ErrExpired means the device code is dead; start again.
	ErrExpired = errors.New("code expired")
	// ErrDenied means the user said no to the app.
	ErrDenied = errors.New("the request was denied on mdblist.com")
	// ErrUnauthorized means the access token was rejected.
	ErrUnauthorized = errors.New("mdblist rejected the token")
)

type Client struct {
	// ClientID is a "Device Code App" registered at mdblist.com/developer,
	// which has no secret. Empty disables linking accounts.
	ClientID   func() string
	AppVersion string
	HTTP       *http.Client
	// Base overrides https://api.mdblist.com (tests).
	Base string
}

func New(clientID func() string, version string) *Client {
	return &Client{ClientID: clientID, AppVersion: version, HTTP: &http.Client{Timeout: 60 * time.Second}}
}

func (c *Client) Enabled() bool { return c != nil && c.ClientID != nil && c.ClientID() != "" }

func (c *Client) base() string {
	if c.Base != "" {
		return c.Base
	}
	return "https://api.mdblist.com"
}

func (c *Client) version() string {
	if v := strings.TrimPrefix(c.AppVersion, "v"); v != "" {
		return v
	}
	return "1.0"
}

// ---------- sign-in (OAuth 2.0 device flow) ----------

type Device struct {
	DeviceCode string `json:"device_code"`
	UserCode   string `json:"user_code"`
	URL        string `json:"verification_uri"`
	URLFull    string `json:"verification_uri_complete"`
	ExpiresIn  int    `json:"expires_in"`
	Interval   int    `json:"interval"`
}

type Token struct {
	Access  string
	Refresh string
	Expires int64 // unix seconds
}

func (c *Client) StartDevice(ctx context.Context) (Device, error) {
	var d Device
	err := c.form(ctx, "/oauth/device-authorization/", url.Values{"client_id": {c.ClientID()}, "scope": {"write"}}, &d)
	if d.Interval <= 0 {
		d.Interval = 5
	}
	if d.URL == "" {
		d.URL = "https://mdblist.com/oauth/device/"
	}
	return d, err
}

// PollDevice returns the tokens once the user approves, else ErrPending,
// ErrSlowDown, ErrExpired or ErrDenied.
func (c *Client) PollDevice(ctx context.Context, deviceCode string) (Token, error) {
	return c.token(ctx, url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:device_code"},
		"client_id": {c.ClientID()}, "device_code": {deviceCode}})
}

func (c *Client) Refresh(ctx context.Context, refresh string) (Token, error) {
	return c.token(ctx, url.Values{"grant_type": {"refresh_token"}, "client_id": {c.ClientID()}, "refresh_token": {refresh}})
}

func (c *Client) token(ctx context.Context, v url.Values) (Token, error) {
	var out struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int64  `json:"expires_in"`
	}
	if err := c.form(ctx, "/oauth/token/", v, &out); err != nil {
		return Token{}, err
	}
	if out.AccessToken == "" {
		return Token{}, errors.New("mdblist returned no token")
	}
	exp := out.ExpiresIn
	if exp <= 0 {
		exp = 30 * 24 * 3600
	}
	return Token{Access: out.AccessToken, Refresh: out.RefreshToken, Expires: time.Now().Unix() + exp}, nil
}

func (c *Client) form(ctx context.Context, path string, v url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base()+path, strings.NewReader(v.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", appName+"/"+c.version())
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		var e struct {
			Error string `json:"error"`
			Desc  string `json:"error_description"`
		}
		_ = json.Unmarshal(b, &e)
		switch e.Error {
		case "authorization_pending":
			return ErrPending
		case "slow_down":
			return ErrSlowDown
		case "expired_token":
			return ErrExpired
		case "access_denied":
			return ErrDenied
		case "invalid_client", "unauthorized_client":
			return errors.New("MDBList didn't accept this server's app. The server owner needs to check its client ID under Integrations")
		}
		return fmt.Errorf("mdblist %s: %s", resp.Status, firstOf(e.Desc, e.Error, strings.TrimSpace(string(b))))
	}
	return json.Unmarshal(b, out)
}

// ---------- API calls ----------

// IDs are the ids MDBList knows a title by.
type IDs struct {
	IMDB string `json:"imdb,omitempty"`
	TMDB int    `json:"tmdb,omitempty"`
}

// Media identifies a movie or show.
type Media struct {
	Title string `json:"title,omitempty"`
	Year  int    `json:"year,omitempty"`
	IDs   IDs    `json:"ids"`
}

// Account returns the account's name and number.
func (c *Client) Account(ctx context.Context, access string) (name, id string, err error) {
	var out struct {
		UserID   json.Number `json:"user_id"`
		Username string      `json:"username"`
		Name     string      `json:"name"`
	}
	_, err = c.call(ctx, access, http.MethodGet, "/user", nil, nil, &out)
	return firstOf(out.Username, out.Name), out.UserID.String(), err
}

// Activities are when parts of an account last changed.
type Activities struct {
	Watchlisted    string `json:"watchlisted_at"`
	Watched        string `json:"watched_at"`
	SeasonWatched  string `json:"season_watched_at"`
	EpisodeWatched string `json:"episode_watched_at"`
	Paused         string `json:"paused_at"`
	EpisodePaused  string `json:"episode_paused_at"`
	Journal        string `json:"journal_at"`
}

func (c *Client) LastActivities(ctx context.Context, access string) (Activities, error) {
	var out Activities
	_, err := c.call(ctx, access, http.MethodGet, "/sync/last_activities", nil, nil, &out)
	return out, err
}

// Watched is one page of /sync/watched as ids only. Titles are named by
// their TMDB ID, and an episode by its show's.
type Watched struct {
	Movies []struct {
		TMDB int    `json:"tmdb"`
		At   string `json:"last_watched_at"`
	} `json:"movies"`
	Shows []struct {
		TMDB      int    `json:"tmdb"`
		At        string `json:"last_watched_at"`
		Completed bool   `json:"completed"`
	} `json:"shows"`
	Episodes []struct {
		Show    int    `json:"show"`
		Season  int    `json:"season"`
		Episode int    `json:"episode"`
		At      string `json:"last_watched_at"`
	} `json:"episodes"`
}

// maxPages bounds a list read page by page: 1,000 entries a page.
const maxPages = 100

// WatchedAll reads the whole watch history.
func (c *Client) WatchedAll(ctx context.Context, access string) (Watched, error) {
	var all Watched
	err := c.pages(ctx, access, "/sync/watched", url.Values{"extended": {"ids_only"}}, func(b []byte) error {
		var w Watched
		if err := json.Unmarshal(b, &w); err != nil {
			return err
		}
		all.Movies, all.Shows, all.Episodes = append(all.Movies, w.Movies...), append(all.Shows, w.Shows...), append(all.Episodes, w.Episodes...)
		return nil
	})
	return all, err
}

// pages reads a list a page at a time, following its cursor.
func (c *Client) pages(ctx context.Context, access, path string, q url.Values, take func([]byte) error) error {
	q.Set("limit", "1000")
	for range maxPages {
		var raw json.RawMessage
		h, err := c.call(ctx, access, http.MethodGet, path, q, nil, &raw)
		if err != nil {
			return err
		}
		if err := take(raw); err != nil {
			return err
		}
		var p struct {
			Pagination struct {
				Next string `json:"next_cursor"`
			} `json:"pagination"`
		}
		_ = json.Unmarshal(raw, &p)
		next := firstOf(p.Pagination.Next, h.Get("X-Next-Cursor"))
		if next == "" || next == q.Get("cursor") {
			return nil
		}
		q.Set("cursor", next)
	}
	return nil
}

// Percent is a percentage, which MDBList sends as text ("41.50") in some
// answers and as a number in others.
type Percent float64

func (p *Percent) UnmarshalJSON(b []byte) error {
	t := strings.TrimSpace(strings.Trim(string(b), `"`))
	if t == "" || t == "null" {
		*p = 0
		return nil
	}
	f, err := strconv.ParseFloat(t, 64)
	if err != nil {
		return fmt.Errorf("mdblist progress %s: %w", b, err)
	}
	*p = Percent(f)
	return nil
}

// Playback is a session someone paused partway: progress is a percentage.
type Playback struct {
	Progress Percent `json:"progress"`
	PausedAt string  `json:"paused_at"`
	Updated  string  `json:"updated_at"`
	Movie    *Media  `json:"movie"`
	Show     *Media  `json:"show"`
	Episode  *struct {
		Season  int    `json:"season"`
		Number  int    `json:"number"`
		Episode int    `json:"episode"`
		Show    *Media `json:"show"`
	} `json:"episode"`
	Past bool `json:"past_watched_mark"`
}

func (c *Client) Playbacks(ctx context.Context, access string) ([]Playback, error) {
	var out []Playback
	_, err := c.call(ctx, access, http.MethodGet, "/sync/playback", nil, nil, &out)
	return out, err
}

// ScrobbleShow is an episode in a scrobble.
type ScrobbleShow struct {
	IDs     IDs `json:"ids"`
	Season  int `json:"season"`
	Episode int `json:"episode"`
}

// Scrobble is the body of /scrobble/{start,pause,stop}.
type Scrobble struct {
	Progress float64       `json:"progress"`
	Movie    *Media        `json:"movie,omitempty"`
	Show     *ScrobbleShow `json:"show,omitempty"`
	AppName  string        `json:"app_name,omitempty"`
	AppVer   string        `json:"app_version,omitempty"`
}

// Scrobble reports a player event. minProgress (50–100) is the share of the
// runtime at which a stop marks the title watched.
func (c *Client) Scrobble(ctx context.Context, access, action string, minProgress int, body Scrobble) error {
	q := url.Values{}
	if minProgress > 0 {
		q.Set("min_progress", strconv.Itoa(min(max(minProgress, 50), 100)))
	}
	body.AppName, body.AppVer = "Wren TV", c.version()
	_, err := c.call(ctx, access, http.MethodPost, "/scrobble/"+action, q, body, nil)
	return err
}

// Titles is a set of movies and shows to add or remove.
type Titles struct {
	Movies []Item `json:"movies,omitempty"`
	Shows  []Item `json:"shows,omitempty"`
}

type Item struct {
	IDs       IDs      `json:"ids"`
	WatchedAt string   `json:"watched_at,omitempty"`
	Seasons   []Season `json:"seasons,omitempty"`
}

type Season struct {
	Number   int       `json:"number"`
	Episodes []Episode `json:"episodes,omitempty"`
}

type Episode struct {
	Number    int    `json:"number"`
	WatchedAt string `json:"watched_at,omitempty"`
}

func (c *Client) AddWatched(ctx context.Context, access string, t Titles) error {
	_, err := c.call(ctx, access, http.MethodPost, "/sync/watched", nil, t, nil)
	return err
}

func (c *Client) RemoveWatched(ctx context.Context, access string, t Titles) error {
	_, err := c.call(ctx, access, http.MethodPost, "/sync/watched/remove", nil, t, nil)
	return err
}

func (c *Client) AddWatchlist(ctx context.Context, access string, t Titles) error {
	_, err := c.call(ctx, access, http.MethodPost, "/watchlist/items/add", nil, t, nil)
	return err
}

func (c *Client) RemoveWatchlist(ctx context.Context, access string, t Titles) error {
	_, err := c.call(ctx, access, http.MethodPost, "/watchlist/items/remove", nil, t, nil)
	return err
}

// ListItem is one title of a list. ID is its TMDB ID.
type ListItem struct {
	ID     int    `json:"id"`
	Title  string `json:"title"`
	IMDB   string `json:"imdb_id"`
	Year   int    `json:"release_year"`
	Type   string `json:"mediatype"`
	Rank   int    `json:"rank"`
	Listed string `json:"watchlist_at"`
}

func (c *Client) items(ctx context.Context, access, path string) (movies, shows []ListItem, err error) {
	err = c.pages(ctx, access, path, url.Values{}, func(b []byte) error {
		var p struct {
			Movies []ListItem `json:"movies"`
			Shows  []ListItem `json:"shows"`
		}
		if err := json.Unmarshal(b, &p); err != nil {
			return err
		}
		movies, shows = append(movies, p.Movies...), append(shows, p.Shows...)
		return nil
	})
	return movies, shows, err
}

func (c *Client) Watchlist(ctx context.Context, access string) (movies, shows []ListItem, err error) {
	return c.items(ctx, access, "/watchlist/items")
}

// List is one of an account's own lists.
type List struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Items int    `json:"items"`
}

func (c *Client) Lists(ctx context.Context, access string) ([]List, error) {
	var out []List
	_, err := c.call(ctx, access, http.MethodGet, "/lists/user", nil, nil, &out)
	return out, err
}

func (c *Client) ListItems(ctx context.Context, access string, id int) (movies, shows []ListItem, err error) {
	return c.items(ctx, access, "/lists/"+strconv.Itoa(id)+"/items")
}

type StatusError struct {
	Code int
	Body string
}

func (e *StatusError) Error() string {
	if e.Code == http.StatusTooManyRequests {
		return "MDBList says this account has made too many requests for now"
	}
	return fmt.Sprintf("mdblist %d: %s", e.Code, e.Body)
}

func (c *Client) call(ctx context.Context, access, method, path string, q url.Values, body, out any) (http.Header, error) {
	u := c.base() + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+access)
	req.Header.Set("User-Agent", appName+"/"+c.version())
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, ErrUnauthorized
	}
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, &StatusError{Code: resp.StatusCode, Body: strings.TrimSpace(string(b))}
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		return resp.Header, nil
	}
	return resp.Header, json.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(out)
}

func firstOf(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}
