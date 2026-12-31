// Package config loads Wren TV server configuration from a YAML file in the
// data directory, with environment-variable overrides (WRENTV_*).
package config

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

// The settings below change while the server runs (the settings page, and
// claiming the server). Everything that reads them after startup goes
// through Snapshot, and every change through Update, so a change is never
// seen half made. The rest of Config (DataDir, MachineID, Listen, the
// signing and integration keys, the ffmpeg paths, LocalURLs) is fixed once
// loaded and may be read directly.
var (
	mu     sync.RWMutex
	saveMu sync.Mutex
)

// Snapshot is the configuration as it is right now. Its slices and maps are
// shared with other snapshots and must not be changed.
func (c *Config) Snapshot() Config {
	mu.RLock()
	defer mu.RUnlock()
	return *c
}

// Update changes the configuration. fn edits a private copy; if it returns
// nil the copy's settings replace the live ones and are saved, otherwise
// nothing changes.
func (c *Config) Update(fn func(next *Config) error) error {
	saveMu.Lock()
	defer saveMu.Unlock()
	next, err := c.clone()
	if err != nil {
		return err
	}
	if err := fn(next); err != nil {
		return err
	}
	mu.Lock()
	c.ServerName, c.PublicURL = next.ServerName, next.PublicURL
	c.Auth.Supabase = next.Auth.Supabase
	c.TrustedProxies = next.TrustedProxies
	c.RemoteAccess, c.Metadata = next.RemoteAccess, next.Metadata
	c.Transcode.HWAccel = next.Transcode.HWAccel
	c.Streaming, c.LiveTV, c.Users = next.Streaming, next.LiveTV, next.Users
	c.Webhooks, c.Simkl, c.Trakt = next.Webhooks, next.Simkl, next.Trakt
	c.MDBList, c.Bingecat = next.MDBList, next.Bingecat
	c.Markers, c.Subtitles = next.Markers, next.Subtitles
	c.Transcode.MaxTranscodes, c.Transcode.AheadSec, c.Transcode.KeepBehindSec = next.Transcode.MaxTranscodes, next.Transcode.AheadSec, next.Transcode.KeepBehindSec
	c.Storage, c.Backup, c.Maintenance = next.Storage, next.Backup, next.Maintenance
	c.Playback, c.Arr, c.HeartbeatURL = next.Playback, next.Arr, next.HeartbeatURL
	mu.Unlock()
	return c.save()
}

// clone is a deep copy: nothing in it is shared with c.
func (c *Config) clone() (*Config, error) {
	mu.RLock()
	b, err := yaml.Marshal(c)
	mu.RUnlock()
	if err != nil {
		return nil, err
	}
	var n Config
	if err := yaml.Unmarshal(b, &n); err != nil {
		return nil, err
	}
	n.DataDir, n.fromFile, n.fromEnv, n.defaultScratch = c.DataDir, c.fromFile, c.fromEnv, c.defaultScratch
	return &n, nil
}

type Config struct {
	// DataDir holds the database, caches and transcode scratch space.
	DataDir string `yaml:"-"`

	ServerName string `yaml:"server_name"`
	// MachineID uniquely identifies this server install. Generated on first run.
	MachineID string `yaml:"machine_id"`
	Listen    string `yaml:"listen"`
	// PublicURL is how external services (webhook receivers) reach this server.
	PublicURL string `yaml:"public_url"`
	// LocalURLs overrides the LAN addresses advertised to apps (detected from
	// network interfaces by default, which inside Docker are container IPs).
	LocalURLs []string `yaml:"local_urls,omitempty"`
	// TrustedProxies are the reverse proxies (addresses or CIDR ranges) whose
	// X-Forwarded-For header is believed. Empty, any proxy on this machine or a
	// private network is.
	TrustedProxies []string `yaml:"trusted_proxies,omitempty"`
	// IntegrationKey authenticates backend services (e.g. a Riven-like source
	// manager) calling the integration API. Generated on first run.
	IntegrationKey string `yaml:"integration_key"`

	Auth         AuthConfig         `yaml:"auth"`
	RemoteAccess RemoteAccessConfig `yaml:"remote_access"`
	Metadata     MetadataConfig     `yaml:"metadata"`
	Transcode    TranscodeConfig    `yaml:"transcode"`
	Streaming    StreamingConfig    `yaml:"streaming"`
	LiveTV       LiveTVConfig       `yaml:"live_tv"`
	Users        UserLimitsConfig   `yaml:"users"`
	Webhooks     []WebhookConfig    `yaml:"webhooks"`
	Simkl        SimklConfig        `yaml:"simkl"`
	Trakt        TraktConfig        `yaml:"trakt"`
	MDBList      MDBListConfig      `yaml:"mdblist"`
	Bingecat     BingecatConfig     `yaml:"bingecat"`
	Scanner      ScannerConfig      `yaml:"scanner"`
	Markers      MarkersConfig      `yaml:"markers"`
	Subtitles    SubtitlesConfig    `yaml:"subtitles"`
	Storage      StorageConfig      `yaml:"storage"`
	Backup       BackupConfig       `yaml:"backup"`
	Maintenance  MaintenanceConfig  `yaml:"maintenance"`
	Playback     PlaybackConfig     `yaml:"playback"`
	// Arr are the Sonarr, Radarr and Seerr servers to work with.
	Arr []ArrConfig `yaml:"arr,omitempty"`
	// HeartbeatURL is an uptime service's address, called every minute, so
	// the owner hears when the server itself is down.
	HeartbeatURL string `yaml:"heartbeat_url,omitempty"`

	// LegacyTorrents is read from configs written before streaming replaced
	// torrents, so a Real-Debrid key carries over. Never written back.
	LegacyTorrents *legacyTorrents `yaml:"torrents,omitempty"`

	// What the file said, and what the environment made of it, for the
	// settings WRENTV_* variables override: Save writes the file's value
	// back for any that still hold the environment's, so an override never
	// ends up in the file.
	fromFile, fromEnv *envSettings
	defaultScratch    bool
}

// envSettings are the settings environment variables can override.
type envSettings struct {
	Listen, ServerName, TMDBKey, OMDbKey, FFmpeg, FFprobe, HWAccel     string
	TorBoxKey, AllDebridKey, RealDebridKey, PublicURL, DirectAPI, ACME string
	RemoteAccess, Streaming                                            bool
	PublicPort, PollSec                                                int
	LocalURLs                                                          []string
}

func (c *Config) envSettings() *envSettings {
	return &envSettings{
		Listen: c.Listen, ServerName: c.ServerName, TMDBKey: c.Metadata.TMDBAPIKey, OMDbKey: c.Metadata.OMDbAPIKey,
		FFmpeg: c.Transcode.FFmpegPath, FFprobe: c.Transcode.FFprobePath, HWAccel: c.Transcode.HWAccel,
		TorBoxKey: c.Streaming.TorBoxKey, AllDebridKey: c.Streaming.AllDebridKey, RealDebridKey: c.Streaming.RealDebridKey,
		PublicURL: c.PublicURL, DirectAPI: c.RemoteAccess.API, ACME: c.RemoteAccess.ACMEDirectory,
		RemoteAccess: c.RemoteAccess.Enabled, Streaming: c.Streaming.Enabled,
		PublicPort: c.RemoteAccess.PublicPort, PollSec: c.Scanner.PollSec, LocalURLs: c.LocalURLs,
	}
}

// withoutEnv puts the file's value back for every setting that still holds
// what the environment set. One changed since (on the settings page) is kept.
func (c *Config) withoutEnv() {
	f, e := c.fromFile, c.fromEnv
	if f == nil || e == nil {
		return
	}
	str := func(dst *string, env, file string) {
		if *dst == env {
			*dst = file
		}
	}
	str(&c.Listen, e.Listen, f.Listen)
	str(&c.ServerName, e.ServerName, f.ServerName)
	str(&c.Metadata.TMDBAPIKey, e.TMDBKey, f.TMDBKey)
	str(&c.Metadata.OMDbAPIKey, e.OMDbKey, f.OMDbKey)
	str(&c.Transcode.FFmpegPath, e.FFmpeg, f.FFmpeg)
	str(&c.Transcode.FFprobePath, e.FFprobe, f.FFprobe)
	str(&c.Transcode.HWAccel, e.HWAccel, f.HWAccel)
	str(&c.Streaming.TorBoxKey, e.TorBoxKey, f.TorBoxKey)
	str(&c.Streaming.AllDebridKey, e.AllDebridKey, f.AllDebridKey)
	str(&c.Streaming.RealDebridKey, e.RealDebridKey, f.RealDebridKey)
	str(&c.PublicURL, e.PublicURL, f.PublicURL)
	str(&c.RemoteAccess.API, e.DirectAPI, f.DirectAPI)
	str(&c.RemoteAccess.ACMEDirectory, e.ACME, f.ACME)
	if c.RemoteAccess.Enabled == e.RemoteAccess {
		c.RemoteAccess.Enabled = f.RemoteAccess
	}
	if c.Streaming.Enabled == e.Streaming {
		c.Streaming.Enabled = f.Streaming
	}
	if c.RemoteAccess.PublicPort == e.PublicPort {
		c.RemoteAccess.PublicPort = f.PublicPort
	}
	if c.Scanner.PollSec == e.PollSec {
		c.Scanner.PollSec = f.PollSec
	}
	if slices.Equal(c.LocalURLs, e.LocalURLs) {
		c.LocalURLs = f.LocalURLs
	}
}

type legacyTorrents struct {
	Debrid struct {
		Service string `yaml:"service"`
		APIKey  string `yaml:"api_key"`
	} `yaml:"debrid"`
}

// MarkersConfig controls intro/credits detection. Chapter names are always
// used; Fingerprint additionally compares the audio of episodes in a season
// (a background job) to find intros and credits in files without chapters,
// and Community fills what's left (streamed titles above all) from
// viewer-submitted IntroDB timestamps.
type MarkersConfig struct {
	Fingerprint bool `yaml:"fingerprint"`
	Community   bool `yaml:"community"`
}

// SubtitlesConfig holds the online subtitle providers players can search.
// A provider is on once it has a key.
type SubtitlesConfig struct {
	OpenSubtitles OpenSubtitlesConfig `yaml:"opensubtitles"`
	SubDL         SubDLConfig         `yaml:"subdl"`
	// First is the site whose subtitles are tried first, SubsOpenSubtitles
	// or SubsSubDL. Empty takes the best match from either.
	First string `yaml:"first,omitempty"`
}

// The subtitle sites, by the names their results carry.
const (
	SubsBest          = "best"
	SubsOpenSubtitles = "opensubtitles"
	SubsSubDL         = "subdl"
)

// OpenSubtitlesConfig is an opensubtitles.com API consumer key. An account
// is optional and raises the daily download limit.
type OpenSubtitlesConfig struct {
	APIKey   string `yaml:"api_key"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

type SubDLConfig struct {
	APIKey string `yaml:"api_key"`
}

// The Wren TV account service. Every server uses this one; the publishable
// key is public (every app ships it) and row-level security guards the data.
const (
	SupabaseURL            = "https://buycndonhmcafzzcvmgu.supabase.co"
	SupabasePublishableKey = "sb_publishable_vNiXbucy_8L_RQBFPoBPvA_HNZv1i15"
)

type AuthConfig struct {
	// SigningKey signs locally issued tokens. Generated on first run.
	SigningKey string         `yaml:"signing_key"`
	Supabase   SupabaseConfig `yaml:"supabase"`
}

type SupabaseConfig struct {
	// ServerID and ServerSecret are filled in when the server is claimed.
	ServerID     string `yaml:"server_id"`
	ServerSecret string `yaml:"server_secret"`
	// ClaimCode must be entered to claim an unclaimed server (printed in the
	// log at startup), so whoever reaches it first over the internet can't.
	ClaimCode string `yaml:"claim_code,omitempty"`
}

// RemoteAccessConfig controls the automatic HTTPS addresses under wrentv.net
// (servers using Wren TV accounts only): https names for each LAN address,
// plus a public one when the server is reachable from the internet.
type RemoteAccessConfig struct {
	Enabled bool `yaml:"enabled"`
	// UPnP asks the router to forward a port (UPnP IGD or NAT-PMP).
	UPnP bool `yaml:"upnp"`
	// PublicPort is a port the owner forwarded by hand to this server's
	// listen port. Set, it replaces automatic port mapping.
	PublicPort int `yaml:"public_port,omitempty"`
	// AllowHTTP lets devices outside the local network connect without
	// HTTPS, which shows passwords and sign-ins to anyone in between.
	AllowHTTP bool `yaml:"allow_http,omitempty"`
	// API and ACMEDirectory override the address service and the certificate
	// authority (for testing, e.g. Let's Encrypt staging).
	API           string `yaml:"api,omitempty"`
	ACMEDirectory string `yaml:"acme_directory,omitempty"`
}

type MetadataConfig struct {
	TMDBAPIKey string `yaml:"tmdb_api_key"`
	// OMDbAPIKey enables IMDb, Rotten Tomatoes and Metacritic ratings
	// (free key: https://www.omdbapi.com/apikey.aspx).
	OMDbAPIKey string `yaml:"omdb_api_key"`
	Language   string `yaml:"language"`
	// AllowAdult shows adult titles. Off, they're left out of every list,
	// search and page, for owners too.
	AllowAdult bool `yaml:"allow_adult,omitempty"`
	// Workers is the number of concurrent metadata lookups.
	Workers int `yaml:"workers"`
}

type TranscodeConfig struct {
	FFmpegPath  string `yaml:"ffmpeg_path"`
	FFprobePath string `yaml:"ffprobe_path"`
	// HWAccel: "auto", "none", "videotoolbox", "nvenc", "qsv", "vaapi", "amf".
	HWAccel     string `yaml:"hwaccel"`
	VAAPIDevice string `yaml:"vaapi_device"`
	// ScratchDir defaults to <data>/transcode.
	ScratchDir string `yaml:"scratch_dir"`
	// MaxTranscodes caps video encodes at once. 0 works it out from the hardware.
	MaxTranscodes int `yaml:"max_transcodes,omitempty"`
	// AheadSec is how far ahead of the viewer an encode runs before it
	// pauses, and KeepBehindSec how much watched video stays on disk.
	AheadSec      int `yaml:"ahead_sec,omitempty"`
	KeepBehindSec int `yaml:"keep_behind_sec,omitempty"`
}

// StorageConfig bounds what the server keeps on disk. 0 is the default.
type StorageConfig struct {
	NZBMaxGB   float64 `yaml:"nzb_max_gb,omitempty"`   // 2
	ImageMaxGB float64 `yaml:"image_max_gb,omitempty"` // 20
	ThumbMaxGB float64 `yaml:"thumb_max_gb,omitempty"` // 5
	// MinFreeGB stops caches growing before the disk fills. 0 is the
	// smaller of 10 GB and 5% of the disk.
	MinFreeGB float64 `yaml:"min_free_gb,omitempty"`
	// HistoryDays is how long events and play attempts are kept (90).
	HistoryDays int `yaml:"history_days,omitempty"`
	// MemoryMB is the server's own memory target. 0 works it out.
	MemoryMB int `yaml:"memory_mb,omitempty"`
}

// BackupConfig is the nightly copy of the database and settings.
type BackupConfig struct {
	Enabled bool `yaml:"enabled"`
	Keep    int  `yaml:"keep"`
	// Dir defaults to <data>/backups.
	Dir string `yaml:"dir,omitempty"`
}

// MaintenanceConfig is when heavy upkeep may run, in the server's own time.
type MaintenanceConfig struct {
	StartHour int `yaml:"start_hour"`
	EndHour   int `yaml:"end_hour"`
	// WaitForIdle holds scans, thumbnails and the like while someone watches.
	WaitForIdle bool `yaml:"wait_for_idle"`
}

// PlaybackConfig is what every play starts from.
type PlaybackConfig struct {
	// AudioLanguage and SubtitleLanguage apply to viewers who haven't chosen.
	AudioLanguage    string `yaml:"audio_language,omitempty"`
	SubtitleLanguage string `yaml:"subtitle_language,omitempty"`
	// MaxSwitches is how many times one play may change to another stream (6).
	MaxSwitches int `yaml:"max_switches,omitempty"`
}

// ArrConfig is a Sonarr, Radarr or Seerr server.
type ArrConfig struct {
	ID      string `yaml:"id"`
	Kind    string `yaml:"kind"` // sonarr, radarr, seerr
	Name    string `yaml:"name"`
	URL     string `yaml:"url"`
	APIKey  string `yaml:"api_key"`
	Enabled bool   `yaml:"enabled"`
	// CanAdd lets the console add titles; off, it only reads.
	CanAdd bool `yaml:"can_add,omitempty"`
}

// LiveTVConfig sets up live TV from IPTV playlists (M3U, or an Xtream Codes
// login). Channels, numbers and the guide are worked out from the playlist;
// the owner only picks which groups to show.
type LiveTVConfig struct {
	Enabled bool           `yaml:"enabled"`
	Sources []LiveTVSource `yaml:"sources"`
	// HiddenGroups are playlist groups left out of the channel list.
	HiddenGroups []string `yaml:"hidden_groups,omitempty"`
	// MaxStreams caps channels playing at once, as providers limit
	// connections. 0 is no limit.
	MaxStreams int `yaml:"max_streams,omitempty"`
	// Priority is how many of those channels each account (by user id) is
	// promised: others are disconnected when they're needed. Together no more
	// than MaxStreams.
	Priority map[string]int `yaml:"priority,omitempty"`
	// HiddenChannels are single channels left out, by id.
	HiddenChannels []string `yaml:"hidden_channels,omitempty"`
	// TopChannels are listed before the others, in this order.
	TopChannels []string `yaml:"top_channels,omitempty"`
	// GuideMap matches a channel id to a guide channel id the owner picked.
	GuideMap map[string]string `yaml:"guide_map,omitempty"`
}

type LiveTVSource struct {
	ID      string `yaml:"id" json:"id"`
	Name    string `yaml:"name" json:"name"`
	Enabled bool   `yaml:"enabled" json:"enabled"`
	// Kind is "m3u" (a playlist URL), "xtream" (a server with a username
	// and password) or "stremio" (an addon manifest with TV catalogs).
	Kind string `yaml:"kind" json:"kind"`
	// URL is the playlist, the Xtream server's address, or the addon's manifest.
	URL      string `yaml:"url" json:"url"`
	Username string `yaml:"username,omitempty" json:"username"`
	Password string `yaml:"password,omitempty" json:"password"`
	// EPGURL is the XMLTV guide. Blank finds it on its own: the playlist's
	// url-tvg header, or the Xtream server's guide.
	EPGURL    string `yaml:"epg_url,omitempty" json:"epgUrl"`
	UserAgent string `yaml:"user_agent,omitempty" json:"userAgent"`
}

// StreamingConfig turns the server into a shared Stremio-style client:
// any movie or show can be searched and played, resolved through Stremio
// addons to releases that are already cached on the owner's debrid accounts.
// Only the stream (info hash and file) is stored; bytes are proxied on demand.
// In download mode the file is also saved into a real library.
type StreamingConfig struct {
	Enabled bool `yaml:"enabled"`
	// Debrid accounts (owner's keys, shared by every user). Providers are
	// tried in ProviderOrder; a stream plays through the first that has it cached.
	TorBoxKey     string   `yaml:"torbox_key"`
	AllDebridKey  string   `yaml:"alldebrid_key"`
	RealDebridKey string   `yaml:"realdebrid_key"`
	ProviderOrder []string `yaml:"provider_order"`
	// Addons are Stremio addon manifests queried for releases. None come with
	// the server: the owner adds their own.
	Addons []AddonConfig `yaml:"addons"`
	// Qualities resolved and stored for every title, best first.
	Qualities []string `yaml:"qualities"`
	// PerQuality is how many streams each quality keeps for users to choose
	// from; the first plays by default.
	PerQuality int `yaml:"per_quality"`
	// PlayFirst is the kind of source that plays when both have a title, the
	// other being its backup: FirstUsenet, FirstDebrid or FirstBest. Empty
	// follows Usenet, the setting it replaced; read it through First.
	PlayFirst string `yaml:"play_first,omitempty"`
	Usenet    bool   `yaml:"usenet"`
	// Indexers are searched for Usenet posts, which play straight from
	// NewsServers: articles are fetched as the player reads them.
	Indexers    []IndexerConfig    `yaml:"indexers"`
	NewsServers []NewsServerConfig `yaml:"news_servers"`
	// UsenetCacheMB keeps recently read articles in memory for every stream
	// (0 = 256 MB); UsenetDiskCacheGB keeps more on disk (0 = none).
	UsenetCacheMB     int     `yaml:"usenet_cache_mb"`
	UsenetDiskCacheGB float64 `yaml:"usenet_disk_cache_gb"`
	// ExcludeWords skips releases whose name has any of these: whole words
	// ("TS" doesn't match "DTS"), phrases ("korean dub" matches
	// "Korean.Dub"), or /regular expressions/.
	ExcludeWords []string `yaml:"exclude_words"`
	// MaxSizeGB skips releases larger than this per quality (0 = no limit).
	MaxSizeGB map[string]float64 `yaml:"max_size_gb"`
	// MinSizeGB skips releases smaller than this per quality (0 = no limit).
	// Season packs are let through: their size is the whole pack's.
	MinSizeGB map[string]float64 `yaml:"min_size_gb"`
	// PreferWords puts releases that have any of these (same forms as
	// ExcludeWords) ahead of the rest at their quality; earlier entries
	// count for more.
	PreferWords []string `yaml:"prefer_words"`
	// Prefetch looks streams up ahead of play: the rest of the season after
	// an episode is played, and what's on watchlists.
	Prefetch bool `yaml:"prefetch"`
	// LookupOnOpen starts finding a movie's or episode's streams when its
	// details page opens (a show's next episode too), so play starts sooner.
	LookupOnOpen bool `yaml:"lookup_on_open"`
	// CheckAddonLinks opens every addon play link while looking up streams,
	// so dead ones are dropped before play. Off, links from addons that give
	// a size are only opened when played (debrid links are always checked).
	CheckAddonLinks bool `yaml:"check_addon_links"`
	// LinkTTLMinutes is how long a resolved play link is reused before the
	// provider is asked for a fresh one, by provider ("realdebrid",
	// "alldebrid", "torbox", or "addon" for addon links); 0 = an hour.
	LinkTTLMinutes map[string]int `yaml:"link_ttl_minutes"`
	// Mode: "stream" stores only the stream; "download" also saves the file
	// into the download library, which then replaces the stream.
	Mode string `yaml:"mode"`
	// DownloadWhilePlaying starts server downloads while someone is watching.
	// Off, new ones wait until nobody is.
	DownloadWhilePlaying bool `yaml:"download_while_playing"`
	// MovieLibrary and ShowLibrary are the real libraries downloads go into.
	MovieLibrary    string          `yaml:"movie_library"`
	ShowLibrary     string          `yaml:"show_library"`
	DownloadQuality string          `yaml:"download_quality"`
	Limits          StreamingLimits `yaml:"limits"`
}

type IndexerConfig struct {
	Name    string `yaml:"name" json:"name"`
	URL     string `yaml:"url" json:"url"`
	APIKey  string `yaml:"api_key" json:"-"`
	Enabled bool   `yaml:"enabled" json:"enabled"`
}

const (
	FirstUsenet = "usenet"
	FirstDebrid = "debrid"
	FirstBest   = "best" // whichever has the better release
)

// First is which kind of source plays first.
func (c StreamingConfig) First() string {
	switch {
	case c.PlayFirst != "":
		return c.PlayFirst
	case c.Usenet:
		return FirstUsenet
	}
	return FirstBest
}

// NewsServerConfig is a Usenet provider account. Servers are used in
// order; later ones fill in articles the first lacks.
type NewsServerConfig struct {
	Host     string `yaml:"host" json:"host"`
	Port     int    `yaml:"port" json:"port"`
	TLS      bool   `yaml:"tls" json:"tls"`
	Username string `yaml:"username" json:"username"`
	Password string `yaml:"password" json:"-"`
	// Connections is the most this server opens at once (the plan's limit).
	Connections int  `yaml:"connections" json:"connections"`
	Enabled     bool `yaml:"enabled" json:"enabled"`
	// Backup servers are only asked for articles the others don't have.
	Backup bool `yaml:"backup" json:"backup"`
}

type AddonConfig struct {
	Name    string `yaml:"name" json:"name"`
	URL     string `yaml:"url" json:"url"`
	Enabled bool   `yaml:"enabled" json:"enabled"`
}

// StreamingLimits bound what streaming may cost the server. 0 means no limit.
type StreamingLimits struct {
	// MaxStreams is the most debrid-backed playbacks at once (all users).
	MaxStreams int `yaml:"max_streams" json:"maxStreams"`
	// BandwidthMbps caps all debrid traffic through the server; PerStreamMbps
	// caps one playback; DownloadMbps caps server downloads.
	BandwidthMbps float64 `yaml:"bandwidth_mbps" json:"bandwidthMbps"`
	PerStreamMbps float64 `yaml:"per_stream_mbps" json:"perStreamMbps"`
	DownloadMbps  float64 `yaml:"download_mbps" json:"downloadMbps"`
	// MaxDownloads is how many server downloads run at once.
	MaxDownloads int `yaml:"max_downloads" json:"maxDownloads"`
	// PrefetchWorkers is how many episodes are resolved at once in the background.
	PrefetchWorkers int `yaml:"prefetch_workers" json:"prefetchWorkers"`
	// DownloadQuotaGB stops downloading once downloaded files total this
	// much; MinFreeGB keeps this much disk free.
	DownloadQuotaGB float64 `yaml:"download_quota_gb" json:"downloadQuotaGB"`
	MinFreeGB       float64 `yaml:"min_free_gb" json:"minFreeGB"`
}

// UserLimitsConfig holds defaults for users without their own limits.
type UserLimitsConfig struct {
	// MaxStreams is how many playbacks one user may run at once (0 = no limit).
	MaxStreams int `yaml:"max_streams" json:"maxStreams"`
	// DeviceDownloads lets users save titles to their devices.
	DeviceDownloads bool `yaml:"device_downloads" json:"deviceDownloads"`
	// MaxDownloads is how many device downloads one user may run at once.
	MaxDownloads int `yaml:"max_downloads" json:"maxDownloads"`
}

// SimklConfig lets users link Simkl accounts for scrobbling and importing
// watch history. ClientID is an AUTH V2 app registered at
// simkl.com/settings/developer. Only apps of the type "Server apps &
// services" have a secret, and those can't link accounts without it.
type SimklConfig struct {
	ClientID     string `yaml:"client_id"`
	ClientSecret string `yaml:"client_secret,omitempty"`
}

// TraktConfig lets users link Trakt accounts for scrobbling and importing
// watch history. It's an app registered at trakt.tv/oauth/applications
// (redirect URI urn:ietf:wg:oauth:2.0:oob).
type TraktConfig struct {
	ClientID     string `yaml:"client_id"`
	ClientSecret string `yaml:"client_secret"`
}

// MDBListConfig lets users link MDBList accounts. It's a "Device Code App"
// registered at mdblist.com/developer, which has no secret.
type MDBListConfig struct {
	ClientID string `yaml:"client_id"`
}

// BingecatConfig lets users link BingeCat accounts. It's an app registered
// in an account's API settings on bingecat.com.
type BingecatConfig struct {
	ClientID     string `yaml:"client_id"`
	ClientSecret string `yaml:"client_secret,omitempty"`
}

type WebhookConfig struct {
	URL string `yaml:"url" json:"url"`
	// Secret signs the payload: X-WrenTV-Signature: sha256=<hex hmac>.
	Secret string `yaml:"secret" json:"secret,omitempty"`
	// Events to send; empty means all.
	Events []string `yaml:"events" json:"events"`
}

type ScannerConfig struct {
	// Watch enables filesystem notifications for instant pickup of new files.
	Watch bool `yaml:"watch"`
	// PollSec is how often the watcher checks folders for changes (0 = 5s on
	// macOS, 30s elsewhere). Network/FUSE mounts rely on this.
	PollSec int `yaml:"poll_sec"`
	// IntervalMin runs a full incremental rescan this often as a safety net
	// (catches anything the watcher missed). 0 disables.
	IntervalMin int `yaml:"interval_min"`
	// ProbeWorkers is the number of concurrent background ffprobe runs.
	// -1 disables background probing (files are probed on first play), which
	// suits debrid/cloud mounts where every probe downloads data.
	ProbeWorkers int `yaml:"probe_workers"`
}

func defaults() Config {
	host, _ := os.Hostname()
	return Config{
		ServerName:   host,
		Listen:       ":32500",
		RemoteAccess: RemoteAccessConfig{Enabled: true, UPnP: true},
		Metadata:     MetadataConfig{Language: "en-US", Workers: 8},
		Transcode:    TranscodeConfig{FFmpegPath: "ffmpeg", FFprobePath: "ffprobe", HWAccel: "auto", VAAPIDevice: "/dev/dri/renderD128"},
		Streaming: StreamingConfig{
			ProviderOrder:   []string{"torbox", "alldebrid", "realdebrid"},
			Qualities:       []string{"2160p", "1080p"},
			PerQuality:      3,
			Usenet:          true,
			MaxSizeGB:       map[string]float64{"2160p": 0, "1080p": 0},
			Prefetch:        true,
			LookupOnOpen:    true,
			Mode:            "stream",
			DownloadQuality: "2160p",
			Limits:          StreamingLimits{MaxDownloads: 2, PrefetchWorkers: 2, MinFreeGB: 20},
		},
		Users:       UserLimitsConfig{DeviceDownloads: true, MaxDownloads: 2},
		Scanner:     ScannerConfig{Watch: true, IntervalMin: 30, ProbeWorkers: 4},
		Markers:     MarkersConfig{Fingerprint: true, Community: true},
		Backup:      BackupConfig{Enabled: true, Keep: 7},
		Maintenance: MaintenanceConfig{StartHour: 2, EndHour: 6, WaitForIdle: true},
	}
}

// DefaultDataDir returns the platform's conventional location.
func DefaultDataDir() string {
	if d := Getenv("DATA_DIR"); d != "" {
		return d
	}
	if _, err := os.Stat("/.dockerenv"); err == nil {
		return "/config"
	}
	switch runtime.GOOS {
	case "darwin":
		home, _ := os.UserHomeDir()
		return filepath.Join(home, "Library", "Application Support", "Wren TV")
	case "windows":
		if pd := os.Getenv("ProgramData"); pd != "" {
			return filepath.Join(pd, "WrenTV")
		}
		return `C:\ProgramData\WrenTV`
	default:
		if os.Geteuid() == 0 {
			return "/var/lib/wrentv"
		}
		home, _ := os.UserHomeDir()
		return filepath.Join(home, ".local", "share", "wrentv")
	}
}

func (c *Config) Path() string { return filepath.Join(c.DataDir, configFile) }

// Load reads <dataDir>/wrentv.yaml, creating it with defaults if missing, and
// applies environment overrides. Generated secrets are persisted.
func Load(dataDir string) (*Config, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	c := defaults()
	c.DataDir = dataDir
	b, err := os.ReadFile(c.Path())
	switch {
	case err == nil:
		if err := yaml.Unmarshal(b, &c); err != nil {
			return nil, fmt.Errorf("parse %s: %w", c.Path(), err)
		}
	case !os.IsNotExist(err):
		return nil, err
	}

	dirty := false
	if lt := c.LegacyTorrents; lt != nil {
		if lt.Debrid.APIKey != "" && c.Streaming.RealDebridKey == "" && (lt.Debrid.Service == "" || lt.Debrid.Service == "realdebrid") {
			c.Streaming.RealDebridKey = lt.Debrid.APIKey
		}
		c.LegacyTorrents = nil
		dirty = true
	}
	if len(c.Streaming.ProviderOrder) == 0 {
		c.Streaming.ProviderOrder = []string{"torbox", "alldebrid", "realdebrid"}
	}
	if c.MachineID == "" {
		c.MachineID = randHex(16)
		dirty = true
	}
	if c.IntegrationKey == "" {
		c.IntegrationKey = "wtv_" + randHex(24)
		dirty = true
	}
	if c.Auth.SigningKey == "" {
		c.Auth.SigningKey = randHex(32)
		dirty = true
	}
	if dirty || os.IsNotExist(err) {
		if err := c.Save(); err != nil {
			return nil, err
		}
	}
	c.fromFile = c.envSettings()
	c.applyEnv()
	c.fromEnv = c.envSettings()
	// Left blank in the file, the scratch folder follows the data directory.
	c.defaultScratch = c.Transcode.ScratchDir == ""
	if c.defaultScratch {
		c.Transcode.ScratchDir = filepath.Join(dataDir, "transcode")
	}
	return &c, nil
}

func (c *Config) applyEnv() {
	set := func(key string, dst *string) {
		if v, ok := LookupEnv(key); ok {
			*dst = v
		}
	}
	set("LISTEN", &c.Listen)
	set("SERVER_NAME", &c.ServerName)
	set("TMDB_API_KEY", &c.Metadata.TMDBAPIKey)
	set("OMDB_API_KEY", &c.Metadata.OMDbAPIKey)
	set("FFMPEG", &c.Transcode.FFmpegPath)
	set("FFPROBE", &c.Transcode.FFprobePath)
	set("HWACCEL", &c.Transcode.HWAccel)
	set("TORBOX_API_KEY", &c.Streaming.TorBoxKey)
	set("ALLDEBRID_API_KEY", &c.Streaming.AllDebridKey)
	set("REALDEBRID_API_KEY", &c.Streaming.RealDebridKey)
	set("PUBLIC_URL", &c.PublicURL)
	set("DIRECT_API", &c.RemoteAccess.API)
	set("ACME_DIRECTORY", &c.RemoteAccess.ACMEDirectory)
	if v, err := strconv.ParseBool(Getenv("REMOTE_ACCESS")); err == nil {
		c.RemoteAccess.Enabled = v
	}
	if v, err := strconv.Atoi(Getenv("PUBLIC_PORT")); err == nil {
		c.RemoteAccess.PublicPort = v
	}
	if v, err := strconv.Atoi(Getenv("SCAN_POLL_SEC")); err == nil {
		c.Scanner.PollSec = v
	}
	if v := Getenv("LOCAL_URLS"); v != "" {
		c.LocalURLs = nil
		for _, u := range strings.Split(v, ",") {
			if u = strings.TrimSpace(u); u != "" {
				c.LocalURLs = append(c.LocalURLs, u)
			}
		}
	}
	if v, err := strconv.ParseBool(Getenv("STREAMING")); err == nil {
		c.Streaming.Enabled = v
	}
}

// Save writes the config back to disk (used for generated secrets and claim state).
func (c *Config) Save() error {
	saveMu.Lock()
	defer saveMu.Unlock()
	return c.save()
}

// save writes the file; the caller holds saveMu.
func (c *Config) save() error {
	out, err := c.clone()
	if err != nil {
		return err
	}
	out.withoutEnv()
	if out.defaultScratch {
		out.Transcode.ScratchDir = ""
	}
	b, err := yaml.Marshal(out)
	if err != nil {
		return err
	}
	tmp := c.Path() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, c.Path())
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
