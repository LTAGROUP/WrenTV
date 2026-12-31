// What the server is connected to: the download managers and request apps,
// watch trackers, API keys and webhooks.
import { html, useState, useApi, post, patch, del, act, toast, go, when, ago, plural, num, bytes } from '../lib.js';
import { Page, Panel, Btn, Badge, Row, Load, Empty, Field, Input, Secret, Select, Segmented, Toggle, Chips, Tiles, Tile, Table, Cell, Drawer, Dialog, Note, Status, Progress, Logo, ask } from '../kit.js';
import { tabsOf } from '../nav.js';

const SERVICES = [
  { id: 'sonarr', name: 'Sonarr', kind: 'sonarr', note: 'Shows', url: 'http://localhost:8989', where: 'Settings, General, API Key.' },
  { id: 'radarr', name: 'Radarr', kind: 'radarr', note: 'Films', url: 'http://localhost:7878', where: 'Settings, General, API Key.' },
  { id: 'overseerr', name: 'Overseerr', kind: 'seerr', note: 'Requests', url: 'http://localhost:5055', where: 'Settings, General, API Key.' },
  { id: 'jellyseerr', name: 'Jellyseerr', kind: 'seerr', note: 'Requests', url: 'http://localhost:5055', where: 'Settings, General, API Key.' },
  { id: 'seerr', name: 'Seerr', kind: 'seerr', note: 'Requests', url: 'http://localhost:5055', where: 'Settings, General, API Key.' },
];
const TRACKERS = [
  { id: 'trakt', name: 'Trakt', secret: 'optional', url: 'https://developer.trakt.tv/apps', about: 'People can link their Trakt account to import what they’ve watched and keep it and their watchlist up to date. It also adds Trakt charts and watchlists to collections.', how: 'Create an app with the redirect URI urn:ietf:wg:oauth:2.0:oob, then paste its client ID. New apps have no secret; if yours is older, paste its secret too. A Development app lets you and up to 16 people you invite on Trakt sign in.' },
  { id: 'simkl', name: 'Simkl', secret: 'optional', url: 'https://simkl.com/settings/developer/', about: 'People can link their Simkl account to import what they’ve watched and keep it and their watchlist up to date.', how: 'Register an app (AUTH V2, type “TV, devices & command line”) and paste its client ID. That type has no secret; if yours is “Server apps & services”, paste its secret too.' },
  { id: 'mdblist', name: 'MDBList', url: 'https://mdblist.com/developer/apps/', about: 'People can link their MDBList account to import what they’ve watched, keep it and their watchlist up to date, and add their own lists to their pages.', how: 'Create an app of the type “Device Code App” and paste its client ID. It has no secret.' },
  { id: 'bingecat', name: 'BingeCat', secret: 'optional', url: 'https://bingecat.com/settings', about: 'People can link their BingeCat account to import what they’ve watched, keep it and their watchlist up to date, and add their own lists to their pages.', how: 'On BingeCat, open your account settings, then Manage profiles, and find the API section at the bottom. Create a developer app with the redirect URI urn:ietf:wg:oauth:2.0:oob and the scopes profiles read, lists read, lists write, history read and history write. Then paste its client ID and secret.' },
];
// Overseerr and its relatives are one kind to the server; the name tells them apart.
const brand = (c) => (c.kind === 'seerr' ? /overseerr|jellyseerr/i.exec(c.name)?.[0].toLowerCase() || 'seerr' : c.kind);

// Copying also has to work on a plain http address, where browsers hold the clipboard back.
async function copy(text) {
  try { await navigator.clipboard.writeText(text); } catch {
    const t = Object.assign(document.createElement('textarea'), { value: text });
    document.body.append(t); t.select();
    const ok = document.execCommand('copy');
    t.remove();
    if (!ok) return toast('Select it and copy it by hand.', 'bad');
  }
  toast('Copied');
}

// A refused save names its field: show it there.
const fieldsOf = (setErrors) => async (fn) => { setErrors({}); try { return await fn(); } catch (e) { if (e.field) setErrors({ [e.field]: e.message }); throw e; } };
const tried = (r) => r && toast(r.ok ? `Connected${r.version ? ` to version ${r.version}` : ''}` : r.error, r.ok ? 'ok' : 'bad');

// ---------- download managers and request apps ----------

function Connect({ service, onDone }) {
  const [v, setV] = useState({ url: '', apiKey: '', name: service.name, canAdd: false });
  const [errors, setErrors] = useState({});
  const [more, setMore] = useState(false);
  const bind = (k) => ({ value: v[k], onInput: (x) => setV((o) => ({ ...o, [k]: x })) });
  const body = () => ({ ...v, kind: service.kind });
  const test = () => act(() => fieldsOf(setErrors)(() => post('/api/admin/integrations/test', body()))).then(tried);
  const save = async (e) => {
    e?.preventDefault();
    const r = await act(() => fieldsOf(setErrors)(() => post('/api/admin/integrations', body())), `${v.name || service.name} added`);
    if (r) await onDone();
  };
  return html`<form class="stack" style="gap:16px" onSubmit=${save}>
    <div class="fields two"><${Field} label="Address" hint=${`Where ${service.name} opens in your browser.`} error=${errors.url}><${Input} ...${bind('url')} placeholder=${service.url} /></${Field}>
      <${Field} label="API key" hint=${`In ${service.name}: ${service.where}`} error=${errors.apiKey}><${Secret} ...${bind('apiKey')} /></${Field}>
      ${more && html`<${Field} label="Name" error=${errors.name}><${Input} ...${bind('name')} /></${Field}>`}</div>
    ${more ? html`<div class="switch-line"><span>Allow adding titles to it from Wren TV</span><${Toggle} label="Allow adding titles to it from Wren TV" value=${v.canAdd} onChange=${(x) => setV({ ...v, canAdd: x })} /></div>`
      : html`<div><${Btn} kind="ghost" small onClick=${() => setMore(true)}>More options</${Btn}></div>`}
    <div class="actions"><${Btn} kind="primary" onClick=${save}>Connect</${Btn}><${Btn} onClick=${test}>Test</${Btn}></div><button type="submit" hidden></button></form>`;
}

function Server({ c, status, onClose, onChange }) {
  const [v, setV] = useState({ name: c.name, url: c.url, apiKey: '', enabled: c.enabled, canAdd: c.canAdd });
  const [errors, setErrors] = useState({});
  const bind = (k) => ({ value: v[k], onInput: (x) => setV((o) => ({ ...o, [k]: x })) });
  const moved = v.url !== c.url;
  const save = async () => {
    const r = await act(() => fieldsOf(setErrors)(() => patch(`/api/admin/integrations/${c.id}`, v)), 'Saved');
    if (r) { await onChange(); onClose(); }
  };
  const remove = async () => {
    if (!(await ask({ title: `Disconnect ${c.name}?`, text: 'Wren TV forgets its address and key. Nothing changes in the app itself.', ok: 'Disconnect', danger: true }))) return;
    if (await act(() => del(`/api/admin/integrations/${c.id}`), 'Disconnected')) { await onChange(); onClose(); }
  };
  return html`<${Drawer} title=${c.name} sub=${status?.version ? `Version ${status.version}` : ''} lead=${html`<${Logo} id=${brand(c)} name=${c.name} size=${36} />`} onClose=${onClose}
    footer=${html`<${Btn} kind="danger" onClick=${remove}>Disconnect</${Btn}><span class="grow"></span><${Btn} onClick=${() => act(() => post(`/api/admin/integrations/${c.id}/test`)).then(tried)}>Test</${Btn}><${Btn} kind="primary" onClick=${save}>Save</${Btn}>`}>
    ${status?.error && html`<${Note} tone="bad">${status.error}</${Note}>`}
    <div class="switch-line"><span><b>In use</b></span><${Toggle} label="In use" value=${v.enabled} onChange=${(x) => setV({ ...v, enabled: x })} /></div>
    <${Field} label="Name"><${Input} ...${bind('name')} /></${Field}>
    <${Field} label="Address" error=${errors.url}><${Input} ...${bind('url')} /></${Field}>
    <${Field} label="API key" hint=${moved ? 'The address changed, so type the key again.' : ''} error=${errors.apiKey}><${Secret} saved=${c.apiKeySet && !moved} ...${bind('apiKey')} />${c.apiKeySet && !moved && html`<small>Saved</small>`}</${Field}>
    <div class="switch-line"><span>Allow adding titles to it from Wren TV</span><${Toggle} label="Allow adding titles to it from Wren TV" value=${v.canAdd} onChange=${(x) => setV({ ...v, canAdd: x })} /></div>
    <p class="muted">Test uses what is saved.</p></${Drawer}>`;
}

const pad = (n) => String(n || 0).padStart(2, '0');
const SHOWN = 25;

function Activity({ queue = [], wanted = [], requests = [], kinds }) {
  const [all, setAll] = useState({});
  const list = (key, title, items, none, line) => html`<${Panel} title=${title} sub=${items.length > 0 ? num(items.length) : ''} flush>
    ${items.length ? items.slice(0, all[key] ? items.length : SHOWN).map(line) : html`<p class="muted panel-none">${none}</p>`}
    ${!all[key] && items.length > SHOWN && html`<div class="pager"><${Btn} small onClick=${() => setAll({ ...all, [key]: true })}>Show all ${num(items.length)}</${Btn}></div>`}</${Panel}>`;
  const downloads = kinds.some((k) => k !== 'seerr');
  return html`<div class="grid c3">
    ${downloads && list('q', 'Downloading', queue || [], 'Nothing is downloading.', (q) => html`<div class="line"><div class="grow"><b>${q.title}</b>
      <small>${[q.server, q.status, q.size > 0 && bytes(q.size)].filter(Boolean).join(' · ')}</small><${Progress} value=${(q.progress || 0) * 100} label=${`${q.title} downloaded`} /></div></div>`)}
    ${downloads && list('w', 'Missing', wanted || [], 'Nothing is missing.', (w) => html`<${Row} title=${w.title}
      sub=${[w.kind === 'episode' && `S${pad(w.season)}E${pad(w.episode)}`, w.episodeTitle, w.date, w.server].filter(Boolean).join(' · ')} />`)}
    ${kinds.includes('seerr') && list('r', 'Requests waiting', requests || [], 'No requests are waiting.', (r) => html`<${Row} title=${r.title || `${r.kind === 'show' ? 'Show' : 'Film'} ${r.tmdbId}`}
      sub=${[r.kind === 'show' ? 'Show' : 'Film', r.createdAt && `asked ${ago(Date.parse(r.createdAt) / 1000).toLowerCase()}`, r.server].filter(Boolean).join(' · ')} />`)}</div>`;
}

// ---------- trackers ----------

function Tracker({ t, s, onDone }) {
  const saved = s[`${t.id}ClientId`] || '';
  const hasSecret = !!t.secret && !!s[`${t.id}ClientSecret`];
  const [id, setId] = useState(saved);
  const [secret, setSecret] = useState('');
  const save = async (e) => {
    e?.preventDefault();
    const body = { [`${t.id}ClientId`]: id.trim() };
    if (t.secret && secret) body[`${t.id}ClientSecret`] = secret.trim();
    if (await act(() => patch('/api/admin/settings', body), `${t.name} saved`)) await onDone();
  };
  const remove = async () => {
    if (!(await ask({ title: `Disconnect ${t.name}?`, text: `People can no longer link or sync ${t.name}.`, ok: 'Disconnect', danger: true }))) return;
    const body = { [`${t.id}ClientId`]: '' };
    if (t.secret) body[`${t.id}ClientSecret`] = '';
    if (await act(() => patch('/api/admin/settings', body), `${t.name} disconnected`)) { setId(''); setSecret(''); await onDone(); }
  };
  return html`<form class="stack" style="gap:16px" onSubmit=${save}>
    <p class="muted">${t.about} ${t.how} <a class="textlink" href=${t.url} target="_blank" rel="noopener">Open ${t.name}</a></p>
    <div class="fields two"><${Field} label="Client ID"><${Input} value=${id} onInput=${setId} autocomplete="off" spellcheck="false" /></${Field}>
      ${t.secret && html`<${Field} label=${t.secret === 'optional' ? 'Client secret (if it has one)' : 'Client secret'}><${Secret} saved=${hasSecret} value=${secret} onInput=${setSecret} />${hasSecret && html`<small>Saved</small>`}</${Field}>`}</div>
    <div class="actions"><${Btn} kind="primary" onClick=${save}>Save</${Btn}>${saved && html`<${Btn} kind="danger" onClick=${remove}>Disconnect</${Btn}>`}</div><button type="submit" hidden></button></form>`;
}

function Services({ open }) {
  const from = useApi('/api/admin/integrations', { every: 30000 });
  const over = useApi('/api/admin/integrations/overview', { every: 15000 });
  const settings = useApi('/api/admin/settings');
  const [picked, setPicked] = useState(null);
  const reload = () => Promise.all([from.reload(), over.reload()]);
  return html`<${Load} from=${from} rows=${3}>${({ integrations }) => {
    const status = (id) => over.data?.servers?.find((s) => s.id === id);
    const current = integrations.find((c) => c.id === open);
    const service = SERVICES.find((x) => x.id === picked);
    const tracker = TRACKERS.find((x) => x.id === picked);
    const line = (c) => {
      const s = status(c.id);
      if (!c.enabled) return 'Turned off';
      if (!s) return c.url;
      if (s.state === 'down') return s.error;
      return c.kind === 'seerr' ? `${plural(s.wanted, 'request')} waiting` : `${num(s.queue)} downloading · ${num(s.wanted)} missing`;
    };
    const state = (c) => (!c.enabled ? 'off' : status(c.id)?.state || 'unknown');
    return html`${integrations.length > 0 && html`<${Panel} title="Connected" flush>${integrations.map((c) => html`<${Row} key=${c.id} lead=${html`<${Logo} id=${brand(c)} name=${c.name} size=${34} />`} title=${c.name} sub=${line(c)} onClick=${() => go('/integrations/' + c.id)}><${Status} state=${state(c)} /></${Row}>`)}</${Panel}>`}
      <${Panel} title="Connect a service"><div class="stack" style="gap:18px"><${Tiles}>
        ${SERVICES.map((x) => html`<${Tile} key=${x.id} id=${x.id} name=${x.name} note=${x.note} on=${picked === x.id} connected=${integrations.some((c) => brand(c) === x.id)} onClick=${() => setPicked(picked === x.id ? null : x.id)} />`)}
        ${TRACKERS.map((x) => html`<${Tile} key=${x.id} id=${x.id} name=${x.name} note=${x.id === 'mdblist' || x.id === 'bingecat' ? 'Watch history and lists' : 'Watch history'} on=${picked === x.id} connected=${!!settings.data?.[`${x.id}ClientId`]} onClick=${() => setPicked(picked === x.id ? null : x.id)} />`)}</${Tiles}>
        ${service && html`<${Connect} key=${picked} service=${service} onDone=${async () => { setPicked(null); await reload(); }} />`}
        ${tracker && html`<${Load} from=${settings} rows=${2}>${(s) => html`<${Tracker} key=${picked} t=${tracker} s=${s} onDone=${settings.reload} />`}</${Load}>`}
        <p class="muted">Keys for posters and ratings (TMDB, OMDb) are in <a class="textlink" href="/settings">Settings</a>.</p></div></${Panel}>
      ${integrations.some((c) => c.enabled) && html`<${Load} from=${over} rows=${3}>${(o) => html`<${Activity} queue=${o.queue} wanted=${o.wanted} requests=${o.requests} kinds=${integrations.filter((c) => c.enabled).map((c) => c.kind)} />`}</${Load}>`}
      ${current && html`<${Server} key=${current.id} c=${current} status=${status(current.id)} onClose=${() => go('/integrations')} onChange=${reload} />`}`;
  }}</${Load}>`;
}

// ---------- API keys ----------

const SCOPES = { read: ['Read only', 'Can look at libraries and how the server is doing. Changes nothing.'], full: ['Full', 'Can manage libraries and settings. It can’t touch accounts, keys, backups or restarting.'] };
const LASTS = [[0, 'Never expires'], [30, '30 days'], [90, '90 days'], [365, '1 year']];

function Secretly({ value, label }) {
  const [show, setShow] = useState(false);
  return html`<div class="secret-line"><input class="mono" readonly aria-label=${label} type=${show ? 'text' : 'password'} value=${value} onFocus=${(e) => e.target.select()} />
    <${Btn} small onClick=${() => setShow(!show)}>${show ? 'Hide' : 'Show'}</${Btn}><${Btn} small onClick=${() => copy(value)}>Copy</${Btn}></div>`;
}

function Keys() {
  const from = useApi('/api/admin/apikeys', { every: 30000 });
  const settings = useApi('/api/admin/settings');
  const [name, setName] = useState('');
  const [scope, setScope] = useState('read');
  const [days, setDays] = useState(0);
  const [errors, setErrors] = useState({});
  const [made, setMade] = useState(null);
  const create = async (e) => {
    e?.preventDefault();
    const r = await act(() => fieldsOf(setErrors)(() => post('/api/admin/apikeys', { name, scope, expiresDays: days })));
    if (r) { setMade(r); setName(''); await from.reload(); }
  };
  const remove = async (k) => {
    if (!(await ask({ title: `Delete the key ${k.name}?`, text: 'Anything using it stops working at once.', ok: 'Delete key', danger: true }))) return;
    if (await act(() => del(`/api/admin/apikeys/${k.id}`), 'Key deleted')) await from.reload();
  };
  const expired = (k) => k.expiresAt > 0 && k.expiresAt <= Date.now() / 1000;
  const columns = [
    { key: 'name', label: 'Name', cell: (k) => html`<${Cell} title=${k.name} sub=${k.prefix + '…'} />`, sort: (k) => k.name },
    { key: 'scope', label: 'Can', cell: (k) => SCOPES[k.scope]?.[0] || k.scope },
    { key: 'used', label: 'Last used', cell: (k) => ago(k.lastUsedAt), sort: (k) => k.lastUsedAt || 0, hide: 'phone' },
    { key: 'ends', label: 'Expires', cell: (k) => (expired(k) ? html`<${Badge} tone="bad">Expired</${Badge}>` : k.expiresAt ? when(k.expiresAt) : 'Never'), hide: 'tablet' },
    { key: 'do', label: '', align: 'right', cell: (k) => html`<${Btn} kind="ghost" small icon="trash" title=${`Delete the key ${k.name}`} onClick=${() => remove(k)} />` },
  ];
  return html`<${Panel} title="API keys" sub="For other apps and scripts" flush><${Load} from=${from} rows=${3}>${({ keys }) => html`<${Table} columns=${columns} rows=${keys || []}
      empty=${html`<${Empty} icon="key" title="No keys yet">Make one below for each app that needs to reach this server.</${Empty}>`} />`}</${Load}></${Panel}>
    <${Panel} title="Make a key"><form class="stack" style="gap:16px" onSubmit=${create}>
      <div class="fields two"><${Field} label="Name" hint="What will use it." error=${errors.name}><${Input} value=${name} onInput=${setName} maxlength="80" /></${Field}>
        <${Field} label="Expires" error=${errors.expiresDays}><${Select} value=${days} options=${LASTS} onChange=${setDays} /></${Field}></div>
      <div class="stack" style="gap:6px"><div><${Segmented} label="What it can do" value=${scope} onChange=${setScope} options=${Object.entries(SCOPES).map(([k, x]) => [k, x[0]])} /></div><small>${SCOPES[scope][1]}</small></div>
      <div class="actions"><${Btn} kind="primary" onClick=${create}>Make key</${Btn}></div><button type="submit" hidden></button></form></${Panel}>
    <${Panel} title="Integration key" sub="For services that manage libraries"><${Load} from=${settings} rows=${1}>${(s) => html`<div class="stack" style="gap:10px">
      <p class="muted">Sent in the <span class="mono">X-WrenTV-Key</span> header. It can’t be changed here.</p><${Secretly} label="Integration key" value=${s.integrationKey} /></div>`}</${Load}></${Panel}>
    ${made && html`<${Dialog} title="Copy your key now" onClose=${() => setMade(null)} footer=${html`<${Btn} kind="primary" onClick=${() => setMade(null)}>Done</${Btn}>`}>
      <p class="muted">This is the only time it is shown.</p><${Secretly} label=${`Key for ${made.key.name}`} value=${made.secret} /></${Dialog}>`}`;
}

// ---------- webhooks ----------

const EVENTS = [['playback.start', 'Playback started'], ['playback.pause', 'Paused'], ['playback.resume', 'Resumed'], ['playback.stop', 'Stopped'], ['playback.watched', 'Finished watching'],
  ['item.watched', 'Marked watched or unwatched'], ['stream.unavailable', 'No stream found'], ['download.completed', 'Download finished'], ['download.failed', 'Download failed']];
const MASK = '••••••'; // what the server sends for a saved secret, and keeps when sent back
const hostOf = (u) => { try { return new URL(u).host; } catch { return u; } };
const saveHooks = (webhooks, done) => act(() => patch('/api/admin/settings', { webhooks }), done);

function Webhook({ hooks, at, onClose, onChange }) {
  const was = hooks[at] || { url: '', secret: '', events: [] };
  const [url, setUrl] = useState(was.url);
  const [secret, setSecret] = useState('');
  const [drop, setDrop] = useState(false);
  const [events, setEvents] = useState(was.events || []);
  const [error, setError] = useState('');
  // The server finds a saved secret by its address.
  const kept = !!was.secret && url.trim() === was.url && !drop;
  const save = async (e) => {
    e?.preventDefault();
    const address = url.trim();
    if (!/^https?:\/\/.+/i.test(address)) return setError('Enter a web address starting with http:// or https://.');
    if (hooks.some((h, i) => i !== at && h.url === address)) return setError('There is already a webhook with this address.');
    const hook = { url: address, events, secret: secret || (kept ? MASK : '') };
    const next = at < hooks.length ? hooks.map((h, i) => (i === at ? hook : h)) : [...hooks, hook];
    if (await saveHooks(next, at < hooks.length ? 'Webhook saved' : 'Webhook added')) { await onChange(); onClose(); }
  };
  const remove = async () => {
    if (!(await ask({ title: 'Delete this webhook?', text: 'Nothing more is sent to it.', ok: 'Delete webhook', danger: true }))) return;
    if (await saveHooks(hooks.filter((_, i) => i !== at), 'Webhook deleted')) { await onChange(); onClose(); }
  };
  const extra = events.filter((e) => !EVENTS.some(([k]) => k === e)).map((e) => [e, e]);
  return html`<${Drawer} title=${at < hooks.length ? hostOf(was.url) : 'Add a webhook'} onClose=${onClose}
    footer=${html`${at < hooks.length && html`<${Btn} kind="danger" onClick=${remove}>Delete</${Btn}>`}<span class="grow"></span><${Btn} kind="primary" onClick=${save}>${at < hooks.length ? 'Save' : 'Add webhook'}</${Btn}>`}>
    <${Field} label="Address" error=${error}><${Input} value=${url} onInput=${(v) => { setUrl(v); setError(''); }} placeholder="https://example.com/wrentv" /></${Field}>
    <${Field} label="Signing secret (optional)" hint=${was.secret && url.trim() !== was.url ? 'The address changed, so type the secret again.' : 'Lets the receiver check a message really came from this server.'}>
      <${Secret} saved=${kept} value=${secret} onInput=${setSecret} />${kept && html`<small>Saved · <button type="button" class="textlink" onClick=${() => setDrop(true)}>Remove it</button></small>`}</${Field}>
    <section><h3>Send</h3><${Chips} value=${events} onChange=${setEvents} options=${[...EVENTS, ...extra]} /><p class="muted small-gap">${events.length ? `Only the ${plural(events.length, 'event')} chosen.` : 'None chosen, so everything is sent.'}</p></section></${Drawer}>`;
}

function Webhooks({ open }) {
  const settings = useApi('/api/admin/settings');
  const close = () => go('/integrations/webhooks');
  return html`<${Load} from=${settings} rows=${3}>${(s) => {
    const hooks = s.webhooks || [];
    const at = open === 'new' ? hooks.length : open != null && hooks[+open] ? +open : null;
    return html`<div class="toolbar"><${Btn} kind="primary" icon="plus" onClick=${() => go('/integrations/webhooks/new')}>Add webhook</${Btn}></div>
      <${Panel} flush>${hooks.length ? hooks.map((h, i) => html`<${Row} key=${i + h.url} title=${hostOf(h.url)} sub=${[h.events?.length ? plural(h.events.length, 'event') : 'Everything', h.secret && 'Signed'].filter(Boolean).join(' · ')} onClick=${() => go('/integrations/webhooks/' + i)} />`)
        : html`<${Empty} icon="globe" title="No webhooks">A webhook tells another program when something is played, watched or downloaded.</${Empty}>`}</${Panel}>
      ${at != null && html`<${Webhook} key=${open} hooks=${hooks} at=${at} onClose=${close} onChange=${settings.reload} />`}`;
  }}</${Load}>`;
}

export default function Integrations({ tab, rest }) {
  return html`<${Page} title="Integrations" tabs=${tabsOf('/integrations')}>
    ${tab === 'keys' ? html`<${Keys} />` : tab === 'webhooks' ? html`<${Webhooks} open=${rest[1]} />` : html`<${Services} open=${rest[0]} />`}</${Page}>`;
}
