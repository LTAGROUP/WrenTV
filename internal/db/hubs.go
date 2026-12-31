package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// ---------- hubs ----------

// ShelfDef is one row of titles inside a hub.
type ShelfDef struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Source is "discover" (TMDB's catalog, filtered), "chart" (a TMDB
	// chart), "library" (the server's own items, filtered by Rules) or
	// "collection" (a collection's titles, by CollectionID).
	Source    string `json:"source"`
	MediaType string `json:"mediaType,omitempty"` // "movie" or "show"
	// Sort is "popular", "top_rated", "new" or "airing" for discover, and a library
	// sort ("added", "rating", "title", "year") for library shelves.
	Sort         string          `json:"sort,omitempty"`
	Chart        string          `json:"chart,omitempty"`
	GenreIDs     []int           `json:"genreIds,omitempty"`  // TMDB genres (any of)
	Providers    []int           `json:"providers,omitempty"` // TMDB watch providers (any of)
	Networks     []int           `json:"networks,omitempty"`  // TMDB TV networks (any of)
	Rules        CollectionRules `json:"rules,omitempty"`
	CollectionID string          `json:"collectionId,omitempty"`
	Ranked       bool            `json:"ranked,omitempty"`
}

// Hub is a destination with its own shelves: a genre, a streaming service, a TV channel
// or anything an admin puts together.
type Hub struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	Kind         string     `json:"kind"` // "genre", "service", "channel" or "custom"
	Tagline      string     `json:"tagline"`
	BackdropPath string     `json:"backdropPath,omitempty"`
	LogoPath     string     `json:"logoPath,omitempty"`
	Color        string     `json:"color,omitempty"` // "#rrggbb" behind the tile
	Shelves      []ShelfDef `json:"shelves"`
	CreatedAt    int64      `json:"createdAt"`
	UpdatedAt    int64      `json:"updatedAt"`
}

// HubCategory groups hubs into one row of tiles.
type HubCategory struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Style     string   `json:"style"` // "tiles" (artwork) or "logos"
	HubIDs    []string `json:"hubIds"`
	CreatedAt int64    `json:"createdAt"`
	UpdatedAt int64    `json:"updatedAt"`
}

func scanHub(r interface{ Scan(...any) error }) (*Hub, error) {
	h := &Hub{}
	var shelves string
	err := r.Scan(&h.ID, &h.Name, &h.Kind, &h.Tagline, &h.BackdropPath, &h.LogoPath, &h.Color, &shelves, &h.CreatedAt, &h.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(shelves), &h.Shelves)
	if h.Shelves == nil {
		h.Shelves = []ShelfDef{}
	}
	return h, nil
}

const hubCols = `id, name, kind, tagline, backdrop_path, logo_path, color, shelves, created_at, updated_at`

func (d *DB) ListHubs(ctx context.Context) ([]*Hub, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+hubCols+` FROM hubs ORDER BY kind, name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Hub{}
	for rows.Next() {
		h, err := scanHub(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func (d *DB) GetHub(ctx context.Context, id string) (*Hub, error) {
	return scanHub(d.QueryRowContext(ctx, `SELECT `+hubCols+` FROM hubs WHERE id=?`, id))
}

func (d *DB) SaveHub(ctx context.Context, h *Hub) error {
	now := Now()
	if h.ID == "" {
		h.ID = NewID()
		h.CreatedAt = now
	}
	h.UpdatedAt = now
	if h.Shelves == nil {
		h.Shelves = []ShelfDef{}
	}
	shelves, _ := json.Marshal(h.Shelves)
	_, err := d.ExecContext(ctx, `INSERT INTO hubs (`+hubCols+`) VALUES (?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name, kind=excluded.kind, tagline=excluded.tagline, backdrop_path=excluded.backdrop_path,
		logo_path=excluded.logo_path, color=excluded.color, shelves=excluded.shelves, updated_at=excluded.updated_at`,
		h.ID, h.Name, h.Kind, h.Tagline, h.BackdropPath, h.LogoPath, h.Color, string(shelves), h.CreatedAt, h.UpdatedAt)
	return err
}

// DeleteHub removes a hub and takes it out of every category.
func (d *DB) DeleteHub(ctx context.Context, id string) error {
	if _, err := d.ExecContext(ctx, `DELETE FROM hubs WHERE id=?`, id); err != nil {
		return err
	}
	cs, err := d.ListHubCategories(ctx)
	if err != nil {
		return err
	}
	for _, c := range cs {
		kept := []string{}
		for _, h := range c.HubIDs {
			if h != id {
				kept = append(kept, h)
			}
		}
		if len(kept) != len(c.HubIDs) {
			c.HubIDs = kept
			if err := d.SaveHubCategory(ctx, c); err != nil {
				return err
			}
		}
	}
	return nil
}

const hubCategoryCols = `id, name, style, hub_ids, created_at, updated_at`

func scanHubCategory(r interface{ Scan(...any) error }) (*HubCategory, error) {
	c := &HubCategory{}
	var ids string
	err := r.Scan(&c.ID, &c.Name, &c.Style, &ids, &c.CreatedAt, &c.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(ids), &c.HubIDs)
	if c.HubIDs == nil {
		c.HubIDs = []string{}
	}
	return c, nil
}

func (d *DB) ListHubCategories(ctx context.Context) ([]*HubCategory, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+hubCategoryCols+` FROM hub_categories ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*HubCategory{}
	for rows.Next() {
		c, err := scanHubCategory(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (d *DB) GetHubCategory(ctx context.Context, id string) (*HubCategory, error) {
	return scanHubCategory(d.QueryRowContext(ctx, `SELECT `+hubCategoryCols+` FROM hub_categories WHERE id=?`, id))
}

func (d *DB) SaveHubCategory(ctx context.Context, c *HubCategory) error {
	now := Now()
	if c.ID == "" {
		c.ID = NewID()
		c.CreatedAt = now
	}
	c.UpdatedAt = now
	if c.HubIDs == nil {
		c.HubIDs = []string{}
	}
	ids, _ := json.Marshal(c.HubIDs)
	_, err := d.ExecContext(ctx, `INSERT INTO hub_categories (`+hubCategoryCols+`) VALUES (?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name, style=excluded.style, hub_ids=excluded.hub_ids, updated_at=excluded.updated_at`,
		c.ID, c.Name, c.Style, string(ids), c.CreatedAt, c.UpdatedAt)
	return err
}

func (d *DB) DeleteHubCategory(ctx context.Context, id string) error {
	_, err := d.ExecContext(ctx, `DELETE FROM hub_categories WHERE id=?`, id)
	return err
}

// ---------- layouts ----------

// LayoutEntry is one row of a page's layout.
type LayoutEntry struct {
	// Type is "shelf" (a built-in row, by Ref), "hub", "category" or
	// "collection" (by ID in Ref).
	Type   string `json:"type"`
	Ref    string `json:"ref"`
	Hidden bool   `json:"hidden,omitempty"`
	// Options is when and for whom the row shows, and what it's called.
	Options *RowOptions `json:"options,omitempty"`
	// Mine is set on a row for a catalog of the viewer's own, not saved.
	Mine bool `json:"-"`
}

// RowOptions are one row's own rules.
type RowOptions struct {
	Audience *Audience    `json:"audience,omitempty"`
	Schedule *RowSchedule `json:"schedule,omitempty"`
	// MinItems hides the row when it has fewer titles than this.
	MinItems int `json:"minItems,omitempty"`
	// Title replaces the row's own name.
	Title string `json:"title,omitempty"`
}

// RowSchedule is when a row shows. Every part that's set must match.
type RowSchedule struct {
	From     string `json:"from,omitempty"` // "MM-DD", may wrap the new year
	Until    string `json:"until,omitempty"`
	Weekdays []int  `json:"weekdays,omitempty"` // 0 is Sunday
	// StartHour and EndHour are 0-24, and may wrap midnight; equal means
	// all day. EndHour is not included.
	StartHour int `json:"startHour,omitempty"`
	EndHour   int `json:"endHour,omitempty"`
}

// ActiveAt reports whether the schedule includes t.
func (s *RowSchedule) ActiveAt(t time.Time) bool {
	if s == nil {
		return true
	}
	if !(&Collection{VisibleFrom: s.From, VisibleUntil: s.Until}).ActiveOn(t) {
		return false
	}
	if len(s.Weekdays) > 0 && !slices.Contains(s.Weekdays, int(t.Weekday())) {
		return false
	}
	h := t.Hour()
	switch {
	case s.StartHour == s.EndHour:
		return true
	case s.StartHour < s.EndHour:
		return h >= s.StartHour && h < s.EndHour
	}
	return h >= s.StartHour || h < s.EndHour
}

// Layout returns the rows saved for a page ("home", "movies", "shows",
// "library:<id>"): the user's own when userID is set, the admin's default
// when it's empty. ok is false when none was saved.
func (d *DB) Layout(ctx context.Context, scope, userID string) (entries []LayoutEntry, ok bool, err error) {
	var body string
	err = d.QueryRowContext(ctx, `SELECT entries FROM layouts WHERE scope=? AND user_id=?`, scope, userID).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	_ = json.Unmarshal([]byte(body), &entries)
	if entries == nil {
		entries = []LayoutEntry{}
	}
	return entries, true, nil
}

func (d *DB) SetLayout(ctx context.Context, scope, userID string, entries []LayoutEntry) error {
	if entries == nil {
		entries = []LayoutEntry{}
	}
	body, _ := json.Marshal(entries)
	_, err := d.ExecContext(ctx, `INSERT INTO layouts (scope, user_id, entries, updated_at) VALUES (?,?,?,?)
		ON CONFLICT(scope, user_id) DO UPDATE SET entries=excluded.entries, updated_at=excluded.updated_at`, scope, userID, string(body), Now())
	return err
}

// ResetLayout forgets a saved layout, so the page falls back to the next one
// (a user's to the admin's default, the default to the built-in rows).
func (d *DB) ResetLayout(ctx context.Context, scope, userID string) error {
	_, err := d.ExecContext(ctx, `DELETE FROM layouts WHERE scope=? AND user_id=?`, scope, userID)
	return err
}

// SavedLayout is one stored page: whose it is ("" is everyone's default).
type SavedLayout struct {
	Scope, UserID string
	Entries       []LayoutEntry
}

// AllLayouts lists every saved layout, to say where a collection is shown.
func (d *DB) AllLayouts(ctx context.Context) ([]SavedLayout, error) {
	rows, err := d.QueryContext(ctx, `SELECT scope, user_id, entries FROM layouts ORDER BY scope, user_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SavedLayout
	for rows.Next() {
		var l SavedLayout
		var body string
		if err := rows.Scan(&l.Scope, &l.UserID, &body); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(body), &l.Entries)
		out = append(out, l)
	}
	return out, rows.Err()
}

// ---------- seeded hubs ----------

// genreSeed is a starter genre hub: its TMDB genres for movies and shows
// and the names the library tags it with.
type genreSeed struct {
	id, name, tagline string
	movie, show       int
	tags              []string
}

var genreSeeds = []genreSeed{
	{"action", "Action", "Chases, fights and big set pieces.", 28, 10759, []string{"Action", "Action & Adventure"}},
	{"comedy", "Comedy", "Something to laugh at.", 35, 35, []string{"Comedy"}},
	{"drama", "Drama", "Stories that stay with you.", 18, 18, []string{"Drama"}},
	{"scifi", "Sci-Fi", "Other worlds, other times.", 878, 10765, []string{"Science Fiction", "Sci-Fi & Fantasy"}},
	{"horror", "Horror", "Lights off.", 27, 0, []string{"Horror"}},
	{"thriller", "Thriller", "Edge of your seat.", 53, 0, []string{"Thriller"}},
	{"crime", "Crime", "Heists, detectives and the people they chase.", 80, 80, []string{"Crime"}},
	{"animation", "Animation", "Drawn, modelled and stop-motion.", 16, 16, []string{"Animation"}},
	{"documentary", "Documentary", "True stories.", 99, 99, []string{"Documentary"}},
	{"family", "Family", "For everyone on the couch.", 10751, 10751, []string{"Family"}},
}

// serviceSeeds are starter streaming-service hubs, by TMDB watch provider.
var serviceSeeds = []struct {
	id, name, color string
	provider        int
}{
	{"netflix", "Netflix", "#b20710", 8},
	{"prime", "Prime Video", "#0f79af", 9},
	{"disney", "Disney+", "#0b1f5c", 337},
	{"max", "Max", "#002be7", 1899},
	{"hulu", "Hulu", "#118a4f", 15},
	{"appletv", "Apple TV+", "#2b2b2b", 350},
	{"paramount", "Paramount+", "#0064ff", 531},
	{"peacock", "Peacock", "#3a3a3a", 386},
}

// channelSeeds are starter TV channel hubs, by TMDB network.
var channelSeeds = []struct {
	id, name, color string
	network         int
}{
	{"hgtv", "HGTV", "#0a7d8c", 210},
	{"discovery", "Discovery", "#1b4fa0", 64},
	{"food-network", "Food Network", "#c8202f", 143},
	{"tlc", "TLC", "#b3123f", 84},
	{"history", "History", "#8a6a1f", 65},
	{"ae", "A&E", "#2f3b52", 129},
	{"national-geographic", "National Geographic", "#a88400", 43},
	{"animal-planet", "Animal Planet", "#0b6fb8", 91},
	{"travel-channel", "Travel Channel", "#1f7a63", 209},
	{"investigation-discovery", "Investigation Discovery", "#8c1d1d", 244},
	{"bravo", "Bravo", "#1d5fa8", 74},
	{"hallmark", "Hallmark Channel", "#5b2a86", 384},
	{"lifetime", "Lifetime", "#a3214f", 34},
	{"amc", "AMC", "#3a3a3a", 174},
	{"fx", "FX", "#2b2b2b", 88},
	{"usa", "USA Network", "#24508f", 30},
	{"tnt", "TNT", "#a07d1c", 41},
	{"tbs", "TBS", "#4b2a9a", 68},
	{"syfy", "Syfy", "#5a2d91", 77},
	{"comedy-central", "Comedy Central", "#a88a00", 47},
	{"cartoon-network", "Cartoon Network", "#3a3a3a", 56},
	{"nickelodeon", "Nickelodeon", "#d9600a", 13},
	{"disney-channel", "Disney Channel", "#1266b0", 54},
	{"abc", "ABC", "#2b2b2b", 2},
	{"cbs", "CBS", "#14459c", 16},
	{"nbc", "NBC", "#4a3a8c", 6},
	{"fox", "FOX", "#1b3f77", 19},
	{"cw", "The CW", "#0d7a44", 71},
	{"pbs", "PBS", "#2638c4", 14},
}

func genreShelves(g genreSeed) []ShelfDef {
	shelves := []ShelfDef{{ID: "popular-movies", Title: "Popular " + g.name + " Movies", Source: "discover", MediaType: "movie", Sort: "popular", GenreIDs: []int{g.movie}}}
	if g.show > 0 {
		shelves = append(shelves, ShelfDef{ID: "popular-shows", Title: "Popular " + g.name + " Series", Source: "discover", MediaType: "show", Sort: "popular", GenreIDs: []int{g.show}})
	}
	return append(shelves,
		ShelfDef{ID: "library", Title: "In Your Library", Source: "library", Sort: "added", Rules: CollectionRules{Genres: g.tags}},
		ShelfDef{ID: "top-movies", Title: "Top Rated " + g.name, Source: "discover", MediaType: "movie", Sort: "top_rated", GenreIDs: []int{g.movie}, Ranked: true},
		ShelfDef{ID: "new-movies", Title: "New " + g.name + " Releases", Source: "discover", MediaType: "movie", Sort: "new", GenreIDs: []int{g.movie}},
	)
}

func serviceShelves(name string, provider int) []ShelfDef {
	p := []int{provider}
	return []ShelfDef{
		{ID: "popular-movies", Title: "Popular Movies on " + name, Source: "discover", MediaType: "movie", Sort: "popular", Providers: p},
		{ID: "popular-shows", Title: "Popular Series on " + name, Source: "discover", MediaType: "show", Sort: "popular", Providers: p},
		{ID: "new-movies", Title: "New Movies", Source: "discover", MediaType: "movie", Sort: "new", Providers: p},
		{ID: "new-shows", Title: "New Series", Source: "discover", MediaType: "show", Sort: "new", Providers: p},
		{ID: "top-movies", Title: "Top Rated Movies", Source: "discover", MediaType: "movie", Sort: "top_rated", Providers: p, Ranked: true},
		{ID: "top-shows", Title: "Top Rated Series", Source: "discover", MediaType: "show", Sort: "top_rated", Providers: p, Ranked: true},
	}
}

func channelShelves(name string, network int) []ShelfDef {
	n := []int{network}
	return []ShelfDef{
		{ID: "popular-shows", Title: "Popular on " + name, Source: "discover", MediaType: "show", Sort: "popular", Networks: n},
		{ID: "airing-shows", Title: "New Episodes", Source: "discover", MediaType: "show", Sort: "airing", Networks: n},
		{ID: "new-shows", Title: "New Series", Source: "discover", MediaType: "show", Sort: "new", Networks: n},
		{ID: "top-shows", Title: "Top Rated Series", Source: "discover", MediaType: "show", Sort: "top_rated", Networks: n, Ranked: true},
	}
}

// Seeded category IDs, used by the built-in home layout.
const (
	GenresCategoryID   = "genres"
	ServicesCategoryID = "streaming-services"
	ChannelsCategoryID = "tv-channels"
)

// seedHubsSQL inserts the starter genre and streaming-service hubs and
// their two categories. Admins can change or delete them afterwards.
func seedHubsSQL() string {
	q := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
	js := func(v any) string { b, _ := json.Marshal(v); return q(string(b)) }
	var b strings.Builder
	var genres, services []string
	for _, g := range genreSeeds {
		id := "genre-" + g.id
		genres = append(genres, id)
		fmt.Fprintf(&b, "INSERT INTO hubs (%s) VALUES (%s,%s,'genre',%s,'','','',%s,strftime('%%s','now'),strftime('%%s','now'));\n",
			hubCols, q(id), q(g.name), q(g.tagline), js(genreShelves(g)))
	}
	for _, s := range serviceSeeds {
		id := "service-" + s.id
		services = append(services, id)
		fmt.Fprintf(&b, "INSERT INTO hubs (%s) VALUES (%s,%s,'service',%s,'','',%s,%s,strftime('%%s','now'),strftime('%%s','now'));\n",
			hubCols, q(id), q(s.name), q("What's on "+s.name+"."), q(s.color), js(serviceShelves(s.name, s.provider)))
	}
	fmt.Fprintf(&b, "INSERT INTO hub_categories (%s) VALUES (%s,'Genres','tiles',%s,strftime('%%s','now'),strftime('%%s','now'));\n",
		hubCategoryCols, q(GenresCategoryID), js(genres))
	fmt.Fprintf(&b, "INSERT INTO hub_categories (%s) VALUES (%s,'Streaming Services','logos',%s,strftime('%%s','now'),strftime('%%s','now'));\n",
		hubCategoryCols, q(ServicesCategoryID), js(services))
	return b.String()
}

// seedChannelsSQL inserts the starter TV channel hubs and their category,
// and puts the row right after the streaming services on pages whose layout
// was saved before it existed (hidden where that row is hidden).
func seedChannelsSQL() string {
	q := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
	js := func(v any) string { b, _ := json.Marshal(v); return q(string(b)) }
	var b strings.Builder
	var channels []string
	for _, c := range channelSeeds {
		id := "channel-" + c.id
		channels = append(channels, id)
		fmt.Fprintf(&b, "INSERT OR IGNORE INTO hubs (%s) VALUES (%s,%s,'channel',%s,'','',%s,%s,strftime('%%s','now'),strftime('%%s','now'));\n",
			hubCols, q(id), q(c.name), q("Shows from "+c.name+"."), q(c.color), js(channelShelves(c.name, c.network)))
	}
	fmt.Fprintf(&b, "INSERT OR IGNORE INTO hub_categories (%s) VALUES (%s,'TV Channels','logos',%s,strftime('%%s','now'),strftime('%%s','now'));\n",
		hubCategoryCols, q(ChannelsCategoryID), js(channels))
	for _, hidden := range []bool{false, true} {
		one := func(ref string) string {
			e, _ := json.Marshal(LayoutEntry{Type: "category", Ref: ref, Hidden: hidden})
			return string(e)
		}
		services := one(ServicesCategoryID)
		fmt.Fprintf(&b, "UPDATE layouts SET entries=REPLACE(entries,%s,%s) WHERE entries NOT LIKE '%%\"%s\"%%';\n",
			q(services), q(services+","+one(ChannelsCategoryID)), ChannelsCategoryID)
	}
	return b.String()
}
