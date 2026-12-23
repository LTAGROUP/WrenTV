// Home screens: the rows of each page, for everyone or one viewer, with the
// page itself drawn beside them. Brand hubs are made here too.
import { html, useState, useEffect, useMemo, useRef, useApi, useQuery, go, act, post, patch, put, del, forget, plural, cls } from '../lib.js';
import { Page, Panel, Btn, Badge, Field, Input, Select, Segmented, Chips, Words, Toggle, Search, Poster, Row, Empty, Load, Note, Drawer, Dialog, Menu, Sortable, SaveBar, Skeleton, Icon, Logo, ask, useForm } from '../kit.js';
import { useViewers, Audience, DateWindow, datesProblem, usePreview, Strip, art } from './content-shared.js';

const DAYS = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'];
const TYPE = { shelf: 'Shelf', category: 'Category', collection: 'Collection', hub: 'Hub' };
const keyOf = (e) => `${e.type}|${e.ref}`;
const nameOf = (e) => e.options?.title || e.title || e.ref;
const hour = (h) => `${String(h).padStart(2, '0')}:00`;
const md = (s) => { const [m, d] = s.split('-').map(Number); return new Date(2000, m - 1, d).toLocaleDateString(undefined, { day: 'numeric', month: 'short' }); };

// The row's own rules in words, for the list.
function rulesText(o) {
  const out = [];
  const a = o?.audience, s = o?.schedule;
  if (a?.mode === 'only') out.push(`Only ${plural(a.userIds?.length || 0, 'viewer')}`);
  if (a?.mode === 'except') out.push(`All but ${plural(a.userIds?.length || 0, 'viewer')}`);
  if (s?.from) out.push(`${md(s.from)} to ${md(s.until)}`);
  if (s?.weekdays?.length) out.push(s.weekdays.map((d) => DAYS[d]).join(' '));
  if (s && (s.startHour || 0) !== (s.endHour || 0)) out.push(`${hour(s.startHour || 0)}–${hour(s.endHour || 0)}`);
  if (o?.minItems > 0) out.push(`At least ${o.minItems} titles`);
  return out.join(' · ');
}

// ---------- one row's options ----------

function RowDrawer({ row, forEveryone, viewers, onChange, onRemove, onClose }) {
  const o = row.options || {}; const s = o.schedule || {};
  const set = (k, v) => onChange({ ...row, options: { ...o, [k]: v } });
  const when = (more) => {
    const n = { ...s, ...more };
    const empty = !n.from && !n.until && !n.weekdays?.length && (n.startHour || 0) === (n.endHour || 0);
    set('schedule', empty ? undefined : n);
  };
  const hours = Array.from({ length: 25 }, (_, h) => [h, hour(h)]);
  const hoursOn = (s.startHour || 0) !== (s.endHour || 0);
  return html`<${Drawer} title=${nameOf(row)} sub=${row.detail || TYPE[row.type]} onClose=${onClose} footer=${html`<${Btn} kind="danger" icon="trash" onClick=${onRemove}>Remove from page</${Btn}><${Btn} kind="primary" onClick=${onClose}>Done</${Btn}>`}>
    ${row.type === 'collection' && html`<small>A collection set to show on this page comes back after removing. Turn it off instead, or <a href=${'/collections/' + row.ref}><b>edit the collection</b></a>.</small>`}
    <${Field} label="Show on the page" row><${Toggle} value=${!row.hidden} onChange=${(x) => onChange({ ...row, hidden: !x })} label="Show on the page" /></${Field}>
    <${Field} label="Row title" hint="Leave empty to keep its own name"><${Input} value=${o.title || ''} maxlength="80" placeholder=${row.title} onInput=${(x) => set('title', x)} /></${Field}>
    ${forEveryone && html`<${Audience} value=${o.audience} onChange=${(a) => set('audience', a || undefined)} viewers=${viewers} />`}
    <${DateWindow} from=${s.from || ''} until=${s.until || ''} label="Time of year" onChange=${(from, until) => when({ from, until })} />
    <div class="field"><div class="lab"><b>Days</b><small>None picked means every day</small></div><${Chips} value=${s.weekdays || []} onChange=${(weekdays) => when({ weekdays: [...weekdays].sort() })} options=${DAYS.map((d, i) => [i, d])} /></div>
    <${Field} label="Only at certain hours" row><${Toggle} value=${hoursOn} onChange=${(x) => when(x ? { startHour: 18, endHour: 23 } : { startHour: 0, endHour: 0 })} label="Only at certain hours" /></${Field}>
    ${hoursOn && html`<div class="fields two"><${Field} label="From"><${Select} value=${s.startHour || 0} onChange=${(startHour) => when({ startHour })} options=${hours} /></${Field}><${Field} label="Until" hint="May run past midnight"><${Select} value=${s.endHour || 0} onChange=${(endHour) => when({ endHour })} options=${hours} /></${Field}></div>`}
    <${Field} label="Hide when it has fewer titles than" hint="0 shows it with any number"><${Input} type="number" min="0" max="100" value=${o.minItems || ''} placeholder="0" onInput=${(x) => set('minItems', x || 0)} /></${Field}></${Drawer}>`;
}

// ---------- adding a row ----------

const KINDS = [['', 'All'], ['shelf', 'Shelves'], ['category', 'Categories'], ['collection', 'Collections'], ['hub', 'Hubs']];
function AddDrawer({ options, have, onAdd, onClose }) {
  const [kind, setKind] = useState(''); const [q, setQ] = useState('');
  const list = options.filter((o) => !have.has(keyOf(o)) && (!kind || o.type === kind) && `${o.title} ${o.detail}`.toLowerCase().includes(q.toLowerCase()));
  return html`<${Drawer} title="Add a row" onClose=${onClose}>
    <${Search} value=${q} onInput=${setQ} placeholder="Search rows" /><div><${Segmented} label="Kind of row" value=${kind} onChange=${setKind} options=${KINDS} /></div>
    ${list.length ? html`<div>${list.map((o) => html`<${Row} key=${keyOf(o)} title=${o.title || o.ref} sub=${o.detail}><${Btn} small icon="plus" title=${`Add ${o.title}`} onClick=${() => onAdd(o)}>Add</${Btn}></${Row}>`)}</div>`
    : html`<${Empty} icon="search" title="Nothing left to add">${kind === 'collection' ? 'Make a collection first.' : 'Try another kind.'}</${Empty}>`}</${Drawer}>`;
}

// ---------- the page as they see it ----------

function HubTiles({ hubs, logos }) {
  return html`<div class="strip">${hubs.map((h) => html`<span class="hub-tile" style=${{ background: h.color || null }} title=${h.name}>${h.backdropPath && !(logos && h.logoPath) && html`<img src=${art(h.backdropPath, 'w300')} alt="" loading="lazy" />`}${logos && h.logoPath && html`<img class="mark" src=${art(h.logoPath, 'w300')} alt="" loading="lazy" />`}<b>${h.name}</b></span>`)}</div>`;
}
function PreviewRow({ row }) {
  const titles = row.kind === 'titles' ? (row.titles || []).map((t) => ({ ...t, missing: !t.item && !!row.subtitle })) : [...(row.items || []), ...(row.missing || []).map((t) => ({ ...t, missing: true }))];
  return html`<section class="page-row"><h3>${row.title}</h3><small>${row.why}${row.subtitle ? ` · ${row.subtitle}` : ''}</small>
    ${row.kind === 'hubs' ? html`<${HubTiles} hubs=${row.hubs || []} logos=${row.style === 'logos'} />` : html`<${Strip} list=${titles.slice(0, 14)} />`}</section>`;
}
function PagePreview({ preview, who }) {
  const d = preview.data;
  return html`<${Panel} title="Preview" sub=${who} class="page-preview" actions=${preview.busy && d && html`<span class="spin" aria-label="Updating"></span>`}>
    <div aria-live="polite">${preview.error ? html`<${Note} tone="warn" action=${html`<${Btn} small onClick=${preview.retry}>Try again</${Btn}>`}>${preview.error.message}</${Note}>`
    : !d ? html`<${Skeleton} rows=${4} h=${120} />`
    : html`${d.rows.length ? d.rows.map((r) => html`<${PreviewRow} key=${r.id} row=${r} />`) : html`<${Empty} icon="home" title="This page is empty">Add a row, or check that your libraries have titles.</${Empty}>`}
      ${d.skipped.length > 0 && html`<div class="skipped"><h3>Not showing</h3>${d.skipped.map((s) => html`<div class="line"><div class="grow"><b>${s.title}</b></div><small>${s.why === 'hidden' ? 'Turned off' : s.why[0].toUpperCase() + s.why.slice(1)}</small></div>`)}</div>`}`}</div></${Panel}>`;
}

// ---------- arranging one page ----------

const clean = (e) => ({ type: e.type, ref: e.ref, hidden: !!e.hidden, options: e.options });

function CopyDialog({ viewers, from, onCopy, onClose }) {
  const [to, setTo] = useState([]);
  const options = [['default', 'Everyone\'s default'], ['all', 'All viewers'], ...viewers.map((v) => [v.id, v.name])].filter(([k]) => k !== from);
  return html`<${Dialog} title="Copy this page to" onClose=${onClose} footer=${html`<${Btn} kind="ghost" onClick=${onClose}>Cancel</${Btn}><${Btn} kind="primary" disabled=${!to.length} onClick=${() => onCopy(to)}>Copy page</${Btn}>`}>
    <p class="muted">Their rows for this page are replaced.</p><${Chips} value=${to} onChange=${setTo} options=${options} /></${Dialog}>`;
}

function Arrange({ page, who, whoName, viewers, dirtyRef }) {
  const url = `/api/admin/layouts/${encodeURIComponent(page)}`; const q = `?user=${encodeURIComponent(who)}`;
  const conf = useApi(url + q);
  const saved = useMemo(() => ({ entries: conf.data?.entries || [] }), [conf.data]);
  const form = useForm(saved, async (_, v) => { await put(url + q, { entries: v.entries.map(clean) }); await conf.reload(); return {}; });
  const entries = form.value.entries;
  const [open, setOpen] = useState(null); const [adding, setAdding] = useState(false); const [copying, setCopying] = useState(false);
  const [version, setVersion] = useState(0);
  dirtyRef.current = form.dirty;
  const setRows = (list) => form.set('entries', list);
  const change = ({ hidden, ...row }) => setRows(entries.map((e) => (keyOf(e) === keyOf(row) ? (hidden ? { ...row, hidden } : row) : e)));
  const preview = usePreview(`${url}/preview${q}&v=${version}`, conf.data ? { entries: entries.map(clean) } : null, 500);
  const forEveryone = who === 'default';
  const own = forEveryone ? conf.data?.hasDefault : conf.data?.custom;
  const reset = async () => {
    const text = forEveryone ? 'Goes back to the rows Wren TV starts with.' : `${whoName} goes back to everyone's default.`;
    if (!(await ask({ title: 'Reset this page?', text, ok: 'Reset page', danger: true }))) return;
    if (await act(() => del(url + q), 'Page reset')) { form.discard(); await conf.reload(); setVersion((x) => x + 1); }
  };
  const copy = async (to) => {
    const ok = await act(async () => {
      // Only a saved page can be copied.
      if (form.dirty || !own) { await put(url + q, { entries: entries.map(clean) }); form.discard(); await conf.reload(); }
      return post(url + '/copy', { from: who, to });
    }, (r) => `Copied to ${plural(r.copied, 'page')}`);
    if (ok) { forget(url); setCopying(false); }
  };
  const current = open && entries.find((e) => keyOf(e) === open);
  return html`<div class="editor home"><div class="stack" style="gap:18px">
    <${Panel} title="Rows" sub=${conf.data ? (own ? (forEveryone ? 'Your default' : 'Their own') : forEveryone ? 'Wren TV\'s starting rows' : 'Same as the default') : ''} flush actions=${html`<${Btn} small kind="primary" icon="plus" onClick=${() => setAdding(true)}>Add row</${Btn}><${Menu} items=${[{ label: 'Copy this page to…', icon: 'upload', onClick: () => setCopying(true) }, own && { label: 'Reset page', icon: 'refresh', danger: true, onClick: reset }]} />`}>
      <${Load} from=${conf} rows=${6} h=${44}>${() => entries.length ? html`<${Sortable} items=${entries} keyOf=${keyOf} onOrder=${setRows}>${(e, handle) => html`<div class=${cls('line', 'row-line', e.hidden && 'off')}>${handle}
        <button type="button" class="grow" onClick=${() => setOpen(keyOf(e))}><b>${nameOf(e)}</b><small>${[TYPE[e.type], rulesText(e.options)].filter(Boolean).join(' · ')}</small></button>
        <${Toggle} value=${!e.hidden} onChange=${(x) => change({ ...e, hidden: !x })} label=${`Show ${nameOf(e)}`} />
        <${Btn} small kind="ghost" icon="edit" title=${`Options for ${nameOf(e)}`} onClick=${() => setOpen(keyOf(e))} /></div>`}</${Sortable}>`
      : html`<${Empty} icon="home" title="No rows" action=${html`<${Btn} onClick=${() => setAdding(true)}>Add row</${Btn}>`} />`}</${Load}></${Panel}>
    </div><${PagePreview} preview=${preview} who=${forEveryone ? 'As you would see the default' : `As ${whoName} sees it`} />
    <${SaveBar} form=${form} />
    ${current && html`<${RowDrawer} row=${current} forEveryone=${forEveryone} viewers=${viewers} onChange=${change} onClose=${() => setOpen(null)} onRemove=${() => { setRows(entries.filter((e) => keyOf(e) !== open)); setOpen(null); }} />`}
    ${adding && html`<${AddDrawer} options=${conf.data?.options || []} have=${new Set(entries.map(keyOf))} onClose=${() => setAdding(false)} onAdd=${({ hidden, options, ...o }) => setRows([...entries, o])} />`}
    ${copying && html`<${CopyDialog} viewers=${viewers} from=${who} onCopy=${copy} onClose=${() => setCopying(false)} />`}</div>`;
}

function Screens() {
  const libs = useApi('/api/libraries'); const viewers = useViewers();
  const [page, setPage] = useQuery('page', 'home'); const [who, setWho] = useQuery('viewer', 'default');
  const dirtyRef = useRef(false);
  const leave = async (then) => { if (!dirtyRef.current || await ask({ title: 'Leave without saving?', text: 'Your changes to this page will be lost.', ok: 'Leave', cancel: 'Stay' })) { dirtyRef.current = false; then(); } };
  const pages = [['home', 'Home'], ['movies', 'Movies'], ['shows', 'TV Shows'], ...(libs.data || []).map((l) => [`library:${l.id}`, `Library: ${l.name}`])];
  const whoName = who === 'default' ? 'Everyone' : viewers.find((v) => v.id === who)?.name || 'This viewer';
  return html`<${Page} title="Home screens" sub="Choose the rows each page shows" wide actions=${html`<${Btn} icon="tv" href="/home-screens/hubs">Hubs</${Btn}>`}>
    <div class="toolbar"><${Select} aria-label="Page" value=${page} onChange=${(v) => leave(() => setPage(v))} options=${pages} />
      <${Select} aria-label="For whom" value=${who} onChange=${(v) => leave(() => setWho(v))} options=${[['default', 'Everyone (default)'], ...viewers.map((v) => [v.id, v.name])]} /></div>
    <${Arrange} key=${page + '|' + who} page=${page} who=${who} whoName=${whoName} viewers=${viewers} dirtyRef=${dirtyRef} /></${Page}>`;
}

// ---------- hubs ----------

const HUB_KINDS = [['custom', 'Custom'], ['service', 'Streaming service'], ['channel', 'TV channel'], ['genre', 'Genre']];
const SHELF_SOURCES = [['discover', 'TMDB catalog'], ['chart', 'TMDB chart'], ['library', 'Your library'], ['collection', 'A collection']];
const SHELF_CHARTS = [['trending', 'Trending'], ['popular', 'Popular'], ['top_rated', 'Top rated'], ['now_playing', 'In theaters'], ['upcoming', 'Coming soon'], ['airing', 'On the air']];
const DISCOVER_SORT = [['popular', 'Popular'], ['top_rated', 'Top rated'], ['new', 'Newest'], ['airing', 'On the air']];
const LIBRARY_SORT = [['added', 'Recently added'], ['rating', 'Rating'], ['title', 'Title'], ['year', 'Newest']];
const newShelf = () => ({ id: crypto.randomUUID?.().replaceAll('-', '') || String(Date.now()) + Math.random().toString(36).slice(2), title: '', source: 'discover', mediaType: 'movie', sort: 'popular', rules: {} });
// Every field is sent, so nothing a row used to have lingers.
const shelfBody = (s) => ({ id: s.id, title: s.title || '', source: s.source, mediaType: s.mediaType || '', sort: s.sort || '', chart: s.source === 'chart' ? s.chart || 'trending' : '', genreIds: s.source === 'discover' ? s.genreIds || [] : [], providers: s.source === 'discover' ? s.providers || [] : [], networks: s.source === 'discover' ? s.networks || [] : [], rules: s.source === 'library' ? s.rules || {} : {}, collectionId: s.source === 'library' || s.source === 'collection' ? s.collectionId || '' : '', ranked: !!s.ranked });

function Providers({ value = [], onChange }) {
  const list = useApi('/api/admin/watch-providers'); const [q, setQ] = useState('');
  const all = list.data || [];
  const found = q ? all.filter((p) => p.provider_name.toLowerCase().includes(q.toLowerCase())).slice(0, 8) : all.slice(0, 8);
  const shown = [...all.filter((p) => value.includes(p.provider_id)), ...found.filter((p) => !value.includes(p.provider_id))];
  return html`<div class="field"><div class="lab"><b>Streaming services</b><small>Titles on any of these</small></div>
    ${list.error ? html`<small>${list.error.message}</small>` : !all.length ? html`<small>Needs a TMDB key in Settings.</small>` : html`<${Search} value=${q} onInput=${setQ} placeholder="Search services" />
    <${Chips} value=${value} onChange=${onChange} options=${shown.map((p) => [p.provider_id, p.provider_name])} />`}</div>`;
}

function Shelf({ shelf, onChange, collections, libs, genres }) {
  const set = (more) => onChange({ ...shelf, ...more });
  const r = shelf.rules || {};
  const tmdb = shelf.source === 'discover' || shelf.source === 'chart';
  const list = genres.data?.genres || [];
  return html`<div class="fields">
    <div class="fields two"><${Field} label="Row title"><${Input} value=${shelf.title} onInput=${(title) => set({ title })} /></${Field}>
      <${Field} label="Titles from"><${Select} value=${shelf.source} onChange=${(source) => set({ source, sort: source === 'library' ? 'added' : source === 'discover' ? 'popular' : '', collectionId: '' })} options=${SHELF_SOURCES} /></${Field}>
      ${shelf.source !== 'collection' && html`<${Field} label="Movies or shows"><${Select} value=${shelf.mediaType || ''} onChange=${(mediaType) => set({ mediaType, genreIds: [] })} options=${[['movie', 'Movies'], ['show', 'Shows'], ...(shelf.source === 'library' ? [['', 'Both']] : [])]} /></${Field}>`}
      ${shelf.source === 'chart' && html`<${Field} label="Chart"><${Select} value=${shelf.chart || 'trending'} onChange=${(chart) => set({ chart })} options=${SHELF_CHARTS} /></${Field}>`}
      ${shelf.source === 'discover' && html`<${Field} label="Sort"><${Select} value=${shelf.sort || 'popular'} onChange=${(sort) => set({ sort })} options=${DISCOVER_SORT} /></${Field}>`}
      ${shelf.source === 'library' && html`<${Field} label="Sort"><${Select} value=${shelf.sort || 'added'} onChange=${(sort) => set({ sort })} options=${LIBRARY_SORT} /></${Field}><${Field} label="Look in"><${Select} value=${shelf.collectionId || ''} onChange=${(collectionId) => set({ collectionId })} options=${[['', 'All libraries'], ...libs.map((l) => [l.id, l.name])]} /></${Field}>
        <${Field} label="Genres" hint="Any of these"><${Words} value=${r.genres || []} onChange=${(g) => set({ rules: { ...r, genres: g } })} /></${Field}>
        <${Field} label="From year"><${Input} type="number" value=${r.yearFrom || ''} onInput=${(x) => set({ rules: { ...r, yearFrom: x || undefined } })} /></${Field}><${Field} label="To year"><${Input} type="number" value=${r.yearTo || ''} onInput=${(x) => set({ rules: { ...r, yearTo: x || undefined } })} /></${Field}>
        <${Field} label="Rated at least"><${Input} type="number" min="0" max="10" step="0.1" value=${r.minRating || ''} onInput=${(x) => set({ rules: { ...r, minRating: x || undefined } })} /></${Field}>`}
      ${shelf.source === 'collection' && html`<${Field} label="Collection"><${Select} value=${shelf.collectionId || ''} onChange=${(collectionId) => set({ collectionId })} options=${[['', 'Choose one'], ...collections.map((c) => [c.id, c.name])]} /></${Field}>`}</div>
    ${shelf.source === 'discover' && html`<div class="field"><div class="lab"><b>Genres</b><small>Any of these</small></div>${list.length ? html`<${Chips} value=${shelf.genreIds || []} onChange=${(genreIds) => set({ genreIds })} options=${list.map((g) => [g.id, g.name])} />` : html`<small>Needs a TMDB key in Settings.</small>`}</div>
      <${Providers} value=${shelf.providers || []} onChange=${(providers) => set({ providers })} />
      ${shelf.mediaType === 'show' && html`<${Field} label="TV network numbers" hint="From themoviedb.org/network/…"><${Words} value=${(shelf.networks || []).map(String)} onChange=${(n) => set({ networks: n.map(Number).filter((x) => x > 0) })} /></${Field}>`}`}
    ${tmdb && html`<${Field} label="Number the titles" row><${Toggle} value=${!!shelf.ranked} onChange=${(ranked) => set({ ranked })} label="Number the titles" /></${Field}>`}</div>`;
}

function HubShelf({ shelf, handle, open, onOpen, onRemove, ...rest }) {
  // TMDB's genres differ between movies and shows.
  const genres = useApi(open && shelf.source === 'discover' ? `/api/discover/browse?type=${shelf.mediaType === 'show' ? 'show' : 'movie'}` : null);
  const label = SHELF_SOURCES.find(([k]) => k === shelf.source)?.[1];
  return html`<div class="extra"><div class="toolbar">${handle}<button type="button" class="grow" aria-expanded=${open} onClick=${onOpen}><b>${shelf.title || 'Untitled row'}</b> <small>${label}</small></button>
    <${Btn} small kind="ghost" icon=${open ? 'up' : 'down'} title=${open ? 'Close row' : 'Change row'} onClick=${onOpen} /><${Btn} small kind="ghost" icon="trash" title="Remove row" onClick=${onRemove} /></div>
    ${open && html`<${Shelf} shelf=${shelf} genres=${genres} ...${rest} />`}</div>`;
}

const hubDraft = (h = {}) => ({ name: h.name || '', kind: h.kind || 'custom', tagline: h.tagline || '', color: h.color || '', backdropPath: h.backdropPath || '', logoPath: h.logoPath || '', shelves: h.shelves || [] });

function HubDrawer({ hub, onClose, onSaved }) {
  const libs = useApi('/api/libraries'); const colls = useApi('/api/admin/collections');
  const live = useApi(hub ? '/api/hubs/' + encodeURIComponent(hub.id) : null);
  const [start] = useState(() => hubDraft(hub));
  const [v, setV] = useState(start); const [open, setOpen] = useState(hub ? '' : null); const [more, setMore] = useState(false);
  const dirty = JSON.stringify(v) !== JSON.stringify(start);
  const set = (k, x) => setV((o) => ({ ...o, [k]: x }));
  const close = async () => { if (!dirty || await ask({ title: 'Close without saving?', text: 'Your changes to this hub will be lost.', ok: 'Close', cancel: 'Stay' })) onClose(); };
  const save = async () => {
    const body = { ...v, shelves: v.shelves.map(shelfBody) };
    if (body.shelves.some((s) => s.source === 'collection' && !s.collectionId)) return act(() => { throw new Error('Choose a collection for every collection row'); });
    const r = await act(() => (hub ? patch('/api/hubs/' + hub.id, body) : post('/api/hubs', body)), 'Hub saved');
    if (r) onSaved(r);
  };
  const remove = async () => {
    if (!(await ask({ title: `Delete ${hub.name}?`, text: 'It disappears from every screen. The titles stay.', ok: 'Delete hub', danger: true }))) return;
    if (await act(() => del('/api/hubs/' + hub.id), 'Hub deleted')) onSaved(null);
  };
  const backdrops = [...new Set([v.backdropPath, ...(live.data?.rows || []).flatMap((r) => [...(r.titles || []), ...(r.items || [])]).map((t) => t.backdropPath)].filter(Boolean))].slice(0, 9);
  const rows = live.data?.rows || [];
  return html`<${Drawer} wide title=${hub ? hub.name : 'New hub'} sub="A page of its own, with its own rows" onClose=${close}
    footer=${html`${hub && html`<${Btn} kind="danger" icon="trash" onClick=${remove}>Delete hub</${Btn}>`}<span class="grow"></span><${Btn} kind="ghost" onClick=${close}>Cancel</${Btn}><${Btn} kind="primary" disabled=${!v.name.trim()} onClick=${save}>${hub ? 'Save hub' : 'Create hub'}</${Btn}>`}>
    <div class="fields two"><${Field} label="Name"><${Input} value=${v.name} onInput=${(x) => set('name', x)} /></${Field}><${Field} label="Kind"><${Select} value=${v.kind} onChange=${(x) => set('kind', x)} options=${HUB_KINDS} /></${Field}>
      <${Field} label="Tagline"><${Input} value=${v.tagline} onInput=${(x) => set('tagline', x)} /></${Field}><${Field} label="Tile colour"><${Input} type="color" value=${v.color || '#232028'} onInput=${(x) => set('color', x)} /></${Field}></div>
    ${backdrops.length > 0 && html`<div class="field"><div class="lab"><b>Tile picture</b></div><div class="art-pick wide"><button type="button" class=${cls('auto', !v.backdropPath && 'on')} aria-pressed=${!v.backdropPath} onClick=${() => set('backdropPath', '')}>Automatic</button>${backdrops.map((p, i) => html`<button type="button" class=${cls(v.backdropPath === p && 'on')} aria-label=${`Picture ${i + 1}`} aria-pressed=${v.backdropPath === p} onClick=${() => set('backdropPath', p)}><img src=${art(p, 'w300')} alt="" loading="lazy" /></button>`)}</div></div>`}
    ${more ? html`<div class="fields two"><${Field} label="Logo image path" hint="A TMDB image path. Services and channels find their own"><${Input} value=${v.logoPath} onInput=${(x) => set('logoPath', x)} /></${Field}><${Field} label="Tile picture path"><${Input} value=${v.backdropPath} onInput=${(x) => set('backdropPath', x)} /></${Field}></div>` : html`<div><${Btn} small kind="ghost" icon="down" onClick=${() => setMore(true)}>More options</${Btn}></div>`}
    <div><h3>Rows</h3>${v.shelves.length ? html`<${Sortable} items=${v.shelves} onOrder=${(l) => set('shelves', l)}>${(s, handle) => html`<${HubShelf} shelf=${s} handle=${handle} open=${open === s.id} onOpen=${() => setOpen(open === s.id ? '' : s.id)} onRemove=${() => set('shelves', v.shelves.filter((x) => x.id !== s.id))} onChange=${(n) => setV((o) => ({ ...o, shelves: o.shelves.map((x) => (x.id === n.id ? n : x)) }))} libs=${libs.data || []} collections=${(colls.data || []).map((r) => r.collection)} />`}</${Sortable}>` : html`<small>A hub needs at least one row to show anything.</small>`}
      <div style="margin-top:10px"><${Btn} small icon="plus" onClick=${() => { const s = newShelf(); set('shelves', [...v.shelves, s]); setOpen(s.id); }}>Add row</${Btn}></div></div>
    ${hub && html`<div><h3>What's in it now${dirty ? ' (save to update)' : ''}</h3><${Load} from=${live} rows=${2} h=${110}>${() => rows.length ? rows.map((r) => html`<section class="page-row"><h3>${r.title}</h3><${Strip} list=${[...(r.titles || []), ...(r.items || []), ...(r.missing || [])].slice(0, 12)} /></section>`) : html`<small>No row has titles yet.</small>`}</${Load}></div>`}</${Drawer}>`;
}

function CategoryDrawer({ category, hubs, onClose, onSaved }) {
  const [name, setName] = useState(category?.name || ''); const [style, setStyle] = useState(category?.style || 'tiles'); const [ids, setIds] = useState(category?.hubIds || []);
  const list = ids.map((id) => hubs.find((h) => h.id === id)).filter(Boolean);
  const others = hubs.filter((h) => !ids.includes(h.id));
  const save = async () => { const body = { name, style, hubIds: list.map((h) => h.id) }; const r = await act(() => (category ? patch('/api/hub-categories/' + category.id, body) : post('/api/hub-categories', body)), 'Category saved'); if (r) onSaved(); };
  const remove = async () => {
    if (!(await ask({ title: `Delete ${category.name}?`, text: 'The row goes from every screen. Its hubs stay.', ok: 'Delete category', danger: true }))) return;
    if (await act(() => del('/api/hub-categories/' + category.id), 'Category deleted')) onSaved();
  };
  return html`<${Drawer} title=${category ? category.name : 'New category'} sub="A row of hub tiles" onClose=${onClose} footer=${html`${category && html`<${Btn} kind="danger" icon="trash" onClick=${remove}>Delete</${Btn}>`}<span class="grow"></span><${Btn} kind="ghost" onClick=${onClose}>Cancel</${Btn}><${Btn} kind="primary" disabled=${!name.trim()} onClick=${save}>Save category</${Btn}>`}>
    <${Field} label="Name"><${Input} value=${name} onInput=${setName} /></${Field}>
    <${Field} label="Tiles show"><${Select} value=${style} onChange=${setStyle} options=${[['tiles', 'Artwork'], ['logos', 'Logos']]} /></${Field}>
    <div><h3>Hubs in this row</h3>${list.length ? html`<${Sortable} items=${list} onOrder=${(l) => setIds(l.map((h) => h.id))}>${(h, handle) => html`<div class="line">${handle}<div class="grow"><b>${h.name}</b></div><${Btn} small kind="ghost" icon="close" title=${`Remove ${h.name}`} onClick=${() => setIds(ids.filter((x) => x !== h.id))} /></div>`}</${Sortable}>` : html`<small>Add hubs below.</small>`}</div>
    ${others.length > 0 && html`<div><h3>Add</h3><div class="chips">${others.map((h) => html`<button type="button" class="chip" onClick=${() => setIds([...ids, h.id])}>${h.name}</button>`)}</div></div>`}</${Drawer}>`;
}

function Hubs({ open }) {
  const all = useApi('/api/hubs');
  const [cat, setCat] = useQuery('category'); const [q, setQ] = useQuery('q'); const [kind, setKind] = useQuery('kind', 'all');
  const hubs = all.data?.hubs || [], cats = all.data?.categories || [];
  const match = hubs.filter((h) => (kind === 'all' || h.kind === kind) && h.name.toLowerCase().includes(q.toLowerCase()));
  const hub = hubs.find((h) => h.id === open);
  const close = () => go('/home-screens/hubs');
  const saved = async () => { forget('/api/hubs'); await all.reload(); };
  return html`<${Page} title="Hubs" sub="Brand pages like streaming services and channels" wide stale=${all.stale}
    actions=${html`<${Btn} kind="ghost" icon="left" href="/home-screens">Home screens</${Btn}><${Btn} kind="primary" icon="plus" href="/home-screens/hubs/new">New hub</${Btn}>`}>
    <${Load} from=${all} rows=${3} h=${110}>${() => html`
      <${Panel} title="Categories" sub="Rows of hub tiles" flush actions=${html`<${Btn} small icon="plus" onClick=${() => setCat('new')}>New category</${Btn}>`}>
        ${cats.length ? cats.map((c) => html`<${Row} key=${c.id} title=${c.name} sub=${`${plural(c.hubIds.length, 'hub')} · ${c.style === 'logos' ? 'Logos' : 'Artwork'}`} onClick=${() => setCat(c.id)} />`) : html`<${Empty} title="No categories yet">Group hubs to show them as one row.</${Empty}>`}</${Panel}>
      <div class="toolbar"><${Search} value=${q} onInput=${setQ} placeholder="Search hubs" /><${Segmented} label="Kind" value=${kind} onChange=${setKind} options=${[['all', 'All'], ['service', 'Services'], ['channel', 'Channels'], ['genre', 'Genres'], ['custom', 'Custom']]} /></div>
      ${match.length ? html`<div class="hub-grid">${match.map((h) => html`<a key=${h.id} class="hub-tile" href=${'/home-screens/hubs/' + encodeURIComponent(h.id)} style=${{ background: h.color || null }}>${h.backdropPath && html`<img src=${art(h.backdropPath, 'w300')} alt="" loading="lazy" />`}<b>${h.name}</b><small>${plural(h.shelves.length, 'row')}</small></a>`)}</div>`
      : html`<${Empty} icon="tv" title=${hubs.length ? 'Nothing matches' : 'No hubs yet'} action=${!hubs.length && html`<${Btn} href="/home-screens/hubs/new">New hub</${Btn}>`} />`}`}</${Load}>
    ${(open === 'new' || hub) && html`<${HubDrawer} key=${open} hub=${hub} onClose=${close} onSaved=${async (h) => { await saved(); h && open === 'new' ? go('/home-screens/hubs/' + h.id) : close(); }} />`}
    ${cat && (cat === 'new' || cats.some((c) => c.id === cat)) && html`<${CategoryDrawer} key=${cat} category=${cats.find((c) => c.id === cat)} hubs=${hubs} onClose=${() => setCat('')} onSaved=${async () => { setCat(''); await saved(); }} />`}</${Page}>`;
}

export default function HomeScreens({ rest }) {
  return rest[0] === 'hubs' ? html`<${Hubs} open=${rest[1]} />` : html`<${Screens} />`;
}
