// Package bingecat talks to the BingeCat Public API (bingecat.com): device
// sign-in, watch history, the watchlist and an account's lists. BingeCat
// keeps no half-watched positions and has no scrobbling: a title is added to
// its history once it's watched.
package bingecat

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

// Scopes are what the app asks an account for.
const Scopes = "profiles:read lists:read lists:write history:read history:write"

var (
	// ErrPending means the user hasn't approved the device code yet.
	ErrPending = errors.New("authorization pending")
	// ErrSlowDown asks the poller to wait longer between polls.
	ErrSlowDown = errors.New("slow down")
	// ErrExpired means the device code is dead; start again.
	ErrExpired = errors.New("code expired")
	// ErrDenied means the user said no to the app.
	ErrDenied = errors.New("the request was denied on bingecat.com")
	// ErrUnauthorized means the access token was rejected.
	ErrUnauthorized = errors.New("bingecat rejected the token")
)

type Client struct {
	// ClientID and ClientSecret are an app registered under Settings → API
	// on bingecat.com. Public apps have no secret.
	ClientID     func() string
	ClientSecret func() string
	AppVersion   string
	HTTP         *http.Client
	// Base overrides https://bingecat.com (tests).
	Base string
}

func New(clientID, secret func() string, version string) *Client {
	return &Client{ClientID: clientID, ClientSecret: secret, AppVersion: version, HTTP: &http.Client{Timeout: 60 * time.Second}}
}

func (c *Client) Enabled() bool { return c != nil && c.ClientID != nil && c.ClientID() != "" }

func (c *Client) base() string {
	if c.Base != "" {
		return c.Base
	}
	return "https://bingecat.com"
}

func (c *Client) userAgent() string {
	v := strings.TrimPrefix(c.AppVersion, "v")
	if v == "" {
		v = "1.0"
	}
	return appName + "/" + v
}

// ---------- sign-in (OAuth 2.0 device flow) ----------

type Device struct {
	DeviceCode string `json:"device_code"`
	UserCode   string `json:"user_code"`
	URL        string `json:"verification_url"`
	URLFull    string `json:"verification_url_complete"`
	ExpiresIn  int    `json:"expires_in"`
	Interval   int    `json:"interval"`
}

type Token struct {
	Access  string
	Refresh string
	Expires int64 // unix seconds
}

// app is the fields every sign-in call carries.
func (c *Client) app(m map[string]string) map[string]string {
	m["client_id"] = c.ClientID()
	if c.ClientSecret != nil {
		if s := c.ClientSecret(); s != "" {
			m["client_secret"] = s
		}
	}
	return m
}

func (c *Client) StartDevice(ctx context.Context) (Device, error) {
	var d Device
	_, err := c.post(ctx, "/oauth/device/code", c.app(map[string]string{"scope": Scopes}), &d)
	if d.Interval <= 0 {
		d.Interval = 5
	}
	return d, err
}

// PollDevice returns the tokens once the user approves, else ErrPending,
// ErrSlowDown, ErrExpired or ErrDenied.
func (c *Client) PollDevice(ctx context.Context, deviceCode string) (Token, error) {
	code, t, err := c.token(ctx, map[string]string{"grant_type": "urn:ietf:params:oauth:grant-type:device_code", "code": deviceCode})
	var oe *oauthError
	switch errors.As(err, &oe); {
	case oe == nil:
		return t, err
	case oe.Code == "authorization_pending":
		return t, ErrPending
	case code == http.StatusTooManyRequests:
		return t, ErrSlowDown
	case code == http.StatusNotFound, code == http.StatusConflict, code == http.StatusGone:
		return t, ErrExpired
	case code == 418:
		return t, ErrDenied
	}
	return t, err
}

// Refresh swaps both tokens: the old pair stops working at once.
func (c *Client) Refresh(ctx context.Context, refresh string) (Token, error) {
	_, t, err := c.token(ctx, map[string]string{"grant_type": "refresh_token", "refresh_token": refresh})
	return t, err
}

func (c *Client) token(ctx context.Context, body map[string]string) (int, Token, error) {
	var out struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int64  `json:"expires_in"`
	}
	code, err := c.post(ctx, "/oauth/token", c.app(body), &out)
	if err != nil {
		return code, Token{}, err
	}
	if out.AccessToken == "" {
		return code, Token{}, errors.New("bingecat returned no token")
	}
	exp := out.ExpiresIn
	if exp <= 0 {
		exp = 7 * 24 * 3600
	}
	return code, Token{Access: out.AccessToken, Refresh: out.RefreshToken, Expires: time.Now().Unix() + exp}, nil
}

type oauthError struct {
	Status int
	Code   string
	Desc   string
}

func (e *oauthError) Error() string {
	if e.Code == "invalid_client" || e.Code == "unauthorized_client" {
		return "BingeCat didn't accept this server's app. The server owner needs to check its client ID and secret under Integrations"
	}
	return fmt.Sprintf("bingecat %d: %s", e.Status, firstOf(e.Desc, e.Code))
}

func (c *Client) headers(req *http.Request) {
	req.Header.Set("bingecat-api-key", c.ClientID())
	req.Header.Set("bingecat-api-version", "1")
	req.Header.Set("User-Agent", c.userAgent())
}

func (c *Client) post(ctx context.Context, path string, body, out any) (int, error) {
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base()+path, bytes.NewReader(b))
	if err != nil {
		return 0, err
	}
	c.headers(req)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	rb, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		e := &oauthError{Status: resp.StatusCode}
		var v struct {
			Error string `json:"error"`
			Desc  string `json:"error_description"`
		}
		if json.Unmarshal(rb, &v) != nil || v.Error == "" {
			v.Error = strings.TrimSpace(string(rb))
		}
		e.Code, e.Desc = v.Error, v.Desc
		return resp.StatusCode, e
	}
	return resp.StatusCode, json.Unmarshal(rb, out)
}

// ---------- API calls ----------

// IDs are the ids BingeCat knows a title by. Every ID sent must name the
// same title, so only one is sent.
type IDs struct {
	BingeCat int    `json:"bingecat,omitempty"`
	IMDB     string `json:"imdb,omitempty"`
	TMDB     int    `json:"tmdb,omitempty"`
}

// Media is a movie or show as BingeCat lists it.
type Media struct {
	Title string `json:"title"`
	Year  int    `json:"year"`
	IDs   IDs    `json:"ids"`
}

type Profile struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	IsMain bool   `json:"is_main"`
}

// Main is the account's main profile: its history and watchlist are the ones
// synced.
func (c *Client) Main(ctx context.Context, access string) (Profile, error) {
	var raw json.RawMessage
	if err := c.call(ctx, access, http.MethodGet, "/profiles", nil, nil, &raw); err != nil {
		return Profile{}, err
	}
	var ps []Profile
	if json.Unmarshal(raw, &ps) != nil {
		var w struct {
			Profiles []Profile `json:"profiles"`
		}
		if err := json.Unmarshal(raw, &w); err != nil {
			return Profile{}, err
		}
		ps = w.Profiles
	}
	for _, p := range ps {
		if p.IsMain {
			return p, nil
		}
	}
	if len(ps) > 0 {
		return ps[0], nil
	}
	return Profile{}, errors.New("bingecat listed no profiles")
}

// Watched is one entry of /sync/watched/{movies,shows}.
type Watched struct {
	LastWatchedAt string `json:"last_watched_at"`
	Movie         *Media `json:"movie"`
	Show          *Media `json:"show"`
	Seasons       []struct {
		Number   int `json:"number"`
		Episodes []struct {
			Number        int    `json:"number"`
			LastWatchedAt string `json:"last_watched_at"`
		} `json:"episodes"`
	} `json:"seasons"`
}

// Watched lists everything watched of one kind ("movies" or "shows").
func (c *Client) Watched(ctx context.Context, access, kind string) ([]Watched, error) {
	var out []Watched
	err := c.call(ctx, access, http.MethodGet, "/sync/watched/"+kind, nil, nil, &out)
	return out, err
}

// Titles is the body of the history and watchlist writes. BingeCat turns
// down fields it doesn't know, so titles go by ID alone.
type Titles struct {
	Movies []Item `json:"movies,omitempty"`
	Shows  []Item `json:"shows,omitempty"`
	// Episodes are plays with their own dates (history only).
	Episodes []Play `json:"episodes,omitempty"`
}

// Play is one episode watched.
type Play struct {
	Show      Item   `json:"show"`
	Season    int    `json:"season"`
	Number    int    `json:"number"`
	WatchedAt string `json:"watched_at,omitempty"`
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
	Number int `json:"number"`
}

// AddHistory adds plays. A repeat counts as another play, so a call whose
// outcome isn't known must not be sent again.
func (c *Client) AddHistory(ctx context.Context, access string, t Titles) error {
	return c.call(ctx, access, http.MethodPost, "/sync/history", nil, t, nil)
}

func (c *Client) RemoveHistory(ctx context.Context, access string, t Titles) error {
	return c.call(ctx, access, http.MethodPost, "/sync/history/remove", nil, t, nil)
}

// Listed is one title on the watchlist or a list.
type Listed struct {
	ListedAt string `json:"listed_at"`
	Position int    `json:"position"`
	Movie    *Media `json:"movie"`
	Show     *Media `json:"show"`
}

// Watchlist lists the watchlist's movies or shows, newest first.
func (c *Client) Watchlist(ctx context.Context, access, kind string) ([]Listed, error) {
	var out []Listed
	err := c.call(ctx, access, http.MethodGet, "/sync/watchlist/"+kind+"/added/desc", nil, nil, &out)
	return out, err
}

func (c *Client) AddWatchlist(ctx context.Context, access string, t Titles) error {
	return c.call(ctx, access, http.MethodPost, "/sync/watchlist", nil, t, nil)
}

func (c *Client) RemoveWatchlist(ctx context.Context, access string, t Titles) error {
	return c.call(ctx, access, http.MethodPost, "/sync/watchlist/remove", nil, t, nil)
}

// List is one of an account's lists; Ref names it ("internal:12").
type List struct {
	Ref   string `json:"ref"`
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Items int    `json:"item_count"`
}

const pageSize, maxPages = 100, 50

// Lists lists every list of the account.
func (c *Client) Lists(ctx context.Context, access string, profile int) ([]List, error) {
	var out []List
	for page := 1; page <= maxPages; page++ {
		var raw json.RawMessage
		q := url.Values{"scope": {"account"}, "page": {strconv.Itoa(page)}, "limit": {strconv.Itoa(pageSize)}}
		if err := c.call(ctx, access, http.MethodGet, "/profiles/"+strconv.Itoa(profile)+"/lists", q, nil, &raw); err != nil {
			return nil, err
		}
		var got []List
		if json.Unmarshal(raw, &got) != nil {
			var w struct {
				Lists []List `json:"lists"`
			}
			if err := json.Unmarshal(raw, &w); err != nil {
				return nil, err
			}
			got = w.Lists
		}
		out = append(out, got...)
		if len(got) < pageSize {
			break
		}
	}
	return out, nil
}

// ListItems lists a list's titles in its order, up to limit.
func (c *Client) ListItems(ctx context.Context, access, ref string, limit int) ([]Listed, error) {
	var out []Listed
	for page := 1; page <= maxPages && len(out) < limit; page++ {
		var got struct {
			Items []Listed `json:"items"`
		}
		q := url.Values{"page": {strconv.Itoa(page)}, "limit": {strconv.Itoa(pageSize)}}
		if err := c.call(ctx, access, http.MethodGet, "/lists/"+url.PathEscape(ref)+"/items", q, nil, &got); err != nil {
			return nil, err
		}
		out = append(out, got.Items...)
		if len(got.Items) < pageSize {
			break
		}
	}
	return out[:min(len(out), limit)], nil
}

type StatusError struct {
	Code int
	Body string
}

func (e *StatusError) Error() string {
	switch e.Code {
	case http.StatusTooManyRequests:
		return "BingeCat says this account has made too many requests for now"
	case http.StatusForbidden:
		return "BingeCat didn't allow that. Unlink the account and link it again"
	}
	return fmt.Sprintf("bingecat %d: %s", e.Code, e.Body)
}

func (c *Client) call(ctx context.Context, access, method, path string, q url.Values, body, out any) error {
	u := c.base() + "/api/v1" + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return err
	}
	c.headers(req)
	req.Header.Set("Authorization", "Bearer "+access)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return ErrUnauthorized
	}
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return &StatusError{Code: resp.StatusCode, Body: strings.TrimSpace(string(b))}
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(out)
}

func firstOf(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}
