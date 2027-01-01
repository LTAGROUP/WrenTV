# Wren TV

**A free, self-hosted media server for your movies and shows: direct play at full quality, no ads, no paywalls.**

Dolby Vision, HDR10 and Dolby Atmos play untouched on devices that support them. The server transcodes only when a
device truly can't play the file, and hardware transcoding is free. Accounts are optional: run it fully offline with local usernames, or turn on
Wren TV accounts for Plex-style sharing and automatic remote access. Open source under the
[AGPL-3.0](LICENSE).

![Home, with Continue Watching and the watchlist](docs/screenshots/home.webp)

| Movies | Shows |
|:---:|:---:|
| ![A movie's page, with ratings, cast and its collection](docs/screenshots/movie.webp) | ![A show's page, with its seasons and episodes](docs/screenshots/show.webp) |
| **Browse everything** | **Live TV** |
| ![Every TV show, by genre and popularity](docs/screenshots/shows.webp) | ![Live TV with a channel guide](docs/screenshots/live-tv.webp) |

<sub>The Mac app. The other apps and the web player have the same design.</sub>

## Highlights

- **Direct play first.** Remuxing keeps HDR10 and Dolby Vision (profile 7 plays as HDR10 where dual-layer isn't
  supported) and passes Dolby Digital Plus Atmos through. Android devices also pass TrueHD and DTS to a receiver that
  takes them. On iPhone, iPad and Apple TV, TrueHD and DTS become lossless ALAC, which keeps the channels but not
  TrueHD's Atmos height objects. Transcoding is the last resort.
- **Free hardware transcoding.** VideoToolbox, NVENC, Quick Sync, VAAPI and AMF are auto-detected. With
  jellyfin-ffmpeg (included in the Docker image), HDR→SDR tone mapping runs on the CPU to keep dark scenes visible,
  and those transcodes are capped at 1080p.
- **No account required.** Local accounts work with no internet and no outside service. Wren TV accounts are an
  optional extra (sharing by email, signing in a TV with a QR code, remote HTTPS without a domain).
- **Apps for every screen.** Web, iPhone/iPad, Apple TV, Android, Android TV, macOS and Windows, with offline
  downloads on phones, tablets, the Mac and Windows.
- **Profiles.** Everyone sharing an account gets their own history, watchlist, trackers and downloads, with a monster
  for a face. Add a PIN, or make a kids' profile with a highest rating. In every app and the web player.
- **Live TV.** Add an M3U playlist, an Xtream login or a Stremio addon for a channel guide, favorites, and what's on now.
- **Fast scans.** New episodes show up in seconds, and metadata fills in while you browse.
- **Bring your own accounts.** Connect your own Usenet or debrid account (TorBox, AllDebrid or Real-Debrid) to play
  files you have the rights to, with per-user limits. No sources are included.
- **Playback that keeps going.** Films carry on through a server restart, a crashed converter or a dead source. Every
  play is recorded, so when something did go wrong you can see why.
- **A console for the owner.** Who's watching, server health, sources, viewers, release rules, cache, a release
  calendar, collections, home screens, notifications and nightly backups, from any browser.
- **Built for backends.** Integration API, signed webhooks, and one static Go binary that runs on Docker, Linux,
  macOS and Windows.

## How it compares

| | Wren TV | Plex | Jellyfin | Emby |
|---|---|---|---|---|
| Price | Free | Free; Plex Pass for remote streaming, downloads, HW transcoding | Free | Free; Premiere for HW transcoding, downloads |
| Source code | Public | Closed | Open (GPL) | Closed |
| Account required | No (optional) | Yes | No | No (optional) |
| Works with no internet | Yes | Limited | Yes | Yes |
| Hardware transcoding | Free | Plex Pass | Free | Premiere |
| Dolby Vision + Atmos kept when remuxing | Yes (TrueHD Atmos depends on the device) | Partly | Partly | Partly |
| Remote HTTPS without a domain or proxy | Yes (with a Wren TV account) | Yes | No (reverse proxy) | No (reverse proxy) |
| Offline downloads on devices | Free | Plex Pass | Some apps | Premiere |
| Built-in debrid streaming | Yes | No | Plugins | No |
| Ads or promoted content | None | Yes | None | None |
| Music, photos, smart-TV apps (Roku, Samsung, LG) | Not yet | Yes | Yes | Yes |
| Maturity | New | Mature | Mature | Mature |

**Why not Jellyfin?** Jellyfin is great, and if it works for you, keep it. Wren TV is for people who want Plex's
polish and conveniences (one-tap sharing, QR sign-in on TVs, remote access with no setup) without Plex's
account requirement and paywalls, plus playback that keeps Dolby Vision and Dolby Digital Plus Atmos on Apple devices.

**Not there yet:** music, photos, and apps for Roku, Samsung, LG and game consoles. The Apple TV app is
in TestFlight beta. Wren TV is young, so expect rough edges and please [open an issue](https://github.com/LTAGROUP/WrenTV/issues).

## Quick start

### Docker

The image is published to GitHub Container Registry on every push to `main`:

```bash
docker pull ghcr.io/ltagroup/wrentv:latest
docker run -d --name wrentv -p 32500:32500 \
  -v ./config:/config -v /path/to/media:/media:ro \
  ghcr.io/ltagroup/wrentv:latest
```

Or use the compose file:

```bash
docker compose -f deploy/docker/docker-compose.yml up -d
```

Then open `http://<server>:32500`, create the owner account, and add a library (for example `/media/Movies`).
A free [TMDB API key](https://www.themoviedb.org/settings/api) in **Settings** gives you posters and metadata.

| Address | What it is |
|---|---|
| `http://<server>:32500/` | The console, for admins: manage the server |
| `http://<server>:32500/watch` | The web player, for everyone |

People who aren't admins go straight to the player. Links to the old addresses still work.

To update:

```bash
docker compose pull && docker compose up -d
```

Use `network_mode: host` on Linux so automatic port forwarding (UPnP) and LAN address detection see the real network.
Mount your media read-only. Config and the database live in `/config`. The image bundles jellyfin-ffmpeg; uncomment
`/dev/dri` (Intel/AMD) or the NVIDIA block in the compose file for hardware transcoding.

### Native

```bash
go build -o bin/wrentv ./cmd/wrentv
./bin/wrentv                 # run in the foreground
sudo ./bin/wrentv install    # install as a system service (systemd / launchd / Windows SCM)
./bin/wrentv start|stop|restart|status|uninstall|version
```

Requires `ffmpeg` and `ffprobe` on `PATH` (or set `transcode.ffmpeg_path`). On macOS, `brew install ffmpeg`.
Unit files: `deploy/systemd/wrentv.service`, `deploy/launchd/com.wrentv.server.plist`, `deploy/windows/README.md`.

### Apps

| Platform | Get it |
|---|---|
| Web | Built into the server at `http://<server>:32500/watch` |
| macOS | [WrenTV-macOS.dmg](https://github.com/LTAGROUP/WrenTV/releases/latest/download/WrenTV-macOS.dmg) (updates itself) |
| Windows | [WrenTV-Windows-Setup.exe](https://github.com/LTAGROUP/WrenTV/releases/latest/download/WrenTV-Windows-Setup.exe) (updates itself from 1.8.5) |
| Android | [WrenTV-Android.apk](https://github.com/LTAGROUP/WrenTV/releases/latest/download/WrenTV-Android.apk) (updates itself from 1.8.5) |
| Android TV / Google TV | [WrenTV-AndroidTV.apk](https://github.com/LTAGROUP/WrenTV/releases/latest/download/WrenTV-AndroidTV.apk) (updates itself from 1.8.5) |
| iPhone, iPad | [App Store](https://apps.apple.com/app/wren-tv/id6823729653) |
| Apple TV | [TestFlight beta](https://testflight.apple.com/join/VzW2XUBM) |

Full docs: [wrentv.com/docs](https://wrentv.com/docs/).

### Signing in

- **Wren TV accounts** (see [below](#wren-tv-accounts)): people sign in with their email, and the apps find their
  servers automatically. Owners share by email.
- **Local accounts**, if you want them: admins add them under **Viewers → Add local account** for people who don't want
  a Wren TV account. In the apps, choose **Connect to a server by address**, enter the address, then sign in with
  the username and password.

Both work on every server, so there's nothing to switch.

### Profiles

Several people can share one account, each with their own profile. Profiles need server 1.8.1 or later.

- **What's separate:** history, Continue Watching, watchlist, tracker links, catalogs, home screen layouts, Live TV
  favorites, settings and downloads. What was watched before profiles stays with the main profile.
- **The main profile** adds, edits and removes the others. Everyone else can change their own name, monster and PIN.
- **PINs** are optional and have four digits. The server checks them, and slows down after wrong tries.
- **Kids' profiles** only show titles up to a rating you choose. Unrated titles, Live TV and Settings are hidden.
- **Stream and download limits** are shared by everyone on the account.

Every app has profiles, and so does the web player. Older versions always open the main profile, so PINs and kids'
limits don't apply there: update the apps on every device a child uses.

### First run from the command line

```bash
curl -X POST localhost:32500/api/auth/login -d '{"username":"me","password":"…"}'       # a local admin → {token}
curl -X POST localhost:32500/api/libraries -H "Authorization: Bearer $TOKEN" \
     -d '{"name":"Movies","type":"movies","paths":["/media/Movies"]}'
```

## Configuration

`wrentv.yaml` lives in the data directory and is created on first start:

| Platform | Data directory                         |
|----------|----------------------------------------|
| Docker   | `/config`                              |
| macOS    | `~/Library/Application Support/Wren TV` |
| Linux    | `/var/lib/wrentv` (root) or `~/.local/share/wrentv` |
| Windows  | `C:\ProgramData\WrenTV`                |

```yaml
server_name: Wren TV
listen: ":32500"
public_url: ""                 # externally reachable URL
trusted_proxies: []            # reverse proxies whose X-Forwarded-For is believed; empty = any on a private network
integration_key: wtv_…         # generated; for backend services (X-WrenTV-Key)
remote_access:                 # automatic HTTPS addresses (Wren TV accounts only)
  enabled: true
  upnp: true                   # forward a port with UPnP / NAT-PMP
  public_port: 0               # a port you forwarded by hand (replaces UPnP)
  allow_http: false            # true lets devices outside your network connect without HTTPS
metadata:
  tmdb_api_key: ""
  language: en-US
  workers: 8
transcode:
  ffmpeg_path: ffmpeg
  ffprobe_path: ffprobe
  hwaccel: auto                # auto | videotoolbox | nvenc | qsv | vaapi | amf | none
  vaapi_device: /dev/dri/renderD128
streaming:
  enabled: false
  torbox_key: ""
  alldebrid_key: ""
  realdebrid_key: ""
  provider_order: [torbox, alldebrid, realdebrid]
  addons: []                   # none included; add your own as { name: …, url: "https://…/manifest.json", enabled: true }
  qualities: [2160p, 1080p]    # a stream is saved for each; with none found, 1080p, 720p or SD stands in
  max_size_gb: { 2160p: 0, 1080p: 0 } # per file; 0 = any size
  prefetch: true               # find the rest of the season in the background
  lookup_on_open: true         # start finding streams when a details page opens
  mode: stream                 # stream | download (also save what's watched as files)
  download_while_playing: false # start server downloads while people watch
  movie_library: ""            # where downloads go (library ids)
  show_library: ""
  download_quality: 2160p
  limits:                      # 0 = no limit
    max_streams: 0             # debrid streams at once, all users
    bandwidth_mbps: 0          # all debrid traffic
    per_stream_mbps: 0
    download_mbps: 0
    max_downloads: 2           # server downloads at once
    prefetch_workers: 2
    download_quota_gb: 0
    min_free_gb: 20
users:                         # defaults; each user can override them
  max_streams: 0               # playbacks at once per user
  device_downloads: true
  max_downloads: 2             # device downloads at once per user
webhooks:
  - url: https://backend.example.com/wrentv
    secret: change-me
    events: [download.completed, download.failed, stream.unavailable]
scanner:
  watch: true
  poll_sec: 0                  # folder poll interval (0 = 5s macOS, 30s elsewhere)
  interval_min: 30             # full incremental rescan safety net
  probe_workers: 4             # -1 = probe on first play only (best for debrid/cloud mounts)
```

Environment overrides: `WRENTV_DATA_DIR`, `WRENTV_LISTEN`, `WRENTV_SERVER_NAME`, `WRENTV_PUBLIC_URL`,
`WRENTV_TMDB_API_KEY`,
`WRENTV_FFMPEG`, `WRENTV_FFPROBE`, `WRENTV_HWACCEL`, `WRENTV_SCAN_POLL_SEC`, `WRENTV_STREAMING`,
`WRENTV_TORBOX_API_KEY`, `WRENTV_ALLDEBRID_API_KEY`, `WRENTV_REALDEBRID_API_KEY`,
`WRENTV_REMOTE_ACCESS`, `WRENTV_PUBLIC_PORT`, `WRENTV_ACME_DIRECTORY`, `WRENTV_DIRECT_API`.

## Streaming

Streaming is off until you turn it on, and Wren TV comes with no sources: no addons, indexers or accounts are included
or suggested. You connect your own, to play files you have the rights to.

> [!IMPORTANT]
> Search shows titles from [TMDB](https://www.themoviedb.org/), a public catalog of movies and shows. A title appearing
> there doesn't mean it's available, or that you may stream or download it. Wren TV can't tell what your sources return
> is licensed for. You're responsible for the sources you connect and for only using content you have the rights to.

Turn it on under **Sources** in the console, then add a debrid API key and a Stremio addon, or a Usenet server and an
indexer. A debrid service plays releases but doesn't look for them, so it needs an addon too. You can add more than
one debrid account, news server, indexer or addon: the server watches how each one is doing and moves to the next when
one fails. **Releases** decides which version plays (qualities, sizes, words to skip or prefer, profiles per viewer),
and lets you pin or block a release.
Everyone who may stream (on by default, set per user) then sees two extra libraries, *Streaming Movies* and
*Streaming Shows*, and search results for titles the server doesn't have.

- Pressing play asks the addons for releases, keeps the ones your debrid service has **cached** (uncached releases
  are never downloaded), and plays the best match. Bytes always go through this server, so debrid links stay private.
- Season packs fill every episode they contain, and the rest of the season is looked up in the background.
- When a stored link stops working, the server re-adds the release; after repeated failures it forgets the stream and
  searches again. Admins can force this with **Find new streams** on a title.
- A file for the same movie or episode in a regular library takes precedence, and the streamed copy is hidden.
- Download mode (or **Download to server** on a title) saves streamed titles into the libraries you pick, named
  `Title (Year) {tmdb-ID}/…`. A disk quota and a free-space floor stop downloads before the disk fills.
  Downloads wait until nobody is watching, unless you turn on **Download while people are watching** under **Cache**.
  Damaged Usenet posts are repaired with their PAR2 files.
- A source gets 10 seconds to start. If it's slow or gone, another one plays.

Upgrading from a version with torrent support removes the torrent engine and its `/api/torrents` and
`/api/integration/torrents` endpoints, and deletes torrent-backed items. A Real-Debrid key from the old
`torrents.debrid` setting carries over.

## Looking after the server

![The console's overview: what's playing, the last 30 days, the server and its health](docs/screenshots/console.webp)

- **Overview** shows what's playing and anything that needs you, with what to do about it. **Problems** keeps the
  list, the logs and a record of who changed what.
- **Notifications** tells you by Discord, Telegram, ntfy, email or a webhook.
- **Maintenance → Backups** saves the database and settings every night (not your media). Restoring one can be undone.
- **Integrations** connects Sonarr, Radarr, Overseerr, Jellyseerr or Seerr, Simkl, Trakt, MDBList and BingeCat, and
  makes API keys with only the access you choose.

![Services the console can connect](docs/screenshots/integrations.webp)

## Integration API (for backend services)

Backends authenticate with the integration key: `X-WrenTV-Key: wtv_…`.

| Method | Path | Body |
|--------|------|------|
| GET    | `/api/integration/libraries` | |
| POST   | `/api/integration/libraries` | `{"name","type":"movies"|"shows","paths":[…]}` |
| POST   | `/api/integration/libraries/{id}/scan` | |

Webhooks are signed with the webhook secret:

```http
POST https://backend.example.com/wrentv
X-WrenTV-Event: download.completed
X-WrenTV-Signature: sha256=<hex HMAC-SHA256 of the body using the webhook secret>
```

```json
{
  "event": "download.completed",
  "id": "…",
  "timestamp": 1760000000,
  "server": { "id": "…", "name": "Wren TV", "url": "https://wrentv.example.com" },
  "data": { "id": "…", "itemId": "…", "title": "…", "quality": "2160p", "status": "done", "path": "/media/Movies/…", "bytes": 0, "total": 0 }
}
```

Events: `download.completed`, `download.failed` (a server download) and `stream.unavailable` (no cached release
was found for a title someone tried to play).

## Client API (summary)

Authenticate with `Authorization: Bearer <token>` (from `/api/auth/login`).

- `GET /api/home`: continue watching, next up and recently added, limited to the libraries the user can access.
- `GET /api/libraries`, `GET /api/libraries/{id}/items`, `GET /api/items/{id}`, `GET /api/items/{id}/children`, `GET /api/search?q=`
- `POST /api/items/{id}/play` with `{"caps": {...}, "audioIndex", "maxWidth"}` returns `{engine, method, url, …}`, or `202 pending` while a stream is being found
- `GET /api/discover/search?q=`: every matching movie and show, linked to library items; `POST /api/streaming/titles` `{"tmdbId","mediaType"}` adds one to the streaming library
- `POST /api/items/{id}/download` `{"fileId"}` returns a 24-hour link (`/download/<ticket>/<name>`) to the original file, or `202 pending`
- `POST /api/items/{id}/progress`, `POST /api/items/{id}/watched`, `DELETE /api/sessions/{sid}`
- `GET /api/events`: server-sent events (library changes, scan progress)
- `GET /api/me` includes the user's effective `limits` and the open `profile`
- `GET /api/me/profiles` lists the account's profiles; `POST /api/me/profiles/{id}/open` `{"pin"}` returns a token for one.
  The token from signing in is the main profile's
- Admin: `/api/libraries` (CRUD and scan), `/api/users` (with per-user `limits`), `/api/admin/status`, `/api/admin/settings`,
  `/api/admin/downloads`, `/api/items/{id}/server-download`, `/api/items/{id}/streams`

## Wren TV accounts

Every server signs people in with the hosted Wren TV account service; there's nothing to set up. Open the web app,
sign in, and claim the server with the claim code printed in the server log. (`supabase/migrations/` is that
service's schema: profiles, server claiming, and sharing and invites.)

Local accounts keep working in this mode. Admins create them under **Viewers → Add local account** (or `POST /api/users`),
and those people sign in by entering the server's address in the app and then their username and password.
`GET /api/server` reports `"localAccounts": true` so apps know to offer the username form.

An account belongs to one server: its own, or one shared with it. Accounts that already had two keep both.

### Remote access (automatic HTTPS)

A claimed server gets secure addresses without a domain or reverse proxy, like Plex's plex.direct:

- `https://192-168-1-20.<id>.wrentv.net:32500` for each LAN address, and
- `https://203-0-113-7.<id>.wrentv.net:<port>` for its public address, when it's reachable from the internet.

The server forwards a port on the router (UPnP or NAT-PMP, or `remote_access.public_port` for a manual forward),
asks the address service (`api.wrentv.net`, a Cloudflare Worker in the website repo) to publish the DNS records,
and gets a wildcard Let's Encrypt certificate for `*.<id>.wrentv.net` with a DNS-01 challenge. The certificate is
stored in `<data>/certs/direct/` and renewed automatically. HTTP and HTTPS share the listen port. The addresses are
published in the heartbeat (`local_urls` and `remote_url`), so the web player at watch.wrentv.com and the apps can
use them. Video always goes straight from the server to the viewer.

From outside its own network, a claimed server with remote access on only accepts HTTPS (`remote_access.allow_http`
turns that off). Reverse proxies on a private network, or listed in `trusted_proxies`, may use HTTP.

Behind CGNAT (an internet provider sharing one public IP between customers) the server is only reachable at home;
the settings page says so. Some routers block DNS answers that point to LAN addresses ("DNS rebinding protection"):
allow `wrentv.net` there, or viewers at home fall back to the public address.

## Credits

The layout of the server console, and some of the server's reliability ideas, were inspired by
[Ether](https://github.com/braedonsaunders/ether), a GPL-3.0 media server. Wren TV is a separate project: it isn't
affiliated with or endorsed by Ether, and doesn't include its code.

Parts of the apps' look, such as the title pages, the network tiles and the profile menu, were inspired by
[Vela](https://github.com/braedonsaunders/vela), a GPL-3.0 media player from the same developer as Ether. Wren TV isn't
affiliated with or endorsed by Vela either.

Wren TV uses Trakt but is not endorsed or certified by Trakt.

## License

Wren TV is free software under the [GNU Affero General Public License v3.0](LICENSE). You can use, change and share
it. If you share a changed version, or run one as a service other people use over a network, you must make your
source code available under the same license.
