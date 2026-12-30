// Who can watch: the people, what each has been watching, their devices, the
// rules they're held to and what they may reach. Wren TV accounts are shared
// with through the account service; local accounts live on this server.
import { html, useState, useEffect, useMemo, useRef, useApi, useQuery, api, state, post, patch, put, del, act, toast, go, ago, when, hours, num, bytes, plural, cls } from '../lib.js';
import { Page, Panel, Grid, Stack, Btn, Badge, Avatar, Poster, Kpi, Kpis, Empty, Load, Note, Row, Segmented, Select, Search, Toggle, Field, Input, Secret, Chips, Table, Cell, Drawer, Dialog, Facts, Skeleton, Failed, useForm, SaveBar, ask } from '../kit.js';
import { Bars, Ranked, Split } from '../charts.js';
import { tabsOf } from '../nav.js';
import { AttemptDrawer, Outcome, howOf } from './activity.js';
import { account, usingAccount, saveServerToken } from '/js/api.js';

const me = () => state.user.id;
const isOwner = () => state.user.role === 'owner';
const nameOf = (u) => u.displayName || u.username || u.email || 'Unnamed';
const fileLibs = (libs) => (libs || []).filter((l) => l.source !== 'stream');
const libNames = (ids, libs) => ids.map((id) => libs.find((l) => l.id === id)?.name).filter(Boolean);
const TVCODES = 'Every device signed in to this server with a password or a TV code has to sign in again.';

// ---------- sharing with Wren TV accounts ----------

// Shares and invites live with the account service, so they can only be read
// while signed in with a Wren TV account. Local sign-ins see the server's own list.
function useSharing() {
  const on = usingAccount();
  const [s, set] = useState({ loading: on, shares: [], invites: [], profiles: [] });
  const load = async () => {
    if (!on) return;
    const sid = state.server.serverId;
    try {
      const [shares, invites] = await Promise.all([
        account.select('server_shares', `server_id=eq.${sid}&select=user_id,library_ids,created_at&order=created_at`),
        isOwner() ? account.select('share_invites', `server_id=eq.${sid}&select=id,email,library_ids,created_at&order=created_at`) : [],
      ]);
      const profiles = shares.length ? await account.select('profiles', `id=in.(${shares.map((x) => x.user_id).join(',')})&select=id,display_name,email`) : [];
      set({ loading: false, shares, invites, profiles });
    } catch (error) { set({ loading: false, error, shares: [], invites: [], profiles: [] }); }
  };
  useEffect(() => { load(); }, []);
  return { ...s, on, known: on && !s.loading && !s.error, reload: load };
}
const setShare = (userId, library_ids) => account.update('server_shares', `server_id=eq.${state.server.serverId}&user_id=eq.${userId}`, { library_ids });
const removeShare = (userId) => account.remove('server_shares', `server_id=eq.${state.server.serverId}&user_id=eq.${userId}`);

// The invite stands even when its email doesn't go out.
async function emailInvite(id, email) {
  try { await account.fn('invite-email', { inviteId: id }); toast(`Invite sent to ${email}.`); }
  catch (e) { toast(`Invite saved, but not emailed. ${e.message} They can still accept it at watch.wrentv.com.`, 'bad'); }
}

// Everyone with a way in: this server's users, plus shares not signed in yet.
function people(users, viewers, sharing) {
  const stats = Object.fromEntries((viewers || []).map((v) => [v.userId, v]));
  const share = Object.fromEntries(sharing.shares.map((s) => [s.user_id, s]));
  const list = users.map((u) => ({ id: u.id, user: u, stats: stats[u.id] || {}, share: share[u.externalId], name: nameOf(u), sub: u.email || u.username }));
  const have = new Set(users.map((u) => u.externalId).filter(Boolean));
  for (const s of sharing.shares) {
    if (have.has(s.user_id)) continue;
    const p = sharing.profiles.find((x) => x.id === s.user_id) || {};
    list.push({ id: s.user_id, stats: {}, share: s, name: p.display_name || p.email || 'Invited person', sub: p.email });
  }
  return list;
}

// No longer shared: a Wren TV account this server knows that has no way in now.
const unshared = (p, sharing) => sharing.known && p.user?.externalId && !p.share && !p.user.isAdmin && p.user.id !== me();

function Role({ p, sharing }) {
  if (p.user?.id === me() && isOwner()) return html`<${Badge}>Owner</${Badge}>`;
  if (p.user?.isAdmin) return html`<${Badge}>Admin</${Badge}>`;
  if (!p.user) return html`<${Badge} tone="info">Not signed in yet</${Badge}>`;
  if (unshared(p, sharing)) return html`<${Badge} tone="warn">No access now</${Badge}>`;
  return p.user.externalId ? '' : html`<${Badge}>Local account</${Badge}>`;
}

function limitsAtAGlance(p, libs) {
  if (p.user?.isAdmin) return 'No limits';
  const e = p.user?.effective; const ids = p.share ? p.share.library_ids : p.user?.externalId ? undefined : p.user?.libraryIds;
  return [p.stats.limits,
    e && !e.canStream && state.server.streaming && 'no streaming',
    e && (e.maxStreams ? plural(e.maxStreams, 'stream') : 'unlimited streams'),
    e && !e.canDownload && 'no downloads',
    ids === null ? 'all libraries' : ids && (ids.length ? plural(libNames(ids, libs).length, 'library', 'libraries') : 'no libraries')].filter(Boolean).join(' · ').replace(/^./, (c) => c.toUpperCase()) || 'Server defaults';
}

// ---------- adding people ----------

function LibraryChoice({ libs, value, onChange, canAll, error }) {
  const all = canAll && value == null;
  return html`<div class="stack" style="gap:12px">
    ${canAll && html`<${Field} row label="All libraries" hint="Including ones added later."><${Toggle} label="All libraries" value=${all} onChange=${(v) => onChange(v ? null : fileLibs(libs).map((l) => l.id))} /></${Field}>`}
    ${!all && (fileLibs(libs).length ? html`<${Chips} value=${value || []} onChange=${onChange} options=${fileLibs(libs).map((l) => [l.id, l.name])} />` : html`<p class="muted">No libraries of your own files yet.</p>`)}
    ${error && html`<small class="bad-text">${error}</small>`}
    <small>Streaming libraries are open to anyone who is allowed to stream.</small></div>`;
}

function Invite({ libs, onClose, onDone }) {
  const [email, setEmail] = useState(''); const [ids, setIds] = useState(null);
  const ok = /^\S+@\S+\.\S+$/.test(email.trim()) && (ids === null || ids.length > 0);
  const send = async () => {
    const to = email.trim().toLowerCase();
    const made = await act(async () => (await account.insert('share_invites', { server_id: state.server.serverId, email: to, library_ids: ids }))[0]);
    if (!made) return;
    await emailInvite(made.id, to);
    onDone(); onClose();
  };
  return html`<${Dialog} title="Invite by email" onClose=${onClose} footer=${html`<${Btn} kind="ghost" onClick=${onClose}>Cancel</${Btn}><${Btn} kind="primary" disabled=${!ok} onClick=${send}>Send invite</${Btn}>`}>
    <p class="muted">They sign in with their own Wren TV account, or make one. Access starts when they accept.</p>
    <${Field} label="Email"><${Input} type="email" value=${email} onInput=${setEmail} placeholder="friend@example.com" autofocus /></${Field}>
    <${LibraryChoice} libs=${libs} value=${ids} onChange=${setIds} canAll /></${Dialog}>`;
}

function AddLocal({ libs, onClose, onDone }) {
  const [v, set] = useState({ username: '', displayName: '', password: '', isAdmin: false, libraryIds: fileLibs(libs).map((l) => l.id) });
  const bind = (k) => ({ value: v[k], onInput: (x) => set((o) => ({ ...o, [k]: x })) });
  const save = async () => {
    if (await act(() => post('/api/users', { ...v, username: v.username.trim(), limits: { allowStreaming: true, allowDownloads: -1, maxStreams: -1, maxDownloads: -1 } }), 'Account added')) { onDone(); onClose(); }
  };
  return html`<${Drawer} title="Add local account" sub="For someone without a Wren TV account" onClose=${onClose}
    footer=${html`<${Btn} kind="ghost" onClick=${onClose}>Cancel</${Btn}><${Btn} kind="primary" disabled=${!v.username.trim() || v.password.length < 8} onClick=${save}>Add account</${Btn}>`}>
    <${Field} label="Username"><${Input} ...${bind('username')} autocomplete="off" autofocus /></${Field}>
    <${Field} label="Name" hint="Optional"><${Input} ...${bind('displayName')} /></${Field}>
    <${Field} label="Password" hint="At least 8 characters"><${Secret} ...${bind('password')} /></${Field}>
    <${Field} row label="Admin" hint="Manages the server and sees every library."><${Toggle} label="Admin" value=${v.isAdmin} onChange=${(x) => set({ ...v, isAdmin: x })} /></${Field}>
    ${!v.isAdmin && html`<section><h3>Libraries</h3><${LibraryChoice} libs=${libs} value=${v.libraryIds} onChange=${(x) => set({ ...v, libraryIds: x })} /></section>`}
    <p class="muted">In the app they choose to connect by address, enter this server's address and sign in with these.</p></${Drawer}>`;
}

// ---------- the list ----------

function People() {
  const users = useApi('/api/users', { every: 30000 }); const viewers = useApi('/api/admin/viewers', { every: 30000 });
  const libs = useApi('/api/libraries'); const sharing = useSharing();
  const [q, setQ] = useQuery('q'); const [adding, setAdding] = useState(null);
  const [gone, setGone] = useQuery('gone'); // '1' lists people without access too
  // Who has lost access is only known once the shares are in, so the list waits for them.
  const all = users.data && !sharing.loading ? people(users.data, viewers.data, sharing) : null;
  const without = (all || []).filter((p) => unshared(p, sharing)).length;
  const canInvite = sharing.on && isOwner(); const canAdd = state.server.localAccounts;
  const reload = () => { users.reload(); viewers.reload(); sharing.reload(); };
  const columns = [
    { key: 'name', label: 'Person', cell: (p) => html`<${Cell} lead=${html`<${Avatar} name=${p.name} size=${34} />`} title=${p.name} sub=${p.sub !== p.name && p.sub} />`, sort: (p) => p.name.toLowerCase() },
    { key: 'role', label: '', cell: (p) => html`<${Role} p=${p} sharing=${sharing} />`, hide: 'phone' },
    { key: 'active', label: 'Last active', cell: (p) => (p.user ? ago(p.stats.lastActive) : '–'), sort: (p) => p.stats.lastActive || 0 },
    { key: 'plays', label: 'Plays, 30 days', cell: (p) => (p.user ? html`${num(p.stats.plays30d)}${p.stats.hours30d > 0 && html`<small> ${hours(p.stats.hours30d * 3600)}</small>`}` : '–'), sort: (p) => p.stats.plays30d || 0, hide: 'phone', align: 'right' },
    { key: 'limits', label: 'Limits', cell: (p) => html`<small>${limitsAtAGlance(p, libs.data || [])}</small>`, hide: 'tablet' },
  ];
  return html`<div class="toolbar"><${Search} value=${q} onInput=${setQ} placeholder="Search people" />
      ${without > 0 && html`<span class="switch"><${Toggle} label="Show people without access" value=${gone === '1'} onChange=${(v) => setGone(v ? '1' : '')} />Show people without access (${num(without)})</span>`}
      <div class="push actions">${canAdd && html`<${Btn} icon="plus" kind=${canInvite ? '' : 'primary'} onClick=${() => { setAdding('local'); }}>Add local account</${Btn}>`}
      ${canInvite && html`<${Btn} icon="mail" kind="primary" onClick=${() => { setAdding('invite'); }}>Invite by email</${Btn}>`}</div></div>
    ${sharing.error && html`<${Note} tone="warn" action=${html`<${Btn} small onClick=${sharing.reload}>Try again</${Btn}>`}>Sharing couldn't be loaded from the account service, so invites and people who haven't signed in are missing. ${sharing.error.message}</${Note}>`}
    ${!sharing.on && state.server.authMode === 'supabase' && html`<${Note}>Sign in with your Wren TV account to invite people and change what's shared with them.</${Note}>`}
    <${Panel} flush><${Load} from=${{ ...users, data: all }} rows=${5}>${(list) => { const found = list.filter((p) => `${p.name} ${p.sub || ''}`.toLowerCase().includes(q.toLowerCase())); const shown = found.filter((p) => gone === '1' || !unshared(p, sharing)); const hidden = found.length - shown.length;
      return html`<${Table} columns=${columns} rows=${shown} onRow=${(p) => go('/viewers/' + encodeURIComponent(p.id))} empty=${html`<${Empty} icon="viewers" title=${hidden ? 'Nobody with access matches' : q ? 'Nobody matches' : 'Nobody here yet'}>${hidden > 0 && `${plural(hidden, 'person', 'people')} without access ${hidden === 1 ? 'does' : 'do'}.`}</${Empty}>`} />`; }}</${Load}></${Panel}>
    ${sharing.invites.length > 0 && html`<${Panel} title="Invites waiting" flush>${sharing.invites.map((i) => html`<${Row} key=${i.id} title=${i.email}
        sub=${`${i.library_ids == null ? 'All libraries' : libNames(i.library_ids, libs.data || []).join(', ') || 'No libraries'} · sent ${new Date(i.created_at).toLocaleDateString()}`}>
        <${Btn} small onClick=${() => emailInvite(i.id, i.email)}>Resend</${Btn}>
        <${Btn} small kind="ghost" onClick=${async () => { if (await ask({ title: 'Cancel this invite?', text: `${i.email} can no longer accept it.`, ok: 'Cancel invite', cancel: 'Keep it', danger: true }) && await act(() => account.remove('share_invites', `id=eq.${i.id}`), 'Invite cancelled')) sharing.reload(); }}>Cancel</${Btn}></${Row}>`)}</${Panel}>`}
    ${adding === 'invite' && html`<${Invite} libs=${libs.data || []} onClose=${() => setAdding(null)} onDone=${reload} />`}
    ${adding === 'local' && html`<${AddLocal} libs=${libs.data || []} onClose=${() => setAdding(null)} onDone=${reload} />`}`;
}

// ---------- devices ----------

const HEIGHTS = [[0, 'No limit'], [2160, '4K'], [1080, '1080p'], [720, '720p'], [480, '480p']];
const heightOptions = (v) => (HEIGHTS.some(([h]) => h === v) ? HEIGHTS : [...HEIGHTS, [v, v + 'p']]);
const toMbps = (k) => (k ? k / 1000 : '');
const CODEC = { h264: 'H.264', hevc: 'HEVC', av1: 'AV1', vp9: 'VP9', mpeg2video: 'MPEG-2' };
function failureWords(f) {
  const [kind, codec, size] = f.what.split(':');
  const what = `${CODEC[codec] || codec} ${size >= 2160 ? '4K' : size > 0 ? size + 'p' : ''}`.trim();
  return kind === 'video' ? `Can't play ${what}: it's converted` : kind === 'direct' ? `Can't play ${what} as it is` : `${what} broke once when played as it is`;
}
const deviceLimits = (d) => [d.overrides.maxHeight && `up to ${d.overrides.maxHeight}p`, d.overrides.maxKbps && `${toMbps(d.overrides.maxKbps)} Mbps`,
  d.overrides.forceTranscode && 'always converted', d.overrides.preferDirect && 'prefers original'].filter(Boolean).join(' · ');

function DeviceDrawer({ d, onClose, onChange, owner }) {
  const [v, set] = useState({ ...d.overrides, mbps: toMbps(d.overrides.maxKbps) });
  const [failures, setFailures] = useState(d.failures);
  const overrides = { maxHeight: v.maxHeight || 0, maxKbps: v.mbps > 0 ? Math.round(v.mbps * 1000) : 0, forceTranscode: !!v.forceTranscode, preferDirect: !!v.preferDirect };
  const save = async () => { if (await act(() => patch(`/api/admin/playback/devices/${encodeURIComponent(d.id)}`, { overrides }), 'Device saved')) { onChange(); onClose(); } };
  const clear = async () => { if (await act(() => patch(`/api/admin/playback/devices/${encodeURIComponent(d.id)}`, { clearFailures: true }), 'Forgotten. It will be tried again.')) { setFailures([]); onChange(); } };
  const forgetIt = async () => {
    if (!(await ask({ title: `Forget ${d.name}?`, text: 'Its settings and what it could not play are dropped, and anything playing on it stops. It stays signed in: to end its sign-in, sign the person out everywhere.', ok: 'Forget device', danger: true }))) return;
    if (await act(() => del(`/api/admin/viewers/${encodeURIComponent(d.userId)}/devices/${encodeURIComponent(d.id)}`), 'Device forgotten')) { onChange(); onClose(); }
  };
  return html`<${Drawer} title=${d.name || 'Unnamed device'} sub=${d.userName} onClose=${onClose}
    footer=${html`<${Btn} kind="ghost" icon="trash" onClick=${forgetIt}>Forget device</${Btn}><span class="grow"></span><${Btn} kind="primary" onClick=${save}>Save</${Btn}>`}>
    <${Facts} items=${[['App', [d.client, d.version].filter(Boolean).join(' ')], ['Last used', ago(d.lastSeen)], ['First seen', when(d.firstSeen)], ['Address', d.ip],
      ['Person', owner && html`<a href=${'/viewers/' + d.userId}><b>${d.userName}</b></a>`]]} />
    <section><h3>Only for this device</h3>
      <${Field} row label="Highest quality"><${Select} value=${v.maxHeight || 0} onChange=${(x) => set({ ...v, maxHeight: x })} options=${heightOptions(v.maxHeight || 0)} /></${Field}>
      <${Field} row label="Highest bitrate" hint="At home and away. Blank for no limit."><${Input} type="number" min="0" step="any" suffix="Mbps" value=${v.mbps} onInput=${(x) => set({ ...v, mbps: x })} /></${Field}>
      <${Field} row label="Always convert" hint="For a player that stumbles on original files."><${Toggle} label="Always convert" value=${!!v.forceTranscode} onChange=${(x) => set({ ...v, forceTranscode: x, preferDirect: x ? false : v.preferDirect })} /></${Field}>
      <${Field} row label="Prefer the original file" hint="Send it unchanged when the player might manage."><${Toggle} label="Prefer the original file" value=${!!v.preferDirect} onChange=${(x) => set({ ...v, preferDirect: x, forceTranscode: x ? false : v.forceTranscode })} /></${Field}></section>
    ${failures.length > 0 && html`<section><h3>What it couldn't play</h3>${failures.map((f) => html`<${Row} key=${f.what} state="degraded" title=${failureWords(f)} sub=${`Remembered until ${when(f.expiresAt)}`} />`)}
      <p class="small-gap"><${Btn} small onClick=${clear}>Try these again</${Btn}></p></section>`}</${Drawer}>`;
}

function DeviceTable({ list, who, reload, empty }) {
  const [open, setOpen] = useQuery('device');
  const columns = [
    { key: 'name', label: 'Device', cell: (d) => html`<${Cell} title=${d.name || 'Unnamed device'} sub=${[d.client !== d.name && d.client, d.version].filter(Boolean).join(' ')} />`, sort: (d) => d.name },
    who && { key: 'user', label: 'Person', cell: (d) => d.userName, sort: (d) => d.userName },
    { key: 'seen', label: 'Last used', cell: (d) => ago(d.lastSeen), sort: (d) => d.lastSeen },
    { key: 'notes', label: 'Settings', cell: (d) => html`<small>${deviceLimits(d) || 'Automatic'}</small>${d.failures.length > 0 && html` <${Badge} tone="warn">Can't play some files</${Badge}>`}`, hide: 'phone' },
  ].filter(Boolean);
  const d = list.find((x) => x.id === open);
  return html`<${Table} columns=${columns} rows=${list} onRow=${(x) => setOpen(x.id)} empty=${empty} />
    ${d && html`<${DeviceDrawer} key=${d.id} d=${d} owner=${who} onClose=${() => setOpen('')} onChange=${reload} />`}`;
}

const noDevices = html`<${Empty} icon="device" title="No devices yet">A phone, TV or browser appears here the first time it plays something.</${Empty}>`;

function AllDevices() {
  const from = useApi('/api/admin/playback', { every: 30000 });
  return html`<${Panel} flush><${Load} from=${from} rows=${6}>${(d) => html`<${DeviceTable} who list=${d.devices || []} reload=${from.reload} empty=${noDevices} />`}</${Load}></${Panel}>`;
}

// ---------- server-wide limits ----------

function DefaultsForm({ saved, from }) {
  const form = useForm(saved, async (changed, all) => from.set(await patch('/api/admin/settings', { userDefaults: { maxStreams: Number(all.maxStreams) || 0, maxDownloads: Number(all.maxDownloads) || 0, deviceDownloads: !!all.deviceDownloads } })));
  return html`<${Panel} title="For everyone" sub="Used unless a person has their own">
      <${Field} row label="Streams at once" hint="Per person. 0 is no limit."><${Input} type="number" min="0" ...${form.bind('maxStreams')} /></${Field}>
      <${Field} row label="Downloads to devices" hint="Let people save titles to watch offline."><${Toggle} label="Downloads to devices" ...${form.pick('deviceDownloads')} /></${Field}>
      <${Field} row label="Downloads at once" hint="Per person. 0 is no limit."><${Input} type="number" min="0" ...${form.bind('maxDownloads')} /></${Field}></${Panel}>
    <${SaveBar} form=${form} />`;
}
function Defaults() {
  const from = useApi('/api/admin/settings');
  return html`<${Load} from=${from} rows=${3}>${(d) => html`<${DefaultsForm} saved=${d.userDefaults} from=${from} />`}</${Load}>`;
}

// ---------- one person: rules ----------

const DAYS = [['mon', 'Monday'], ['tue', 'Tuesday'], ['wed', 'Wednesday'], ['thu', 'Thursday'], ['fri', 'Friday'], ['sat', 'Saturday'], ['sun', 'Sunday']];
const HOURS = Array.from({ length: 24 }, (_, i) => i);
const mins = (s) => { const [h, m] = s.split(':').map(Number); return h * 60 + m; };
const hhmm = (m) => `${String(Math.floor(m / 60)).padStart(2, '0')}:${String(m % 60).padStart(2, '0')}`;

// The week as one flag per minute, so half hours set elsewhere survive editing.
// A range ending before it starts runs on into the next day.
function toWeek(map) {
  const week = DAYS.map(() => new Uint8Array(1440));
  DAYS.forEach(([d], i) => {
    for (const r of map?.[d] || []) {
      const from = mins(r.from), to = mins(r.to);
      week[i].fill(1, from, to > from ? to : 1440);
      if (to <= from) week[(i + 1) % 7].fill(1, 0, to);
    }
  });
  return week;
}
function fromWeek(week) {
  const out = {};
  week.forEach((day, i) => {
    const ranges = [];
    for (let m = 0; m < 1440; m++) {
      if (!day[m]) continue;
      const from = m;
      while (m < 1440 && day[m]) m++;
      ranges.push({ from: hhmm(from), to: m === 1440 ? '24:00' : hhmm(m) });
    }
    if (ranges.length) out[DAYS[i][0]] = ranges;
  });
  return out;
}
const allWeek = (from = 0, to = 24) => Object.fromEntries(DAYS.map(([d]) => [d, [{ from: hhmm(from * 60), to: to === 24 ? '24:00' : hhmm(to * 60) }]]));

// A week of hour squares: click or drag to allow and block; arrows and space by keyboard.
function WeekGrid({ value, onChange }) {
  const week = useMemo(() => toWeek(value), [value]);
  const paint = useRef(null); const latest = useRef(week); latest.current = week;
  const [at, setAt] = useState([0, 8]); const box = useRef(null);
  const filled = (d, h) => latest.current[d].subarray(h * 60, h * 60 + 60).reduce((a, b) => a + b, 0);
  const set = (cells, on) => {
    const next = latest.current.map((x) => x.slice());
    for (const [d, h] of cells) next[d].fill(on ? 1 : 0, h * 60, h * 60 + 60);
    latest.current = next;
    onChange(fromWeek(next));
  };
  const flip = (cells) => set(cells, !cells.every(([d, h]) => filled(d, h) === 60));
  useEffect(() => { const up = () => { paint.current = null; }; window.addEventListener('pointerup', up); window.addEventListener('pointercancel', up); return () => { window.removeEventListener('pointerup', up); window.removeEventListener('pointercancel', up); }; }, []);
  const cellAt = (e) => { const c = document.elementFromPoint(e.clientX, e.clientY)?.closest('[data-h]'); return c && box.current.contains(c) ? [Number(c.dataset.d), Number(c.dataset.h)] : null; };
  const key = (e) => {
    const step = { ArrowLeft: [0, -1], ArrowRight: [0, 1], ArrowUp: [-1, 0], ArrowDown: [1, 0] }[e.key];
    if (!step) return;
    e.preventDefault();
    const next = [Math.max(0, Math.min(6, at[0] + step[0])), Math.max(0, Math.min(23, at[1] + step[1]))];
    setAt(next); box.current.querySelector(`[data-d="${next[0]}"][data-h="${next[1]}"]`)?.focus();
  };
  return html`<div class="week" ref=${box} role="group" aria-label="Allowed hours" onKeyDown=${key}
      onPointerDown=${(e) => { const c = cellAt(e); if (!c || e.button) return; e.preventDefault(); paint.current = filled(...c) < 60; set([c], paint.current); }}
      onPointerMove=${(e) => { if (paint.current == null) return; const c = cellAt(e); if (c && (filled(...c) === 60) !== paint.current) set([c], paint.current); }}>
    <span></span>${HOURS.map((h) => html`<button type="button" tabindex="-1" class="hr" title=${`${h}:00 on every day`} aria-label=${`Switch ${h}:00 on every day`} onClick=${() => flip(DAYS.map((_, d) => [d, h]))}>${h % 3 === 0 ? h : ''}</button>`)}
    ${DAYS.map(([, name], d) => html`<button type="button" class="d" title=${`All of ${name}`} aria-label=${`Switch all of ${name}`} onClick=${() => flip(HOURS.map((h) => [d, h]))}>${name.slice(0, 3)}</button>${HOURS.map((h) => { const n = filled(d, h); const late = n > 0 && n < 60 && !latest.current[d][h * 60]; return html`<button type="button" data-d=${d} data-h=${h} tabindex=${at[0] === d && at[1] === h ? 0 : -1} class=${cls('cell-h', n === 60 ? 'on' : n > 0 && 'part', late && 'late')}
      aria-pressed=${n === 60} aria-label=${`${name} ${h}:00 to ${h + 1}:00`} title=${`${name} ${hhmm(h * 60)} to ${hhmm((h + 1) * 60)}: ${n === 60 ? 'allowed' : n ? 'partly allowed' : 'blocked'}`}
      onClick=${(e) => { setAt([d, h]); if (e.detail === 0) flip([[d, h]]); }}></button>`; })}`)}</div>`;
}

const RATINGS = [['', 'No limit'], ['G', 'G, everyone'], ['6', '6 and up'], ['PG', 'PG, 8 and up'], ['12', '12 and up'], ['PG-13', 'PG-13, 13 and up'], ['15', '15 and up'], ['16', '16 and up'], ['R', 'R, 17 and up']];
const zones = () => { try { return Intl.supportedValuesOf('timeZone'); } catch { return []; } };

function RulesForm({ from, id }) {
  const saved = useMemo(() => {
    const r = from.data.rules;
    return { maxRating: r.maxRating || '', unrated: r.unrated || 'block', hoursOn: Object.keys(r.allowedHours || {}).length > 0, allowedHours: r.allowedHours || {}, timezone: r.timezone || '',
      maxHeight: r.maxHeight || 0, mbps: toMbps(r.maxKbps), convert: r.allowTranscode !== false, localOnly: !!r.localOnly };
  }, [from.data]);
  const form = useForm(saved, async (changed, v) => {
    if (v.hoursOn && !Object.keys(v.allowedHours).length) throw new Error('Choose at least one hour, or turn the hours limit off.');
    from.set(await put(`/api/admin/viewers/${encodeURIComponent(id)}/rules`, {
      maxRating: v.maxRating, unrated: v.maxRating ? v.unrated : '', allowedHours: v.hoursOn ? v.allowedHours : undefined, timezone: v.hoursOn ? v.timezone : '',
      maxHeight: v.maxHeight, maxKbps: v.mbps > 0 ? Math.round(v.mbps * 1000) : 0, allowTranscode: v.convert ? undefined : false, localOnly: v.localOnly }));
  });
  const v = form.value;
  const ratings = RATINGS.some(([k]) => k === v.maxRating) ? RATINGS : [...RATINGS, [v.maxRating, v.maxRating]];
  const here = Intl.DateTimeFormat().resolvedOptions().timeZone;
  const hoursOn = (on) => { form.set('hoursOn', on); if (on && !Object.keys(v.allowedHours).length) { form.set('allowedHours', allWeek()); if (!v.timezone) form.set('timezone', here); } };
  return html`<${Panel} title="What they can watch">
      <${Field} row label="Highest rating" hint="Titles rated above this are hidden from them."><${Select} value=${v.maxRating} onChange=${(x) => form.set('maxRating', x)} options=${ratings} /></${Field}>
      ${v.maxRating && html`<${Field} row label="Titles with no rating"><${Segmented} label="Titles with no rating" value=${v.unrated} onChange=${(x) => form.set('unrated', x)} options=${[['block', 'Hide'], ['allow', 'Show']]} /></${Field}>`}
      <${Note}>Ratings don't cover Live TV: every channel stays available, whatever it is showing.</${Note}></${Panel}>
    <${Panel} title="When and where">
      <${Field} row label="Only on the home network"><${Toggle} label="Only on the home network" ...${form.pick('localOnly')} /></${Field}>
      <${Field} row label="Only at certain hours"><${Toggle} label="Only at certain hours" value=${v.hoursOn} onChange=${hoursOn} /></${Field}>
      ${v.hoursOn && html`<div class="stack" style="gap:12px">
        <p class="muted">Filled squares are allowed. Click or drag to change them. Click a day or an hour to switch the whole line.</p>
        <${WeekGrid} value=${v.allowedHours} onChange=${(x) => form.set('allowedHours', x)} />
        <div class="toolbar"><${Btn} small onClick=${() => { form.set('allowedHours', allWeek()); }}>All day</${Btn}><${Btn} small onClick=${() => { form.set('allowedHours', allWeek(7, 21)); }}>7 to 21</${Btn}><${Btn} small onClick=${() => { form.set('allowedHours', allWeek(16, 20)); }}>16 to 20</${Btn}><${Btn} small onClick=${() => { form.set('allowedHours', {}); }}>Clear</${Btn}></div>
        <${Field} row label="Time zone"><${Select} value=${v.timezone} onChange=${(x) => form.set('timezone', x)} options=${[['', 'The server\'s time'], ...[...new Set([v.timezone, here, ...zones()])].filter(Boolean)]} /></${Field}></div>`}
      <small>Checked when something starts playing, Live TV included. It doesn't stop something already playing, or cover downloads.</small></${Panel}>
    <${Panel} title="Quality">
      <${Field} row label="Highest quality"><${Select} value=${v.maxHeight} onChange=${(x) => form.set('maxHeight', x)} options=${heightOptions(v.maxHeight)} /></${Field}>
      <${Field} row label="Highest bitrate away from home" hint="Blank for no limit."><${Input} type="number" min="0" step="any" suffix="Mbps" ...${form.bind('mbps')} /></${Field}>
      <${Field} row label="Allow converting" hint="When off, a title their device can't play as it is won't play."><${Toggle} label="Allow converting" ...${form.pick('convert')} /></${Field}>
      <small>These don't apply to Live TV.</small></${Panel}>
    <${SaveBar} form=${form} />`;
}

function Rules({ id }) {
  const from = useApi(`/api/admin/viewers/${encodeURIComponent(id)}/rules`);
  return html`<${Load} from=${from} rows=${3} h=${120}>${(d) => (d.exempt ? html`<${Panel}><${Empty} icon="lock" title="Rules don't apply to owners and admins">So nobody can lock themselves out of their own server.</${Empty}></${Panel}>` : html`<${RulesForm} from=${from} id=${id} />`)}</${Load}>`;
}

// ---------- one person: access ----------

function AccessForm({ p, libs, sharing, reload }) {
  const u = p.user; const local = u && !u.externalId; const self = u?.id === me();
  const shared = !!p.share && isOwner();
  const saved = useMemo(() => ({ displayName: u?.displayName || '', password: '', isAdmin: !!u?.isAdmin,
    libraryIds: p.share ? p.share.library_ids : u?.libraryIds || [],
    allowStreaming: u?.allowStreaming !== false, allowDownloads: u?.allowDownloads ?? -1,
    maxStreams: u?.maxStreams >= 0 ? u.maxStreams : '', maxDownloads: u?.maxDownloads >= 0 ? u.maxDownloads : '' }), [u, p.share]);
  const defaults = useApi('/api/admin/settings').data?.userDefaults || {};
  const form = useForm(saved, async (changed, v) => {
    const n = (x) => (x === '' || x == null ? -1 : Math.max(0, Math.floor(x)));
    if (shared && 'libraryIds' in changed) {
      if (v.libraryIds && !v.libraryIds.length) throw new Error('Pick at least one library.');
      await setShare(p.share.user_id, v.libraryIds);
    }
    if (!u) return reload();
    const body = {};
    if (local) Object.assign(body, { displayName: v.displayName, libraryIds: v.libraryIds }, !self && { isAdmin: v.isAdmin }, v.password && { password: v.password });
    if (['allowStreaming', 'allowDownloads', 'maxStreams', 'maxDownloads'].some((k) => k in changed)) body.limits = { allowStreaming: v.allowStreaming, allowDownloads: v.allowDownloads, maxStreams: n(v.maxStreams), maxDownloads: n(v.maxDownloads) };
    if (Object.keys(body).length) {
      const r = await patch('/api/users/' + encodeURIComponent(u.id), body);
      // Changing your own password signs you out everywhere else.
      if (r?.token) saveServerToken(r.token);
    }
    await reload();
  });
  const v = form.value;
  const dflt = (x) => `Server default (${x || 'no limit'})`;
  const admin = local ? v.isAdmin : u?.isAdmin;
  return html`
    <${Panel} title="Libraries">${admin ? html`<p class="muted">Admins see every library.</p>`
      : local || shared ? html`<${LibraryChoice} libs=${libs} value=${v.libraryIds} onChange=${(x) => form.set('libraryIds', x)} canAll=${shared} />`
      : p.share ? html`<p>${p.share.library_ids == null ? 'All libraries' : libNames(p.share.library_ids, libs).join(', ') || 'None'}</p><p class="muted">Only the owner can change this.</p>`
      : html`<p class="muted">${sharing.on ? 'Nothing is shared with this account.' : 'Sign in with your Wren TV account to see and change this.'}</p>`}</${Panel}>
    ${u ? html`<${Panel} title="Permissions and limits">
        <${Field} row label="Streaming" hint="Play titles streamed through your sources."><${Toggle} label="Streaming" ...${form.pick('allowStreaming')} /></${Field}>
        <${Field} row label="Downloads to devices"><${Select} value=${v.allowDownloads} onChange=${(x) => form.set('allowDownloads', x)} options=${[[-1, `Server default (${defaults.deviceDownloads ? 'allowed' : 'off'})`], [1, 'Allowed'], [0, 'Not allowed']]} /></${Field}>
        <${Field} row label="Streams at once" hint="Blank uses the server default. 0 is no limit."><${Input} type="number" min="0" placeholder=${dflt(defaults.maxStreams)} ...${form.bind('maxStreams')} /></${Field}>
        <${Field} row label="Downloads at once"><${Input} type="number" min="0" placeholder=${dflt(defaults.maxDownloads)} ...${form.bind('maxDownloads')} /></${Field}></${Panel}>`
      : html`<${Note}>Streaming and download limits can be set once they have signed in.</${Note}>`}
    ${local && html`<${Panel} title="Account">
        <${Field} row label="Name"><${Input} ...${form.bind('displayName')} /></${Field}>
        <${Field} row label="New password" hint="At least 8 characters. Signs them out everywhere."><${Secret} ...${form.bind('password')} /></${Field}>
        ${!self && html`<${Field} row label="Admin" hint="Manages the server and sees every library."><${Toggle} label="Admin" ...${form.pick('isAdmin')} /></${Field}>`}</${Panel}>`}
    <${SaveBar} form=${form} />`;
}

function Access({ p, libs, sharing, reload }) {
  const u = p.user;
  const signOut = async () => {
    const tv = !!u.externalId;
    if (!(await ask({ title: tv ? `Sign out ${p.name}'s TVs?` : `Sign ${p.name} out everywhere?`, text: tv ? 'TVs they linked with a code, and other sign-ins this server issued, have to sign in again.' : TVCODES, ok: 'Sign out', danger: true }))) return;
    const r = await act(() => post(`/api/users/${encodeURIComponent(u.id)}/signout`), 'Signed out');
    if (r?.token) saveServerToken(r.token);
  };
  const remove = async () => {
    if (!(await ask({ title: `Remove access for ${p.name}?`, text: `${p.sub || 'This person'} will no longer see this server.`, ok: 'Remove access', danger: true }))) return;
    if (await act(() => removeShare(p.share.user_id), 'Access removed')) go('/viewers');
  };
  const erase = async () => {
    if (!(await ask({ title: `Delete ${p.name}'s account?`, text: 'They are signed out and lose access to this server. Their watch history goes with it. This can\'t be undone.', ok: 'Delete account', danger: true }))) return;
    if (await act(() => del('/api/users/' + encodeURIComponent(u.id)), 'Account deleted')) go('/viewers');
  };
  return html`<${AccessForm} key=${p.id} p=${p} libs=${libs} sharing=${sharing} reload=${reload} />
    ${(u || (p.share && isOwner())) && html`<${Panel} flush>
      ${u && html`<${Row} title=${u.externalId ? 'Sign out TVs' : 'Sign out everywhere'} sub=${u.externalId ? 'Devices linked to this server with a code.' : 'Every device signed in with their password or a TV code.'}><${Btn} small onClick=${signOut}>Sign out</${Btn}></${Row}>`}
      ${p.share && isOwner() && html`<${Row} title="Stop sharing with them" sub="Their Wren TV account stays; this server leaves it."><${Btn} small kind="danger" onClick=${remove}>Remove access</${Btn}></${Row}>`}
      ${u && !u.externalId && u.id !== me() && html`<${Row} title="Delete this account"><${Btn} small kind="danger" onClick=${erase}>Delete account</${Btn}></${Row}>`}</${Panel}>`}`;
}

// ---------- one person: usage and history ----------

const day = (s) => new Date(s + 'T12:00').toLocaleDateString([], { day: 'numeric', month: 'short' });

function Usage({ id }) {
  const [unit, setUnit] = useState('plays');
  const detail = useApi(`/api/admin/viewers/${encodeURIComponent(id)}`);
  const usage = useApi(`/api/admin/viewers/${encodeURIComponent(id)}/usage?days=30`);
  return html`<${Load} from=${detail} rows=${3} h=${120}>${(v) => { const m = v.methods || {};
    const used = (rows, address) => html`<${Table} keyOf=${(r) => r.name} rows=${rows || []} empty=${html`<p class="muted pad">Nothing yet.</p>`} columns=${[
      { key: 'name', label: address ? 'Address' : 'Player', cell: (r) => html`<${Cell} title=${r.name} sub=${address && r.detail} />` },
      { key: 'plays', label: 'Plays', cell: (r) => num(r.plays), align: 'right' },
      { key: 'hours', label: 'Watched', cell: (r) => hours(r.hours * 3600), align: 'right', hide: 'phone' },
      { key: 'seen', label: 'Last used', cell: (r) => ago(r.lastSeen) }]} />`;
    return html`<${Kpis}>${(v.totals || []).map((t) => html`<${Kpi} label=${t.label} value=${plural(t.plays, 'play')} note=${hours(t.hours * 3600)} />`)}</${Kpis}>
      <${Panel} title="Last 30 days" actions=${html`<${Segmented} label="Measure" value=${unit} onChange=${setUnit} options=${[['plays', 'Plays'], ['hours', 'Hours']]} />`}><${Load} from=${usage} rows=${1} h=${160}>${(x) => { const failed = x.byDay.reduce((a, d) => a + d.failed, 0);
        return html`<${Bars} label=${unit + ' per day'} series=${[{ name: unit === 'plays' ? 'Plays' : 'Hours' }]} format=${(n) => num(Math.round(n * 10) / 10)} data=${x.byDay.map((d) => ({ label: day(d.date), values: [unit === 'plays' ? d.plays : d.hours] }))} />
          ${failed > 0 && html`<p class="muted small-gap">${plural(failed, 'play')} failed. <a href=${`/activity/history?user=${encodeURIComponent(id)}&outcome=failed`}><b>See why</b></a></p>`}`; }}</${Load}></${Panel}>
      <${Grid}><${Panel} title="Most watched">${v.topTitles?.length ? html`<${Ranked} items=${v.topTitles.map((t) => ({ label: t.title, value: t.hours, note: plural(t.plays, 'play'), id: t.itemId, lead: html`<${Poster} path=${t.posterPath} title=${t.title} w=${28} />` }))} format=${(h) => hours(h * 3600)} onPick=${(t) => t.id && go('/libraries/title/' + t.id)} />` : html`<p class="muted">Nothing yet.</p>`}</${Panel}>
        <${Panel} title="How it was sent">${m.direct + m.remux + m.transcode > 0 ? html`<${Split} format=${num} parts=${[{ label: 'Original', value: m.direct }, { label: 'Repackaged', value: m.remux }, { label: 'Converted', value: m.transcode }]} />` : html`<p class="muted">Nothing yet.</p>`}</${Panel}></${Grid}>
      <${Panel} title="Players" flush>${used(v.players)}</${Panel}><${Panel} title="Addresses" flush>${used(v.addresses, true)}</${Panel}>`; }}</${Load}>`;
}

function PersonHistory({ id }) {
  const [play, setPlay] = useQuery('play');
  const usage = useApi(`/api/admin/viewers/${encodeURIComponent(id)}/usage?days=30`, { every: 30000 });
  const detail = useApi(`/api/admin/viewers/${encodeURIComponent(id)}`);
  const all = `/activity/history?user=${encodeURIComponent(id)}`;
  return html`<${Panel} title="Latest plays" flush actions=${html`<${Btn} small href=${all}>All their plays</${Btn}>`}><${Load} from=${usage} rows=${5}>${(x) => html`<${Table} rows=${x.attempts || []} onRow=${(a) => setPlay(a.id)}
      empty=${html`<${Empty} icon="activity" title="No plays recorded yet" />`} columns=${[
        { key: 'title', label: 'Title', cell: (a) => html`<${Cell} title=${a.title} sub=${a.error || a.client} />` },
        { key: 'outcome', label: 'Result', cell: (a) => html`<${Outcome} a=${a} />` },
        { key: 'when', label: 'When', cell: (a) => when(a.startedAt) }]} />`}</${Load}></${Panel}>
    <${Panel} title="Watched" flush actions=${html`<${Btn} small href=${all + '&list=watched'}>Full watch history</${Btn}>`}><${Load} from=${detail} rows=${5}>${(v) => html`<${Table} rows=${v.recent || []} onRow=${(h) => h.itemId && go('/libraries/title/' + h.itemId)}
      empty=${html`<${Empty} icon="playback" title="Nothing watched yet" />`} columns=${[
        { key: 'title', label: 'Title', cell: (h) => html`<${Cell} lead=${html`<${Poster} path=${h.posterPath} title=${h.title} w=${32} />`} title=${h.showTitle ? `${h.showTitle}: ${h.title}` : h.title} sub=${h.client} />` },
        { key: 'watched', label: 'Watched', cell: (h) => (h.playedSeconds >= 60 ? hours(h.playedSeconds) : 'Under a minute') },
        { key: 'method', label: 'Sent as', cell: (h) => howOf(h)[1], hide: 'tablet' },
        { key: 'when', label: 'When', cell: (h) => ago(h.startedAt), hide: 'phone' }]} />`}</${Load}></${Panel}>
    ${play && html`<${AttemptDrawer} key=${play} id=${play} onClose=${() => setPlay('')} />`}`;
}

function PersonDevices({ id }) {
  const from = useApi(`/api/admin/viewers/${encodeURIComponent(id)}/devices`, { every: 30000 });
  return html`<${Panel} flush><${Load} from=${from} rows=${4}>${(list) => html`<${DeviceTable} list=${list || []} reload=${from.reload} empty=${noDevices} />`}</${Load}></${Panel}>`;
}

const VIEWS = [['usage', 'Usage'], ['history', 'History'], ['devices', 'Devices'], ['rules', 'Rules'], ['access', 'Access']];

function Person({ id }) {
  const users = useApi('/api/users'); const libs = useApi('/api/libraries'); const sharing = useSharing();
  const [view, setView] = useQuery('view', 'usage');
  const back = html`<${Btn} small kind="ghost" icon="left" href="/viewers">All viewers</${Btn}>`;
  const p = users.data && people(users.data, [], sharing).find((x) => x.id === id);
  if (!p) return html`<${Page} title="Viewer" actions=${back}>${users.error && !users.data ? html`<${Failed} error=${users.error} retry=${users.reload} />` : !users.data || sharing.loading ? html`<${Skeleton} rows=${3} h=${90} />`
    : html`<${Panel}><${Empty} icon="viewers" title="Nobody at this address" action=${html`<${Btn} href="/viewers">All viewers</${Btn}>`}>They may have been removed.</${Empty}></${Panel}>`}</${Page}>`;
  // Someone who hasn't signed in has nothing to show but their access.
  const views = p.user ? VIEWS : VIEWS.slice(-1);
  const at = views.some(([k]) => k === view) ? view : views[0][0];
  return html`<${Page} title=${p.name} sub=${p.sub !== p.name ? p.sub : null} actions=${back} stale=${users.stale}>
    <div class="toolbar"><${Avatar} name=${p.name} size=${44} /><${Role} p=${p} sharing=${sharing} />${p.user?.createdAt > 0 && html`<small>Joined ${new Date(p.user.createdAt * 1000).toLocaleDateString()}</small>`}<span class="push"></span>
      ${views.length > 1 && html`<${Segmented} label="Section" value=${at} onChange=${setView} options=${views} />`}</div>
    ${at === 'usage' ? html`<${Usage} id=${id} />` : at === 'history' ? html`<${PersonHistory} id=${id} />` : at === 'devices' ? html`<${PersonDevices} id=${id} />` : at === 'rules' ? html`<${Rules} id=${id} />`
      : sharing.loading ? html`<${Skeleton} rows=${3} h=${90} />` : html`<${Access} p=${p} libs=${libs.data || []} sharing=${sharing} reload=${async () => { await Promise.all([users.reload(), sharing.reload()]); }} />`}</${Page}>`;
}

export default function Viewers({ tab, rest }) {
  if (rest[0] && !tab) return html`<${Person} key=${rest[0]} id=${rest[0]} />`;
  return html`<${Page} title="Viewers" wide=${tab !== 'defaults'} tabs=${tabsOf('/viewers')}>
    ${tab === 'devices' ? html`<${AllDevices} />` : tab === 'defaults' ? html`<${Defaults} />` : html`<${People} />`}</${Page}>`;
}
