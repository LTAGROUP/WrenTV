package db

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	sqlite "modernc.org/sqlite"
)

// ---------- content ratings ----------

// ratingAges maps certificates from the US, UK, Germany, Australia and
// others to the youngest age they're meant for. Plain numbers ("12", "16+",
// "FSK 6") are read as ages, so only the worded ones are listed.
var ratingAges = map[string]int{
	// US films and television.
	"g": 0, "pg": 8, "pg-13": 13, "r": 17, "nc-17": 18, "x": 18,
	"tv-y": 0, "tv-y7": 7, "tv-y7-fv": 7, "tv-g": 0, "tv-pg": 10, "tv-14": 14, "tv-ma": 17,
	// UK, Ireland, Australia and Canada.
	"u": 0, "uc": 0, "12a": 12, "15a": 15, "r18": 18, "m": 15, "ma15+": 15, "ma 15+": 15, "r18+": 18, "x18+": 18,
	"14a": 14, "18a": 18, "c": 0, "c8": 8, "e": 0,
	// Elsewhere.
	"al": 0, "tp": 0, "t": 13, "l": 0, "atp": 0, "apta": 0, "btl": 0, "a": 18,
}

// RatingAge is the youngest age a certificate is meant for; false when the
// title is unrated or the certificate isn't known.
func RatingAge(rating string) (int, bool) {
	r := strings.ToLower(strings.TrimSpace(rating))
	for _, p := range []string{"fsk", "usk", "de:", "us:", "gb:", "uk:"} {
		r = strings.TrimSpace(strings.TrimPrefix(r, p))
	}
	if r == "" {
		return 0, false
	}
	if age, ok := ratingAges[r]; ok {
		return age, true
	}
	n, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(strings.TrimSuffix(strings.TrimPrefix(r, "-"), "+"), "r-")))
	if err != nil || n < 0 || n > 21 {
		return 0, false
	}
	return n, true
}

func init() {
	// So a viewer's rating limit can be applied inside queries, before
	// paging and counting.
	sqlite.MustRegisterDeterministicScalarFunction("wren_rating_age", 1,
		func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
			s, _ := args[0].(string)
			if age, ok := RatingAge(s); ok {
				return int64(age), nil
			}
			return int64(-1), nil
		})
}

// RatingLimit is what a viewer may see.
type RatingLimit struct {
	MaxAge       int
	AllowUnrated bool
}

// Allows reports whether a certificate is within the limit.
func (l RatingLimit) Allows(rating string) bool {
	age, ok := RatingAge(rating)
	if !ok {
		return l.AllowUnrated
	}
	return age <= l.MaxAge
}

type ratingKey struct{}

// WithRatingLimit makes every item read with this context leave out titles
// the limit doesn't allow. Requests by a limited viewer carry it, so no
// list, search or detail page has to remember to filter.
func WithRatingLimit(ctx context.Context, l RatingLimit) context.Context {
	return context.WithValue(ctx, ratingKey{}, &l)
}

// WithoutRatingLimit is for the server's own reads during such a request.
func WithoutRatingLimit(ctx context.Context) context.Context {
	return context.WithValue(ctx, ratingKey{}, (*RatingLimit)(nil))
}

// RatingLimitFrom is the context's limit, or nil.
func RatingLimitFrom(ctx context.Context) *RatingLimit {
	l, _ := ctx.Value(ratingKey{}).(*RatingLimit)
	return l
}

// ratingColumn is a title's certificate; seasons and episodes go by their show's.
func ratingColumn(alias string) string {
	return `COALESCE(NULLIF(` + alias + `.content_rating,''), (SELECT rs.content_rating FROM items rs WHERE rs.id=` + alias + `.show_id), '')`
}

// ratingCond is the SQL that keeps only allowed rows of the items table
// named alias: within the viewer's limit, and not adult while that's off. It's
// "" when neither applies.
func ratingCond(ctx context.Context, alias string) (string, []any) {
	l := RatingLimitFrom(ctx)
	if l == nil {
		return adultCond(ctx, alias), nil
	}
	unrated := 0
	if l.AllowUnrated {
		unrated = 1
	}
	return `(TRUE` + andAdult(ctx, alias) + ` AND CASE WHEN wren_rating_age(` + ratingColumn(alias) + `) < 0 THEN ? ELSE wren_rating_age(` + ratingColumn(alias) + `) <= ? END)`,
		[]any{unrated, l.MaxAge}
}

// andRating appends the limit to a WHERE clause already being built.
func andRating(ctx context.Context, alias string) (string, []any) {
	cond, args := ratingCond(ctx, alias)
	if cond == "" {
		return "", nil
	}
	return " AND " + cond, args
}

// itemAllowed checks one item already read against what ctx may see.
func (d *DB) itemAllowed(ctx context.Context, it *Item) bool {
	if AdultHidden(ctx) {
		adult := it.Adult
		if it.ShowID != "" {
			_ = d.QueryRowContext(ctx, `SELECT adult FROM items WHERE id=?`, it.ShowID).Scan(&adult)
		}
		if adult == AdultYes {
			return false
		}
	}
	l := RatingLimitFrom(ctx)
	if l == nil {
		return true
	}
	rating := it.ContentRating
	if rating == "" && it.ShowID != "" {
		_ = d.QueryRowContext(ctx, `SELECT content_rating FROM items WHERE id=?`, it.ShowID).Scan(&rating)
	}
	return l.Allows(rating)
}

// RatingByTMDB is the certificate of a movie or show some library holds, or "".
func (d *DB) RatingByTMDB(ctx context.Context, kind string, tmdbID int) string {
	var r string
	_ = d.QueryRowContext(ctx, `SELECT content_rating FROM items WHERE kind=? AND tmdb_id=? AND content_rating<>'' LIMIT 1`, kind, tmdbID).Scan(&r)
	return r
}

// ---------- viewer rules ----------

// HourRange is a stretch of the day, "07:00" to "21:30". One that ends at or
// before it starts runs past midnight.
type HourRange struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// ViewerRules are what an owner limits one viewer to. Zero values don't limit.
type ViewerRules struct {
	// MaxRating is the highest certificate allowed, such as "PG-13", "15" or "12".
	MaxRating string `json:"maxRating,omitempty"`
	// Unrated is "allow" or "block" (the default) for titles without a certificate.
	Unrated string `json:"unrated,omitempty"`
	// AllowedHours lists when viewing is allowed, by weekday ("mon".."sun").
	// Empty allows any time; a day left out of a non-empty list allows none.
	AllowedHours   map[string][]HourRange `json:"allowedHours,omitempty"`
	Timezone       string                 `json:"timezone,omitempty"`
	MaxHeight      int                    `json:"maxHeight,omitempty"`
	MaxKbpsRemote  int                    `json:"maxKbps,omitempty"` // away from home
	AllowTranscode *bool                  `json:"allowTranscode,omitempty"`
	LocalOnly      bool                   `json:"localOnly,omitempty"`
	// AlsoHours are more rules whose hours must allow it too: a profile's
	// and its account's can be in different time zones. Never stored.
	AlsoHours []ViewerRules `json:"-"`
}

// ViewerRules returns a user's rules; none is the zero value.
func (d *DB) ViewerRules(ctx context.Context, userID string) (ViewerRules, error) {
	var r ViewerRules
	var body string
	err := d.QueryRowContext(ctx, `SELECT rules FROM viewer_rules WHERE user_id=?`, userID).Scan(&body)
	if err == sql.ErrNoRows {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	err = json.Unmarshal([]byte(body), &r)
	return r, err
}

func (d *DB) SetViewerRules(ctx context.Context, userID string, r ViewerRules) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = d.ExecContext(ctx, `INSERT INTO viewer_rules (user_id, rules) VALUES (?,?) ON CONFLICT(user_id) DO UPDATE SET rules=excluded.rules`,
		userID, string(b))
	return err
}

// ---------- play attempts ----------

// SaveAttempts writes several attempts in one transaction.
func (d *DB) SaveAttempts(ctx context.Context, list []PlayAttempt) error {
	if len(list) == 0 {
		return nil
	}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	const q = `INSERT INTO play_attempts (` + attemptCols + `) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET session_id=excluded.session_id, file_id=excluded.file_id, stream_id=excluded.stream_id,
			release=excluded.release, device=excluded.device, method=excluded.method, height=excluded.height, reasons=excluded.reasons,
			source_kind=excluded.source_kind, source_provider=excluded.source_provider, source_addon=excluded.source_addon,
			ready_ms=excluded.ready_ms, first_frame_ms=excluded.first_frame_ms, ended_at=excluded.ended_at, outcome=excluded.outcome,
			error=excluded.error, error_class=excluded.error_class, timings=excluded.timings, stalls=excluded.stalls,
			stall_ms=excluded.stall_ms, bytes=excluded.bytes, prev_id=excluded.prev_id`
	for i := range list {
		a := &list[i]
		timings := ""
		if len(a.Timings) > 0 {
			b, _ := json.Marshal(a.Timings)
			timings = string(b)
		}
		// A viewer removed meanwhile has no attempts to keep.
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE id=?`, a.UserID).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx, q, a.ID, a.SessionID, a.UserID, a.ItemID, a.Kind, a.Title, a.FileID, a.StreamID, a.Release, a.Client,
			a.Device, a.IP, a.Method, a.Height, a.Reasons, a.SourceKind, a.SourceProvider, a.SourceAddon, a.StartedAt, a.ReadyMs,
			a.FirstFrameMs, a.EndedAt, a.Outcome, a.Error, a.ErrorClass, timings, a.Stalls, a.StallMs, a.Bytes, a.PrevID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// RecentAttempt is a viewer's latest attempt at a title since a time, or nil.
func (d *DB) RecentAttempt(ctx context.Context, userID, itemID string, since int64) *PlayAttempt {
	a, err := scanAttempt(d.QueryRowContext(ctx, `SELECT `+attemptCols+` FROM play_attempts WHERE user_id=? AND item_id=? AND started_at>=?
		ORDER BY started_at DESC, rowid DESC LIMIT 1`, userID, itemID, since))
	if err != nil {
		return nil
	}
	return a
}

// CloseAbandonedAttempts ends attempts a stopped server left open that no
// saved session can bring back.
func (d *DB) CloseAbandonedAttempts(ctx context.Context) error {
	_, err := d.ExecContext(ctx, `UPDATE play_attempts SET outcome='failed', error='The server restarted during this play.',
		error_class='restart', ended_at=? WHERE outcome IN ('starting','playing')
		AND (session_id='' OR session_id NOT IN (SELECT id FROM saved_sessions))`, Now())
	return err
}

// AttemptsSince lists every attempt started since a time, for the experience figures.
func (d *DB) AttemptsSince(ctx context.Context, since int64) ([]*PlayAttempt, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+attemptCols+` FROM play_attempts WHERE started_at>=? ORDER BY started_at LIMIT 50000`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*PlayAttempt{}
	for rows.Next() {
		a, err := scanAttempt(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// WatchedHours is the time actually watched since a time.
func (d *DB) WatchedHours(ctx context.Context, since int64) (h float64) {
	_ = d.QueryRowContext(ctx, `SELECT COALESCE(SUM(played_seconds),0)/3600.0 FROM play_history WHERE started_at>=?`, since).Scan(&h)
	return h
}

// AttemptEvents is an attempt's timeline: what was recorded under its
// session, or under its own id before it had one.
func (d *DB) AttemptEvents(ctx context.Context, a *PlayAttempt) ([]ServerEvent, error) {
	out, err := d.Events(ctx, EventQuery{SessionID: a.ID, OldestFirst: true, Limit: 500})
	if err != nil || a.SessionID == "" {
		return out, err
	}
	more, err := d.Events(ctx, EventQuery{SessionID: a.SessionID, OldestFirst: true, Limit: 500})
	if err != nil {
		return out, err
	}
	out = append(out, more...)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].At < out[j-1].At; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out, nil
}

// UserNames maps every user's id to the name shown for them.
func (d *DB) UserNames(ctx context.Context) map[string]string {
	out := map[string]string{}
	rows, err := d.QueryContext(ctx, `SELECT u.id, `+userNameExpr+` FROM users u`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, name string
		if rows.Scan(&id, &name) == nil {
			out[id] = name
		}
	}
	return out
}

// ViewerDay is one day of one viewer's watching.
type ViewerDay struct {
	Date   string  `json:"date"`
	Plays  int     `json:"plays"`
	Hours  float64 `json:"hours"`
	Failed int     `json:"failed"`
}

// ViewerDays is a viewer's plays, hours and failures for each of the last
// days days (server time), oldest first.
func (d *DB) ViewerDays(ctx context.Context, userID string, days int) ([]ViewerDay, error) {
	now := time.Now()
	out := make([]ViewerDay, days)
	at := map[string]int{}
	for i := range out {
		out[i].Date = now.AddDate(0, 0, i-days+1).Format(time.DateOnly)
		at[out[i].Date] = i
	}
	since := now.AddDate(0, 0, -days).Unix()
	rows, err := d.QueryContext(ctx, `SELECT started_at, played_seconds FROM play_history WHERE user_id=? AND started_at>=?`, userID, since)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var t int64
		var secs float64
		if rows.Scan(&t, &secs) == nil {
			if i, ok := at[time.Unix(t, 0).Format(time.DateOnly)]; ok {
				out[i].Plays++
				out[i].Hours += secs / 3600
			}
		}
	}
	rows.Close()
	rows, err = d.QueryContext(ctx, `SELECT started_at FROM play_attempts WHERE user_id=? AND started_at>=? AND outcome='failed'`, userID, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var t int64
		if rows.Scan(&t) == nil {
			if i, ok := at[time.Unix(t, 0).Format(time.DateOnly)]; ok {
				out[i].Failed++
			}
		}
	}
	return out, rows.Err()
}

// ---------- saved sessions ----------

// SavedSession is a playback kept so it can be picked up after a restart.
type SavedSession struct {
	ID, UserID, ItemID, FileID string
	State                      string
	CreatedAt, LastSeenAt      int64
}

func (d *DB) SaveSession(ctx context.Context, s SavedSession) error {
	_, err := d.ExecContext(ctx, `INSERT INTO saved_sessions (id, user_id, item_id, file_id, state, created_at, last_seen_at) VALUES (?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET file_id=excluded.file_id, state=excluded.state, last_seen_at=excluded.last_seen_at`,
		s.ID, s.UserID, s.ItemID, s.FileID, s.State, s.CreatedAt, s.LastSeenAt)
	return err
}

func (d *DB) SavedSession(ctx context.Context, id string) (*SavedSession, error) {
	var s SavedSession
	err := d.QueryRowContext(ctx, `SELECT id, user_id, item_id, file_id, state, created_at, last_seen_at FROM saved_sessions WHERE id=?`, id).
		Scan(&s.ID, &s.UserID, &s.ItemID, &s.FileID, &s.State, &s.CreatedAt, &s.LastSeenAt)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	return &s, err
}

// SavedSessionsSince lists those used since a time, the latest first.
func (d *DB) SavedSessionsSince(ctx context.Context, since int64) ([]SavedSession, error) {
	rows, err := d.QueryContext(ctx, `SELECT id, user_id, item_id, file_id, state, created_at, last_seen_at FROM saved_sessions
		WHERE last_seen_at>=? ORDER BY last_seen_at DESC, created_at DESC`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SavedSession
	for rows.Next() {
		var s SavedSession
		if err := rows.Scan(&s.ID, &s.UserID, &s.ItemID, &s.FileID, &s.State, &s.CreatedAt, &s.LastSeenAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// TouchSession refreshes a saved session's last use and state.
func (d *DB) TouchSession(ctx context.Context, id, fileID, state string, seen int64) error {
	_, err := d.ExecContext(ctx, `UPDATE saved_sessions SET file_id=?, state=?, last_seen_at=? WHERE id=?`, fileID, state, seen, id)
	return err
}

func (d *DB) DeleteSavedSession(ctx context.Context, id string) error {
	_, err := d.ExecContext(ctx, `DELETE FROM saved_sessions WHERE id=?`, id)
	return err
}

// DeleteSavedSessionsFor forgets a user's saved sessions, when they're
// signed out everywhere.
func (d *DB) DeleteSavedSessionsFor(ctx context.Context, userID string) error {
	_, err := d.ExecContext(ctx, `DELETE FROM saved_sessions WHERE user_id=?`, userID)
	return err
}

// PruneSavedSessions drops those unused since before.
func (d *DB) PruneSavedSessions(ctx context.Context, before int64) error {
	_, err := d.ExecContext(ctx, `DELETE FROM saved_sessions WHERE last_seen_at<?`, before)
	return err
}

// ---------- devices ----------

// DeviceOverrides are an owner's settings for one device.
type DeviceOverrides struct {
	MaxHeight      int  `json:"maxHeight,omitempty"`
	MaxKbps        int  `json:"maxKbps,omitempty"`
	ForceTranscode bool `json:"forceTranscode,omitempty"`
	PreferDirect   bool `json:"preferDirect,omitempty"`
}

// DeviceFailure is something a device turned out not to play.
type DeviceFailure struct {
	What      string `json:"what"`
	At        int64  `json:"at"`
	ExpiresAt int64  `json:"expiresAt"`
}

// Device is one player of one user.
type Device struct {
	ID        string          `json:"id"`
	UserID    string          `json:"userId"`
	UserName  string          `json:"userName,omitempty"`
	Name      string          `json:"name"`
	Client    string          `json:"client"`
	Version   string          `json:"version,omitempty"`
	IP        string          `json:"ip,omitempty"`
	Caps      json.RawMessage `json:"caps,omitempty"`
	Overrides DeviceOverrides `json:"overrides"`
	Failures  []DeviceFailure `json:"failures"`
	FirstSeen int64           `json:"firstSeen"`
	LastSeen  int64           `json:"lastSeen"`
}

// SeenDevice adds a device or notes that it was used again. An owner's
// overrides stay.
func (d *DB) SeenDevice(ctx context.Context, x Device) error {
	now := Now()
	_, err := d.ExecContext(ctx, `INSERT INTO devices (id, user_id, name, client, version, ip, caps, first_seen, last_seen) VALUES (?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name, client=excluded.client, version=excluded.version, ip=excluded.ip,
			caps=CASE WHEN excluded.caps='' THEN devices.caps ELSE excluded.caps END, last_seen=excluded.last_seen`,
		x.ID, x.UserID, x.Name, x.Client, x.Version, x.IP, string(x.Caps), now, now)
	return err
}

// Devices lists a user's devices ("" for everyone's), latest used first.
func (d *DB) Devices(ctx context.Context, userID string) ([]*Device, error) {
	return d.devices(ctx, `(?='' OR v.user_id=?)`, userID, userID)
}

func (d *DB) Device(ctx context.Context, id string) (*Device, error) {
	list, err := d.devices(ctx, `v.id=?`, id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, ErrNotFound
	}
	return list[0], nil
}

func (d *DB) devices(ctx context.Context, where string, args ...any) ([]*Device, error) {
	rows, err := d.QueryContext(ctx, `SELECT v.id, v.user_id, `+userNameExpr+`, v.name, v.client, v.version, v.ip, v.caps, v.overrides, v.first_seen, v.last_seen
		FROM devices v JOIN users u ON u.id=v.user_id WHERE `+where+` ORDER BY v.last_seen DESC LIMIT 500`, args...)
	if err != nil {
		return nil, err
	}
	out := []*Device{}
	for rows.Next() {
		x := &Device{Failures: []DeviceFailure{}}
		var caps, over string
		if err := rows.Scan(&x.ID, &x.UserID, &x.UserName, &x.Name, &x.Client, &x.Version, &x.IP, &caps, &over, &x.FirstSeen, &x.LastSeen); err != nil {
			rows.Close()
			return nil, err
		}
		if json.Valid([]byte(caps)) {
			x.Caps = json.RawMessage(caps)
		}
		if over != "" {
			_ = json.Unmarshal([]byte(over), &x.Overrides)
		}
		out = append(out, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, x := range out {
		if x.Failures, err = d.DeviceFailures(ctx, x.ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (d *DB) SetDeviceOverrides(ctx context.Context, id string, o DeviceOverrides) error {
	b, _ := json.Marshal(o)
	res, err := d.ExecContext(ctx, `UPDATE devices SET overrides=? WHERE id=?`, string(b), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (d *DB) DeleteDevice(ctx context.Context, userID, id string) error {
	res, err := d.ExecContext(ctx, `DELETE FROM devices WHERE id=? AND user_id=?`, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeviceFailed remembers for a while that a device couldn't play something.
func (d *DB) DeviceFailed(ctx context.Context, deviceID, what string, ttl time.Duration) error {
	now := Now()
	_, err := d.ExecContext(ctx, `INSERT INTO device_failures (device_id, what, at, expires_at) SELECT ?,?,?,? WHERE EXISTS (SELECT 1 FROM devices WHERE id=?)
		ON CONFLICT(device_id, what) DO UPDATE SET at=excluded.at, expires_at=excluded.expires_at`,
		deviceID, what, now, now+int64(ttl.Seconds()), deviceID)
	return err
}

// DeviceRecovered forgets a failure: the device played it after all.
func (d *DB) DeviceRecovered(ctx context.Context, deviceID, what string) error {
	_, err := d.ExecContext(ctx, `DELETE FROM device_failures WHERE device_id=? AND what=?`, deviceID, what)
	return err
}

// DeviceFailures are those still remembered.
func (d *DB) DeviceFailures(ctx context.Context, deviceID string) ([]DeviceFailure, error) {
	rows, err := d.QueryContext(ctx, `SELECT what, at, expires_at FROM device_failures WHERE device_id=? AND expires_at>? ORDER BY what`, deviceID, Now())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DeviceFailure{}
	for rows.Next() {
		var f DeviceFailure
		if err := rows.Scan(&f.What, &f.At, &f.ExpiresAt); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// EpisodeAfter is the episode that follows one in its show and can be
// played, or ErrNotFound.
func (d *DB) EpisodeAfter(ctx context.Context, it *Item) (*Item, error) {
	cond, args := andRating(ctx, "i")
	args = append([]any{it.ShowID, it.SeasonNumber, it.SeasonNumber, it.EpisodeNumber}, args...)
	return scanItem(d.QueryRowContext(ctx, `SELECT `+itemCols+` FROM items i WHERE i.show_id=? AND i.kind='episode'
		AND (i.season_number>? OR (i.season_number=? AND i.episode_number>?))
		AND (EXISTS (SELECT 1 FROM media_files f WHERE f.item_id=i.id)
			OR (i.air_date <> '' AND i.air_date <= date('now')
				AND EXISTS (SELECT 1 FROM libraries l WHERE l.id=i.library_id AND l.source='stream')))`+cond+`
		ORDER BY i.season_number, i.episode_number LIMIT 1`, args...))
}

// SourceState is the health of a source by name ("closed", "open" and so on),
// or "" if nothing is recorded.
func (d *DB) SourceState(ctx context.Context, name string) string {
	var state string
	var paused bool
	if err := d.QueryRowContext(ctx, `SELECT state, paused FROM source_health WHERE name=? COLLATE NOCASE
		ORDER BY paused DESC, state DESC LIMIT 1`, name).Scan(&state, &paused); err != nil {
		return ""
	}
	if paused {
		return "paused"
	}
	return state
}
