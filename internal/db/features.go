package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
)

// ---------- user preferences ----------

// Prefs follow the account to every device that uses this server.
type Prefs struct {
	// AudioLanguage is an ISO 639-1 code ("en"); empty keeps the file's default track.
	AudioLanguage string `json:"audioLanguage"`
	// SubtitleLanguage turns subtitles on in this language ("fr"); empty is off.
	SubtitleLanguage string `json:"subtitleLanguage"`
	// ForcedSubtitles shows a forced track (one covering only foreign-language
	// lines) when no other subtitles are on.
	ForcedSubtitles bool `json:"forcedSubtitles"`
	// ForeignAudioSubtitles turns on subtitles in the audio language when a
	// title plays in another language.
	ForeignAudioSubtitles bool `json:"foreignAudioSubtitles"`
	// WatchedPercent is how far into a movie or episode (50–98) playback must
	// get before it counts as watched.
	WatchedPercent int `json:"watchedPercent"`
	// ContinueAfter is how many seconds (10–1800) of a movie or episode
	// must be watched before it's on Continue Watching.
	ContinueAfter int `json:"continueAfter"`
	// PosterSize scales posters in every app: "small", "medium" or "large".
	PosterSize string `json:"posterSize"`
	// HideWatched leaves what's been watched off the watchlist page.
	HideWatched bool `json:"hideWatched"`
}

// DefaultWatchedPercent is the watched threshold for users who haven't set one.
const DefaultWatchedPercent = 90

// DefaultContinueAfter is the Continue Watching threshold, in seconds, for
// users who haven't set one.
const DefaultContinueAfter = 30

func DefaultPrefs() Prefs {
	return Prefs{AudioLanguage: "en", ForcedSubtitles: true, ForeignAudioSubtitles: true, WatchedPercent: DefaultWatchedPercent, ContinueAfter: DefaultContinueAfter, HideWatched: true, PosterSize: "medium"}
}

// ContinueAfterSeconds is how far in a title must be to be on Continue Watching.
func (p Prefs) ContinueAfterSeconds() int {
	if p.ContinueAfter < 10 || p.ContinueAfter > 1800 {
		return DefaultContinueAfter
	}
	return p.ContinueAfter
}

// WatchedAt is the fraction of the runtime that counts as watched.
func (p Prefs) WatchedAt() float64 {
	if p.WatchedPercent < 50 || p.WatchedPercent > 98 {
		return DefaultWatchedPercent / 100.0
	}
	return float64(p.WatchedPercent) / 100
}

func (d *DB) GetPrefs(ctx context.Context, userID string) (Prefs, error) {
	p := DefaultPrefs()
	var body string
	err := d.QueryRowContext(ctx, `SELECT body FROM user_prefs WHERE user_id=?`, userID).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	_ = json.Unmarshal([]byte(body), &p)
	return p, nil
}

func (d *DB) SetPrefs(ctx context.Context, userID string, p Prefs) error {
	b, _ := json.Marshal(p)
	_, err := d.ExecContext(ctx, `INSERT INTO user_prefs (user_id, body, updated_at) VALUES (?,?,?)
		ON CONFLICT(user_id) DO UPDATE SET body=excluded.body, updated_at=excluded.updated_at`, userID, string(b), Now())
	return err
}

// ---------- collections ----------

// CollectionRules drive smart collections (library filters) and TMDB
// collections (an external source matched against the library).
type CollectionRules struct {
	// Smart
	Kind           string   `json:"kind,omitempty"` // "movie", "show" or "" for both
	Genres         []string `json:"genres,omitempty"`
	ExcludeGenres  []string `json:"excludeGenres,omitempty"`
	YearFrom       int      `json:"yearFrom,omitempty"`
	YearTo         int      `json:"yearTo,omitempty"`
	MinRating      float64  `json:"minRating,omitempty"`
	ContentRatings []string `json:"contentRatings,omitempty"`
	AddedDays      int      `json:"addedDays,omitempty"`
	Unwatched      bool     `json:"unwatched,omitempty"`
	MinHeight      int      `json:"minHeight,omitempty"`
	HDR            bool     `json:"hdr,omitempty"`
	TitleContains  string   `json:"titleContains,omitempty"`
	// MaxMinutes keeps titles no longer than this (short films).
	MaxMinutes int `json:"maxMinutes,omitempty"`

	// TMDB: "collection" (a franchise), "list", "trending", "popular",
	// "top_rated", "now_playing", "upcoming", "airing". Outside TMDB:
	// "mdblist", "simkl", "trakt", "letterboxd", "anilist" and "stremio",
	// named by SourceRef. "person" is one person's films and shows: SourceID
	// is the TMDB person and SourceRef "directing" or "acting".
	Source    string `json:"source,omitempty"`
	SourceID  int    `json:"sourceId,omitempty"`
	MediaType string `json:"mediaType,omitempty"` // "movie" or "show" for chart sources
	// SourceRef names an MDBList list ("user/list" or its URL), a Simkl
	// chart ("trending/movies/week") or watchlist ("watchlist/plantowatch"),
	// or a Trakt chart ("trending/movies") or "watchlist". With "mdblist" and
	// "bingecat", "watchlist" and "list:<id>" are the linked account's.
	SourceRef string `json:"sourceRef,omitempty"`
	// SimklUser is whose linked account a watchlist or an account's own list
	// comes from, on any tracker.
	SimklUser string `json:"simklUser,omitempty"`
}

// IsWatchlist: the source is read with a user's linked account: a watchlist,
// or one of their own MDBList or BingeCat lists ("list:<id>").
func (ru CollectionRules) IsWatchlist() bool {
	if ru.Source == MDBList || ru.Source == Bingecat {
		return ru.SourceRef == "watchlist" || strings.HasPrefix(ru.SourceRef, "list:")
	}
	return (ru.Source == "simkl" && strings.HasPrefix(ru.SourceRef, "watchlist/")) ||
		(ru.Source == "trakt" && ru.SourceRef == "watchlist")
}

// Audience is which viewers something is for. Nil means everyone.
type Audience struct {
	Mode    string   `json:"mode"` // "everyone", "only" or "except"
	UserIDs []string `json:"userIds,omitempty"`
}

// Includes reports whether a viewer is in the audience, given their own ID
// and their account's: naming an account means everyone on it, naming a
// profile only that one.
func (a *Audience) Includes(ids ...string) bool {
	if a == nil {
		return true
	}
	switch a.Mode {
	case "only":
		return a.names(ids)
	case "except":
		return !a.names(ids)
	}
	return true
}

func (a *Audience) names(ids []string) bool {
	return slices.ContainsFunc(ids, func(id string) bool { return id != "" && slices.Contains(a.UserIDs, id) })
}

// CollectionSource is one more source combined into a list collection.
type CollectionSource struct {
	Source    string `json:"source"`
	SourceID  int    `json:"sourceId,omitempty"`
	SourceRef string `json:"sourceRef,omitempty"`
	MediaType string `json:"mediaType,omitempty"`
	SimklUser string `json:"simklUser,omitempty"`
}

// CollectionExclude is what a collection leaves out.
type CollectionExclude struct {
	// Items are "movie:<tmdbId>", "show:<tmdbId>" or library item IDs.
	Items  []string `json:"items,omitempty"`
	Genres []string `json:"genres,omitempty"`
	// GenreIDs are TMDB's IDs for Genres, worked out when saved, for titles
	// the library doesn't have.
	GenreIDs []int `json:"genreIds,omitempty"`
}

// CollectionOptions is everything about a collection beyond its main rule.
type CollectionOptions struct {
	Sources []CollectionSource `json:"sources,omitempty"`
	Exclude *CollectionExclude `json:"exclude,omitempty"`
	// RefreshHours is how often a list is re-read; 0 is every 12 hours.
	RefreshHours int       `json:"refreshHours,omitempty"`
	Audience     *Audience `json:"audience,omitempty"`
	// WatchOrder keeps the list's own order and starts its rows at the
	// viewer's first unwatched title.
	WatchOrder bool `json:"watchOrder,omitempty"`
}

// CollectionTitle is one entry of a TMDB-sourced collection, in source order.
type CollectionTitle struct {
	TMDBID     int    `json:"tmdbId"`
	MediaType  string `json:"mediaType"`
	Title      string `json:"title"`
	Year       int    `json:"year,omitempty"`
	PosterPath string `json:"posterPath,omitempty"`
	// BackdropPath and GenreIDs come from TMDB lists and charts.
	BackdropPath string `json:"backdropPath,omitempty"`
	GenreIDs     []int  `json:"genreIds,omitempty"`
	Adult        bool   `json:"adult,omitempty"`
}

type Collection struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Description  string          `json:"description"`
	Kind         string          `json:"kind"`
	Rules        CollectionRules `json:"rules"`
	LibraryID    string          `json:"libraryId,omitempty"`
	PosterPath   string          `json:"posterPath,omitempty"`
	BackdropPath string          `json:"backdropPath,omitempty"`
	Sort         string          `json:"sort"`
	ItemLimit    int             `json:"itemLimit"`
	ShowOnHome   bool            `json:"showOnHome"`
	HomeOrder    int             `json:"homeOrder"`
	ShowMissing  bool            `json:"showMissing"`
	// ShowInLibrary puts the collection as a row on its library's page,
	// ordered by LibraryOrder.
	ShowInLibrary bool              `json:"showInLibrary"`
	LibraryOrder  int               `json:"libraryOrder"`
	VisibleFrom   string            `json:"visibleFrom"` // "MM-DD", empty = always
	VisibleUntil  string            `json:"visibleUntil"`
	Titles        []CollectionTitle `json:"-"`
	// HideAdult is set where adult titles are turned off: they stay in Titles,
	// marked, and are left out of what's shown.
	HideAdult bool   `json:"-"`
	SyncedAt  int64  `json:"syncedAt"`
	SyncError string `json:"syncError,omitempty"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt"`
	// Options is nil when empty, and left out of viewers' responses.
	Options *CollectionOptions `json:"options,omitempty"`

	// OwnerID is the user a personal catalog belongs to, the only one who sees
	// it. Mine says as much to their apps.
	OwnerID string `json:"-"`
	Mine    bool   `json:"mine,omitempty"`

	// Filled by handlers.
	ItemCount int  `json:"itemCount"`
	Active    bool `json:"active"`
	// Group is the shelf the collection sits on: "Collections",
	// "Franchises", "Lists", "Charts" or "Smart Collections".
	Group string `json:"group,omitempty"`
	// Posters are its first few titles', for its tile. Only lists have them.
	Posters []string `json:"posters,omitempty"`
}

// MyCatalogs is the shelf of the catalogs a viewer added for themselves.
const MyCatalogs = "My Catalogs"

// collectionGroups is the order shelves of collections are shown in.
var collectionGroups = []string{MyCatalogs, "Collections", "Franchises", "Lists", "Charts", "Smart Collections"}

// GroupOf names the shelf a collection belongs on.
func (c *Collection) GroupOf() string {
	switch {
	case c.OwnerID != "":
		return MyCatalogs
	case c.Kind == "smart":
		return "Smart Collections"
	case c.Kind != "tmdb":
		return "Collections"
	case c.Rules.Source == "collection":
		return "Franchises"
	case c.Rules.Source == "list" || c.Rules.Source == "mdblist", c.Rules.IsWatchlist():
		return "Lists"
	}
	return "Charts"
}

// GroupRank orders collections by their shelf.
func GroupRank(group string) int {
	for i, g := range collectionGroups {
		if g == group {
			return i
		}
	}
	return len(collectionGroups)
}

// Opts is the collection's options, never nil.
func (c *Collection) Opts() CollectionOptions {
	if c.Options == nil {
		return CollectionOptions{}
	}
	return *c.Options
}

// For reports whether the collection's audience includes a viewer.
func (c *Collection) For(ids ...string) bool { return c.Opts().Audience.Includes(ids...) }

// ActiveOn reports whether the visibility window (which may wrap the new
// year, e.g. 12-01 to 01-06) includes t.
func (c *Collection) ActiveOn(t time.Time) bool {
	if c.VisibleFrom == "" || c.VisibleUntil == "" {
		return true
	}
	md := t.Format("01-02")
	if c.VisibleFrom <= c.VisibleUntil {
		return md >= c.VisibleFrom && md <= c.VisibleUntil
	}
	return md >= c.VisibleFrom || md <= c.VisibleUntil
}

const collectionCols = `id, name, description, kind, rules, COALESCE(library_id,''), poster_path, backdrop_path, sort, item_limit,
	show_on_home, home_order, show_missing, visible_from, visible_until, titles, synced_at, sync_error, created_at, updated_at,
	show_in_library, library_order, options, COALESCE(owner_id,'')`

func scanCollection(r interface{ Scan(...any) error }) (*Collection, error) {
	c := &Collection{}
	var rules, titles, options string
	err := r.Scan(&c.ID, &c.Name, &c.Description, &c.Kind, &rules, &c.LibraryID, &c.PosterPath, &c.BackdropPath, &c.Sort, &c.ItemLimit,
		&c.ShowOnHome, &c.HomeOrder, &c.ShowMissing, &c.VisibleFrom, &c.VisibleUntil, &titles, &c.SyncedAt, &c.SyncError, &c.CreatedAt, &c.UpdatedAt,
		&c.ShowInLibrary, &c.LibraryOrder, &options, &c.OwnerID)
	c.Mine = c.OwnerID != ""
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(rules), &c.Rules)
	_ = json.Unmarshal([]byte(titles), &c.Titles)
	if options != "" && options != "{}" {
		var o CollectionOptions
		// Settings that can't be read mustn't open a restricted collection
		// to everyone.
		if json.Unmarshal([]byte(options), &o) != nil {
			o = CollectionOptions{Audience: &Audience{Mode: "only"}}
		}
		c.Options = &o
	}
	return c, nil
}

// ListCollections lists the server's collections, leaving out the catalogs
// people added for themselves.
func (d *DB) ListCollections(ctx context.Context) ([]*Collection, error) {
	return d.listCollections(ctx, `owner_id IS NULL`)
}

// CollectionsFor lists the server's collections and a user's own catalogs,
// their own first.
func (d *DB) CollectionsFor(ctx context.Context, userID string) ([]*Collection, error) {
	return d.listCollections(ctx, `owner_id IS NULL OR owner_id=?`, userID)
}

// CatalogsOf lists the catalogs a user added for themselves.
func (d *DB) CatalogsOf(ctx context.Context, userID string) ([]*Collection, error) {
	return d.listCollections(ctx, `owner_id=?`, userID)
}

// AllCollections lists every collection, whoever's, to refresh them.
func (d *DB) AllCollections(ctx context.Context) ([]*Collection, error) {
	return d.listCollections(ctx, `1`)
}

func (d *DB) listCollections(ctx context.Context, where string, args ...any) ([]*Collection, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+collectionCols+` FROM collections WHERE `+where+`
		ORDER BY owner_id IS NULL, home_order, name COLLATE NOCASE`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Collection
	for rows.Next() {
		c, err := scanCollection(rows)
		if err != nil {
			return nil, err
		}
		c.HideAdult = AdultHidden(ctx)
		out = append(out, c)
	}
	return out, rows.Err()
}

func (d *DB) GetCollection(ctx context.Context, id string) (*Collection, error) {
	c, err := scanCollection(d.QueryRowContext(ctx, `SELECT `+collectionCols+` FROM collections WHERE id=?`, id))
	if err == nil {
		c.HideAdult = AdultHidden(ctx)
	}
	return c, err
}

// OnlyAdult reports whether every title of a list is one it has to hide.
func (c *Collection) OnlyAdult() bool {
	return c.HideAdult && len(c.Titles) > 0 && !slices.ContainsFunc(c.Titles, func(t CollectionTitle) bool { return !t.Adult })
}

func (d *DB) CollectionByTMDB(ctx context.Context, source string, sourceID int) (*Collection, error) {
	cs, err := d.ListCollections(ctx)
	if err != nil {
		return nil, err
	}
	for _, c := range cs {
		if c.Kind == "tmdb" && c.Rules.Source == source && c.Rules.SourceID == sourceID {
			return c, nil
		}
	}
	return nil, ErrNotFound
}

func (d *DB) SaveCollection(ctx context.Context, c *Collection) error {
	now := Now()
	if c.ID == "" {
		c.ID = NewID()
		c.CreatedAt = now
	}
	c.UpdatedAt = now
	rules, _ := json.Marshal(c.Rules)
	if c.Titles == nil {
		c.Titles = []CollectionTitle{}
	}
	titles, _ := json.Marshal(c.Titles)
	options := []byte("{}")
	if c.Options != nil {
		options, _ = json.Marshal(c.Options)
	}
	_, err := d.ExecContext(ctx, `INSERT INTO collections (`+strings.NewReplacer("COALESCE(library_id,'')", "library_id", "COALESCE(owner_id,'')", "owner_id").Replace(collectionCols)+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name, description=excluded.description, kind=excluded.kind, rules=excluded.rules,
		library_id=excluded.library_id, poster_path=excluded.poster_path, backdrop_path=excluded.backdrop_path, sort=excluded.sort,
		item_limit=excluded.item_limit, show_on_home=excluded.show_on_home, home_order=excluded.home_order, show_missing=excluded.show_missing,
		visible_from=excluded.visible_from, visible_until=excluded.visible_until, titles=excluded.titles, synced_at=excluded.synced_at,
		sync_error=excluded.sync_error, updated_at=excluded.updated_at, show_in_library=excluded.show_in_library,
		library_order=excluded.library_order, options=excluded.options`,
		c.ID, c.Name, c.Description, c.Kind, string(rules), nullStr(c.LibraryID), c.PosterPath, c.BackdropPath, c.Sort, c.ItemLimit,
		c.ShowOnHome, c.HomeOrder, c.ShowMissing, c.VisibleFrom, c.VisibleUntil, string(titles), c.SyncedAt, c.SyncError, c.CreatedAt, c.UpdatedAt,
		c.ShowInLibrary, c.LibraryOrder, string(options), nullStr(c.OwnerID))
	return err
}

// SaveCollectionSync stores what a background refresh found, and nothing
// else, so it can't undo an edit made while it ran.
func (d *DB) SaveCollectionSync(ctx context.Context, c *Collection) error {
	if c.Titles == nil {
		c.Titles = []CollectionTitle{}
	}
	titles, _ := json.Marshal(c.Titles)
	_, err := d.ExecContext(ctx, `UPDATE collections SET titles=?, synced_at=?, sync_error=? WHERE id=?`,
		string(titles), c.SyncedAt, c.SyncError, c.ID)
	return err
}

// SetCatalog saves what a viewer can change of a catalog of theirs.
func (d *DB) SetCatalog(ctx context.Context, c *Collection) error {
	_, err := d.ExecContext(ctx, `UPDATE collections SET name=?, show_on_home=?, home_order=?, updated_at=? WHERE id=? AND owner_id=?`,
		c.Name, c.ShowOnHome, c.HomeOrder, Now(), c.ID, c.OwnerID)
	return err
}

func (d *DB) DeleteCollection(ctx context.Context, id string) error {
	_, err := d.ExecContext(ctx, `DELETE FROM collections WHERE id=?`, id)
	return err
}

// AddToCollection appends items to a manual collection (already-present items keep their place).
func (d *DB) AddToCollection(ctx context.Context, collectionID string, itemIDs []string) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var pos int
	_ = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(position),0) FROM collection_items WHERE collection_id=?`, collectionID).Scan(&pos)
	for _, id := range itemIDs {
		pos++
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO collection_items (collection_id, item_id, position, added_at) VALUES (?,?,?,?)`,
			collectionID, id, pos, Now()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (d *DB) RemoveFromCollection(ctx context.Context, collectionID, itemID string) error {
	_, err := d.ExecContext(ctx, `DELETE FROM collection_items WHERE collection_id=? AND item_id=?`, collectionID, itemID)
	return err
}

// ReorderCollection sets positions from the given order.
func (d *DB) ReorderCollection(ctx context.Context, collectionID string, itemIDs []string) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i, id := range itemIDs {
		if _, err := tx.ExecContext(ctx, `UPDATE collection_items SET position=? WHERE collection_id=? AND item_id=?`, i+1, collectionID, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// CollectionsWithItem lists manual collections containing an item.
func (d *DB) CollectionsWithItem(ctx context.Context, itemID string) ([]string, error) {
	rows, err := d.QueryContext(ctx, `SELECT collection_id FROM collection_items WHERE item_id=?`, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ---------- genres ----------

type GenreCount struct {
	Genre        string `json:"genre"`
	Count        int    `json:"count"`
	Movies       int    `json:"movies"`
	Shows        int    `json:"shows"`
	BackdropPath string `json:"backdropPath,omitempty"`
}

// GenreCounts lists every genre among movies and shows in the given
// libraries, with a representative backdrop (the best-rated title's).
func (d *DB) GenreCounts(ctx context.Context, libraryIDs []string) ([]GenreCount, error) {
	if len(libraryIDs) == 0 {
		return []GenreCount{}, nil
	}
	args := []any{}
	for _, l := range libraryIDs {
		args = append(args, l)
	}
	cond, rargs := andRating(ctx, "i")
	cond2, rargs2 := andRating(ctx, "i2")
	all := append(append(append(append([]any{}, args...), rargs2...), args...), rargs...)
	rows, err := d.QueryContext(ctx, `SELECT g.value, COUNT(*), SUM(i.kind='movie'), SUM(i.kind='show'),
		(SELECT i2.backdrop_path FROM items i2, json_each(i2.genres) g2 WHERE g2.value=g.value AND i2.backdrop_path != ''
			AND i2.library_id IN (`+placeholders(len(libraryIDs))+`)`+cond2+` ORDER BY i2.rating DESC LIMIT 1)
		FROM items i, json_each(i.genres) g
		WHERE i.kind IN ('movie','show') AND i.library_id IN (`+placeholders(len(libraryIDs))+`)`+cond+`
		GROUP BY g.value ORDER BY g.value`, all...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []GenreCount{}
	for rows.Next() {
		var g GenreCount
		var bd sql.NullString
		if err := rows.Scan(&g.Genre, &g.Count, &g.Movies, &g.Shows, &bd); err != nil {
			return nil, err
		}
		g.BackdropPath = bd.String
		out = append(out, g)
	}
	return out, rows.Err()
}

// GenreBackdrops lists, for each genre, backdrops of the given libraries'
// titles of kind ("movie", "show" or "all"): titles mainly of the genre
// first, the best rated first among them.
func (d *DB) GenreBackdrops(ctx context.Context, libraryIDs []string, kind string) (map[string][]string, error) {
	out := map[string][]string{}
	if len(libraryIDs) == 0 {
		return out, nil
	}
	args := []any{}
	for _, l := range libraryIDs {
		args = append(args, l)
	}
	kinds := "'movie','show'"
	if kind == "movie" || kind == "show" {
		kinds = "'" + kind + "'"
	}
	cond, rargs := andRating(ctx, "i")
	args = append(args, rargs...)
	// json_each's key is the genre's place in the title's list, the main one first.
	rows, err := d.QueryContext(ctx, `SELECT g.value, i.backdrop_path FROM items i, json_each(i.genres) g
		WHERE i.kind IN (`+kinds+`) AND i.backdrop_path != '' AND i.library_id IN (`+placeholders(len(libraryIDs))+`)`+cond+`
		ORDER BY g.key, i.rating DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var genre, path string
		if err := rows.Scan(&genre, &path); err != nil {
			return nil, err
		}
		if len(out[genre]) < 10 {
			out[genre] = append(out[genre], path)
		}
	}
	return out, rows.Err()
}

// ---------- play history ----------

type PlayStart struct {
	SessionID, UserID, FileID, Method, Engine, Client string
	IP, Quality, Reasons                              string
	// Source* say where a stored stream came from; empty for files.
	SourceKind, SourceProvider, SourceAddon string
	StreamHeight                            int
	Item                                    *Item
	ShowTitle                               string
	VideoCopy                               bool
	Height                                  int
	Position, Duration                      float64
}

// StartPlay records a playback. Restarting the same title within ten minutes
// (a quality or audio change opens a new session) continues the same entry.
func (d *DB) StartPlay(ctx context.Context, p PlayStart) error {
	now := Now()
	it := p.Item
	var id string
	err := d.QueryRowContext(ctx, `SELECT id FROM play_history WHERE user_id=? AND item_id=? AND completed=0 AND last_seen_at > ?
		ORDER BY last_seen_at DESC LIMIT 1`, p.UserID, it.ID, now-600).Scan(&id)
	if err == nil {
		_, err = d.ExecContext(ctx, `UPDATE play_history SET session_id=?, file_id=?, method=?, engine=?, video_copy=?, height=?, client=?,
			ip=?, quality=?, stream_height=?, reasons=?, source_kind=?, source_provider=?, source_addon=?, last_seen_at=? WHERE id=?`,
			p.SessionID, p.FileID, p.Method, p.Engine, p.VideoCopy, p.Height, p.Client, p.IP, p.Quality, p.StreamHeight, p.Reasons,
			p.SourceKind, p.SourceProvider, p.SourceAddon, now, id)
		return err
	}
	poster := it.PosterPath
	_, err = d.ExecContext(ctx, `INSERT INTO play_history (id, session_id, user_id, item_id, show_id, library_id, kind, title, show_title, year,
		poster_path, file_id, method, engine, video_copy, height, client, started_at, last_seen_at, position_start, position_end, duration,
		ip, quality, stream_height, reasons, source_kind, source_provider, source_addon)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		NewID(), p.SessionID, p.UserID, it.ID, it.ShowID, it.LibraryID, it.Kind, it.Title, p.ShowTitle, it.Year, poster,
		p.FileID, p.Method, p.Engine, p.VideoCopy, p.Height, p.Client, now, now, p.Position, p.Position, p.Duration,
		p.IP, p.Quality, p.StreamHeight, p.Reasons, p.SourceKind, p.SourceProvider, p.SourceAddon)
	return err
}

// TrackPlay adds watch time from a progress report. Time counts only as far
// as the position advanced, capped by wall-clock time, so pauses and seeks
// don't inflate it.
func (d *DB) TrackPlay(ctx context.Context, userID, itemID string, pos, dur, watchedAt float64) error {
	now := Now()
	var id string
	var last int64
	var prev float64
	err := d.QueryRowContext(ctx, `SELECT id, last_seen_at, position_end FROM play_history WHERE user_id=? AND item_id=? AND last_seen_at > ?
		ORDER BY last_seen_at DESC LIMIT 1`, userID, itemID, now-6*3600).Scan(&id, &last, &prev)
	if err != nil {
		return nil // no recorded start (e.g. marked watched from a menu)
	}
	delta := pos - prev
	if lim := float64(now-last) + 5; delta > lim {
		delta = lim
	}
	if delta < 0 {
		delta = 0
	}
	completed := dur > 0 && pos/dur >= watchedAt
	_, err = d.ExecContext(ctx, `UPDATE play_history SET last_seen_at=?, position_end=?, duration=CASE WHEN ? > 0 THEN ? ELSE duration END,
		played_seconds=played_seconds+?, completed=MAX(completed, ?) WHERE id=?`, now, pos, dur, dur, delta, completed, id)
	return err
}

// PlayItemBySession returns the item a user's session played, if recorded.
func (d *DB) PlayItemBySession(ctx context.Context, sessionID, userID string) string {
	var id sql.NullString
	_ = d.QueryRowContext(ctx, `SELECT item_id FROM play_history WHERE session_id=? AND user_id=? ORDER BY last_seen_at DESC LIMIT 1`,
		sessionID, userID).Scan(&id)
	return id.String
}

// PlayBySession returns the latest position recorded for a live session.
func (d *DB) PlayBySession(ctx context.Context, sessionID string) (pos, dur float64, client string) {
	_ = d.QueryRowContext(ctx, `SELECT position_end, duration, client FROM play_history WHERE session_id=? ORDER BY last_seen_at DESC LIMIT 1`, sessionID).
		Scan(&pos, &dur, &client)
	return
}

type HistoryRow struct {
	ID            string  `json:"id"`
	UserID        string  `json:"userId"`
	UserName      string  `json:"userName"`
	ItemID        string  `json:"itemId,omitempty"`
	ShowID        string  `json:"showId,omitempty"`
	Kind          string  `json:"kind"`
	Title         string  `json:"title"`
	ShowTitle     string  `json:"showTitle,omitempty"`
	Year          int     `json:"year,omitempty"`
	PosterPath    string  `json:"posterPath,omitempty"`
	Method        string  `json:"method"`
	Engine        string  `json:"engine"`
	VideoCopy     bool    `json:"videoCopy"`
	Height        int     `json:"height"`
	Client        string  `json:"client"`
	StartedAt     int64   `json:"startedAt"`
	LastSeenAt    int64   `json:"lastSeenAt"`
	PositionEnd   float64 `json:"position"`
	Duration      float64 `json:"duration"`
	PlayedSeconds float64 `json:"playedSeconds"`
	Completed     bool    `json:"completed"`
	LibraryID     string  `json:"libraryId,omitempty"`
	IP            string  `json:"ip,omitempty"`
	Quality       string  `json:"quality,omitempty"`
	StreamHeight  int     `json:"streamHeight,omitempty"`
	Reasons       string  `json:"reasons,omitempty"`
	// From the latest attempt of the same playback, when there is one.
	Outcome      string `json:"outcome,omitempty"`
	Failure      string `json:"failure,omitempty"`
	FirstFrameMs int64  `json:"firstFrameMs,omitempty"`
}

// userNameExpr is User.Label in SQL: "Mia (Logan)" for Mia's profile on
// Logan's account.
const userNameExpr = `(COALESCE(NULLIF(u.display_name,''), NULLIF(u.username,''), NULLIF(u.email,''), u.id) ||
	COALESCE((SELECT ' (' || COALESCE(NULLIF(acct.display_name,''), NULLIF(acct.username,''), NULLIF(acct.email,''), acct.id) || ')'
		FROM users acct WHERE acct.id=u.account_id), ''))`

func (d *DB) RecentHistory(ctx context.Context, since int64, userID string, limit int) ([]HistoryRow, error) {
	rows, _, err := d.History(ctx, HistoryFilter{Since: since, UserID: userID, Limit: limit})
	return rows, err
}

// ---------- stats ----------

type DayStat struct {
	Date  string  `json:"date"`
	Plays int     `json:"plays"`
	Hours float64 `json:"hours"`
	// Plays split by what was watched and how it was sent.
	Movies    int `json:"movies"`
	Episodes  int `json:"episodes"`
	Direct    int `json:"direct"`
	Remux     int `json:"remux"`
	Transcode int `json:"transcode"`
	// Peak is the most streams playing at once that day.
	Peak int `json:"peak"`
}

type TopTitle struct {
	ItemID     string  `json:"itemId"`
	Title      string  `json:"title"`
	Year       int     `json:"year,omitempty"`
	PosterPath string  `json:"posterPath,omitempty"`
	Plays      int     `json:"plays"`
	Users      int     `json:"users"`
	Hours      float64 `json:"hours"`
}

type TopUser struct {
	UserID   string  `json:"userId"`
	Name     string  `json:"name"`
	Plays    int     `json:"plays"`
	Hours    float64 `json:"hours"`
	LastSeen int64   `json:"lastSeen"`
	LastPlay string  `json:"lastPlayed"`
}

type Count struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type PlayStats struct {
	Plays     int       `json:"plays"`
	Hours     float64   `json:"hours"`
	Users     int       `json:"users"`
	Titles    int       `json:"titles"`
	Daily     []DayStat `json:"daily"`
	ByHour    []int     `json:"byHour"`
	ByWeekday []int     `json:"byWeekday"` // Sunday first
	// ByWeekHour is plays by day and hour together: Monday first, 24 hours each.
	ByWeekHour [][]int    `json:"byWeekHour"`
	ByMethod   []Count    `json:"byMethod"`
	ByClient   []Count    `json:"byClient"`
	TopMovies  []TopTitle `json:"topMovies"`
	TopShows   []TopTitle `json:"topShows"`
	TopUsers   []TopUser  `json:"topUsers"`

	MovieHours   float64 `json:"movieHours"`
	EpisodeHours float64 `json:"episodeHours"`
	// Most watched by how many people, not how many plays.
	PopularMovies []TopTitle `json:"popularMovies"`
	PopularShows  []TopTitle `json:"popularShows"`
	// Most streams at once in the period, and when.
	PeakStreams int        `json:"peakStreams"`
	PeakAt      int64      `json:"peakAt,omitempty"`
	SourceRes   []Count    `json:"sourceResolutions"`
	StreamRes   []Count    `json:"streamResolutions"`
	ByLibrary   []LibPlays `json:"byLibrary"`
	// How each player and each viewer's plays were sent.
	ClientMethods []MethodSplit `json:"clientMethods"`
	UserMethods   []MethodSplit `json:"userMethods"`
	Monthly       []MonthStat   `json:"monthly"`
	// Where streamed plays came from: the service that served them, the
	// Usenet indexers and torrent addons that found them, and what each
	// news server sent.
	Sources     []SourceStat `json:"sources"`
	Indexers    []SourceStat `json:"indexers"`
	Addons      []SourceStat `json:"addons"`
	NewsServers []NewsUsage  `json:"newsServers"`
}

// Stats aggregates play history since a time. tzOffset (seconds east of
// UTC) buckets days and hours in the viewer's local time.
func (d *DB) Stats(ctx context.Context, since int64, days int, tzOffset int) (*PlayStats, error) {
	s := &PlayStats{ByHour: make([]int, 24), ByWeekday: make([]int, 7), ByWeekHour: make([][]int, 7)}
	for i := range s.ByWeekHour {
		s.ByWeekHour[i] = make([]int, 24)
	}
	if err := d.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(played_seconds),0)/3600.0, COUNT(DISTINCT user_id),
		COUNT(DISTINCT COALESCE(NULLIF(show_id,''), item_id)) FROM play_history WHERE started_at >= ?`, since).
		Scan(&s.Plays, &s.Hours, &s.Users, &s.Titles); err != nil {
		return nil, err
	}

	byDay := map[string]*DayStat{}
	start := time.Unix(since, 0).UTC().Add(time.Duration(tzOffset) * time.Second)
	for i := 0; i < days; i++ {
		date := start.AddDate(0, 0, i).Format("2006-01-02")
		byDay[date] = &DayStat{Date: date}
	}
	rows, err := d.QueryContext(ctx, `SELECT date(h.started_at + ?, 'unixepoch'), CAST(strftime('%H', h.started_at + ?, 'unixepoch') AS INTEGER),
		CAST(strftime('%w', h.started_at + ?, 'unixepoch') AS INTEGER), h.played_seconds, h.kind, h.method, h.video_copy, h.height,
		h.stream_height, h.client, `+userNameExpr+`, h.started_at, h.last_seen_at
		FROM play_history h JOIN users u ON u.id=h.user_id WHERE h.started_at >= ?`,
		tzOffset, tzOffset, tzOffset, since)
	if err != nil {
		return nil, err
	}
	srcRes, outRes := map[string]int{}, map[string]int{}
	byClient, byUser := map[string]*MethodSplit{}, map[string]*MethodSplit{}
	var spans [][2]int64
	for rows.Next() {
		var day, kind, method, client, user string
		var hour, wd, height, outHeight int
		var videoCopy bool
		var secs float64
		var from, to int64
		if err := rows.Scan(&day, &hour, &wd, &secs, &kind, &method, &videoCopy, &height, &outHeight, &client, &user, &from, &to); err != nil {
			rows.Close()
			return nil, err
		}
		ds := byDay[day]
		if ds == nil {
			ds = &DayStat{}
		}
		ds.Plays++
		ds.Hours += secs / 3600
		switch kind {
		case "movie":
			ds.Movies++
			s.MovieHours += secs / 3600
		case "episode":
			ds.Episodes++
			s.EpisodeHours += secs / 3600
		}
		cls := methodClass(method, videoCopy)
		switch cls {
		case "direct":
			ds.Direct++
		case "remux":
			ds.Remux++
		default:
			ds.Transcode++
		}
		s.ByHour[hour%24]++
		s.ByWeekday[wd%7]++
		s.ByWeekHour[(wd+6)%7][hour%24]++
		srcRes[ResLabel(height)]++
		if cls == "transcode" && !videoCopy {
			outRes[ResLabel(outHeight)]++
		} else {
			outRes[ResLabel(height)]++
		}
		for _, m := range []struct {
			to  map[string]*MethodSplit
			key string
		}{{byClient, cmpOr(client, "Unknown")}, {byUser, user}} {
			x := m.to[m.key]
			if x == nil {
				x = &MethodSplit{Name: m.key}
				m.to[m.key] = x
			}
			x.add(cls)
		}
		spans = append(spans, [2]int64{from, max(to, from+1)})
	}
	rows.Close()
	s.SourceRes, s.StreamRes = sortedCounts(srcRes), sortedCounts(outRes)
	s.ClientMethods, s.UserMethods = sortedSplits(byClient), sortedSplits(byUser)
	s.PeakStreams, s.PeakAt = peakConcurrency(spans, func(at int64, n int) {
		if ds := byDay[time.Unix(at+int64(tzOffset), 0).UTC().Format("2006-01-02")]; ds != nil && n > ds.Peak {
			ds.Peak = n
		}
	})
	for i := 0; i < days; i++ {
		s.Daily = append(s.Daily, *byDay[start.AddDate(0, 0, i).Format("2006-01-02")])
	}

	counts := func(col string) ([]Count, error) {
		rows, err := d.QueryContext(ctx, `SELECT `+col+`, COUNT(*) c FROM play_history WHERE started_at >= ? GROUP BY 1 ORDER BY c DESC LIMIT 12`, since)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := []Count{}
		for rows.Next() {
			var c Count
			if err := rows.Scan(&c.Name, &c.Count); err != nil {
				return nil, err
			}
			if c.Name == "" {
				c.Name = "Unknown"
			}
			out = append(out, c)
		}
		return out, rows.Err()
	}
	if s.ByMethod, err = counts(`CASE WHEN method='transcode' AND video_copy=1 THEN 'audio transcode' ELSE method END`); err != nil {
		return nil, err
	}
	if s.ByClient, err = counts(`client`); err != nil {
		return nil, err
	}

	top := func(q string) ([]TopTitle, error) {
		rows, err := d.QueryContext(ctx, q, since)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := []TopTitle{}
		for rows.Next() {
			var t TopTitle
			if err := rows.Scan(&t.ItemID, &t.Title, &t.Year, &t.PosterPath, &t.Plays, &t.Users, &t.Hours); err != nil {
				return nil, err
			}
			out = append(out, t)
		}
		return out, rows.Err()
	}
	if s.TopMovies, err = top(`SELECT COALESCE(h.item_id,''), h.title, h.year, COALESCE(i.poster_path, h.poster_path), COUNT(*) c,
		COUNT(DISTINCT h.user_id), SUM(h.played_seconds)/3600.0 FROM play_history h LEFT JOIN items i ON i.id=h.item_id
		WHERE h.kind='movie' AND h.started_at >= ? GROUP BY h.title, h.year ORDER BY c DESC, 7 DESC LIMIT 10`); err != nil {
		return nil, err
	}
	if s.TopShows, err = top(`SELECT h.show_id, h.show_title, COALESCE(sh.year,0), COALESCE(sh.poster_path, h.poster_path), COUNT(*) c,
		COUNT(DISTINCT h.user_id), SUM(h.played_seconds)/3600.0 FROM play_history h LEFT JOIN items sh ON sh.id=h.show_id
		WHERE h.kind='episode' AND h.started_at >= ? GROUP BY h.show_id ORDER BY c DESC, 7 DESC LIMIT 10`); err != nil {
		return nil, err
	}

	if s.PopularMovies, err = top(`SELECT COALESCE(h.item_id,''), h.title, h.year, COALESCE(i.poster_path, h.poster_path), COUNT(*) c,
		COUNT(DISTINCT h.user_id) u, SUM(h.played_seconds)/3600.0 FROM play_history h LEFT JOIN items i ON i.id=h.item_id
		WHERE h.kind='movie' AND h.started_at >= ? GROUP BY h.title, h.year ORDER BY u DESC, c DESC LIMIT 10`); err != nil {
		return nil, err
	}
	if s.PopularShows, err = top(`SELECT h.show_id, h.show_title, COALESCE(sh.year,0), COALESCE(sh.poster_path, h.poster_path), COUNT(*) c,
		COUNT(DISTINCT h.user_id) u, SUM(h.played_seconds)/3600.0 FROM play_history h LEFT JOIN items sh ON sh.id=h.show_id
		WHERE h.kind='episode' AND h.started_at >= ? GROUP BY h.show_id ORDER BY u DESC, c DESC LIMIT 10`); err != nil {
		return nil, err
	}
	if s.ByLibrary, err = d.libraryPlays(ctx, since); err != nil {
		return nil, err
	}
	if s.Monthly, err = d.monthly(ctx, tzOffset); err != nil {
		return nil, err
	}
	if err = d.sourceStats(ctx, s, since); err != nil {
		return nil, err
	}

	rows, err = d.QueryContext(ctx, `SELECT h.user_id, `+userNameExpr+`, COUNT(*), SUM(h.played_seconds)/3600.0, MAX(h.last_seen_at),
		(SELECT CASE WHEN h2.show_title != '' THEN h2.show_title ELSE h2.title END FROM play_history h2 WHERE h2.user_id=h.user_id ORDER BY h2.last_seen_at DESC LIMIT 1)
		FROM play_history h JOIN users u ON u.id=h.user_id WHERE h.started_at >= ? GROUP BY h.user_id ORDER BY 4 DESC LIMIT 20`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	s.TopUsers = []TopUser{}
	for rows.Next() {
		var u TopUser
		if err := rows.Scan(&u.UserID, &u.Name, &u.Plays, &u.Hours, &u.LastSeen, &u.LastPlay); err != nil {
			return nil, err
		}
		s.TopUsers = append(s.TopUsers, u)
	}
	return s, rows.Err()
}

type LibraryStats struct {
	Movies      int          `json:"movies"`
	Shows       int          `json:"shows"`
	Episodes    int          `json:"episodes"`
	Files       int          `json:"files"`
	Bytes       int64        `json:"bytes"`
	Hours       float64      `json:"hours"`
	Resolutions []Count      `json:"resolutions"`
	HDR         []Count      `json:"hdr"`
	VideoCodecs []Count      `json:"videoCodecs"`
	Containers  []Count      `json:"containers"`
	Libraries   []LibraryRow `json:"libraries"`
}

// LibraryRow is one library's size and all-time watching.
type LibraryRow struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Type       string  `json:"type"`
	Items      int     `json:"items"`
	Episodes   int     `json:"episodes,omitempty"`
	Bytes      int64   `json:"bytes"`
	Paths      string  `json:"-"`
	Plays      int     `json:"plays"`
	Hours      float64 `json:"hours"`
	LastPlayed string  `json:"lastPlayed,omitempty"`
	LastAt     int64   `json:"lastPlayedAt,omitempty"`
}

func (d *DB) LibraryStats(ctx context.Context) (*LibraryStats, error) {
	s := &LibraryStats{}
	if err := d.QueryRowContext(ctx, `SELECT SUM(kind='movie'), SUM(kind='show'), SUM(kind='episode') FROM items i WHERE TRUE`+andAdult(ctx, "i")).
		Scan(nullInt(&s.Movies), nullInt(&s.Shows), nullInt(&s.Episodes)); err != nil {
		return nil, err
	}
	if err := d.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(size),0), COALESCE(SUM(duration),0)/3600.0 FROM media_files`).
		Scan(&s.Files, &s.Bytes, &s.Hours); err != nil {
		return nil, err
	}
	counts := func(q string) []Count {
		out := []Count{}
		rows, err := d.QueryContext(ctx, q)
		if err != nil {
			return out
		}
		defer rows.Close()
		for rows.Next() {
			var c Count
			if rows.Scan(&c.Name, &c.Count) == nil {
				out = append(out, c)
			}
		}
		return out
	}
	s.Resolutions = counts(`SELECT CASE WHEN width >= 3200 THEN '4K' WHEN width >= 1800 THEN '1080p' WHEN width >= 1200 THEN '720p'
		WHEN width > 0 THEN 'SD' ELSE 'Not analyzed' END r, COUNT(*) c FROM media_files GROUP BY r ORDER BY c DESC`)
	s.HDR = counts(`SELECT CASE WHEN hdr IN ('DV','DV+HDR10') THEN 'Dolby Vision' WHEN hdr != '' THEN hdr WHEN width > 0 AND probed_at > 0 THEN 'SDR' ELSE 'Not analyzed' END h,
		COUNT(*) c FROM media_files GROUP BY h ORDER BY c DESC`)
	s.VideoCodecs = counts(`SELECT CASE WHEN video_codec != '' THEN UPPER(video_codec) ELSE 'Not analyzed' END v, COUNT(*) c FROM media_files GROUP BY v ORDER BY c DESC`)
	s.Containers = counts(`SELECT CASE WHEN container != '' THEN UPPER(container) ELSE 'Not analyzed' END v, COUNT(*) c FROM media_files GROUP BY v ORDER BY c DESC`)
	rows, err := d.QueryContext(ctx, `SELECT l.id, l.name, l.type, l.paths, (SELECT COUNT(*) FROM items i WHERE i.library_id=l.id AND i.kind IN ('movie','show')`+andAdult(ctx, "i")+`),
		(SELECT COUNT(*) FROM items i WHERE i.library_id=l.id AND i.kind='episode'`+andAdult(ctx, "i")+`),
		(SELECT COALESCE(SUM(size),0) FROM media_files f WHERE f.library_id=l.id),
		(SELECT COUNT(*) FROM play_history h WHERE h.library_id=l.id),
		(SELECT COALESCE(SUM(played_seconds),0)/3600.0 FROM play_history h WHERE h.library_id=l.id)
		FROM libraries l ORDER BY l.name`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var l LibraryRow
		if err := rows.Scan(&l.ID, &l.Name, &l.Type, &l.Paths, &l.Items, &l.Episodes, &l.Bytes, &l.Plays, &l.Hours); err != nil {
			rows.Close()
			return nil, err
		}
		s.Libraries = append(s.Libraries, l)
	}
	rows.Close()
	for i := range s.Libraries {
		l := &s.Libraries[i]
		_ = d.QueryRowContext(ctx, `SELECT CASE WHEN show_title != '' THEN show_title ELSE title END, last_seen_at FROM play_history
			WHERE library_id=? ORDER BY last_seen_at DESC LIMIT 1`, l.ID).Scan(&l.LastPlayed, &l.LastAt)
	}
	return s, rows.Err()
}

type nullIntDest struct{ p *int }

func (n nullIntDest) Scan(v any) error {
	switch x := v.(type) {
	case int64:
		*n.p = int(x)
	case nil:
		*n.p = 0
	}
	return nil
}

func nullInt(p *int) any { return nullIntDest{p} }

// NormalizeLang maps ISO 639-2 codes ("eng", "ger") and names to ISO 639-1 ("en", "de").
func NormalizeLang(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if v, ok := lang3[s]; ok {
		return v
	}
	if i := strings.IndexAny(s, "-_"); i > 0 {
		return NormalizeLang(s[:i])
	}
	return s
}

var lang3 = map[string]string{
	"eng": "en", "english": "en", "spa": "es", "spanish": "es", "fre": "fr", "fra": "fr", "french": "fr",
	"ger": "de", "deu": "de", "german": "de", "ita": "it", "italian": "it", "por": "pt", "portuguese": "pt",
	"jpn": "ja", "japanese": "ja", "kor": "ko", "korean": "ko", "chi": "zh", "zho": "zh", "chinese": "zh",
	"rus": "ru", "russian": "ru", "hin": "hi", "hindi": "hi", "ara": "ar", "arabic": "ar", "dut": "nl", "nld": "nl",
	"swe": "sv", "nor": "no", "nob": "no", "dan": "da", "fin": "fi", "pol": "pl", "tur": "tr", "gre": "el", "ell": "el",
	"heb": "he", "tha": "th", "vie": "vi", "ind": "id", "cze": "cs", "ces": "cs", "hun": "hu", "rum": "ro", "ron": "ro",
	"ukr": "uk", "tam": "ta", "tel": "te", "may": "ms", "msa": "ms", "fil": "tl", "tgl": "tl", "per": "fa", "fas": "fa",
}
