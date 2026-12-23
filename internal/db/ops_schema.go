package db

// opsSQL adds what the server keeps about its own running: events and the
// problems they add up to, every attempt at playing something, releases and
// sources known to be bad, playback sessions to pick up after a restart,
// devices, viewer rules, and what the console manages.
const opsSQL = `
CREATE TABLE server_events (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	at INTEGER NOT NULL,
	level TEXT NOT NULL,
	area TEXT NOT NULL,
	kind TEXT NOT NULL,
	key TEXT NOT NULL DEFAULT '',
	message TEXT NOT NULL DEFAULT '',
	detail TEXT NOT NULL DEFAULT '',
	user_id TEXT NOT NULL DEFAULT '',
	item_id TEXT NOT NULL DEFAULT '',
	session_id TEXT NOT NULL DEFAULT ''
);
CREATE INDEX server_events_at ON server_events(at);
CREATE INDEX server_events_kind ON server_events(kind, key);
CREATE INDEX server_events_session ON server_events(session_id) WHERE session_id<>'';
CREATE TABLE problems (
	id TEXT PRIMARY KEY,
	kind TEXT NOT NULL,
	key TEXT NOT NULL DEFAULT '',
	area TEXT NOT NULL,
	level TEXT NOT NULL,
	message TEXT NOT NULL,
	fix TEXT NOT NULL DEFAULT '',
	link TEXT NOT NULL DEFAULT '',
	detail TEXT NOT NULL DEFAULT '',
	first_seen INTEGER NOT NULL,
	last_seen INTEGER NOT NULL,
	count INTEGER NOT NULL DEFAULT 1,
	status TEXT NOT NULL DEFAULT 'open',
	resolved_at INTEGER NOT NULL DEFAULT 0,
	UNIQUE (kind, key)
);
CREATE TABLE play_attempts (
	id TEXT PRIMARY KEY,
	session_id TEXT NOT NULL DEFAULT '',
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	item_id TEXT NOT NULL,
	kind TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL DEFAULT '',
	file_id TEXT NOT NULL DEFAULT '',
	stream_id TEXT NOT NULL DEFAULT '',
	release TEXT NOT NULL DEFAULT '',
	client TEXT NOT NULL DEFAULT '',
	device TEXT NOT NULL DEFAULT '',
	ip TEXT NOT NULL DEFAULT '',
	method TEXT NOT NULL DEFAULT '',
	height INTEGER NOT NULL DEFAULT 0,
	reasons TEXT NOT NULL DEFAULT '',
	source_kind TEXT NOT NULL DEFAULT '',
	source_provider TEXT NOT NULL DEFAULT '',
	source_addon TEXT NOT NULL DEFAULT '',
	started_at INTEGER NOT NULL,
	ready_ms INTEGER NOT NULL DEFAULT 0,
	first_frame_ms INTEGER NOT NULL DEFAULT 0,
	ended_at INTEGER NOT NULL DEFAULT 0,
	outcome TEXT NOT NULL DEFAULT 'starting',
	error TEXT NOT NULL DEFAULT '',
	error_class TEXT NOT NULL DEFAULT '',
	timings TEXT NOT NULL DEFAULT '',
	stalls INTEGER NOT NULL DEFAULT 0,
	stall_ms INTEGER NOT NULL DEFAULT 0,
	bytes INTEGER NOT NULL DEFAULT 0,
	prev_id TEXT NOT NULL DEFAULT ''
);
CREATE INDEX play_attempts_at ON play_attempts(started_at);
CREATE INDEX play_attempts_session ON play_attempts(session_id);
CREATE INDEX play_attempts_user ON play_attempts(user_id, started_at);
CREATE TABLE audit_log (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	at INTEGER NOT NULL,
	user_id TEXT NOT NULL DEFAULT '',
	user_name TEXT NOT NULL DEFAULT '',
	action TEXT NOT NULL,
	target TEXT NOT NULL DEFAULT '',
	detail TEXT NOT NULL DEFAULT '',
	ip TEXT NOT NULL DEFAULT ''
);
-- key is the torrent's info hash, or the post's stable id for usenet.
-- expires_at 0 never expires (the owner's own).
CREATE TABLE bad_releases (
	key TEXT PRIMARY KEY,
	kind TEXT NOT NULL,
	name TEXT NOT NULL DEFAULT '',
	reason TEXT NOT NULL DEFAULT '',
	class TEXT NOT NULL DEFAULT '',
	source TEXT NOT NULL DEFAULT '',
	item_id TEXT NOT NULL DEFAULT '',
	auto INTEGER NOT NULL DEFAULT 1,
	created_at INTEGER NOT NULL,
	expires_at INTEGER NOT NULL DEFAULT 0
);
-- mode is "strict" (only this one) or "prefer".
CREATE TABLE pinned_releases (
	item_id TEXT NOT NULL REFERENCES items(id) ON DELETE CASCADE,
	key TEXT NOT NULL,
	name TEXT NOT NULL DEFAULT '',
	mode TEXT NOT NULL DEFAULT 'prefer',
	created_at INTEGER NOT NULL,
	PRIMARY KEY (item_id)
);
-- Each stream lookup: every release considered and why it lost, as JSON.
CREATE TABLE lookup_history (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	at INTEGER NOT NULL,
	item_id TEXT NOT NULL,
	title TEXT NOT NULL DEFAULT '',
	trigger TEXT NOT NULL DEFAULT '',
	ms INTEGER NOT NULL DEFAULT 0,
	found INTEGER NOT NULL DEFAULT 0,
	winner TEXT NOT NULL DEFAULT '',
	error TEXT NOT NULL DEFAULT '',
	candidates TEXT NOT NULL DEFAULT '[]'
);
CREATE INDEX lookup_history_item ON lookup_history(item_id, at);
CREATE INDEX lookup_history_at ON lookup_history(at);
-- source is kind:name, such as "debrid:torbox" or "indexer:<host>".
CREATE TABLE source_health (
	source TEXT PRIMARY KEY,
	kind TEXT NOT NULL,
	name TEXT NOT NULL DEFAULT '',
	state TEXT NOT NULL DEFAULT 'ok',
	failures INTEGER NOT NULL DEFAULT 0,
	until INTEGER NOT NULL DEFAULT 0,
	last_error TEXT NOT NULL DEFAULT '',
	last_ok INTEGER NOT NULL DEFAULT 0,
	last_fail INTEGER NOT NULL DEFAULT 0,
	paused INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE source_usage (
	day TEXT NOT NULL,
	source TEXT NOT NULL,
	purpose TEXT NOT NULL DEFAULT '',
	ok INTEGER NOT NULL DEFAULT 0,
	failed INTEGER NOT NULL DEFAULT 0,
	ms INTEGER NOT NULL DEFAULT 0,
	bytes INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (day, source, purpose)
);
CREATE TABLE saved_sessions (
	id TEXT PRIMARY KEY,
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	item_id TEXT NOT NULL,
	file_id TEXT NOT NULL,
	state TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	last_seen_at INTEGER NOT NULL
);
CREATE TABLE devices (
	id TEXT PRIMARY KEY,
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	name TEXT NOT NULL DEFAULT '',
	client TEXT NOT NULL DEFAULT '',
	version TEXT NOT NULL DEFAULT '',
	ip TEXT NOT NULL DEFAULT '',
	caps TEXT NOT NULL DEFAULT '',
	overrides TEXT NOT NULL DEFAULT '',
	first_seen INTEGER NOT NULL,
	last_seen INTEGER NOT NULL
);
CREATE INDEX devices_user ON devices(user_id);
-- What a device turned out not to play (a codec, or codec and height).
CREATE TABLE device_failures (
	device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
	what TEXT NOT NULL,
	at INTEGER NOT NULL,
	expires_at INTEGER NOT NULL,
	PRIMARY KEY (device_id, what)
);
CREATE TABLE viewer_rules (
	user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
	rules TEXT NOT NULL DEFAULT '{}'
);
CREATE TABLE quality_profiles (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	position INTEGER NOT NULL DEFAULT 0,
	applies TEXT NOT NULL DEFAULT '{}',
	spec TEXT NOT NULL DEFAULT '{}',
	created_at INTEGER NOT NULL
);
CREATE TABLE notification_channels (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	kind TEXT NOT NULL,
	config TEXT NOT NULL DEFAULT '{}',
	events TEXT NOT NULL DEFAULT '[]',
	enabled INTEGER NOT NULL DEFAULT 1,
	created_at INTEGER NOT NULL
);
CREATE TABLE notification_log (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	channel_id TEXT NOT NULL REFERENCES notification_channels(id) ON DELETE CASCADE,
	at INTEGER NOT NULL,
	kind TEXT NOT NULL,
	title TEXT NOT NULL DEFAULT '',
	ok INTEGER NOT NULL DEFAULT 0,
	error TEXT NOT NULL DEFAULT ''
);
CREATE INDEX notification_log_at ON notification_log(at);
CREATE TABLE api_keys (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	prefix TEXT NOT NULL,
	hash TEXT NOT NULL UNIQUE,
	scope TEXT NOT NULL DEFAULT 'read',
	created_at INTEGER NOT NULL,
	last_used_at INTEGER NOT NULL DEFAULT 0,
	expires_at INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE maintenance_runs (
	task TEXT PRIMARY KEY,
	started_at INTEGER NOT NULL DEFAULT 0,
	ended_at INTEGER NOT NULL DEFAULT 0,
	ok INTEGER NOT NULL DEFAULT 1,
	message TEXT NOT NULL DEFAULT ''
);
CREATE TABLE server_state (key TEXT PRIMARY KEY, value TEXT NOT NULL);
-- What the collection editor adds: more sources, exclusions, refresh, look, audience.
ALTER TABLE collections ADD COLUMN options TEXT NOT NULL DEFAULT '{}';
`
