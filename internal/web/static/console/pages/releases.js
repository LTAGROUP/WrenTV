// Which release plays: what's wanted, who gets what, what's ruled out, and
// why the last lookup chose as it did.
import { html, useState, useEffect, useMemo, useRef, useApi, useQuery, go, api, post, patch, put, del, act, ago, when, num, bytes, ms, plural, cls } from '../lib.js';
import { Page, Panel, Btn, Badge, Field, Input, Select, Segmented, Chips, Toggle, Search, Load, Empty, Note, Drawer, Menu, Sortable, SaveBar, Table, Cell, Row, Facts, Poster, Icon, useForm, ask, Skeleton } from '../kit.js';
import { tabsOf } from '../nav.js';
import { useSettings, Adder } from './streaming-shared.js';

const QUALITIES = [['2160p', '4K'], ['1080p', '1080p'], ['720p', '720p']];
const PROFILE_QUALITIES = [...QUALITIES, ['480p', '480p']];
const qName = (q) => PROFILE_QUALITIES.find(([k]) => k === q)?.[1] || q;
const WORDS_HINT = 'Whole words; phrases match across dots and dashes. Put a pattern between /slashes/.';

// ---------- words ----------

function WordList({ value, onChange, ordered, label }) {
  const add = (w) => !value.includes(w) && onChange([...value, w]);
  const x = (w) => html`<${Btn} kind="ghost" small icon="close" title=${'Remove ' + w} onClick=${() => onChange(value.filter((v) => v !== w))} />`;
  return html`<div class="word-list">
    ${ordered ? value.length > 0 && html`<div class="word-rows"><${Sortable} items=${value} keyOf=${(w) => w} onOrder=${onChange}>${(w, handle) => html`<div class="word-row">${handle}<span class="grow">${w}</span>${x(w)}</div>`}</${Sortable}></div>`
      : value.length > 0 && html`<div class="chips">${value.map((w) => html`<span class="chip on word" key=${w}>${w}<button type="button" aria-label=${'Remove ' + w} onClick=${() => onChange(value.filter((v) => v !== w))}><${Icon} name="close" size=${12} /></button></span>`)}</div>`}
    <${Adder} onAdd=${add} label=${label} placeholder=${ordered ? 'For example remux' : 'For example HDTS'} /></div>`;
}

// ---------- quality ----------

const sizes = (m) => Object.fromEntries(QUALITIES.map(([q]) => [q, m?.[q] || '']));

function Quality() {
  const { from, settings, save } = useSettings();
  return html`<${Load} from=${from} rows=${4} h=${120}>${() => html`<${QualityForm} settings=${settings} save=${save} />`}</${Load}>`;
}
function QualityForm({ settings, save }) {
  const st = settings.streaming;
  const saved = useMemo(() => ({
    qualities: st.qualities, minSizeGB: sizes(st.minSizeGB), maxSizeGB: sizes(st.maxSizeGB), perQuality: st.perQuality,
    excludeWords: st.excludeWords, preferWords: st.preferWords, prefetch: st.prefetch,
    lookupOnOpen: st.lookupOnOpen, checkAddonLinks: st.checkAddonLinks, prefetchWorkers: st.limits?.prefetchWorkers || '',
  }), [settings]);
  const form = useForm(saved, ({ prefetchWorkers, ...changed }) => {
    const out = { ...changed };
    for (const k of ['minSizeGB', 'maxSizeGB']) if (out[k]) out[k] = Object.fromEntries(Object.entries(out[k]).map(([q, v]) => [q, Number(v) || 0]));
    if (prefetchWorkers !== undefined) out.limits = { ...st.limits, prefetchWorkers: Number(prefetchWorkers) || 0 };
    return save({ streaming: out });
  });
  const v = form.value;
  const order = [...v.qualities.filter((q) => QUALITIES.some(([k]) => k === q)), ...QUALITIES.map(([k]) => k).filter((k) => !v.qualities.includes(k))];
  const [rows, setRows] = useState(order);
  useEffect(() => setRows(order), [v.qualities.join()]);
  const pick = (list, on) => form.set('qualities', list.filter((q) => on.includes(q)));
  const size = (field, q, label) => html`<${Input} type="number" min="0" step="0.5" suffix="GB" placeholder="Any" aria-label=${`${label} ${qName(q)} size`} value=${v[field][q]} onInput=${(n) => form.set(field, { ...v[field], [q]: n })} />`;
  const flag = (k, label, hint) => html`<${Field} row label=${label} hint=${hint}><${Toggle} label=${label} value=${v[k]} onChange=${(x) => form.set(k, x)} /></${Field}>`;
  return html`<${Panel} title="Quality, best first" sub="Drag to change which plays first">
      <div class="q-head" aria-hidden="true"><span></span><span>Smallest file</span><span>Largest file</span></div>
      <${Sortable} items=${rows} keyOf=${(q) => q} onOrder=${(list) => { setRows(list); pick(list, v.qualities); }}>${(q, handle) => html`<div class="q-row">
        <div class="q-name">${handle}<${Toggle} label=${`Offer ${qName(q)}`} value=${v.qualities.includes(q)} onChange=${(on) => pick(rows, on ? [...v.qualities, q] : v.qualities.filter((x) => x !== q))} /><b>${qName(q)}</b></div>
        ${size('minSizeGB', q, 'Smallest')}${size('maxSizeGB', q, 'Largest')}</div>`}</${Sortable}>
      <p class="muted small-gap">Sizes are of the file that plays: one episode, not the whole season pack. Season packs aren't held to the smallest size.</p>
      <${Field} row label="Versions kept per quality" hint="The best one plays; viewers can pick another."><${Select} value=${v.perQuality} onChange=${(x) => form.set('perQuality', x)} options=${[1, 2, 3, 4, 5].map((n) => [n, String(n)])} /></${Field}></${Panel}>
    <${Panel} title="Words">
      <div class="fields two"><div class="field"><div class="lab"><label>Never pick releases with</label><small>${WORDS_HINT}</small></div><${WordList} label="Unwanted word" value=${v.excludeWords} onChange=${(x) => form.set('excludeWords', x)} /></div>
        <div class="field"><div class="lab"><label>Prefer releases with</label><small>Most wanted at the top.</small></div><${WordList} ordered label="Wanted word" value=${v.preferWords} onChange=${(x) => form.set('preferWords', x)} /></div></div></${Panel}>
    <${Panel} title="Finding releases">
      ${flag('lookupOnOpen', 'Search when a title is opened', 'So that play starts sooner.')}
      ${flag('prefetch', 'Search ahead', 'Watchlist titles, and the rest of a season once an episode plays.')}
      <${Field} row label="Searches at once in the background"><${Input} type="number" min="0" placeholder="2" value=${v.prefetchWorkers} onInput=${(x) => form.set('prefetchWorkers', x)} /></${Field}>
      ${flag('checkAddonLinks', 'Check addon links while searching', 'Drops dead ones before play. Slower, and some addons start a download for each link checked.')}</${Panel}>
    <${SaveBar} form=${form} />`;
}

// ---------- profiles ----------

// Every viewer's devices, asked for once the editor is open.
function useDevices(users) {
  const [list, set] = useState([]);
  useEffect(() => {
    let on = true;
    Promise.all((users || []).map((u) => api(`/api/admin/viewers/${u.id}/devices`).then((d) => (d || []).map((x) => ({ ...x, who: u.displayName || u.username }))).catch(() => [])))
      .then((all) => on && set(all.flat()));
    return () => { on = false; };
  }, [(users || []).map((u) => u.id).join()]);
  return list;
}
const viewerName = (u) => u.displayName || u.username;
const NETWORK = [['any', 'Anywhere'], ['home', 'At home'], ['away', 'Away']];

function summary(p, users) {
  const a = p.applies, s = p.spec;
  const who = a.users.length ? a.users.map((id) => viewerName((users || []).find((u) => u.id === id) || { username: 'someone removed' })).join(', ') : 'Everyone';
  return [who, a.devices.length && plural(a.devices.length, 'device'), a.network !== 'any' && NETWORK.find(([k]) => k === a.network)?.[1].toLowerCase(),
    s.qualities.length ? s.qualities.map(qName).join(', ') : 'any quality', s.maxSizeGB > 0 && `up to ${s.maxSizeGB} GB`, s.maxHeight > 0 && `no taller than ${s.maxHeight}`].filter(Boolean).join(' · ');
}

const BLANK = { name: '', applies: { users: [], devices: [], network: 'any' }, spec: { qualities: ['2160p', '1080p'], maxSizeGB: 0, preferWords: [], excludeWords: [], maxHeight: 0, preferDirectPlay: false } };

function ProfileDrawer({ profile, position, users, onClose, onSaved }) {
  const [p, setP] = useState(() => structuredClone(profile || BLANK));
  const devices = useDevices(users);
  const applies = (k, v) => setP((o) => ({ ...o, applies: { ...o.applies, [k]: v } }));
  const spec = (k, v) => setP((o) => ({ ...o, spec: { ...o.spec, [k]: v } }));
  const shown = devices.filter((d) => !p.applies.users.length || p.applies.users.includes(d.userId) || p.applies.devices.includes(d.id));
  const save = () => act(() => (profile ? patch('/api/admin/releases/profiles/' + profile.id, p) : post('/api/admin/releases/profiles', { ...p, position })), 'Profile saved').then((r) => r && onSaved());
  const remove = async () => {
    if (!await ask({ title: `Delete ${profile.name}?`, text: 'The people it covered get the next profile that fits them.', ok: 'Delete profile', danger: true })) return;
    if (await act(() => del('/api/admin/releases/profiles/' + profile.id), 'Profile deleted')) onSaved();
  };
  return html`<${Drawer} title=${profile ? profile.name : 'New profile'} onClose=${onClose} wide
    footer=${html`${profile && html`<${Btn} kind="danger" icon="trash" onClick=${remove}>Delete</${Btn}>`}<span class="grow"></span><${Btn} kind="ghost" onClick=${onClose}>Cancel</${Btn}><${Btn} kind="primary" disabled=${!p.name.trim()} onClick=${save}>${profile ? 'Save profile' : 'Add profile'}</${Btn}>`}>
    <${Field} label="Name"><${Input} value=${p.name} onInput=${(v) => setP({ ...p, name: v })} placeholder="For example Phones away from home" autofocus /></${Field}>
    <section><h3>Who it's for</h3>
      <div class="field"><div class="lab"><label>People</label><small>None picked means everyone.</small></div><${Chips} value=${p.applies.users} onChange=${(v) => applies('users', v)} options=${(users || []).map((u) => [u.id, viewerName(u)])} /></div>
      <div class="field"><div class="lab"><label>Devices</label><small>None picked means any device.</small></div>${shown.length ? html`<${Chips} value=${p.applies.devices} onChange=${(v) => applies('devices', v)} options=${shown.map((d) => [d.id, `${d.name || d.client || 'A device'} (${d.who})`])} />` : html`<p class="muted">Devices show here once they've played something.</p>`}</div>
      <div class="field"><div class="lab"><label>Where</label></div><div><${Segmented} label="Where" value=${p.applies.network} onChange=${(v) => applies('network', v)} options=${NETWORK} /></div></div></section>
    <section><h3>What they get</h3>
      <div class="field"><div class="lab"><label>Qualities</label><small>Picked in order, best first. None picked allows any.</small></div><${Chips} value=${p.spec.qualities} onChange=${(v) => spec('qualities', v)} options=${PROFILE_QUALITIES} />
        ${p.spec.qualities.length > 1 && html`<div class="word-rows"><${Sortable} items=${p.spec.qualities} keyOf=${(q) => q} onOrder=${(v) => spec('qualities', v)}>${(q, handle) => html`<div class="word-row">${handle}<span class="grow">${qName(q)}</span></div>`}</${Sortable}></div>`}</div>
      <div class="fields two"><${Field} label="Largest file"><${Input} type="number" min="0" step="0.5" suffix="GB" placeholder="Any size" value=${p.spec.maxSizeGB || ''} onInput=${(v) => spec('maxSizeGB', Number(v) || 0)} /></${Field}>
        <${Field} label="Tallest picture"><${Select} value=${p.spec.maxHeight} onChange=${(v) => spec('maxHeight', v)} options=${[[0, 'Any'], [2160, '4K'], [1080, '1080p'], [720, '720p'], [480, '480p']]} /></${Field}></div>
      <${Field} row label="Prefer what plays without converting" hint="Picks a version the device can play as it is."><${Toggle} label="Prefer what plays without converting" value=${p.spec.preferDirectPlay} onChange=${(v) => spec('preferDirectPlay', v)} /></${Field}>
      <div class="fields two"><div class="field"><div class="lab"><label>Never pick</label></div><${WordList} label="Unwanted word" value=${p.spec.excludeWords} onChange=${(v) => spec('excludeWords', v)} /></div>
        <div class="field"><div class="lab"><label>Prefer</label></div><${WordList} ordered label="Wanted word" value=${p.spec.preferWords} onChange=${(v) => spec('preferWords', v)} /></div></div></section></${Drawer}>`;
}

function Profiles({ id }) {
  const from = useApi('/api/admin/releases/profiles');
  const users = useApi('/api/users');
  const close = () => go('/releases/profiles');
  const order = (list) => act(() => Promise.all(list.map((p, i) => (p.position === i ? null : patch('/api/admin/releases/profiles/' + p.id, { position: i })))), 'Order saved').then(from.reload);
  return html`<${Load} from=${from} rows=${3}>${({ profiles, default: fallback }) => {
    const open = id === 'new' ? null : profiles.find((p) => p.id === id);
    return html`<div class="toolbar"><p class="muted">The first profile that fits a viewer is used.</p><${Btn} kind="primary" icon="plus" class="push" href="/releases/profiles/new">Add profile</${Btn}></div>
      <${Panel} flush>${profiles.length > 0 && html`<${Sortable} items=${profiles} onOrder=${order}>${(p, handle) => html`<div class="line">${handle}<button type="button" class="grow" onClick=${() => go('/releases/profiles/' + p.id)}><b>${p.name}</b><small>${summary(p, users.data)}</small></button><${Icon} name="right" size=${16} class="chev" /></div>`}</${Sortable}>`}
        <${Row} href="/releases" title="Everyone else" sub=${`${summary(fallback, users.data)} · set on the Quality tab`} /></${Panel}>
      ${(open || id === 'new') && html`<${ProfileDrawer} key=${id} profile=${open} position=${profiles.length} users=${users.data} onClose=${close} onSaved=${() => { from.reload(); close(); }} />`}`;
  }}</${Load}>`;
}

// ---------- blocked and pinned ----------

const KIND = { torrent: 'Torrent', usenet: 'Usenet', addon: 'Addon' };

function Blocked() {
  const from = useApi('/api/admin/releases/blocked', { every: 30000 });
  const unblock = (b) => act(() => del('/api/admin/releases/blocked?key=' + encodeURIComponent(b.key)), 'Release unblocked').then(from.reload);
  return html`<${Panel} flush><${Load} from=${from} rows=${5}>${({ blocked }) => html`<${Table} keyOf=${(b) => b.key} rows=${blocked}
    empty=${html`<${Empty} icon="ban" title="Nothing is blocked" action=${html`<${Btn} href="/releases/history">See past lookups</${Btn}>`}>Releases that break are skipped for a while on their own. You can block one from a lookup.</${Empty}>`}
    columns=${[
      { key: 'name', label: 'Release', cell: (b) => html`<${Cell} title=${html`<span class="wrap">${b.name || b.key}</span>`} sub=${[b.reason, KIND[b.kind]].filter(Boolean).join(' · ')} />`, sort: (b) => b.name },
      { key: 'by', label: 'Blocked by', cell: (b) => html`<${Badge} tone=${b.auto ? '' : 'info'}>${b.auto ? 'Wren TV' : 'You'}</${Badge}>`, hide: 'phone' },
      { key: 'createdAt', label: 'When', cell: (b) => ago(b.createdAt), sort: (b) => b.createdAt, hide: 'tablet' },
      { key: 'expiresAt', label: 'Until', cell: (b) => (b.expiresAt ? when(b.expiresAt) : 'You unblock it'), sort: (b) => b.expiresAt || 1e12, hide: 'phone' },
      { key: 'go', label: '', align: 'right', cell: (b) => html`<${Btn} small onClick=${() => unblock(b)}>Unblock</${Btn}>` }]} />`}</${Load}></${Panel}>`;
}

function Pinned() {
  const from = useApi('/api/admin/releases/pinned');
  const unpin = (p) => act(() => del('/api/admin/releases/pinned?itemId=' + encodeURIComponent(p.itemId)), 'Unpinned').then(from.reload);
  const mode = (p, m) => act(() => put('/api/admin/releases/pinned', { itemId: p.itemId, key: p.key, name: p.name, mode: m }), 'Saved').then(from.reload);
  return html`<${Panel} flush><${Load} from=${from} rows=${4}>${({ pinned }) => html`<${Table} keyOf=${(p) => p.itemId} rows=${pinned}
    empty=${html`<${Empty} icon="pin" title="Nothing is pinned" action=${html`<${Btn} href="/releases/history">See past lookups</${Btn}>`}>Pin a release to keep a movie or episode on the version you chose.</${Empty}>`}
    columns=${[
      { key: 'title', label: 'Title', cell: (p) => html`<${Cell} title=${html`<a class="under" href=${'/libraries/title/' + p.itemId}>${p.title || 'A removed title'}</a>`} sub=${html`<span class="wrap">${p.name}</span>`} />`, sort: (p) => p.title },
      { key: 'mode', label: 'If it stops working', cell: (p) => html`<${Select} aria-label=${'If the pinned release of ' + p.title + ' stops working'} value=${p.mode} onChange=${(m) => mode(p, m)} options=${[['prefer', 'Use another'], ['strict', 'Play nothing else']]} />`, hide: 'phone' },
      { key: 'createdAt', label: 'Pinned', cell: (p) => ago(p.createdAt), sort: (p) => p.createdAt, hide: 'tablet' },
      { key: 'go', label: '', align: 'right', cell: (p) => html`<${Btn} small onClick=${() => unpin(p)}>Unpin</${Btn}>` }]} />`}</${Load}></${Panel}>`;
}

// ---------- why this release ----------

const OUTCOME = [['chosen', 'Chosen'], ['kept', 'Also fine, not needed'], ['rejected', 'Turned down']];
const TRIGGER = { play: 'Someone waiting', background: 'Background' };

function Candidate({ c, itemId, kind }) {
  const block = async () => {
    const reason = await ask({ title: 'Block this release?', text: `${c.name} won't be picked for any title until you unblock it.`, input: 'Why (optional)', ok: 'Block release', danger: true });
    if (reason == null) return;
    await act(() => post('/api/admin/releases/blocked', { key: c.key, kind, name: c.name, reason, itemId }), 'Release blocked');
  };
  const pin = (mode) => act(() => put('/api/admin/releases/pinned', { itemId, key: c.key, name: c.name, mode }), 'Pinned for this title');
  return html`<div class="line cand"><div class="grow"><b class="wrap">${c.name}</b><small>${[qName(c.quality), c.size > 0 && bytes(c.size), c.source === 'torrent' ? 'Torrent search' : c.source, c.score ? `score ${c.score}` : ''].filter(Boolean).join(' · ')}</small>
    ${c.reason && html`<small class="cand-why">${c.reason}</small>`}</div>
    <${Menu} title=${'Actions for ' + c.name} items=${[{ label: 'Pin for this title', icon: 'pin', onClick: () => pin('prefer') }, { label: 'Pin and allow no other', icon: 'lock', onClick: () => pin('strict') }, { label: 'Block release', icon: 'ban', danger: true, onClick: block }]} /></div>`;
}

function Lookup({ id, onClose, onTry }) {
  const from = useApi('/api/admin/releases/history/' + encodeURIComponent(id));
  const sources = useApi('/api/admin/sources');
  const l = from.data;
  const kindOf = (name) => ({ indexer: 'usenet', addon: 'addon' })[(sources.data || []).find((s) => s.name === name)?.kind] || 'torrent';
  return html`<${Drawer} title=${l?.title || 'Lookup'} sub=${l && `${when(l.at)} · ${TRIGGER[l.trigger] || l.trigger}`} onClose=${onClose} wide
    footer=${l && html`<${Btn} href=${'/libraries/title/' + l.itemId}>Open title</${Btn}><span class="grow"></span><${Btn} kind="primary" onClick=${() => onTry({ id: l.itemId, title: l.title })}>Try it for a viewer</${Btn}>`}>
    <${Load} from=${from} rows=${5}>${(d) => html`
      ${d.error && html`<${Note} tone="warn">${d.error}</${Note}>`}
      <${Facts} items=${[['Found', plural(d.found, 'release')], ['Took', ms(d.ms)], ['Chosen', d.winner && html`<span class="wrap">${d.winner}</span>`]]} />
      ${d.candidates.length ? OUTCOME.map(([k, title]) => { const list = d.candidates.filter((c) => c.outcome === k); return list.length > 0 && html`<section><h3>${title} (${list.length})</h3><div class="cands">${list.map((c) => html`<${Candidate} key=${c.key} c=${c} itemId=${d.itemId} kind=${kindOf(c.source)} />`)}</div></section>`; })
        : html`<p class="muted">No releases were considered.</p>`}`}</${Load}></${Drawer}>`;
}

// Pick a title and a viewer, and see the ranking they would get.
function Try({ start, onClose }) {
  const [title, setTitle] = useState(start || null);
  const [q, setQ] = useState(''); const [show, setShow] = useState(null); const [season, setSeason] = useState(null);
  const [user, setUser] = useState(''); const [device, setDevice] = useState(''); const [away, setAway] = useState('home');
  const [result, setResult] = useState(null); const [busy, setBusy] = useState(false);
  const found = useApi(q.trim().length > 1 ? '/api/search?q=' + encodeURIComponent(q.trim()) : null);
  const seasons = useApi(show ? `/api/items/${show.id}/children` : null);
  const episodes = useApi(season ? `/api/items/${season.id}/children` : null);
  const users = useApi('/api/users');
  const devices = useApi(user ? `/api/admin/viewers/${user}/devices` : null);
  const latest = useRef(0); // answers to earlier choices are dropped
  const run = async () => {
    const n = ++latest.current;
    setBusy(true);
    const r = await act(() => post('/api/admin/releases/simulate', { itemId: title.id, userId: user, deviceId: device, away: away === 'away' }));
    if (n !== latest.current) return;
    setResult(r || null); setBusy(false);
  };
  useEffect(() => { latest.current++; setResult(null); if (title) run(); }, [title?.id, user, device, away]);
  const pick = (it) => { if (it.kind === 'show') { setShow(it); setSeason(null); return; } setTitle(it); };
  const name = (it) => (it.kind === 'episode' ? `${it.showTitle || show?.title || ''} S${String(it.seasonNumber).padStart(2, '0')}E${String(it.episodeNumber).padStart(2, '0')} · ${it.title}` : it.title);
  const line = (it, sub) => html`<${Row} key=${it.id} lead=${html`<${Poster} path=${it.posterPath} title=${it.title} w=${32} />`} title=${it.title} sub=${sub} onClick=${() => (it.kind === 'season' ? setSeason(it) : pick(it))} />`;
  const winner = result?.ranked.find((x) => x.allowed) || result?.ranked[0];
  return html`<${Drawer} title="Try it" sub="See what a viewer would get, without searching anything" onClose=${onClose} wide>
    ${!title && html`<div class="field"><div class="lab"><label>Title</label></div><${Search} value=${q} onInput=${(v) => { setQ(v); setShow(null); setSeason(null); }} placeholder="Search your libraries" /></div>
      ${show ? html`<div class="toolbar"><${Btn} small kind="ghost" icon="left" onClick=${() => (season ? setSeason(null) : setShow(null))}>Back</${Btn}><b>${show.title}${season ? ` · ${season.title}` : ''}</b></div>
          <div class="picks"><${Load} from=${season ? episodes : seasons} rows=${3}>${(list) => list.map((it) => line(it, season ? `Episode ${it.episodeNumber}` : null))}</${Load}></div>`
        : q.trim().length > 1 && html`<${Load} from=${found} rows=${3}>${(list) => (list.length ? html`<div class="picks">${list.slice(0, 20).map((it) => line(it, [it.showTitle, it.year || '', it.kind === 'show' ? 'Pick an episode' : ''].filter(Boolean).join(' · ')))}</div>` : html`<p class="muted">Nothing in your libraries matches.</p>`)}</${Load}>`}`}
    ${title && html`<div class="toolbar"><b class="grow wrap">${title.kind ? name(title) : title.title}</b><${Btn} small onClick=${() => { setTitle(null); setResult(null); setShow(null); }}>Change title</${Btn}></div>
      <div class="fields two"><${Field} label="Viewer"><${Select} value=${user} onChange=${(v) => { setUser(v); setDevice(''); }} options=${[['', 'Anyone'], ...(users.data || []).map((u) => [u.id, viewerName(u)])]} /></${Field}>
        <${Field} label="Device"><${Select} value=${device} onChange=${setDevice} disabled=${!user} options=${[['', 'Any device'], ...(devices.data || []).map((d) => [d.id, d.name || d.client || 'A device'])]} /></${Field}></div>
      <div><${Segmented} label="Where they are" value=${away} onChange=${setAway} options=${[['home', 'At home'], ['away', 'Away']]} /></div>
      ${busy && !result && html`<${Skeleton} rows=${3} />`}
      ${result && html`<p>Profile used: <b>${result.profile.name}</b></p>
        ${result.ranked.length ? html`<section><h3>Stored versions, in the order they'd be tried</h3><div class="cands">${result.ranked.map((x) => html`<div class="line cand" key=${x.streamId}><div class="grow"><b class="wrap">${x.name}</b>
            <small>${[qName(x.quality), x.size > 0 && bytes(x.size), x.provider].filter(Boolean).join(' · ')}</small>${x.reason && html`<small class="cand-why">${x.reason}</small>`}</div>
            ${x === winner ? html`<${Badge} tone="ok">Would play</${Badge}>` : !x.allowed && html`<${Badge}>Not allowed</${Badge}>`}</div>`)}</div></section>`
          : html`<${Note}>Nothing is stored for this title yet. Play it once, or open its page, and try again.</${Note}>`}
        ${result.considered.length > 0 && html`<p class="muted">The last lookup, ${ago(result.lookupAt).toLowerCase()}, considered ${plural(result.considered.length, 'release')}. <a class="under" onClick=${onClose} href=${'/releases/history?q=' + encodeURIComponent(title.showTitle || show?.title || title.title || '')}>See why</a></p>`}`}`}</${Drawer}>`;
}

function History({ id, trying, setTrying }) {
  const [q, setQ] = useQuery('q');
  const [older, setOlder] = useState([]); const [end, setEnd] = useState(false);
  const from = useApi('/api/admin/releases/history?limit=50&q=' + encodeURIComponent(q), { every: 15000 });
  useEffect(() => { setOlder([]); setEnd(false); }, [q]);
  const close = () => go('/releases/history' + location.search);
  const more = async (rows) => {
    const r = await act(() => api(`/api/admin/releases/history?limit=50&q=${encodeURIComponent(q)}&before=${rows.at(-1).id}`));
    if (r) { setOlder((o) => [...o, ...r.lookups]); setEnd(r.lookups.length < 50); }
  };
  return html`<div class="toolbar"><${Search} value=${q} onInput=${setQ} placeholder="Search by title" /></div>
    <${Panel} flush><${Load} from=${from} rows=${6}>${({ lookups }) => {
      const rows = [...lookups, ...older.filter((o) => !lookups.some((l) => l.id === o.id))];
      return html`<${Table} rows=${rows} onRow=${(l) => go(`/releases/history/${l.id}${location.search}`)}
        empty=${html`<${Empty} icon="search" title=${q ? 'No lookups match' : 'No lookups yet'}>Each search for a title is listed here with every release it looked at.</${Empty}>`}
        columns=${[
          { key: 'title', label: 'Title', cell: (l) => html`<${Cell} title=${l.title} sub=${html`<span class="wrap">${l.error || l.winner || 'Nothing chosen'}</span>`} />` },
          { key: 'found', label: 'Found', align: 'right', cell: (l) => num(l.found), hide: 'phone' },
          { key: 'ms', label: 'Took', align: 'right', cell: (l) => ms(l.ms), hide: 'tablet' },
          { key: 'trigger', label: 'For', cell: (l) => TRIGGER[l.trigger] || l.trigger, hide: 'tablet' },
          { key: 'at', label: 'When', align: 'right', cell: (l) => ago(l.at) }]} />
        ${lookups.length >= 50 && !end && html`<div class="pager"><${Btn} small onClick=${() => more(rows)}>Show older lookups</${Btn}></div>`}`;
    }}</${Load}></${Panel}>
    ${id && html`<${Lookup} key=${id} id=${id} onClose=${close} onTry=${(t) => { close(); setTrying(t); }} />`}
    ${trying && html`<${Try} start=${trying === true ? null : trying} onClose=${() => setTrying(null)} />`}`;
}

export default function ReleasesPage({ tab, rest }) {
  const [trying, setTrying] = useState(null);
  return html`<${Page} title="Releases" tabs=${tabsOf('/releases')}
    actions=${tab === 'history' && html`<${Btn} kind="primary" icon="play" onClick=${() => setTrying(true)}>Try it</${Btn}>`}>
    ${tab === 'profiles' ? html`<${Profiles} id=${rest[1]} />` : tab === 'blocked' ? html`<${Blocked} />` : tab === 'pinned' ? html`<${Pinned} />`
      : tab === 'history' ? html`<${History} id=${rest[1]} trying=${trying} setTrying=${setTrying} />` : html`<${Quality} />`}</${Page}>`;
}
