// Collections: a shelf of posters, and an editor that shows the real titles
// while the collection is being made.
import { html, useState, useEffect, useMemo, useRef, useApi, useQuery, useRoute, go, act, api, post, patch, put, del, forget, toast, ago, until, plural, cls } from '../lib.js';
import { Page, Panel, Btn, Badge, Dot, Field, Input, Select, Segmented, Chips, Words, Toggle, Search, Tiles, Tile, Poster, Cell, Row, Empty, Load, Note, Drawer, Menu, Sortable, SaveBar, Skeleton, Icon, ask, useForm } from '../kit.js';
import { useViewers, Audience, DateWindow, datesProblem, usePreview, art } from './content-shared.js';

const STATUS = { ok: ['ok', 'Working'], error: ['warn', 'Needs a look'], waiting: ['off', 'Not read yet'], hidden: ['off', 'Hidden for now'] };
const FILTER = { working: ['ok'], look: ['error', 'waiting'], hidden: ['hidden'] };
const SORTS = [['', 'As listed'], ['title', 'Title'], ['added', 'Recently added'], ['year', 'Newest first'], ['year_asc', 'Oldest first'], ['rating', 'Rating']];
const SERVICES = [['tmdb', 'TMDB'], ['trakt', 'Trakt'], ['letterboxd', 'Letterboxd'], ['mdblist', 'MDBList'], ['anilist', 'AniList'], ['simkl', 'Simkl'], ['stremio', 'Stremio']];
const CHARTS = [['trending', 'Trending this week'], ['popular', 'Popular'], ['top_rated', 'Top rated'], ['now_playing', 'In theaters'], ['upcoming', 'Coming soon'], ['airing', 'On the air']];
const TMDB_KINDS = [['collection', 'A movie franchise'], ['list', 'A TMDB list'], ...CHARTS, ['director', 'A director\'s films'], ['actor', 'An actor\'s films']];
const TRAKT = [['trending/movies', 'Trending movies'], ['trending/shows', 'Trending shows'], ['popular/movies', 'Popular movies'], ['popular/shows', 'Popular shows'], ['anticipated/movies', 'Most anticipated movies'], ['anticipated/shows', 'Most anticipated shows'], ['watchlist', 'My Trakt watchlist']];
const SIMKL = [['trending/movies/today', 'Trending movies today'], ['trending/movies/week', 'Trending movies this week'], ['trending/movies/month', 'Trending movies this month'], ['trending/tv/today', 'Trending shows today'], ['trending/tv/week', 'Trending shows this week'], ['trending/tv/month', 'Trending shows this month'], ['trending/anime/week', 'Trending anime this week'], ['trending/anime/month', 'Trending anime this month'], ['watchlist/plantowatch', 'My Simkl: plan to watch'], ['watchlist/watching', 'My Simkl: watching'], ['watchlist/completed', 'My Simkl: completed']];
const ANILIST = [['trending', 'Trending'], ['popular', 'Popular'], ['top_rated', 'Top rated'], ['season', 'This season'], ['user', 'Someone\'s list']];
const LINKS = { letterboxd: ['List or watchlist link', 'letterboxd.com/name/list/…'], mdblist: ['List link or user/list', 'mdblist.com/lists/…'], stremio: ['Addon or catalog address', 'https://…/manifest.json'] };

const serviceOf = (s) => (SERVICES.some(([k]) => k === s.source) && s.source !== 'tmdb' ? s.source : 'tmdb');
const DEFAULTS = { tmdb: { source: 'trending', mediaType: 'movie' }, trakt: { source: 'trakt', sourceRef: 'trending/movies' }, simkl: { source: 'simkl', sourceRef: 'trending/movies/week' }, anilist: { source: 'anilist', sourceRef: 'trending' } };
const blankSource = (svc) => ({ ...(DEFAULTS[svc] || { source: svc, sourceRef: '' }) });
const complete = (s) => {
  if (['collection', 'list', 'person'].includes(s.source)) return s.sourceId > 0;
  if (CHARTS.some(([k]) => k === s.source)) return true;
  if (s.source === 'anilist' && s.sourceRef?.startsWith('user')) return /^user\/\w{2,30}/.test(s.sourceRef);
  return !!s.sourceRef?.trim();
};
const sourceName = (s) => {
  const media = s.mediaType === 'show' ? 'shows' : 'movies';
  const chart = CHARTS.find(([k]) => k === s.source);
  if (chart) return `${chart[1]} ${media}`;
  return { collection: 'TMDB franchise', list: 'TMDB list', person: s.sourceRef === 'acting' ? 'An actor\'s films' : 'A director\'s films', mdblist: 'MDBList', letterboxd: 'Letterboxd', anilist: 'AniList', stremio: 'Stremio', simkl: 'Simkl', trakt: 'Trakt' }[s.source] || 'A list';
};
const kindName = (c) => (c.kind === 'manual' ? 'Hand-picked' : c.kind === 'smart' ? 'Rules' : sourceName(c.rules));

// ---------- the shelf ----------

function Art({ row }) {
  const c = row.collection; const one = c.backdropPath || c.posterPath; const list = row.art || [];
  if (one) return html`<span class="coll-art"><img src=${art(one, c.backdropPath ? 'w780' : 'w500')} alt="" loading="lazy" /></span>`;
  if (!list.length) return html`<span class="coll-art none"><b>${c.name.slice(0, 1)}</b></span>`;
  return html`<span class="coll-art collage">${list.map((p) => html`<img src=${art(p, 'w342')} alt="" loading="lazy" />`)}</span>`;
}
const shown = (row) => (row.shownOn.length ? row.shownOn.slice(0, 2).map((s) => s.label).join(', ') + (row.shownOn.length > 2 ? ` +${row.shownOn.length - 2}` : '') : 'Not on any screen');

function Card({ row }) {
  const c = row.collection; const [tone, text] = STATUS[row.status] || STATUS.ok;
  return html`<a class="coll-card" href=${'/collections/' + c.id}><${Art} row=${row} />
    <b>${c.name}</b><small>${plural(row.count, 'title')} · ${kindName(c)}</small>
    <small class="where"><span class=${'status ' + tone}><i></i>${text}</span><span>${shown(row)}</span></small></a>`;
}

const NONE = [];
function Arrange({ rows: live, onClose }) {
  // The rows as they were when this opened: a refresh mustn't undo the dragging.
  const kept = useRef(null);
  if (!kept.current && live.length) kept.current = live;
  const rows = kept.current || NONE;
  const libs = useApi('/api/libraries');
  const [page, setPage] = useState('home');
  const byHome = (a, b) => a.collection.homeOrder - b.collection.homeOrder || a.collection.name.localeCompare(b.collection.name);
  const start = useMemo(() => {
    if (page === 'home') return rows.filter((r) => r.collection.showOnHome).sort(byHome);
    return rows.filter((r) => r.collection.showInLibrary && r.collection.libraryId === page).sort((a, b) => a.collection.libraryOrder - b.collection.libraryOrder);
  }, [page, rows]);
  const [list, setList] = useState(start);
  useEffect(() => setList(start), [start]);
  const others = page === 'home' ? [] : rows.filter((r) => (!r.collection.libraryId || r.collection.libraryId === page) && !list.includes(r));
  const save = () => act(async () => {
    if (page === 'home') {
      for (const [i, r] of list.entries()) if (r.collection.homeOrder !== i) await patch('/api/collections/' + r.collection.id, { homeOrder: i });
    } else await put(`/api/libraries/${page}/rows`, { ids: list.map((r) => r.collection.id) });
    onClose(true);
  }, 'Order saved');
  return html`<${Drawer} title="Order of collections" sub="Top of the list shows first" onClose=${() => onClose(false)} footer=${html`<${Btn} kind="ghost" onClick=${() => onClose(false)}>Cancel</${Btn}><${Btn} kind="primary" onClick=${save}>Save order</${Btn}>`}>
    <${Field} label="Page"><${Select} value=${page} onChange=${setPage} options=${[['home', 'Home'], ...(libs.data || []).map((l) => [l.id, l.name])]} /></${Field}>
    ${page === 'home' && html`<small>Home screens you've arranged by hand keep their own order.</small>`}
    ${list.length ? html`<${Sortable} items=${list} keyOf=${(r) => r.collection.id} onOrder=${setList}>${(r, handle) => html`<div class="line">${handle}<div class="grow"><b>${r.collection.name}</b><small>${plural(r.count, 'title')}</small></div>
      ${page !== 'home' && html`<${Btn} kind="ghost" small icon="close" title=${`Take ${r.collection.name} off this page`} onClick=${() => setList(list.filter((x) => x !== r))} />`}</div>`}</${Sortable}>`
    : html`<${Empty} icon="collections" title="Nothing on this page yet">${page === 'home' ? 'Open a collection and turn on “Show on Home”.' : 'Add one below.'}</${Empty}>`}
    ${others.length > 0 && html`<div><h3>Add to this library's page</h3>${others.map((r) => html`<div class="line"><div class="grow"><b>${r.collection.name}</b>${!r.collection.libraryId && html`<small>Uses all libraries now; it will use this one only</small>`}</div><${Btn} small icon="plus" onClick=${() => setList([...list, r])}>Add</${Btn}></div>`)}</div>`}</${Drawer}>`;
}

function Shelf() {
  const all = useApi('/api/admin/collections', { every: 60000 });
  const [q, setQ] = useQuery('q'); const [filter, setFilter] = useQuery('show', 'all');
  const [arrange, setArrange] = useState(false);
  const franchises = async () => {
    const r = await act(() => post('/api/collections/auto'), (x) => (x.created ? `Made ${plural(x.created, 'franchise collection')}` : 'No new franchises with two or more movies'));
    if (r) all.reload();
  };
  const rows = all.data || [];
  const match = rows.filter((r) => (filter === 'all' || FILTER[filter]?.includes(r.status)) && r.collection.name.toLowerCase().includes(q.toLowerCase()));
  const look = rows.filter((r) => FILTER.look.includes(r.status)).length;
  return html`<${Page} title="Collections" sub="Shelves of titles for home screens and libraries" wide stale=${all.stale}
    actions=${html`<${Menu} items=${[{ label: 'Change the order', icon: 'drag', onClick: () => setArrange(true) }, { label: 'Make franchise collections from my movies', icon: 'bolt', onClick: franchises }]} /><${Btn} kind="primary" icon="plus" href="/collections/new">New collection</${Btn}>`}>
    <${Load} from=${all} rows=${3} h=${150}>${() => !rows.length ? html`<${Panel}><${Empty} icon="collections" title="No collections yet" action=${html`<${Btn} href="/collections/new">New collection</${Btn}>`}>Start from a template, follow a list, or pick titles yourself.</${Empty}></${Panel}>` : html`
      <div class="toolbar"><${Search} value=${q} onInput=${setQ} placeholder="Search collections" /><${Segmented} label="Show" value=${filter} onChange=${setFilter} options=${[['all', `All ${rows.length}`], ['working', 'Working'], ['look', look ? `Needs a look ${look}` : 'Needs a look'], ['hidden', 'Hidden']]} /></div>
      ${match.length ? html`<div class="coll-grid">${match.map((r) => html`<${Card} key=${r.collection.id} row=${r} />`)}</div>` : html`<${Empty} icon="search" title="Nothing matches">Try another word or show all.</${Empty}>`}`}</${Load}>
    ${arrange && html`<${Arrange} rows=${rows} onClose=${(saved) => { setArrange(false); if (saved) all.reload(); }} />`}</${Page}>`;
}

// ---------- starting a new one ----------

function Gallery() {
  const t = useApi('/api/admin/collections/templates');
  const [q, setQ] = useState('');
  const start = (query) => go('/collections/new?' + query);
  return html`<${Page} title="New collection" actions=${html`<${Btn} kind="ghost" href="/collections">Cancel</${Btn}><${Btn} kind="primary" icon="plus" onClick=${() => start('empty=1')}>Start empty</${Btn}>`}>
    <${Panel} title="From a list" sub="Stays up to date by itself"><${Tiles}>${SERVICES.map(([k, l]) => html`<${Tile} key=${k} id=${k} name=${l} onClick=${() => start('from=' + k)} />`)}</${Tiles}></${Panel}>
    <${Panel} title="Templates" actions=${html`<${Search} value=${q} onInput=${setQ} placeholder="Search templates" />`}><${Load} from=${t} rows=${3} h=${60}>${(d) => {
      const list = d.templates.filter((x) => `${x.name} ${x.category} ${x.description}`.toLowerCase().includes(q.toLowerCase()));
      const groups = [...new Set(list.map((x) => x.category))];
      return list.length ? groups.map((g) => html`<h3 class="group">${g}</h3><div class="templates">${list.filter((x) => x.category === g).map((x) => html`<button type="button" class="template" onClick=${() => start('template=' + x.id)}><b>${x.name}</b><small>${x.description}</small></button>`)}</div>`)
        : html`<${Empty} icon="search" title="No template matches">Start empty instead.</${Empty}>`; }}</${Load}></${Panel}></${Page}>`;
}

// ---------- the editor ----------

// Finds one thing by name (a franchise or a person) and remembers the choice.
function Finder({ path, label, placeholder, value, name, onPick, image }) {
  const [q, setQ] = useState(''); const [found, setFound] = useState(null); const [error, setError] = useState('');
  useEffect(() => {
    setError('');
    if (q.trim().length < 2) return setFound(null);
    let on = true;
    api(path + encodeURIComponent(q.trim())).then((r) => on && setFound(r.slice(0, 8)), (e) => on && setError(e.message));
    return () => { on = false; };
  }, [q]);
  return html`<div class="fields"><${Field} label=${label} error=${error}><${Search} value=${q} onInput=${setQ} placeholder=${placeholder} /></${Field}>
    ${value > 0 && !found && html`<p><${Badge} tone="ok">Chosen</${Badge}> ${name || 'Saved choice'}</p>`}
    ${found && (found.length ? html`<div class="picks">${found.map((x) => html`<button type="button" class=${cls('pick', x.id === value && 'on')} aria-pressed=${x.id === value} onClick=${() => { onPick(x); setQ(''); }}><${Poster} path=${x[image]} title=${x.name} w=${34} size="w92" /><span class="grow">${x.name}</span></button>`)}</div>` : html`<small>Nothing found.</small>`)}</div>`;
}

function SourceForm({ source, onChange, name }) {
  const svc = serviceOf(source);
  const [picked, setPicked] = useState(name || '');
  const person = useApi(source.source === 'person' && source.sourceId > 0 && !picked ? '/api/people/' + source.sourceId : null);
  const set = (more) => onChange({ ...source, ...more });
  const what = source.source === 'person' ? (source.sourceRef === 'acting' ? 'actor' : 'director') : source.source;
  const setWhat = (w) => {
    setPicked('');
    if (w === 'director' || w === 'actor') return onChange({ source: 'person', sourceRef: w === 'actor' ? 'acting' : 'directing', sourceId: 0, mediaType: source.mediaType || 'movie' });
    onChange({ source: w, mediaType: source.mediaType || 'movie', sourceId: 0 });
  };
  const [aniUser, aniStatus] = source.source === 'anilist' && source.sourceRef?.startsWith('user') ? source.sourceRef.split('/').slice(1) : [];
  const listText = source.source === 'list' && source.sourceId > 0 ? String(source.sourceId) : '';
  const [list, setList] = useState(listText);
  return html`<div class="fields">
    <${Tiles}>${SERVICES.map(([k, l]) => html`<${Tile} key=${k} id=${k} name=${l} on=${svc === k} onClick=${() => { if (k !== svc) { setPicked(''); onChange(blankSource(k)); } }} />`)}</${Tiles}>
    ${svc === 'tmdb' && html`<div class="fields two"><${Field} label="What"><${Select} value=${what} onChange=${setWhat} options=${TMDB_KINDS} /></${Field}>
      ${(CHARTS.some(([k]) => k === source.source) || source.source === 'person') && html`<${Field} label="Movies or shows"><${Select} value=${source.mediaType || 'movie'} onChange=${(mediaType) => set({ mediaType })} options=${[['movie', 'Movies'], ['show', 'Shows']]} /></${Field}>`}</div>`}
    ${source.source === 'collection' && html`<${Finder} key="franchise" path="/api/collections/franchises?q=" label="Franchise" placeholder="Search, like Harry Potter" image="poster_path" value=${source.sourceId} name=${picked} onPick=${(x) => { setPicked(x.name); set({ sourceId: x.id }); }} />`}
    ${source.source === 'person' && html`<${Finder} key="person" path="/api/admin/collections/people?q=" label=${source.sourceRef === 'acting' ? 'Actor' : 'Director'} placeholder="Search by name" image="profile_path" value=${source.sourceId} name=${picked || person.data?.name} onPick=${(x) => { setPicked(x.name); set({ sourceId: x.id }); }} />`}
    ${source.source === 'list' && html`<${Field} label="List link or number"><${Input} value=${list} placeholder="themoviedb.org/list/…" onInput=${(v) => { setList(v); set({ sourceId: Number(v.match(/list\/(\d+)/)?.[1] || v.match(/^\s*(\d+)/)?.[1] || 0) }); }} /></${Field}>`}
    ${svc === 'trakt' && html`<${Field} label="Follow" hint=${source.sourceRef === 'watchlist' ? 'The watchlist of the Trakt account you linked' : ''}><${Select} value=${source.sourceRef} onChange=${(sourceRef) => set({ sourceRef })} options=${TRAKT} /></${Field}>`}
    ${svc === 'simkl' && html`<${Field} label="Follow" hint=${source.sourceRef?.startsWith('watchlist') ? 'The lists of the Simkl account you linked' : ''}><${Select} value=${source.sourceRef} onChange=${(sourceRef) => set({ sourceRef })} options=${SIMKL} /></${Field}>`}
    ${svc === 'anilist' && html`<div class="fields two"><${Field} label="Follow"><${Select} value=${source.sourceRef?.startsWith('user') ? 'user' : source.sourceRef} onChange=${(v) => set({ sourceRef: v === 'user' ? 'user/' : v })} options=${ANILIST} /></${Field}>
      ${aniUser != null && html`<${Field} label="AniList username"><${Input} value=${aniUser} onInput=${(u) => set({ sourceRef: `user/${u.trim()}${aniStatus ? '/' + aniStatus : ''}` })} /></${Field}>
      <${Field} label="Which list"><${Select} value=${aniStatus || ''} onChange=${(s) => set({ sourceRef: `user/${aniUser}${s ? '/' + s : ''}` })} options=${[['', 'Everything'], ['current', 'Watching'], ['planning', 'Planning'], ['completed', 'Completed'], ['paused', 'Paused'], ['dropped', 'Dropped']]} /></${Field}>`}</div>`}
    ${LINKS[svc] && html`<${Field} label=${LINKS[svc][0]} hint=${source.sourceRef?.includes('…') ? 'The private part is hidden. Paste again to replace it.' : svc === 'stremio' ? '' : 'The list must be public'}><${Input} value=${source.sourceRef} placeholder=${LINKS[svc][1]} onInput=${(sourceRef) => set({ sourceRef })} /></${Field}>`}
  </div>`;
}

function Sources({ form, name }) {
  const v = form.value; const extra = v.options.sources || [];
  const [open, setOpen] = useState(-1);
  const setExtra = (sources) => form.set('options', { ...v.options, sources });
  const main = { source: v.rules.source, sourceId: v.rules.sourceId, sourceRef: v.rules.sourceRef, mediaType: v.rules.mediaType, simklUser: v.rules.simklUser };
  return html`<div class="fields">
    <${SourceForm} source=${main} name=${name} onChange=${(s) => form.set('rules', { maxMinutes: v.rules.maxMinutes, ...s })} />
    ${extra.map((s, i) => html`<div class="extra"><div class="toolbar"><b class="grow">Also: ${sourceName(s)}</b><${Btn} small kind="ghost" onClick=${() => setOpen(open === i ? -1 : i)}>${open === i ? 'Close' : 'Change'}</${Btn}><${Btn} small kind="ghost" icon="trash" title="Remove this source" onClick=${() => { setOpen(-1); setExtra(extra.filter((_, j) => j !== i)); }} /></div>
      ${open === i && html`<${SourceForm} source=${s} onChange=${(n) => setExtra(extra.map((x, j) => (j === i ? n : x)))} />`}${!complete(s) && open !== i && html`<small>Not finished, so it won't be saved.</small>`}</div>`)}
    ${extra.length < 10 && html`<div><${Btn} small icon="plus" onClick=${() => { setExtra([...extra, blankSource('tmdb')]); setOpen(extra.length); }}>Combine another list</${Btn}></div>`}</div>`;
}

function Picker({ picks, onChange }) {
  const [q, setQ] = useState(''); const [found, setFound] = useState(null);
  useEffect(() => {
    if (q.trim().length < 2) return setFound(null);
    let on = true;
    api('/api/search?q=' + encodeURIComponent(q.trim())).then((r) => on && setFound(r.filter((i) => i.kind === 'movie' || i.kind === 'show').slice(0, 8)), () => on && setFound([]));
    return () => { on = false; };
  }, [q]);
  const have = new Set(picks.map((p) => p.id));
  return html`<div class="fields"><${Field} label="Add from your library"><${Search} value=${q} onInput=${setQ} placeholder="Search movies and shows" /></${Field}>
    ${found && (found.length ? html`<div class="picks">${found.map((i) => html`<button type="button" class="pick" disabled=${have.has(i.id)} onClick=${() => onChange([...picks, { id: i.id, title: i.title, year: i.year, posterPath: i.posterPath }])}><${Poster} path=${i.posterPath} title=${i.title} w=${34} size="w92" /><span class="grow">${i.title} <small>${i.year || ''}</small></span><${Icon} name=${have.has(i.id) ? 'check' : 'plus'} size=${16} /></button>`)}</div>` : html`<small>Nothing in your library matches.</small>`)}
    ${picks.length > 0 ? html`<div class="chosen"><${Sortable} items=${picks} onOrder=${onChange}>${(p, handle) => html`<div class="line">${handle}<${Poster} path=${p.posterPath} title=${p.title} w=${28} size="w92" /><div class="grow"><b>${p.title}</b><small>${p.year || ''}</small></div><${Btn} small kind="ghost" icon="close" title=${`Remove ${p.title}`} onClick=${() => onChange(picks.filter((x) => x.id !== p.id))} /></div>`}</${Sortable}></div>` : html`<small>Nothing picked yet.</small>`}</div>`;
}

const GenreChips = ({ label, genres, value = [], onChange }) => {
  const all = [...new Set([...genres, ...value])];
  return html`<div class="field"><div class="lab"><b>${label}</b></div>${all.length ? html`<${Chips} value=${value} onChange=${onChange} options=${all} />` : html`<small>Genres appear once your libraries have titles.</small>`}</div>`;
};

function Rules({ form, genres }) {
  const r = form.value.rules; const [more, setMore] = useState(!!(r.titleContains || r.contentRatings?.length || r.minHeight || r.hdr || r.unwatched || r.maxMinutes));
  const set = (k, v) => form.set('rules', { ...r, [k]: v === '' ? undefined : v });
  const num = (k, label, extra) => html`<${Field} label=${label}><${Input} type="number" value=${r[k] || ''} onInput=${(v) => set(k, v)} ...${extra} /></${Field}>`;
  return html`<div class="fields">
    <div class="fields two"><${Field} label="Includes"><${Select} value=${r.kind || ''} onChange=${(v) => set('kind', v)} options=${[['', 'Movies and shows'], ['movie', 'Movies'], ['show', 'Shows']]} /></${Field}>
      ${num('minRating', 'Rated at least', { min: 0, max: 10, step: 0.1, placeholder: 'Any' })}${num('yearFrom', 'From year', { placeholder: 'Any' })}${num('yearTo', 'To year', { placeholder: 'Any' })}${num('addedDays', 'Added in the last (days)', { min: 0, placeholder: 'Any time' })}</div>
    <${GenreChips} label="Any of these genres" genres=${genres} value=${r.genres} onChange=${(v) => set('genres', v)} />
    <${GenreChips} label="Never these genres" genres=${genres} value=${r.excludeGenres} onChange=${(v) => set('excludeGenres', v)} />
    ${more ? html`<div class="fields two"><${Field} label="Title contains"><${Input} value=${r.titleContains || ''} onInput=${(v) => set('titleContains', v)} /></${Field}>
      <${Field} label="Age ratings" hint="Like G, PG, TV-Y7"><${Words} value=${r.contentRatings || []} onChange=${(v) => set('contentRatings', v)} /></${Field}>
      <${Field} label="Picture at least"><${Select} value=${r.minHeight || 0} onChange=${(v) => set('minHeight', v || undefined)} options=${[[0, 'Any'], [700, '720p'], [1000, '1080p'], [1500, '4K'], ...([0, 700, 1000, 1500].includes(r.minHeight || 0) ? [] : [[r.minHeight, `${r.minHeight} lines`]])]} /></${Field}>
      ${num('maxMinutes', 'Movies no longer than (minutes)', { min: 0, placeholder: 'Any length' })}
      <${Field} label="HDR only" row><${Toggle} value=${!!r.hdr} onChange=${(v) => set('hdr', v || undefined)} label="HDR only" /></${Field}>
      <${Field} label="Only what the viewer hasn't watched" row><${Toggle} value=${!!r.unwatched} onChange=${(v) => set('unwatched', v || undefined)} label="Only unwatched" /></${Field}></div>`
    : html`<div><${Btn} small kind="ghost" icon="down" onClick=${() => setMore(true)}>More options</${Btn}></div>`}</div>`;
}

const sourceRules = ({ source, sourceId, sourceRef, mediaType, simklUser, maxMinutes }) => ({ source, sourceId, sourceRef, mediaType, simklUser, maxMinutes });
// The body the server takes, from what's on the form.
function bodyOf(v) {
  const o = v.options;
  const rules = v.kind === 'tmdb' ? sourceRules(v.rules) : v.kind === 'smart' ? { ...v.rules, source: undefined, sourceId: undefined, sourceRef: undefined, simklUser: undefined, mediaType: undefined } : {};
  const b = { name: v.name.trim(), description: v.description, kind: v.kind, rules, libraryId: v.libraryId, posterPath: v.posterPath, backdropPath: v.backdropPath, sort: v.sort, itemLimit: Number(v.itemLimit) || 0,
    showOnHome: v.showOnHome, showMissing: v.showMissing, showInLibrary: !!v.libraryId && v.showInLibrary, visibleFrom: v.visibleFrom, visibleUntil: v.visibleUntil,
    options: { sources: v.kind === 'tmdb' ? (o.sources || []).filter(complete) : [], exclude: o.exclude, refreshHours: Number(o.refreshHours) || 0, audience: o.audience || null, watchOrder: v.kind !== 'manual' && !!o.watchOrder } };
  if (v.kind === 'manual') b.itemIds = v.picks.map((p) => p.id);
  return b;
}
// Only what changes which titles are in it.
function previewOf(v) {
  if (v.kind === 'tmdb' && !complete(v.rules)) return null;
  const b = bodyOf(v);
  return { kind: b.kind, rules: b.rules, libraryId: b.libraryId, sort: b.sort, itemLimit: b.itemLimit, showMissing: b.showMissing, itemIds: b.itemIds, options: { sources: b.options.sources, exclude: b.options.exclude } };
}

const keyOfTitle = (t) => (t.tmdbId > 0 ? `${t.mediaType}:${t.tmdbId}` : t.item?.id);

function Preview({ form, preview }) {
  const v = form.value; const d = preview.data;
  const leaveOut = (t) => {
    if (v.kind === 'manual') return form.set('picks', v.picks.filter((p) => p.id !== t.item?.id));
    const e = v.options.exclude || {};
    form.set('options', { ...v.options, exclude: { ...e, items: [...(e.items || []), keyOfTitle(t)] } });
  };
  return html`<${Panel} title="Preview" sub=${d ? `${plural(d.count, 'title')}${d.missing ? ` · ${d.missing} not in your library` : ''}` : ''} class="coll-preview" actions=${preview.busy && html`<span class="spin" aria-label="Updating"></span>`}>
    <div aria-live="polite">${preview.error ? html`<${Note} tone="warn" action=${html`<${Btn} small onClick=${preview.retry}>Try again</${Btn}>`}>${preview.error.message}</${Note}>`
    : !d ? (preview.busy ? html`<${Skeleton} rows=${3} h=${120} />` : html`<${Empty} icon="eye" title="Nothing to show yet">Choose what goes in it and the titles appear here.</${Empty}>`)
    : html`${d.warnings.map((w) => html`<${Note} tone="warn">${w}</${Note}>`)}
      <div class="preview-grid">${d.items.map((t) => html`<figure class=${cls(!t.item && 'missing')}><${Poster} path=${t.posterPath} title=${t.title} w=${92} size="w185" />
        <button type="button" class="x" title=${`Leave out ${t.title}`} aria-label=${`Leave out ${t.title}`} onClick=${() => leaveOut(t)}><${Icon} name="close" size=${13} /></button>
        <figcaption><span>${t.title}</span>${!t.item && html`<small>Not in library</small>`}</figcaption></figure>`)}</div>
      ${d.count > d.items.length && html`<p class="muted small-gap">And ${d.count - d.items.length} more.</p>`}`}</div></${Panel}>`;
}

function ArtPick({ label, field, path, form, preview }) {
  const v = form.value[field];
  const list = [...new Set([v, ...(preview.data?.items || []).map((t) => t[path])].filter(Boolean))].slice(0, 9);
  if (!list.length) return null;
  const wide = path === 'backdropPath';
  return html`<div class="field"><div class="lab"><b>${label}</b></div><div class=${cls('art-pick', wide && 'wide')}>
    <button type="button" class=${cls('auto', !v && 'on')} aria-pressed=${!v} onClick=${() => form.set(field, '')}>Automatic</button>
    ${list.map((p, i) => html`<button type="button" class=${cls(v === p && 'on')} aria-pressed=${v === p} aria-label=${`${label} ${i + 1}`} onClick=${() => form.set(field, p)}><img src=${art(p, wide ? 'w300' : 'w185')} alt="" loading="lazy" /></button>`)}</div></div>`;
}

const draftOf = (c = {}, picks = []) => ({ name: c.name || '', description: c.description || '', kind: c.kind || 'manual', rules: c.rules || {}, libraryId: c.libraryId || '', posterPath: c.posterPath || '', backdropPath: c.backdropPath || '', sort: c.sort || '', itemLimit: c.itemLimit || 0,
  showOnHome: c.showOnHome ?? true, showInLibrary: !!c.showInLibrary, showMissing: c.showMissing ?? true, visibleFrom: c.visibleFrom || '', visibleUntil: c.visibleUntil || '', options: c.options || {}, picks });

// Brings a saved hand-picked collection's titles in line with the form.
async function savePicks(id, before, after) {
  const was = before.map((p) => p.id), now = after.map((p) => p.id);
  for (const x of was.filter((x) => !now.includes(x))) await del(`/api/collections/${id}/items/${x}`);
  const added = now.filter((x) => !was.includes(x));
  if (added.length) await post(`/api/collections/${id}/items`, { itemIds: added });
  if (now.join() !== was.join()) await post(`/api/collections/${id}/order`, { itemIds: now });
}

function Editor({ row, saved, onSaved, needs }) {
  const id = row?.collection.id;
  const libs = useApi('/api/libraries'); const genreList = useApi('/api/genres'); const viewers = useViewers();
  const form = useForm(saved, async (_, v) => {
    const problem = v.kind !== 'tmdb' && !v.name.trim() ? 'Give the collection a name' : id && !v.name.trim() ? 'Give the collection a name'
      : v.kind === 'tmdb' && !complete(v.rules) ? 'Finish choosing the list first' : datesProblem(v.visibleFrom, v.visibleUntil);
    if (problem) throw new Error(problem);
    const { itemIds, ...body } = bodyOf(v);
    forget('/api/admin/collections');
    if (!id) {
      const c = await post('/api/collections', { ...body, itemIds });
      go('/collections/' + c.id, { replace: true, force: true });
      return {};
    }
    const c = await patch('/api/collections/' + id, body);
    if (v.kind === 'manual') await savePicks(id, saved.picks, v.picks);
    await onSaved();
    return c;
  });
  const v = form.value;
  const preview = usePreview('/api/admin/collections/preview' + (id ? '?id=' + id : ''), previewOf(v));
  const genres = (genreList.data || []).map((g) => g.genre);
  const setOption = (k, x) => form.set('options', { ...v.options, [k]: x });
  const exclude = v.options.exclude || {};
  const excluded = (exclude.items || []).map((key) => preview.data?.excluded?.find((e) => e.key === key) || { key, title: '' });
  const bind = (k) => form.bind(k); const pick = (k) => form.pick(k);
  const toggle = (k, label, hint) => html`<${Field} label=${label} hint=${hint} row><${Toggle} value=${v[k]} onChange=${(x) => form.set(k, x)} label=${label} /></${Field}>`;
  const remove = async () => {
    if (!(await ask({ title: `Delete ${row.collection.name}?`, text: 'The titles stay in your library. Only the collection goes.', ok: 'Delete collection', danger: true }))) return;
    if (await act(() => del('/api/collections/' + id), 'Collection deleted')) { forget('/api/admin/collections'); go('/collections', { force: true }); }
  };
  const sync = async () => {
    const r = await act(() => post(`/api/collections/${id}/sync`));
    if (!r) return;
    r.syncError ? toast(r.syncError, 'bad') : toast('Refreshed');
    await onSaved(); preview.retry();
  };
  const elsewhere = (row?.shownOn || []).filter((s) => s.type === 'layout' || s.type === 'hub');
  const [tone, text] = STATUS[row?.status] || [];
  return html`<${Page} title=${id ? row.collection.name : 'New collection'} wide
    sub=${id ? html`<span class=${'status ' + tone}><i></i>${text}</span>${v.kind === 'tmdb' && row.lastSync ? ` · Read ${ago(row.lastSync).toLowerCase()}, next ${until(row.nextSync)}` : ''}` : ''}
    actions=${html`<${Btn} kind="ghost" icon="left" href="/collections">All collections</${Btn}>${id && v.kind === 'tmdb' && html`<${Btn} icon="refresh" onClick=${sync}>Refresh now</${Btn}>`}${id && html`<${Menu} items=${[{ label: 'Delete collection', icon: 'trash', danger: true, onClick: remove }]} />`}${!id && html`<${Btn} kind="primary" busy=${form.busy} onClick=${form.submit}>Create collection</${Btn}>`}`}>
    ${row?.error && html`<${Note} tone="warn">${row.error}</${Note}>`}
    <div class="editor"><div class="stack" style="gap:18px">
      <${Panel} title="What's in it"><div class="fields">
        ${!id && html`<${Segmented} label="How titles get in" value=${v.kind} onChange=${(k) => { form.set('kind', k); form.set('rules', k === 'tmdb' ? blankSource('tmdb') : {}); }} options=${[['manual', 'Hand-picked'], ['smart', 'By rules'], ['tmdb', 'From a list']]} />`}
        ${needs && html`<${Note}>${needs.includes('rules.sourceId') ? 'Search for who it\'s about.' : 'Paste the link of the list to follow.'}</${Note}>`}
        ${v.kind === 'tmdb' && html`<${Sources} form=${form} name=${v.rules.source === 'collection' || v.rules.source === 'person' ? row?.collection.name : ''} />`}
        ${v.kind === 'smart' && html`<${Rules} form=${form} genres=${genres} />`}
        ${v.kind === 'manual' && html`<${Picker} picks=${v.picks} onChange=${(p) => form.set('picks', p)} />`}
        <div class="fields two">
          <${Field} label="Look in"><${Select} ...${pick('libraryId')} options=${[['', 'All libraries'], ...(libs.data || []).map((l) => [l.id, l.name])]} /></${Field}>
          <${Field} label="Sort"><${Select} ...${pick('sort')} options=${SORTS} /></${Field}>
          <${Field} label="Show at most"><${Input} type="number" min="0" value=${v.itemLimit || ''} onInput=${(x) => form.set('itemLimit', x || 0)} placeholder="No limit" /></${Field}></div>
        ${v.kind !== 'smart' && html`<${GenreChips} label="Leave out these genres" genres=${genres} value=${exclude.genres || []} onChange=${(g) => setOption('exclude', { ...exclude, genres: g })} />`}
        ${excluded.length > 0 && html`<div class="field"><div class="lab"><b>Left out</b></div><div class="chips">${excluded.map((e) => html`<span class="chip on">${e.title || (e.key.includes(':') ? `${e.key.startsWith('show') ? 'Show' : 'Movie'} ${e.key.split(':')[1]}` : 'A removed title')}<button type="button" aria-label=${`Put back ${e.title || e.key}`} onClick=${() => setOption('exclude', { ...exclude, items: exclude.items.filter((k) => k !== e.key) })}><${Icon} name="close" size=${12} /></button></span>`)}</div></div>`}
        ${v.kind === 'tmdb' && toggle('showMissing', 'Also show titles you don\'t have')}
        ${v.kind !== 'manual' && html`<${Field} label="Watch in order" hint="Keeps the order and starts at the viewer's next unwatched title" row><${Toggle} value=${!!v.options.watchOrder} onChange=${(x) => setOption('watchOrder', x)} label="Watch in order" /></${Field}>`}</div></${Panel}>
      <${Panel} title="How it looks"><div class="fields">
        <${Field} label="Name"><${Input} ...${bind('name')} placeholder=${v.kind === 'tmdb' && !id ? preview.data?.name || 'Uses the list\'s own name' : 'Like Date night'} /></${Field}>
        <${Field} label="Description"><textarea rows="3" value=${v.description} onInput=${(e) => form.set('description', e.target.value)}></textarea></${Field}>
        <${ArtPick} label="Backdrop" field="backdropPath" path="backdropPath" form=${form} preview=${preview} />
        <${ArtPick} label="Poster" field="posterPath" path="posterPath" form=${form} preview=${preview} /></div></${Panel}>
      <${Panel} title="Where it shows"><div class="fields">
        <div>${toggle('showOnHome', 'Show on Home')}${v.libraryId ? toggle('showInLibrary', `Show on the ${(libs.data || []).find((l) => l.id === v.libraryId)?.name || 'library'} page`) : html`<small>To put it on a library's page, choose that library under “Look in”.</small>`}</div>
        ${elsewhere.length > 0 && html`<p class="muted">Also on: ${elsewhere.map((s) => s.label).join(', ')}. <a href="/home-screens"><b>Arrange home screens</b></a></p>`}
        <${Audience} value=${v.options.audience} onChange=${(a) => setOption('audience', a)} viewers=${viewers} />
        <${DateWindow} from=${v.visibleFrom} until=${v.visibleUntil} onChange=${(a, b) => { form.set('visibleFrom', a); form.set('visibleUntil', b); }} />
        ${v.kind === 'tmdb' && html`<${Field} label="Read the list again"><${Select} value=${v.options.refreshHours || 0} onChange=${(h) => setOption('refreshHours', h)} options=${[[0, 'Every 12 hours'], [1, 'Every hour'], [6, 'Every 6 hours'], [24, 'Once a day'], [168, 'Once a week'], ...([0, 1, 6, 24, 168].includes(v.options.refreshHours || 0) ? [] : [[v.options.refreshHours, `Every ${v.options.refreshHours} hours`]])]} /></${Field}>`}</div></${Panel}>
    </div><${Preview} form=${form} preview=${preview} /></div>
    ${id && html`<${SaveBar} form=${form} />`}</${Page}>`;
}

function Existing({ id }) {
  const all = useApi('/api/admin/collections');
  const row = all.data?.find((r) => r.collection.id === id);
  const manual = row?.collection.kind === 'manual';
  const items = useApi(manual ? `/api/collections/${id}?sort=custom` : null);
  const saved = useMemo(() => row && (!manual || items.data) && draftOf(row.collection, (items.data?.items || []).map((i) => ({ id: i.id, title: i.title, year: i.year, posterPath: i.posterPath }))), [row, items.data]);
  if (saved) return html`<${Editor} row=${row} saved=${saved} onSaved=${async () => { if (manual) await items.reload(); await all.reload(); }} />`;
  const from = items.error ? items : all;
  return html`<${Page} title="Collection" actions=${html`<${Btn} href="/collections">All collections</${Btn}>`}><${Load} from=${all.data && !row ? { data: all.data } : { ...from, data: undefined }} rows=${3} h=${140}>${() => html`<${Panel}><${Empty} icon="collections" title="This collection no longer exists" /></${Panel}>`}</${Load}></${Page}>`;
}

function New({ query }) {
  const tid = query.get('template'), from = query.get('from');
  const templates = useApi(tid ? '/api/admin/collections/templates' : null);
  const t = templates.data?.templates.find((x) => x.id === tid);
  const saved = useMemo(() => {
    if (tid) return t && draftOf({ ...t.collection, showMissing: t.collection.showMissing ?? true, showOnHome: !!t.collection.showOnHome });
    // The player links here with a franchise found on TMDB already chosen.
    if (from) return draftOf({ kind: 'tmdb', name: query.get('name') || '', rules: { ...blankSource(from), ...(Number(query.get('source')) > 0 && { sourceId: Number(query.get('source')) }) } });
    return draftOf();
  }, [tid, from, t]);
  if (saved) return html`<${Editor} saved=${saved} needs=${t?.needs} />`;
  return html`<${Page} title="New collection"><${Load} from=${templates} rows=${3} h=${140}>${() => html`<${Empty} title="That template is gone" action=${html`<${Btn} href="/collections/new">Choose another</${Btn}>`} />`}</${Load}></${Page}>`;
}

export default function Collections({ rest }) {
  const { query } = useRoute();
  const id = rest[0];
  if (!id) return html`<${Shelf} />`;
  if (id !== 'new') return html`<${Existing} key=${id} id=${id} />`;
  return ['template', 'from', 'empty'].some((k) => query.has(k)) ? html`<${New} key=${query.toString()} query=${query} />` : html`<${Gallery} />`;
}
