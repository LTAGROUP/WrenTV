// One title: what it is, its versions and streams, and everything an owner
// can do to it.
import { html, useState, useEffect, useRef, useApi, useQuery, img, post, put, del, act, ago, when, bytes, hours, plural } from '../lib.js';
import { Page, Panel, Grid, Btn, Badge, Poster, Empty, Load, Note, Row, Table, Field, Input, Select, Search, Drawer, Menu, Facts, ask } from '../kit.js';
import { useEvents } from '../app.js';

const KIND = { movie: 'Movie', show: 'TV show', season: 'Season', episode: 'Episode' };

// ---------- fix match ----------

function FixMatch({ item, onClose, onDone }) {
  const [q, setQ] = useState(item.title);
  const [pasted, setPasted] = useState('');
  const kind = item.kind === 'show' ? 'show' : 'movie';
  const found = useApi(q.trim() ? '/api/discover/search?q=' + encodeURIComponent(q.trim()) : null);
  const match = async (tmdbId) => { if (await act(() => post(`/api/items/${item.id}/match`, { tmdbId }), 'Match updated')) onDone(); };
  const id = pasted.match(/\/(?:movie|tv)\/(\d+)/)?.[1] || (/^\s*\d+\s*$/.test(pasted) ? pasted.trim() : null);
  return html`<${Drawer} title="Fix match" sub=${item.title} onClose=${onClose}>
    <${Search} value=${q} onInput=${setQ} placeholder=${kind === 'show' ? 'Search TV shows' : 'Search movies'} />
    ${!q.trim() ? '' : html`<${Load} from=${found} rows=${3} h=${70}>${(d) => { const list = d.items.filter((t) => t.mediaType === kind);
      return list.length ? html`<div>${list.map((t) => html`<div class="match" key=${t.tmdbId}><${Poster} path=${t.posterPath} title=${t.title} w=${46} size="w92" />
        <div class="grow"><b>${t.title}</b> <small>${t.year || ''}</small><p class="muted">${t.overview}</p></div>
        ${t.tmdbId === item.tmdbId && item.matchState === 'matched' ? html`<${Badge} tone="ok">Current</${Badge}>` : html`<${Btn} small onClick=${() => match(t.tmdbId)}>Use this</${Btn}>`}</div>`)}</div>`
        : html`<${Empty} icon="search" title="Nothing found" action=${html`<${Btn} href="/settings">Check the TMDB key</${Btn}>`}>Try another name, or paste a link below.</${Empty}>`; }}</${Load}>`}
    <${Field} label="Or paste a TMDB link or number" error=${pasted && !id ? 'That has no TMDB number in it' : null}><${Input} value=${pasted} onInput=${setPasted} placeholder=${`https://www.themoviedb.org/${kind === 'show' ? 'tv' : 'movie'}/603`} /></${Field}>
    ${id && html`<div><${Btn} onClick=${() => match(Number(id))}>Match to number ${id}</${Btn}></div>`}
  </${Drawer}>`;
}

// ---------- versions, streams and what's remembered ----------

const tracks = (list) => [...new Set((list || []).map((t) => (t.language || t.codec || '').toUpperCase()).filter(Boolean))].join(', ');
function Versions({ files }) {
  return html`<${Panel} title="Versions" icon="movie" sub=${files.length ? plural(files.length, 'version') : ''} flush>
    ${files.length ? files.map((f) => html`<div class="version" key=${f.id}><b>${f.label}</b><small class="mono">${f.release || f.fileName}</small>
      <${Facts} items=${[['Size', f.size ? bytes(f.size) : null], ['Picture', f.height ? `${f.width}×${f.height}` : null], ['Video', [f.videoCodec?.toUpperCase(), f.hdr, f.dvProfile ? `Dolby Vision ${f.dvProfile}` : ''].filter(Boolean).join(' · ')],
        ['File type', f.container?.toUpperCase()], ['Audio', tracks(f.info?.audio)], ['Subtitles', tracks(f.info?.subtitles)], ['From', f.tag]]} /></div>`)
      : html`<${Empty} icon="movie" title="Nothing to play yet">No file or stream is saved for this title.</${Empty}>`}</${Panel}>`;
}

function Streams({ from, pinned, reload }) {
  const pin = (s, mode) => act(() => put('/api/admin/releases/pinned', { streamId: s.id, mode }), 'Release pinned').then(reload);
  const block = async (s) => {
    if (!(await ask({ title: 'Block this release?', text: `${s.release || s.fileName} won't be used again, for any viewer.`, ok: 'Block release', danger: true }))) return;
    act(() => post('/api/admin/releases/blocked', { streamId: s.id }), 'Release blocked').then(reload);
  };
  const columns = [
    { key: 'release', label: 'Release', cell: (s) => html`<div class="release"><b class="mono">${s.release || s.fileName}</b>${pinned && pinned.name === s.release && html` <${Badge} tone="ok">Pinned</${Badge}>`}${s.failures > 0 && html` <${Badge} tone="warn">${plural(s.failures, 'failure')}</${Badge}>`}</div>` },
    { key: 'quality', label: 'Quality', cell: (s) => s.quality },
    { key: 'size', label: 'Size', cell: (s) => (s.size ? bytes(s.size) : '–'), hide: 'phone' },
    { key: 'from', label: 'From', cell: (s) => [s.provider || (s.kind === 'usenet' ? 'Usenet' : ''), s.addon].filter(Boolean).join(' · '), hide: 'tablet' },
    { key: 'act', label: '', align: 'right', cell: (s) => html`<${Menu} title=${'Options for ' + (s.release || s.fileName)} items=${[{ label: 'Prefer this release', icon: 'pin', onClick: () => pin(s, 'prefer') }, { label: 'Only use this release', icon: 'lock', onClick: () => pin(s, 'strict') }, { label: 'Block release', icon: 'ban', danger: true, onClick: () => block(s) }]} />` },
  ];
  const l = from.data?.lookup, dl = from.data?.download;
  return html`<${Panel} title="Streams found" icon="sources" flush sub=${l ? `Searched ${ago(l.lookedAt).toLowerCase()}` : ''}>
    <${Load} from=${from} rows=${2} h=${44}>${(d) => html`
      ${l?.error && html`<div class="inset"><${Note} tone="warn">${l.error}</${Note}></div>`}
      ${dl && html`<div class="inset"><${Note} action=${html`<${Btn} small href="/libraries/downloads">Open downloads</${Btn}>`}>This title is ${dl.status === 'queued' ? 'waiting to download' : 'downloading'} to the server.</${Note}></div>`}
      <${Table} columns=${columns} rows=${d.streams} empty=${html`<${Empty} icon="sources" title="No streams saved">They're searched for when someone presses play, or when you choose Find new streams.</${Empty}>`} />`}</${Load}></${Panel}>`;
}

function Memory({ blocked, pinned, item, reload }) {
  if (!pinned && !blocked.length) return null;
  return html`<${Panel} title="Remembered releases" icon="releases" href="/releases/blocked" flush>
    ${pinned && html`<${Row} title=${pinned.name || 'Pinned release'} sub=${pinned.mode === 'strict' ? 'Only this release is used' : 'Tried first'}><${Badge} tone="ok">Pinned</${Badge}><${Btn} small onClick=${() => act(() => del(`/api/admin/releases/pinned?itemId=${encodeURIComponent(item.id)}`), 'Unpinned').then(reload)}>Unpin</${Btn}></${Row}>`}
    ${blocked.map((b) => html`<${Row} key=${b.key} title=${b.name || b.key} sub=${[b.reason, b.expiresAt ? 'until ' + when(b.expiresAt) : ''].filter(Boolean).join(' · ')}><${Badge} tone="warn">Blocked</${Badge}><${Btn} small onClick=${() => act(() => del(`/api/admin/releases/blocked?key=${encodeURIComponent(b.key)}`), 'Unblocked').then(reload)}>Unblock</${Btn}></${Row}>`)}</${Panel}>`;
}

// The last searches for this title, so "why this release" is one press away.
function Searches({ id }) {
  const h = useApi(`/api/admin/releases/history?itemId=${encodeURIComponent(id)}&limit=5`);
  if (!h.data?.lookups?.length) return null;
  return html`<${Panel} title="Recent searches" icon="search" href="/releases/history" flush>
    ${h.data.lookups.map((l) => html`<${Row} key=${l.id} title=${l.winner || l.error || 'Nothing usable found'} sub=${`${ago(l.at)} · ${plural(l.found, 'release')} found`} />`)}</${Panel}>`;
}

// ---------- collections and history ----------

function Collections({ item }) {
  const all = useApi('/api/collections'); const mine = useApi(`/api/items/${item.id}/collections`);
  const reload = () => { mine.reload(); all.reload(); };
  const manual = (all.data || []).filter((c) => c.kind === 'manual');
  const inIt = manual.filter((c) => mine.data?.includes(c.id)); const out = manual.filter((c) => !mine.data?.includes(c.id));
  const add = async (v) => {
    if (v === 'new') {
      const name = await ask({ title: 'New collection', input: 'Name', ok: 'Create and add' });
      if (name?.trim()) act(() => post('/api/collections', { name: name.trim(), kind: 'manual', itemIds: [item.id] }), 'Collection created').then(reload);
    } else if (v) act(() => post(`/api/collections/${v}/items`, { itemIds: [item.id] }), 'Added to the collection').then(reload);
  };
  return html`<${Panel} title="Collections" icon="collections" href="/collections" flush actions=${html`<${Select} aria-label="Add to a collection" value="" onChange=${add} options=${[['', 'Add to…'], ...out.map((c) => [c.id, c.name]), ['new', 'New collection…']]} />`}>
    <${Load} from=${mine} rows=${1} h=${40}>${() => (inIt.length ? inIt.map((c) => html`<${Row} key=${c.id} title=${c.name}><${Btn} small kind="ghost" icon="close" title=${'Remove from ' + c.name} onClick=${() => act(() => del(`/api/collections/${c.id}/items/${item.id}`), 'Removed from the collection').then(reload)} /></${Row}>`)
      : html`<p class="muted inset">Not in any collection you made yourself.</p>`)}</${Load}></${Panel}>`;
}

function History({ id }) {
  const h = useApi(`/api/admin/history?item=${encodeURIComponent(id)}&limit=20`);
  return html`<${Panel} title="Watch history" icon="activity" flush sub=${h.data?.total ? plural(h.data.total, 'play') : ''}>
    <${Load} from=${h} rows=${2} h=${40}>${(d) => (d.rows?.length ? d.rows.map((r) => html`<${Row} key=${r.id} href=${'/viewers/' + r.userId} title=${r.userName || 'Someone'} sub=${[r.showTitle ? r.title : '', r.client, r.playedSeconds ? hours(r.playedSeconds) : '', ago(r.startedAt)].filter(Boolean).join(' · ')}>${r.completed && html`<${Badge} tone="ok">Finished</${Badge}>`}</${Row}>`)
      : html`<p class="muted inset">Nobody has watched this yet.</p>`)}</${Load}></${Panel}>`;
}

// ---------- seasons and episodes ----------

function Episodes({ seasonId }) {
  const list = useApi(`/api/items/${seasonId}/children`);
  return html`<${Load} from=${list} rows=${4} h=${52}>${(eps) => (eps.length ? eps.map((e) => html`<${Row} key=${e.id} href=${'/libraries/title/' + e.id}
    lead=${html`<span class="ep-still">${e.stillPath ? html`<img src=${img(e.stillPath, 'w300')} alt="" loading="lazy" />` : ''}</span>`}
    title=${`${e.episodeNumber}. ${e.title}`} sub=${[e.airDate, e.runtimeMin ? `${e.runtimeMin} min` : ''].filter(Boolean).join(' · ')}>${e.progress?.watched && html`<${Badge}>Watched</${Badge}>`}</${Row}>`)
    : html`<${Empty} icon="tv" title="No episodes here" />`)}</${Load}>`;
}
function Seasons({ seasons }) {
  const [at, setAt] = useQuery('season');
  const cur = seasons.find((s) => s.id === at) || seasons.find((s) => s.seasonNumber > 0) || seasons[0];
  if (!cur) return html`<${Panel}><${Empty} icon="tv" title="No episodes yet" action=${html`<${Btn} href="/libraries">Scan the library</${Btn}>`} /></${Panel}>`;
  return html`<${Panel} title="Episodes" icon="tv" flush sub=${plural(cur.childCount || 0, 'episode')} actions=${seasons.length > 1 && html`<${Select} aria-label="Season" value=${cur.id} onChange=${setAt} options=${seasons.map((s) => [s.id, s.title || `Season ${s.seasonNumber}`])} />`}>
    <${Episodes} key=${cur.id} seasonId=${cur.id} /></${Panel}>`;
}

// ---------- the page ----------

function Detail({ d, reload }) {
  const item = d.item; const playable = item.kind === 'movie' || item.kind === 'episode'; const top = item.kind === 'movie' || item.kind === 'show';
  const [fixing, setFixing] = useState(false);
  const streams = useApi(d.streaming && playable ? `/api/items/${item.id}/streams` : null, { every: 5000 });
  const blocked = useApi(playable ? '/api/admin/releases/blocked' : null); const pins = useApi(playable ? '/api/admin/releases/pinned' : null);
  const pinned = pins.data?.pinned?.find((p) => p.itemId === item.id);
  const mine = (blocked.data?.blocked || []).filter((b) => b.itemId === item.id);
  const releases = () => { blocked.reload(); pins.reload(); streams.reload(); reload(); };

  const forget = async () => {
    const what = item.kind === 'show' ? 'every episode of this show' : item.kind === 'season' ? 'every episode of this season' : 'this title';
    if (!(await ask({ title: 'Find new streams?', text: `The streams saved for ${what} are forgotten and searched for again.`, ok: 'Find new streams' }))) return;
    await act(() => del(`/api/items/${item.id}/streams`), playable ? 'Searching for new streams' : 'Streams forgotten');
    releases();
  };
  const download = async () => {
    if (!playable && !(await ask({ title: `Download every episode of this ${item.kind === 'show' ? 'show' : 'season'}?`, text: 'This can take a lot of space.', ok: 'Download all' }))) return;
    await act(() => post(`/api/items/${item.id}/server-download`), (r) => `${plural(r.queued, 'download')} added`);
    streams.reload();
  };

  const art = item.backdropPath || item.stillPath;
  const meta = [KIND[item.kind], item.kind === 'episode' ? `S${item.seasonNumber} E${item.episodeNumber}` : item.year, item.runtimeMin ? `${item.runtimeMin} min` : '', item.contentRating, item.rating ? `★ ${item.rating.toFixed(1)}` : ''].filter(Boolean).join(' · ');
  return html`
    <section class="hero-title">${art && html`<img class="art" src=${img(art, 'w1280')} alt="" />`}
      <div class="body"><${Poster} path=${item.posterPath} title=${item.title} w=${118} size="w342" />
        <div class="grow">${d.show && html`<p><a href=${'/libraries/title/' + d.show.id}><b>${d.show.title}</b></a></p>`}<p class="muted">${meta}</p>${item.tagline && html`<p><b>${item.tagline}</b></p>`}${item.overview && html`<p>${item.overview}</p>`}
          <div class="toolbar">${d.streaming && html`<${Badge}>Streamed</${Badge}>`}${top && item.matchState !== 'matched' && html`<${Badge} tone="warn">${item.matchState === 'pending' ? 'Waiting to be matched' : 'Not matched'}</${Badge}>`}${item.genres?.map((g) => html`<${Badge}>${g}</${Badge}>`)}</div></div></div></section>
    ${(top || d.streaming) && html`<div class="toolbar">
      ${top && html`<${Btn} icon="search" onClick=${() => { setFixing(true); }}>Fix match</${Btn}>`}
      ${d.streaming && html`<${Btn} icon="refresh" onClick=${forget}>Find new streams</${Btn}><${Btn} icon="download" onClick=${download}>Download to server</${Btn}>`}</div>`}
    ${item.kind === 'show' && html`<${Seasons} seasons=${d.children || []} />`}
    ${item.kind === 'season' && html`<${Panel} title="Episodes" icon="tv" flush><${Episodes} seasonId=${item.id} /></${Panel}>`}
    ${playable && html`<${Versions} files=${d.files || []} />`}
    ${playable && d.streaming && html`<${Streams} from=${streams} pinned=${pinned} reload=${releases} />`}
    ${playable && html`<${Memory} item=${item} blocked=${mine} pinned=${pinned} reload=${releases} />`}
    ${playable && d.streaming && html`<${Searches} id=${item.id} />`}
    <${Grid} cols=${2}>${top && html`<${Collections} item=${item} />`}${item.kind !== 'season' && html`<${History} id=${item.id} />`}</${Grid}>
    ${fixing && html`<${FixMatch} item=${item} onClose=${() => setFixing(false)} onDone=${() => { setFixing(false); reload(); }} />`}`;
}

export default function Title({ id }) {
  const from = useApi(`/api/items/${encodeURIComponent(id)}`);
  const t = useRef(null);
  useEvents((e) => { if (e.itemId === id && !t.current) t.current = setTimeout(() => { t.current = null; from.reload(); }, 1000); });
  useEffect(() => () => clearTimeout(t.current), []);
  const d = from.data, item = d?.item;
  const watch = item && item.kind !== 'season' && html`<${Btn} kind="primary" icon="play" href=${'/watch/item/' + item.id}>Watch</${Btn}>`;
  return html`<${Page} title=${item ? item.title : 'Title'} sub=${item && html`<a href=${'/libraries/' + item.libraryId}>Back to the library</a>`} actions=${watch} stale=${from.stale}>
    ${from.error?.status === 404 && !d ? html`<${Panel}><${Empty} icon="search" title="This title isn't on the server" action=${html`<${Btn} href="/libraries">Open libraries</${Btn}>`}>It may have been removed, or matched to something else.</${Empty}></${Panel}>`
      : html`<${Load} from=${from} rows=${3} h=${130}>${(x) => html`<${Detail} d=${x} reload=${from.reload} />`}</${Load}>`}</${Page}>`;
}
