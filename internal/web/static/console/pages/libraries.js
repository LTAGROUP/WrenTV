// The server's libraries: folders and scans, the titles in each, and what's
// being saved to the server.
import { html, useState, useEffect, useRef, useApi, useQuery, api, go, post, patch, del, act, ago, bytes, num, plural } from '../lib.js';
import { Page, Panel, Grid, Btn, Badge, Progress, Poster, Status, Empty, Load, Note, Row, Cell, Table, Pager, Search, Select, Segmented, Field, Input, Drawer, Menu, Facts, Icon, ask } from '../kit.js';
import { tabsOf } from '../nav.js';
import { useEvents } from '../app.js';
import Title from './title.js';

const TYPE = { movies: 'Movies', shows: 'TV shows' };
const EVENTS = ['scan.started', 'scan.finished', 'library.updated', 'item.added'];

// Reload once after a burst of server events, not once per added file.
function useRefresh(types, reload) {
  const t = useRef(null);
  useEvents((e) => { if (types.includes(e.type) && !t.current) t.current = setTimeout(() => { t.current = null; reload(); }, 1000); });
  useEffect(() => () => clearTimeout(t.current), []);
}

// ---------- add and edit ----------

function FolderBrowser({ onPick, picked }) {
  const [path, setPath] = useState('');
  const from = useApi('/api/admin/browse?path=' + encodeURIComponent(path));
  return html`<div class="folders">
    ${from.error ? html`<${Note} tone="bad" action=${html`<${Btn} small onClick=${() => { setPath(''); }}>Start again</${Btn}>`}>${from.error.message}</${Note}>` : ''}
    <${Load} from=${from} rows=${3} h=${34}>${(d) => html`
      <div class="folder-at"><${Btn} small kind="ghost" icon="up" title="Up one folder" disabled=${!d.parent} onClick=${() => { setPath(d.parent); }} /><span class="mono grow">${d.path}</span>
        <${Btn} small disabled=${picked.includes(d.path)} onClick=${() => { onPick(d.path); }}>Add this folder</${Btn}></div>
      <div class="folder-list">${d.dirs.length ? d.dirs.map((x) => html`<button type="button" key=${x.path} class="line" onClick=${() => setPath(x.path)}><${Icon} name="folder" size=${16} /><span class="grow">${x.name}</span><${Icon} name="right" size=${14} /></button>`) : html`<p class="muted">No folders inside this one.</p>`}</div>`}</${Load}></div>`;
}

function LibraryForm({ lib, onClose, onSaved }) {
  const stream = lib?.source === 'stream';
  const [name, setName] = useState(lib?.name || '');
  const [type, setType] = useState(lib?.type || 'movies');
  const [paths, setPaths] = useState(lib?.paths || []);
  const [typed, setTyped] = useState('');
  const add = (p) => { if (p && !paths.includes(p)) setPaths([...paths, p]); };
  const save = async () => {
    const all = typed.trim() && !paths.includes(typed.trim()) ? [...paths, typed.trim()] : paths;
    const body = stream ? { name: name.trim() } : { name: name.trim(), paths: all };
    const ok = await act(() => (lib ? patch(`/api/libraries/${lib.id}`, body) : post('/api/libraries', { ...body, type })), lib ? 'Library saved' : 'Library added. Scanning now.');
    if (ok) onSaved();
  };
  const ready = name.trim() && (stream || paths.length || typed.trim());
  return html`<${Drawer} title=${lib ? 'Edit library' : 'Add library'} sub=${stream ? 'Streaming library' : null} onClose=${onClose}
    footer=${html`<${Btn} kind="ghost" onClick=${onClose}>Cancel</${Btn}><${Btn} kind="primary" disabled=${!ready} onClick=${save}>${lib ? 'Save' : 'Add library'}</${Btn}>`}>
    <${Field} label="Name"><${Input} value=${name} onInput=${setName} placeholder=${TYPE[type]} autofocus /></${Field}>
    ${!lib && html`<${Field} label="What's in it"><${Segmented} label="What's in it" value=${type} onChange=${setType} options=${[['movies', 'Movies'], ['shows', 'TV shows']]} /></${Field}>`}
    ${stream ? html`<p class="muted">Titles here are streamed, so there are no folders to choose.</p>` : html`
      <div><b>Folders</b>
        ${paths.length ? paths.map((p) => html`<div class="folder-at" key=${p}><span class="mono grow">${p}</span><${Btn} small kind="ghost" icon="close" title=${'Remove folder ' + p} onClick=${() => { setPaths(paths.filter((x) => x !== p)); }} /></div>`) : html`<p class="muted">Choose at least one folder below. On Docker, use the path inside the container.</p>`}</div>
      <${FolderBrowser} onPick=${add} picked=${paths} />
      <${Field} label="Or type a folder path"><${Input} value=${typed} onInput=${setTyped} placeholder="/media/Movies" onKeyDown=${(e) => { if (e.key === 'Enter') { e.preventDefault(); add(typed.trim()); setTyped(''); } }} /></${Field}>`}
  </${Drawer}>`;
}

// ---------- the libraries ----------

function removeLibrary(lib, reload) {
  return ask({ title: `Remove ${lib.name}?`, ok: 'Remove library', danger: true,
    text: lib.source === 'stream' ? 'Its titles, saved streams and watch history are removed. It comes back empty the next time someone streams.'
      : 'The library and its watch history are removed from Wren TV. Your files are not touched.' })
    .then((ok) => ok && act(() => del(`/api/libraries/${lib.id}`), 'Library removed').then(reload));
}

function LibraryCard({ lib, onEdit, onScan, scanning, reload }) {
  const lost = useApi(`/api/libraries/${lib.id}/items?match=unmatched&limit=1&n=${lib.itemCount}`);
  const stream = lib.source === 'stream';
  const unmatched = lost.data?.total || 0;
  return html`<${Panel} title=${lib.name} icon=${lib.type === 'shows' ? 'tv' : 'movie'} href=${`/libraries/${lib.id}`} sub=${stream ? 'Streaming' : TYPE[lib.type]}
    actions=${html`<${Menu} title=${'Options for ' + lib.name} items=${[{ label: stream ? 'Rename' : 'Edit', icon: 'edit', onClick: () => onEdit(lib) }, { label: 'Remove library', icon: 'trash', danger: true, onClick: () => removeLibrary(lib, reload) }]} />`}>
    <div class="lib-card">
      <div>${scanning ? html`<${Status} state="live" label="Scanning" />` : stream ? html`<${Status} state="ok" label="Streamed on demand" />` : !lib.lastScanAt ? html`<${Status} state="unknown" label="Not scanned yet" />` : html`<${Status} state="ok" label="Up to date" />`}</div>
      <${Facts} items=${[['Titles', num(lib.itemCount)], [plural((lib.paths || []).length, 'folder').replace(/^\d+ /, '').replace(/^f/, 'F'), !stream && (lib.paths || []).map((p) => html`<span class="mono">${p}</span><br />`)], ['Last scan', !stream && ago(lib.lastScanAt)]]} />
      ${unmatched > 0 && html`<a class="lib-lost" href=${`/libraries/${lib.id}?show=unmatched`}><${Badge} tone="warn">${plural(unmatched, 'title')} not matched</${Badge}></a>`}
      <div class="toolbar"><${Btn} small href=${`/libraries/${lib.id}`}>Browse titles</${Btn}>${!stream && html`<${Btn} small icon="refresh" disabled=${scanning} onClick=${() => onScan(lib)}>Scan</${Btn}>`}</div>
    </div></${Panel}>`;
}

function Libraries() {
  const libs = useApi('/api/libraries', { every: 10000 });
  const [edit, setEdit] = useState(null); // 'new' or a library
  const [asked, setAsked] = useState({}); // scans just started, before the server says so
  useRefresh(EVENTS, libs.reload);
  const scan = async (lib) => {
    const ok = await act(() => post(`/api/libraries/${lib.id}/scan`));
    if (!ok) return;
    setAsked((a) => ({ ...a, [lib.id]: true }));
    setTimeout(() => { setAsked((a) => ({ ...a, [lib.id]: false })); libs.reload(); }, 1500);
  };
  const folders = (libs.data || []).filter((l) => l.source !== 'stream');
  const scanAll = async () => { for (const l of folders.filter((x) => !x.scanning)) await scan(l); };
  return html`<${Page} title="Libraries" tabs=${tabsOf('/libraries')} stale=${libs.stale}
    actions=${html`${folders.length > 1 && html`<${Btn} icon="refresh" onClick=${scanAll}>Scan all</${Btn}>`}<${Btn} kind="primary" icon="plus" onClick=${() => { setEdit('new'); }}>Add library</${Btn}>`}>
    <${Load} from=${libs} rows=${2} h=${180}>${(list) => (list.length ? html`<${Grid} cols=${3}>${list.map((l) => html`<${LibraryCard} key=${l.id} lib=${l} scanning=${l.scanning || asked[l.id]} onScan=${scan} onEdit=${setEdit} reload=${libs.reload} />`)}</${Grid}>`
      : html`<${Panel}><${Empty} icon="libraries" title="Add your first library" action=${html`<${Btn} onClick=${() => { setEdit('new'); }}>Add library</${Btn}>`}>Point Wren TV at a folder of movies or TV shows.</${Empty}></${Panel}>`)}</${Load}>
    ${edit && html`<${LibraryForm} lib=${edit === 'new' ? null : edit} onClose=${() => setEdit(null)} onSaved=${() => { setEdit(null); libs.reload(); }} />`}</${Page}>`;
}

// ---------- titles in one library ----------

const PER = 50;
function Titles({ id }) {
  const libs = useApi('/api/libraries');
  const [q, setQ] = useQuery('q'); const [show, setShow] = useQuery('show', 'all'); const [sort, setSort] = useQuery('sort', 'title'); const [page, setPage] = useQuery('page', '1');
  const at = Math.max(1, Number(page) || 1);
  const items = useApi(`/api/libraries/${encodeURIComponent(id)}/items?limit=${PER}&offset=${(at - 1) * PER}&sort=${sort}&q=${encodeURIComponent(q)}${show === 'unmatched' ? '&match=unmatched' : ''}`);
  useRefresh([...EVENTS, 'item.updated'], items.reload);
  const lib = libs.data?.find((l) => l.id === id);
  const reset = (set) => (v) => { set(v); if (at > 1) setTimeout(() => setPage('1')); };
  const columns = [
    { key: 'title', label: 'Title', cell: (r) => html`<${Cell} lead=${html`<${Poster} path=${r.posterPath} title=${r.title} w=${34} size="w92" />`} title=${html`<a href=${'/libraries/title/' + r.id}>${r.title}</a>`} sub=${r.childCount ? plural(r.childCount, 'episode') : null} />` },
    { key: 'year', label: 'Year', cell: (r) => r.year || '–' },
    { key: 'match', label: 'Match', cell: (r) => (r.matchState === 'matched' ? html`<${Status} state="ok" label="Matched" />` : r.matchState === 'pending' ? html`<${Status} state="unknown" label="Waiting" />` : html`<${Status} state="degraded" label="Not matched" />`), hide: 'phone' },
    { key: 'added', label: 'Added', cell: (r) => ago(r.addedAt), hide: 'phone' },
  ];
  return html`<${Page} title=${lib?.name || 'Library'} sub=${html`<a href="/libraries">All libraries</a>`} stale=${items.stale}>
    <div class="toolbar"><${Search} value=${q} onInput=${reset(setQ)} placeholder="Search this library" />
      <${Segmented} label="Which titles" value=${show} onChange=${reset(setShow)} options=${[['all', 'All'], ['unmatched', 'Not matched']]} />
      <span class="push"></span><${Select} aria-label="Sort by" value=${sort} onChange=${reset(setSort)} options=${[['title', 'By title'], ['added', 'Newest added'], ['year', 'Newest release']]} /></div>
    <${Panel} flush><${Load} from=${items} rows=${6} h=${52}>${(d) => html`
      <${Table} columns=${columns} rows=${d.items} onRow=${(r) => go('/libraries/title/' + r.id)}
        empty=${q ? html`<${Empty} icon="search" title="Nothing matches" action=${html`<${Btn} onClick=${() => { setQ(''); }}>Clear search</${Btn}>`} />`
          : show === 'unmatched' ? html`<${Empty} icon="check" title="Everything is matched" action=${html`<${Btn} onClick=${() => { setShow('all'); }}>Show all titles</${Btn}>`} />`
            : html`<${Empty} icon="libraries" title="No titles yet" action=${html`<${Btn} href="/libraries">Scan the library</${Btn}>`} />`} />
      <${Pager} page=${at} pages=${Math.ceil(d.total / PER)} onPage=${(p) => setPage(String(p))} />`}</${Load}></${Panel}></${Page}>`;
}

// ---------- server downloads ----------

const DL = { queued: ['unknown', 'Waiting'], downloading: ['live', 'Downloading'], done: ['ok', 'Saved'], failed: ['down', 'Failed'], canceled: ['off', 'Cancelled'] };
const share = (d) => (d.total ? Math.min(100, (d.bytes / d.total) * 100) : 0);

function Downloads() {
  const list = useApi('/api/admin/downloads', { every: 3000 });
  const sys = useApi('/api/admin/system?range=1h', { every: 60000 });
  useRefresh(['download.updated'], list.reload);
  const run = (fn, done) => act(fn, done).then(list.reload);
  const cancel = async (d) => (await ask({ title: `Cancel ${d.title}?`, text: 'What has been downloaded so far is deleted.', ok: 'Cancel download', cancel: 'Keep downloading', danger: true })) && run(() => del(`/api/admin/downloads/${d.id}`), 'Download cancelled');
  const actions = (d) => html`<span class="toolbar right-tools">
    ${(d.status === 'failed' || d.status === 'canceled') && html`<${Btn} small onClick=${() => run(() => post(`/api/admin/downloads/${d.id}/retry`), 'Trying again')}>Try again</${Btn}>`}
    ${d.status === 'queued' || d.status === 'downloading' ? html`<${Btn} small kind="danger" icon=${phone ? 'close' : null} title=${`Cancel ${d.title}`} onClick=${() => cancel(d)}>${phone ? null : 'Cancel'}</${Btn}>`
      : html`<${Btn} small kind="ghost" icon="close" title=${`Remove ${d.title} from the list`} onClick=${() => run(() => del(`/api/admin/downloads/${d.id}`))} />`}</span>`;
  const state = (d) => { const [s, l] = DL[d.status] || ['off', d.status]; return html`<${Status} state=${s} label=${l} />`; };
  const progress = (d) => (d.status === 'downloading' || (d.status === 'failed' && d.bytes) ? html`<div class="dl-progress"><${Progress} value=${share(d)} label=${'Progress of ' + d.title} /><small>${bytes(d.bytes)}${d.total ? ` of ${bytes(d.total)}` : ''}</small></div>` : d.total ? bytes(d.total) : '–');
  // A phone has no room for columns: status and progress go under the title.
  const phone = matchMedia('(max-width: 640px)').matches;
  const columns = [
    { key: 'title', label: 'Title', cell: (d) => html`<div class="dl-title"><b>${d.itemId ? html`<a href=${'/libraries/title/' + d.itemId}>${d.title}</a>` : d.title}</b>
      ${d.error && html`<small class="dl-error">${d.error}</small>`}${d.status === 'done' && d.path && html`<small class="mono">${d.path}</small>`}${phone && html`<div class="dl-under">${state(d)}${progress(d)}</div>`}</div>` },
    { key: 'quality', label: 'Quality', cell: (d) => d.quality, hide: 'phone' },
    { key: 'status', label: 'Status', cell: state, hide: 'phone' },
    { key: 'progress', label: 'Progress', cell: progress, hide: 'phone' },
    { key: 'added', label: 'Added', cell: (d) => ago(d.createdAt), hide: 'tablet' },
    { key: 'act', label: '', cell: actions, align: 'right' },
  ];
  const disks = sys.data?.disks || [];
  return html`<${Page} title="Libraries" tabs=${tabsOf('/libraries', { downloads: (list.data || []).filter((d) => d.status === 'queued' || d.status === 'downloading').length })} stale=${list.stale}>
    <p class="muted">Streamed titles saved to the server as files. Once a download finishes, the file replaces the stream.</p>
    ${disks.length > 0 && html`<${Panel} title="Space" icon="cache">${disks.map((d) => html`<div class="disk" key=${d.path}><div class="toolbar"><b class="grow">${d.label}</b><small>${bytes(d.free)} free of ${bytes(d.total)}</small></div><${Progress} value=${((d.total - d.free) / d.total) * 100} tone=${d.free / d.total < 0.1 ? 'warn' : ''} label=${'Space used on ' + d.label} /></div>`)}</${Panel}>`}
    <${Panel} flush><${Load} from=${list} rows=${4} h=${52}>${(rows) => html`<${Table} columns=${columns} rows=${rows}
      empty=${html`<${Empty} icon="download" title="Nothing downloading" action=${html`<${Btn} href="/libraries">Choose a title</${Btn}>`}>Open a streamed title and choose Download to server.</${Empty}>`} />`}</${Load}></${Panel}></${Page}>`;
}

export default function Page_({ tab, rest }) {
  if (rest[0] === 'title' && rest[1]) return html`<${Title} key=${rest[1]} id=${rest[1]} />`;
  if (tab === 'downloads') return html`<${Downloads} />`;
  if (rest[0]) return html`<${Titles} key=${rest[0]} id=${rest[0]} />`;
  return html`<${Libraries} />`;
}
