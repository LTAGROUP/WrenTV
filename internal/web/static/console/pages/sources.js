// Every place the server plays from, how each is doing, and adding more.
import { html, useState, useEffect, useMemo, useApi, useQuery, post, patch, put, del, act, toast, until, ago, when, num, bytes, ms, plural, cls } from '../lib.js';
import { Page, Panel, Btn, Badge, Status, Logo, Field, Input, Secret, Toggle, Segmented, Tiles, Tile, Load, Empty, Note, Drawer, Menu, Sortable, SaveBar, Table, Cell, Facts, Kpi, Kpis, useForm, ask, Skeleton } from '../kit.js';
import { Bars, Split, SERIES } from '../charts.js';
import { tabsOf } from '../nav.js';
import { useSettings, DEBRID } from './streaming-shared.js';

// ---------- what can be added ----------

const KEY_AT = { realdebrid: 'https://real-debrid.com/apitoken', torbox: 'https://torbox.app/settings', alldebrid: 'https://alldebrid.com/apikeys' };
const TILES = [
  { id: 'realdebrid', name: 'Real-Debrid', kind: 'debrid' },
  { id: 'torbox', name: 'TorBox', kind: 'debrid' },
  { id: 'alldebrid', name: 'AllDebrid', kind: 'debrid' },
  { id: 'usenet', name: 'Usenet server', kind: 'usenet', connect: 'Connect a Usenet server' },
  { id: 'indexer', name: 'Usenet indexer', kind: 'indexer', connect: 'Connect a Usenet indexer' },
  { id: 'addon', name: 'Stremio addon', kind: 'addon', connect: 'Add a Stremio addon' },
  { id: 'livetv', name: 'Live TV playlist', kind: 'livetv', connect: 'Add a Live TV playlist' },
];
const GROUPS = [
  ['debrid', 'Debrid services', 'Tried from the top. The first with a release ready plays it.'],
  ['usenet', 'Usenet servers', 'Where Usenet video is read from. Tried from the top.'],
  ['indexer', 'Usenet indexers', 'Where posts are searched. A lower one is only used when those above can\'t fill a quality.'],
  ['addon', 'Stremio addons', 'Extra places to find releases. Results from all of them are combined.'],
  ['livetv', 'Live TV playlists', 'Channels for the Live TV page.'],
];
const ON_TAB = { '': ['debrid', 'usenet', 'indexer', 'addon', 'livetv'], usenet: ['usenet'], indexers: ['indexer', 'addon'] };

// ---------- words for how a source is ----------

const nowSec = () => Date.now() / 1000;
const atTime = (unix) => new Date(unix * 1000).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' });
const setAside = (c) => (c.state === 'down' || c.state === 'degraded') && c.until > nowSec();

function stateOf(c) {
  if (c.paused) return ['off', 'Paused'];
  if (c.state === 'off') return ['off', 'Off'];
  if (setAside(c)) return ['down', 'Set aside'];
  return { ok: ['ok', 'Working'], degraded: ['degraded', 'Having trouble'], down: ['down', 'Not working'] }[c.state] || ['unknown', 'Not checked yet'];
}
// Why, and what to do about it, in one or two sentences.
function why(c) {
  const stop = (s) => (s && !/[.!?]$/.test(s) ? s + '.' : s || '');
  if (c.paused) return 'You paused it. Nothing is asked of it until you resume.';
  if (c.state === 'off') return c.reason === 'Turned off.' ? 'You turned it off.' : c.reason;
  if (setAside(c)) return `Wren TV stopped asking it after repeated errors and tries again ${until(c.until)} (at ${atTime(c.until)}). ${stop(c.reason)} ${c.fix}`;
  if (c.state === 'ok') return '';
  if (c.state === 'unchecked') return 'Nothing has been asked of it yet. Test it to find out.';
  return `${stop(c.reason)} ${c.fix}`.trim();
}
function planOf(c) {
  const a = c.account;
  if (!a) return null;
  const end = a.expires ? new Date(a.expires) : null;
  const days = end ? Math.ceil((end - Date.now()) / 86400000) : null;
  const date = end && end.toLocaleDateString([], { day: 'numeric', month: 'short', year: 'numeric' });
  if (!a.premium) return ['warn', 'Free plan'];
  if (days != null && days <= 0) return ['bad', `Plan ended ${date}`];
  return [days != null && days <= 14 ? 'warn' : '', end ? `Premium until ${date}` + (days <= 14 ? ` (${plural(days, 'day')} left)` : '') : 'Premium'];
}
const rate = (u) => (u.ok + u.failed ? Math.round((u.ok / (u.ok + u.failed)) * 100) : null);
const path = (c) => '/api/admin/sources/' + encodeURIComponent(c.id);

// ---------- the form for one kind of source ----------

// What a source has now, as far as the server will say.
function initial(card, live) {
  const s = card?.settings || {};
  return {
    type: s.type || 'm3u', host: s.host || '', port: s.port || 563, tls: card ? !!s.tls : true, username: s.username || '',
    connections: s.connections || 10, backup: !!s.backup, name: card && card.kind !== 'usenet' ? card.name : '', url: '', key: '', password: '',
    epgUrl: live?.epgUrl || '', userAgent: live?.userAgent || '',
  };
}
const FIELDS = {
  debrid: ['key'], usenet: ['host', 'username', 'password', 'port', 'tls', 'connections', 'backup'],
  indexer: ['url', 'key', 'name'], addon: ['url', 'name'], livetv: ['type', 'url', 'username', 'password', 'name', 'epgUrl', 'userAgent'],
};
// Only what was typed or changed is sent, so saved secrets stay.
function bodyOf(kind, v, was, adding) {
  const out = {};
  for (const k of FIELDS[kind]) {
    const secret = k === 'key' || k === 'password' || k === 'url';
    if (secret ? v[k] !== '' : adding || v[k] !== was[k]) out[k] = v[k] === '' && !secret && k === 'port' ? 563 : v[k];
  }
  return out;
}
function missing(kind, v, adding) {
  if (!adding) return false;
  if (kind === 'debrid') return !v.key.trim();
  if (kind === 'usenet') return !v.host.trim();
  if (kind === 'indexer') return !v.url.trim() || !v.key.trim();
  if (kind === 'addon') return !v.url.trim();
  return !v.url.trim() || (v.type === 'xtream' && (!v.username.trim() || !v.password));
}

function Fields({ kind, provider, v, set, card }) {
  const [more, setMore] = useState(false);
  const saved = card?.settings;
  const bind = (k) => ({ value: v[k], onInput: (x) => set(k, x) });
  const link = (label, hint, ph) => html`<${Field} label=${label} hint=${hint}><${Input} ...${bind('url')} autocomplete="off" spellcheck="false" placeholder=${card ? (saved?.address ? `Saved (${saved.address}). Type to replace it.` : 'Saved. Type to replace it.') : ph} /></${Field}>`;
  const optional = kind === 'usenet' || kind === 'indexer' || kind === 'addon' || kind === 'livetv';
  return html`<div class="fields two">
      ${kind === 'debrid' && html`<${Field} label="API key" hint=${html`Copy it from your <a class="under" href=${KEY_AT[provider]} target="_blank" rel="noopener noreferrer">${DEBRID[provider]} account page</a>.`}><${Secret} saved=${!!card} ...${bind('key')} /></${Field}>`}
      ${kind === 'usenet' && html`<${Field} label="Server address" hint="For example news.provider.com"><${Input} ...${bind('host')} autocomplete="off" spellcheck="false" /></${Field}>
        <${Field} label="Username"><${Input} ...${bind('username')} autocomplete="off" /></${Field}>
        <${Field} label="Password"><${Secret} saved=${saved?.secretSet} ...${bind('password')} /></${Field}>`}
      ${kind === 'indexer' && html`${link('Address', 'The API address from your indexer\'s own page', 'https://api.indexer.example')}
        <${Field} label="API key"><${Secret} saved=${saved?.secretSet} ...${bind('key')} /></${Field}>`}
      ${kind === 'addon' && link('Addon link', 'The manifest link from the addon\'s own page', 'https://…/manifest.json')}
      ${kind === 'livetv' && html`<${Field} label="Kind"><${Segmented} label="Kind of playlist" value=${v.type} onChange=${(x) => set('type', x)} options=${[['m3u', 'M3U link'], ['xtream', 'Xtream login'], ['stremio', 'Stremio addon']]} /></${Field}>
        ${link(v.type === 'xtream' ? 'Server' : v.type === 'stremio' ? 'Addon link' : 'Playlist link', null, v.type === 'xtream' ? 'http://provider.example:8080' : 'https://…')}
        ${v.type === 'xtream' && html`<${Field} label="Username"><${Input} ...${bind('username')} autocomplete="off" /></${Field}><${Field} label="Password"><${Secret} saved=${!!card} ...${bind('password')} /></${Field}>`}`}
    </div>
    ${optional && more && html`<div class="fields two">
      ${kind === 'usenet' && html`<${Field} label="Port"><${Input} type="number" min="1" max="65535" ...${bind('port')} /></${Field}>
        <${Field} label="Connections" hint="As many as your plan allows"><${Input} type="number" min="1" max="100" ...${bind('connections')} /></${Field}>
        <${Field} row label="Encrypted (TLS)"><${Toggle} label="Encrypted" value=${v.tls} onChange=${(x) => set('tls', x)} /></${Field}>
        <${Field} row label="Backup only" hint="Used when the others don't have something"><${Toggle} label="Backup only" value=${v.backup} onChange=${(x) => set('backup', x)} /></${Field}>`}
      ${kind !== 'usenet' && html`<${Field} label="Name" hint=${card ? null : 'Left empty, one is picked for you'}><${Input} ...${bind('name')} /></${Field}>`}
      ${kind === 'livetv' && html`<${Field} label="Guide link (XMLTV)" hint="Only if your provider gave you one"><${Input} ...${bind('epgUrl')} placeholder="Found automatically" autocomplete="off" /></${Field}>
        <${Field} label="Player name sent to the provider"><${Input} ...${bind('userAgent')} placeholder="VLC" autocomplete="off" /></${Field}>`}
    </div>`}
    ${optional && html`<div><${Btn} kind="ghost" small icon=${more ? 'up' : 'down'} onClick=${() => setMore(!more)}>${more ? 'Fewer options' : 'More options'}</${Btn}></div>`}`;
}

// Connect or save: the server tries the source first, and says why if it
// doesn't answer. The owner can still keep it, for one that's down today.
function SourceForm({ kind, provider, card, live, onDone, label }) {
  // Refreshes keep what's being typed unless the saved values themselves move.
  const key = JSON.stringify(initial(card, live));
  const start = useMemo(() => JSON.parse(key), [key]);
  const [v, setV] = useState(start);
  useEffect(() => setV(start), [start]);
  const [problem, setProblem] = useState(''); const [busy, setBusy] = useState(false);
  const set = (k, x) => { setV((o) => ({ ...o, [k]: x })); setProblem(''); };
  const adding = !card;
  const body = bodyOf(kind, v, start, adding);
  const send = async (test) => {
    setBusy(true); setProblem('');
    try {
      const saved = adding ? await post('/api/admin/sources', { kind, ...(provider && { provider }), ...body, test }) : await patch(path(card), { ...body, test });
      toast(adding ? `${saved.name} connected` : 'Saved');
      setV(start); onDone(saved);
    } catch (e) { setProblem(e.message || 'That didn\'t work.'); }
    setBusy(false);
  };
  return html`<form class="src-form" onSubmit=${(e) => { e.preventDefault(); if (!missing(kind, v, adding) && !busy) send(true); }}>
    <${Fields} kind=${kind} provider=${provider} v=${v} set=${set} card=${card} />
    ${problem && html`<${Note} tone="bad" action=${html`<${Btn} small onClick=${() => send(false)}>Save anyway</${Btn}>`}>It didn't work: ${problem}</${Note}>`}
    <div class="actions"><${Btn} kind="primary" type="submit" busy=${busy} disabled=${missing(kind, v, adding) || (!adding && !Object.keys(body).length)}>${label}</${Btn}>
      <small>${busy ? 'Testing it now…' : 'It\'s tested before it\'s saved.'}</small></div></form>`;
}

function AddSource({ kinds, cards, onAdded }) {
  const [chosen, setChosen] = useQuery('add');
  const tiles = TILES.filter((t) => kinds.includes(t.kind));
  const tile = tiles.find((t) => t.id === chosen);
  return html`<${Panel} title="Add a source" icon="plus">
    <${Tiles}>${tiles.map((t) => { const has = cards.filter((c) => (t.kind === 'debrid' ? c.id === 'debrid:' + t.id : c.kind === t.kind)).length;
      return html`<${Tile} key=${t.id} id=${t.id} name=${t.name} note=${has && t.kind !== 'debrid' ? `${has} added` : null} connected=${t.kind === 'debrid' && has > 0} on=${chosen === t.id} onClick=${() => setChosen(chosen === t.id ? '' : t.id)} />`; })}</${Tiles}>
    ${tile && html`<div class="src-add"><h3>${cards.some((c) => c.id === 'debrid:' + tile.id) ? `Replace the ${tile.name} key` : tile.connect || `Connect ${tile.name}`}</h3>
      <${SourceForm} key=${tile.id} kind=${tile.kind} provider=${tile.kind === 'debrid' ? tile.id : null} label="Connect" onDone=${() => { setChosen(''); onAdded(); }} /></div>`}
    <p class="src-rights">Wren TV comes with no sources. Search shows titles from TMDB, a public catalog, so finding one there doesn't mean you may stream or download it. Wren TV can't tell what your sources return is licensed for: you're responsible for only using content you have the rights to.</p></${Panel}>`;
}

// ---------- one source ----------

async function remove(c) {
  const text = c.kind === 'debrid' ? 'The key is forgotten. With no debrid key left, torrents can\'t play; Usenet and addons that stream on their own still do.'
    : c.kind === 'livetv' ? 'Its channels disappear from Live TV.' : 'Its login and usage figures are forgotten.';
  if (!await ask({ title: `Remove ${c.name}?`, text, ok: 'Remove source', danger: true })) return false;
  return act(() => del(path(c)), `${c.name} removed`);
}
const pause = (c, on) => act(() => post(path(c) + (on ? '/pause' : '/resume'), on ? { on: true } : {}), on ? `${c.name} paused` : `${c.name} is back in use`);
const turnOn = (c) => act(() => patch(path(c), { enabled: true }), `${c.name} turned on`);
async function test(c) {
  const r = await act(() => post(path(c) + '/test'));
  if (r) toast(`${c.name}: ${r.message}${r.ok && r.ms ? ` (${ms(r.ms)})` : ''}`, r.ok ? 'ok' : 'bad');
}

function Card({ c, handle, keyHint, speed, onSpeed, onOpen, reload }) {
  const [tone, word] = stateOf(c); const plan = planOf(c); const reason = why(c); const t = c.usage.today; const good = rate(t);
  const off = !c.enabled && !c.paused && c.kind !== 'debrid';
  const measure = async () => { onSpeed({ busy: true }); const r = await act(() => post(path(c) + '/speed')); onSpeed(r || null); reload(); };
  const facts = [
    plan && html`<${Badge} tone=${plan[0]}>${plan[1]}</${Badge}>`,
    keyHint && `Key ending ${keyHint.replace('…', '')}`,
    c.connections && `${c.connections.used} of ${plural(c.connections.limit, 'connection')} in use`,
    c.settings?.backup && 'Backup only',
    good != null && html`<span class=${good < 80 ? 'bad-text' : ''}>${good}% answered today</span>`,
    t.avgMs > 0 && `Answers in ${ms(t.avgMs)}`,
    (t.bytes > 0 || c.usage.month.bytes > 0) && `${bytes(t.bytes)} today, ${bytes(c.usage.month.bytes)} in 30 days`,
    good == null && c.lastOk > 0 && `Last worked ${ago(c.lastOk).toLowerCase()}`,
  ].filter(Boolean);
  return html`<div class="src">
    ${handle}<${Logo} id=${c.kind === 'debrid' ? c.provider : c.kind} name=${c.name} size=${42} />
    <div class="grow">
      <div class="src-name"><button type="button" onClick=${() => onOpen(c)}><b>${c.name}</b></button><${Status} state=${tone} label=${word} /></div>
      ${reason && html`<p class=${cls('src-why', (tone === 'down' || tone === 'degraded') && 'alert')}>${reason}</p>`}
      ${facts.length > 0 && html`<div class="src-facts">${facts.map((f) => html`<span>${f}</span>`)}</div>`}
      ${speed && html`<p class="src-why" role="status">${speed.busy ? 'Measuring speed. This takes about 10 seconds…' : html`Speed test: <b>${speed.mbps} Mbps</b>. ${speed.verdict}`}</p>`}
    </div>
    <div class="src-acts">
      ${c.paused ? html`<${Btn} small icon="play" onClick=${() => pause(c, false).then(reload)}>Resume</${Btn}>`
        : setAside(c) ? html`<${Btn} small icon="refresh" onClick=${() => pause(c, false).then(reload)}>Try now</${Btn}>`
        : off ? html`<${Btn} small icon="play" onClick=${() => turnOn(c).then(reload)}>Turn on</${Btn}>` : ''}
      <${Btn} small onClick=${() => test(c).then(reload)}>Test</${Btn}>
      <${Menu} title=${'More for ' + c.name} items=${[
        !c.paused && !off && { label: 'Pause', icon: 'pause', onClick: () => pause(c, true).then(reload) },
        (c.kind === 'usenet' || c.kind === 'debrid') && { label: 'Speed test', icon: 'bolt', onClick: measure },
        { label: 'Details and edit', icon: 'edit', onClick: () => onOpen(c) },
        { label: 'Remove', icon: 'trash', danger: true, onClick: () => remove(c).then((r) => r && reload()) },
      ]} />
    </div></div>`;
}

// How long a play link is reused before a fresh one is asked for.
function LinkLife({ kind, provider }) {
  const { settings, save } = useSettings();
  const key = kind === 'addon' ? 'addon' : provider;
  const saved = settings?.streaming.linkTTLMinutes?.[key] || '';
  const [v, setV] = useState(null);
  if (!settings) return null;
  const value = v ?? saved;
  return html`<div class="src-ttl"><${Field} label=${kind === 'addon' ? 'Reuse addon links for' : 'Reuse play links for'} hint=${`Empty is 60 minutes. Shorter catches dead links sooner.${kind === 'addon' ? ' Applies to every addon.' : ''}`}><${Input} type="number" min="0" max="10080" suffix="minutes" value=${value} placeholder="60" onInput=${setV} /></${Field}>
    <${Btn} disabled=${v == null || String(v) === String(saved)} onClick=${() => act(() => save({ streaming: { linkTTLMinutes: { ...settings.streaming.linkTTLMinutes, [key]: Number(value) || 0 } } }), 'Saved').then((r) => r && setV(null))}>Save</${Btn}></div>`;
}

const dayLabel = (d) => new Date(d + 'T12:00Z').toLocaleDateString([], { day: 'numeric', month: 'short' });
const lastDays = (n) => Array.from({ length: n }, (_, i) => new Date(Date.now() - (n - 1 - i) * 86400000).toISOString().slice(0, 10));
const total = (rows) => rows.reduce((a, r) => ({ ok: a.ok + r.ok, failed: a.failed + r.failed, bytes: a.bytes + r.bytes, ms: a.ms + r.ms }), { ok: 0, failed: 0, bytes: 0, ms: 0 });
// Usage is kept by name, so a second server on the same address shares it.
const healthId = (c) => (c.kind === 'usenet' ? 'usenet:' + c.name.toLowerCase().replace(/[^a-z0-9._-]/g, '-') : c.id);
const OUTCOMES = [{ name: 'Worked' }, { name: 'Failed', color: '#6aa9f0' }];

function SourceDrawer({ c, onClose, reload }) {
  const { settings } = useSettings();
  const stats = useApi(c.kind === 'livetv' ? null : '/api/admin/sources/stats?days=30');
  const [tone, word] = stateOf(c); const plan = planOf(c); const s = c.settings || {};
  const live = c.kind === 'livetv' ? settings?.liveTv?.sources?.find((x) => 'livetv:' + x.id === c.id) : null;
  return html`<${Drawer} title=${c.name} sub=${word} lead=${html`<${Logo} id=${c.kind === 'debrid' ? c.provider : c.kind} name=${c.name} size=${36} />`} onClose=${onClose} wide
    footer=${html`<${Btn} kind="danger" icon="trash" onClick=${() => remove(c).then((r) => { if (r) { reload(); onClose(); } })}>Remove</${Btn}><span class="grow"></span><${Btn} onClick=${() => test(c).then(reload)}>Test</${Btn}>`}>
    ${why(c) && html`<${Note} tone=${tone === 'down' ? 'bad' : tone === 'degraded' ? 'warn' : ''}>${why(c)}</${Note}>`}
    <${Facts} items=${[['Plan', plan?.[1]], ['Server', s.host], ['Port', s.port], ['Encrypted', c.kind === 'usenet' && (s.tls ? 'Yes' : 'No')], ['Username', s.username], ['Address', s.address],
      ['Last worked', c.lastOk > 0 && when(c.lastOk)], ['Last failed', c.lastFail > 0 && when(c.lastFail)], ['Tries again', setAside(c) && when(c.until)], ['Recorded as', html`<span class="mono">${c.id}</span>`]]} />
    ${c.kind !== 'livetv' && html`<section><h3>Last 30 days</h3><${Load} from=${stats} rows=${1} h=${140}>${({ rows }) => { const mine = rows.filter((r) => r.source === healthId(c));
      return mine.length ? html`<${Bars} height=${140} label=${`Requests to ${c.name} per day`} series=${OUTCOMES} format=${(n) => num(Math.round(n))} data=${lastDays(30).map((d) => { const t = total(mine.filter((r) => r.day === d)); return { label: dayLabel(d), values: [t.ok, t.failed] }; })} />` : html`<p class="muted">Nothing has been asked of it yet.</p>`; }}</${Load}></section>`}
    <section><h3>Change it</h3>${c.kind === 'livetv' && !settings ? html`<${Skeleton} rows=${2} />` : html`<${SourceForm} key=${c.id} kind=${c.kind} provider=${c.kind === 'debrid' ? c.provider : null} card=${c} live=${live} label="Save changes" onDone=${(x) => { reload(); if (x.id !== c.id) onClose(); }} />`}
      ${(c.kind === 'debrid' || c.kind === 'addon') && html`<${LinkLife} kind=${c.kind} provider=${c.provider} />`}</section></${Drawer}>`;
}

// ---------- the list ----------

function Sources({ cards, settings, kinds, reload }) {
  const [open, setOpen] = useQuery('source');
  const [speeds, setSpeeds] = useState({});
  const have = cards.filter((c) => c.configured || c.kind !== 'debrid');
  const reorder = (kind, list) => {
    // Every id of the kind has to be named, the ones with no key included.
    const ids = [...list.map((c) => c.id), ...cards.filter((c) => c.kind === kind && !list.some((x) => x.id === c.id)).map((c) => c.id)];
    return act(() => put('/api/admin/sources/order', { kind, ids }), 'Order saved').then(reload);
  };
  const hints = Object.fromEntries((settings?.streaming.debrid || []).map((d) => ['debrid:' + d.provider, d.keyHint]));
  const groups = GROUPS.filter(([k]) => kinds.includes(k)).map(([k, title, text]) => [k, title, text, have.filter((c) => c.kind === k)]).filter((g) => g[3].length);
  const record = have.find((c) => c.id === open);
  return html`${!groups.length && html`<${Panel}><${Empty} icon="sources" title="Nothing to play from yet">Choose what you have below. It takes a key or a link.</${Empty}></${Panel}>`}
    ${groups.map(([kind, title, text, list]) => html`<${Panel} key=${kind} title=${title} sub=${list.length > 1 ? text : ''} flush class="src-list">
      <${Sortable} items=${list} onOrder=${(next) => reorder(kind, next)}>${(c, handle) => html`<${Card} c=${c} handle=${list.length > 1 ? handle : html`<span class="handle-gap"></span>`} keyHint=${hints[c.id]} speed=${speeds[c.id]} onSpeed=${(r) => setSpeeds((o) => ({ ...o, [c.id]: r }))} onOpen=${(x) => setOpen(x.id)} reload=${reload} />`}</${Sortable}></${Panel}>`)}
    <${AddSource} kinds=${kinds} cards=${have} onAdded=${reload} />
    ${record && html`<${SourceDrawer} c=${record} onClose=${() => setOpen('')} reload=${reload} />`}`;
}

// ---------- streaming on or off, and how much at once ----------

const LIMITS = [
  ['maxStreams', 'Streams at once', 'Everyone together', ''],
  ['bandwidthMbps', 'Total speed', 'All debrid traffic through this server', 'Mbps'],
  ['perStreamMbps', 'Speed per stream', null, 'Mbps'],
  ['downloadMbps', 'Download speed', 'Copies saved to the server', 'Mbps'],
  ['maxDownloads', 'Downloads at once', 'Copies saved to the server', ''],
];
function Limits({ settings, save }) {
  const L = settings.streaming.limits || {};
  const saved = useMemo(() => Object.fromEntries(LIMITS.map(([k]) => [k, L[k] || ''])), [settings]);
  const form = useForm(saved, (changed) => save({ streaming: { limits: { ...L, ...Object.fromEntries(Object.entries(changed).map(([k, v]) => [k, Number(v) || 0])) } } }));
  return html`<${Panel} title="Streaming limits" sub="Empty means no limit">
    ${LIMITS.map(([k, label, hint, unit]) => html`<${Field} row label=${label} hint=${hint}><${Input} type="number" min="0" suffix=${unit} placeholder="No limit" ...${form.bind(k)} /></${Field}>`)}</${Panel}><${SaveBar} form=${form} />`;
}

function Streaming({ settings, save, cards }) {
  const st = settings.streaming;
  const flip = async (on) => {
    if (!on && !await ask({ title: 'Turn streaming off?', text: 'Streamed titles disappear from everyone\'s apps until it\'s turned on again. Your sources stay.', ok: 'Turn off', danger: true })) return;
    await act(() => save({ streaming: { enabled: on } }), on ? 'Streaming turned on' : 'Streaming turned off');
  };
  const keyless = cards.find((c) => c.kind === 'indexer' && c.enabled && !c.configured);
  const usenet = cards.some((c) => c.kind === 'usenet' && c.enabled) && cards.some((c) => c.kind === 'indexer' && c.enabled && c.configured);
  const trouble = !st.enabled ? null : !settings.tmdbKeySet ? ['Streaming needs a TMDB key to find titles.', html`<${Btn} small href="/settings">Add the key</${Btn}>`]
    : !usenet && keyless && cards.some((c) => c.kind === 'usenet') ? [`Usenet is off: ${keyless.name} needs its API key.`, null]
    : !st.active ? ['Nothing can play yet. Add a debrid service, a Stremio addon, or a Usenet server with an indexer.', null]
    : !usenet && !cards.some((c) => c.kind === 'addon' && c.enabled) ? ['Your debrid service plays releases but doesn\'t look for them. To find new ones, add a Stremio addon, or a Usenet server with an indexer.', null] : null;
  return html`<${Panel}><${Field} row label="Streaming" hint=${st.enabled ? 'Everyone allowed can search the TMDB catalog and play what your sources have. Only the link is saved, not the video.' : 'Off. People only see the files in your libraries.'}><${Toggle} label="Streaming" value=${st.enabled} onChange=${flip} /></${Field}></${Panel}>
    ${trouble && html`<${Note} tone="warn" action=${trouble[1]}>${trouble[0]}</${Note}>`}`;
}

// ---------- which kind plays first ----------

const FIRST = {
  usenet: 'Debrid is the backup: it plays when Usenet has nothing good or can\'t be reached.',
  debrid: 'Usenet is the backup: it plays when debrid has nothing ready or can\'t be reached.',
  best: 'Whichever has the better release plays. The other steps in if it can\'t be reached.',
};
function PlayFirst({ settings, save, cards }) {
  const st = settings.streaming;
  const on = (...kinds) => cards.some((c) => kinds.includes(c.kind) && c.enabled && c.configured !== false);
  const only = !on('usenet') ? 'Only debrid and addons play until you add a Usenet server.' : !on('indexer') ? 'Only debrid and addons play until you add a Usenet indexer.'
    : !on('debrid', 'addon') ? 'Only Usenet plays until you add a debrid service or an addon.' : '';
  return html`<${Panel}><${Field} row label="Play first" hint=${only || FIRST[st.playFirst]}>
    <${Segmented} label="Play first" value=${st.playFirst} onChange=${(v) => act(() => save({ streaming: { playFirst: v } }), 'Saved')} options=${[['debrid', 'Debrid'], ['usenet', 'Usenet'], ['best', 'Best of both']]} /></${Field}></${Panel}>`;
}

// ---------- statistics ----------

const PURPOSE = { play: 'Playing', open: 'Someone waiting', prefetch: 'Looking ahead', background: 'Background', check: 'Tests' };

function Statistics({ cards }) {
  const [days, setDays] = useQuery('days', '30');
  const from = useApi('/api/admin/sources/stats?days=' + days, { every: 60000 });
  const names = Object.fromEntries(cards.map((c) => [healthId(c), c.name]));
  const nameOf = (id) => names[id] || id.replace(/^\w+:/, '');
  return html`<div class="toolbar"><${Segmented} label="Period" value=${days} onChange=${setDays} options=${[['7', '7 days'], ['30', '30 days'], ['90', '90 days']]} /></div>
    <${Load} from=${from} rows=${3} h=${160}>${({ rows }) => {
      if (!rows.length) return html`<${Panel}><${Empty} icon="chart" title="No usage yet">Figures appear once something has been searched or played.</${Empty}></${Panel}>`;
      const all = total(rows); const dates = lastDays(Number(days));
      const per = [...new Set(rows.map((r) => r.source))].map((id) => ({ id, ...total(rows.filter((r) => r.source === id)) }));
      const top = [...per].sort((a, b) => b.bytes - a.bytes || b.ok - a.ok).slice(0, 3).map((x) => x.id);
      const stacked = per.length > top.length ? [...top, null] : top;
      const series = stacked.map((id, i) => ({ name: id ? nameOf(id) : 'Others', color: SERIES[i] }));
      const byDay = (pick) => dates.map((d) => { const day = rows.filter((r) => r.day === d); return { label: dayLabel(d), values: pick(day) }; });
      return html`<${Kpis}><${Kpi} label="Requests" value=${num(all.ok + all.failed)} /><${Kpi} label="Answered" value=${rate(all) == null ? '–' : rate(all) + '%'} /><${Kpi} label="Data read" value=${bytes(all.bytes)} /></${Kpis}>
        ${all.bytes > 0 && html`<${Panel} title="Data per day"><${Bars} label="Data read per day, by source" series=${series} format=${bytes} data=${byDay((day) => stacked.map((id) => total(day.filter((r) => (id ? r.source === id : !top.includes(r.source)))).bytes))} /></${Panel}>`}
        <${Panel} title="Requests per day"><${Bars} label="Requests per day, worked and failed" series=${OUTCOMES} format=${(n) => num(Math.round(n))} data=${byDay((day) => [total(day).ok, total(day).failed])} /></${Panel}>
        <${Panel} title="What the requests were for"><${Split} format=${num} parts=${Object.entries(PURPOSE).map(([k, label]) => { const t = total(rows.filter((r) => r.purpose === k)); return { label, value: t.ok + t.failed }; }).filter((p) => p.value > 0).sort((a, b) => b.value - a.value).reduce((a, p, i) => (i < 4 ? [...a, p] : [...a.slice(0, 3), { label: 'Other', value: a[3].value + p.value }]), [])} /></${Panel}>
        <${Panel} title="By source" flush><${Table} rows=${per} sortBy=${['req', -1]} columns=${[
          { key: 'name', label: 'Source', cell: (r) => html`<${Cell} lead=${html`<${Logo} id=${r.id.startsWith('debrid:') ? r.id.slice(7) : r.id.split(':')[0]} name=${nameOf(r.id)} size=${30} />`} title=${nameOf(r.id)} />`, sort: (r) => nameOf(r.id) },
          { key: 'req', label: 'Requests', align: 'right', cell: (r) => num(r.ok + r.failed), sort: (r) => r.ok + r.failed, hide: 'phone' },
          { key: 'rate', label: 'Answered', align: 'right', cell: (r) => (rate(r) == null ? '–' : rate(r) + '%'), sort: (r) => rate(r) ?? -1 },
          { key: 'ms', label: 'Response', align: 'right', cell: (r) => ms(r.ok + r.failed ? r.ms / (r.ok + r.failed) : 0), sort: (r) => r.ms / (r.ok + r.failed || 1), hide: 'phone' },
          { key: 'bytes', label: 'Data', align: 'right', cell: (r) => bytes(r.bytes), sort: (r) => r.bytes }]} /></${Panel}>`;
    }}</${Load}>`;
}

export default function SourcesPage({ tab }) {
  const from = useApi('/api/admin/sources', { every: 10000 });
  const { from: set, settings, save } = useSettings();
  const reload = () => { from.reload(); set.reload(); };
  return html`<${Page} title="Sources" tabs=${tabsOf('/sources')} stale=${from.stale}>
    <${Load} from=${from} rows=${4} h=${84}>${(cards) => tab === 'statistics' ? html`<${Statistics} cards=${cards} />`
      : html`${!tab && settings && html`<${Streaming} settings=${settings} save=${save} cards=${cards} />`}
        ${(!tab || tab === 'usenet') && settings?.streaming.enabled && html`<${PlayFirst} settings=${settings} save=${save} cards=${cards} />`}
        <${Sources} key=${tab} cards=${cards} settings=${settings} kinds=${ON_TAB[tab] || ON_TAB['']} reload=${reload} />
        ${!tab && settings && html`<${Limits} settings=${settings} save=${save} />`}`}</${Load}></${Page}>`;
}
