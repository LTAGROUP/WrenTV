// The server's own settings: its name and keys, how it's reached, how much it
// keeps, and what it's running. Settings for one area live on that area's page,
// and are linked from here.
import { html, useEffect, useMemo, useApi, patch, post, del, act, go, state, when } from '../lib.js';
import { Page, Panel, Btn, Field, Input, Secret, Select, Toggle, Load, Row, Status, Note, Facts, Icon, SaveBar, useForm, ask } from '../kit.js';
import { tabsOf } from '../nav.js';

// ---------- the settings form, also used by Playback ----------

// Settings where 0 means "the server's default", shown as an empty box.
const NUMBERS = new Set(['storage.nzbMaxGB', 'storage.imageMaxGB', 'storage.thumbMaxGB', 'storage.minFreeGB', 'storage.historyDays', 'storage.memoryMB',
  'transcode.maxTranscodes', 'transcode.aheadSec', 'transcode.keepBehindSec', 'playback.maxSwitches', 'remoteAccess.publicPort']);
const get = (o, key) => key.split('.').reduce((x, k) => x?.[k], o);
// "a.b": 1 becomes {a: {b: 1}}, the shape the server takes.
function nest(changed) {
  const out = {};
  for (const [key, v] of Object.entries(changed)) {
    const path = key.split('.'); const last = path.pop();
    path.reduce((o, k) => (o[k] ||= {}), out)[last] = NUMBERS.has(key) ? Number(v) || 0 : v;
  }
  return out;
}
// Fields are named as the server names them in a refusal, so its message lands
// on the right one. Keys and passwords are never sent back, so start empty.
function useSettingsForm(from, keys) {
  const saved = useMemo(() => Object.fromEntries(keys.map((k) => {
    const v = get(from.data, k);
    return [k, v === undefined || (v === 0 && NUMBERS.has(k)) ? '' : v];
  })), [from.data]);
  return useForm(saved, async (changed) => {
    const r = await patch('/api/admin/settings', nest(changed));
    from.set(r);
    if (r.serverName) state.server.name = r.serverName;
    return r;
  });
}
// SettingsForm loads the settings and gives its child a form over `keys`.
export function SettingsForm({ keys, children }) {
  const from = useApi('/api/admin/settings');
  return html`<${Load} from=${from} rows=${3} h=${130}>${() => html`<${Fields} from=${from} keys=${keys} draw=${children} />`}</${Load}>`;
}
function Fields({ from, keys, draw }) {
  const form = useSettingsForm(from, keys);
  const child = Array.isArray(draw) ? draw[0] : draw;
  return html`${from.data.restartRequired && html`<${Note} tone="warn" action=${html`<${Btn} small href="/settings/about">Restart</${Btn}>`}>Restart the server to finish applying your changes.</${Note}>`}
    ${child(form, from.data, from)}<${SaveBar} form=${form} />`;
}
// One labelled setting: a box, with the server's complaint under it.
export const Setting = ({ form, name, label, hint, suffix, placeholder }) => html`<${Field} row label=${label} hint=${hint} error=${form.errors[name]}>
  <${Input} ...${form.bind(name)} type=${NUMBERS.has(name) ? 'number' : 'text'} min=${NUMBERS.has(name) ? 0 : null} step=${name.endsWith('GB') ? 'any' : null} suffix=${suffix} placeholder=${placeholder} autocomplete="off" /></${Field}>`;
export const Key = ({ form, name, saved, label, hint }) => html`<${Field} row label=${label} hint=${hint} error=${form.errors[name]}><${Secret} saved=${saved} ...${form.bind(name)} /></${Field}>`;
export const Switch = ({ form, name, label, hint }) => html`<${Field} row label=${label} hint=${hint} error=${form.errors[name]}><${Toggle} ...${form.pick(name)} label=${label} /></${Field}>`;
export const Out = ({ href, children }) => html`<a href=${href} target="_blank" rel="noopener"><b>${children}</b></a>`;

// ---------- general ----------

const LANGUAGES = [['en-US', 'English (US)'], ['en-GB', 'English (UK)'], ['es-ES', 'Spanish (Spain)'], ['es-MX', 'Spanish (Mexico)'], ['fr-FR', 'French'], ['de-DE', 'German'],
  ['it-IT', 'Italian'], ['pt-BR', 'Portuguese (Brazil)'], ['pt-PT', 'Portuguese (Portugal)'], ['nl-NL', 'Dutch'], ['sv-SE', 'Swedish'], ['no-NO', 'Norwegian'], ['da-DK', 'Danish'],
  ['fi-FI', 'Finnish'], ['pl-PL', 'Polish'], ['tr-TR', 'Turkish'], ['ru-RU', 'Russian'], ['ja-JP', 'Japanese'], ['ko-KR', 'Korean'], ['zh-CN', 'Chinese (Simplified)'],
  ['zh-TW', 'Chinese (Traditional)'], ['hi-IN', 'Hindi'], ['ar-SA', 'Arabic']];

const GENERAL = ['serverName', 'metadataLanguage', 'allowAdult', 'tmdbApiKey', 'omdbApiKey', 'storage.imageMaxGB', 'storage.nzbMaxGB', 'storage.minFreeGB', 'storage.historyDays', 'storage.memoryMB', 'heartbeatUrl'];

const ELSEWHERE = [
  ['/sources', 'sources', 'Streaming sources', 'Debrid services, Usenet, indexers and addons'],
  ['/releases', 'releases', 'Quality and release rules', 'What gets picked when someone presses play'],
  ['/playback', 'playback', 'Playback', 'Converting video, languages, subtitles and skip buttons'],
  ['/live-tv', 'live', 'Live TV', 'Playlists and channels'],
  ['/viewers/defaults', 'viewers', 'Viewer limits', 'Streams and downloads per person'],
  ['/integrations', 'integrations', 'Connected services', 'Trakt, Simkl, MDBList, BingeCat, webhooks and API keys'],
  ['/maintenance/backups', 'backup', 'Backups and upkeep', 'Nightly copies and when tasks run'],
  ['/cache', 'cache', 'Disk use', 'What is cached right now'],
];

function General({ section }) {
  useEffect(() => { if (section === 'storage') setTimeout(() => document.getElementById('storage')?.scrollIntoView(), 300); }, [section]);
  return html`<${SettingsForm} keys=${GENERAL}>${(form, s, from) => {
    const lang = form.value.metadataLanguage;
    const languages = !lang || LANGUAGES.some(([v]) => v === lang) ? LANGUAGES : [[lang, lang], ...LANGUAGES];
    const stop = async () => {
      if (!(await ask({ title: 'Stop telling the uptime service?', text: 'It will report this server as down unless you also remove the check there.', ok: 'Remove address', danger: true }))) return;
      const r = await act(() => patch('/api/admin/settings', { heartbeatUrl: '' }), 'Address removed');
      if (r) from.set(r);
    };
    return html`<${Panel} title="Server">
        <${Setting} form=${form} name="serverName" label="Server name" hint="What viewers see in their apps." />
        <${Field} row label="Language for titles" hint="Used for names and descriptions. Also sets the region. Needs a restart." error=${form.errors.metadataLanguage}>
          <${Select} ...${form.pick('metadataLanguage')} options=${languages} /></${Field}>
      </${Panel}>
      <${Panel} title="Content">
        <${Switch} form=${form} name="allowAdult" label="Adult content" hint="Off, adult movies, shows, collections and live channels are left out of the library and every search, for everyone. No files are deleted." />
      </${Panel}>
      <${Panel} title="Artwork and ratings">
        <${Key} form=${form} name="tmdbApiKey" saved=${s.tmdbKeySet} label="TMDB key" hint=${html`Needed for posters, descriptions and streaming. <${Out} href="https://www.themoviedb.org/settings/api">Get a free key</${Out}>. Changing it needs a restart.`} />
        <${Key} form=${form} name="omdbApiKey" saved=${s.omdbKeySet} label="OMDb key" hint=${html`Optional: adds IMDb, Rotten Tomatoes and Metacritic scores. <${Out} href="https://www.omdbapi.com/apikey.aspx">Get a free key</${Out}>.`} />
      </${Panel}>
      <div id="storage"><${Panel} title="Storage" actions=${html`<${Btn} small href="/cache">See disk use</${Btn}>`}>
        <${Setting} form=${form} name="storage.imageMaxGB" label="Artwork" hint="Posters and backdrops kept on disk." suffix="GB" placeholder="20" />
        <${Setting} form=${form} name="storage.nzbMaxGB" label="Usenet files" hint="Small index files saved for Usenet releases." suffix="GB" placeholder="2" />
        <${Setting} form=${form} name="storage.minFreeGB" label="Always leave free" hint="Caches stop growing when the disk gets this full." suffix="GB" placeholder="Automatic" />
        <${Setting} form=${form} name="storage.historyDays" label="Keep history for" hint="Past plays and server events." suffix="days" placeholder="90" />
        <${Setting} form=${form} name="storage.memoryMB" label="Memory to use" hint="Leave empty to let the server decide. Needs a restart." suffix="MB" placeholder="Automatic" />
        <p class="muted small-gap">Space for seek previews is set on <a href="/playback"><b>Playback</b></a>.</p>
      </${Panel}></div>
      <${Panel} title="Uptime monitor" actions=${s.heartbeatSet && html`<${Btn} small onClick=${stop}>Remove</${Btn}>`}>
        <${Field} row label="Check-in address" hint=${s.heartbeatSet ? `Calling ${s.heartbeatHost} every minute.` : 'Paste the address an uptime service gives you, and it tells you when this server is down.'} error=${form.errors.heartbeatUrl}>
          <${Secret} saved=${s.heartbeatSet} ...${form.bind('heartbeatUrl')} /></${Field}>
      </${Panel}>
      <${Panel} title="Set elsewhere" flush>${ELSEWHERE.map(([href, icon, title, sub]) => html`<${Row} href=${href} lead=${html`<${Icon} name=${icon} />`} title=${title} sub=${sub} />`)}</${Panel}>`;
  }}</${SettingsForm}>`;
}

// ---------- remote access ----------

const MAPPING = { upnp: 'Opened on your router automatically', 'nat-pmp': 'Opened on your router automatically', manual: 'Forwarded by you' };
const REMOTE = ['publicUrl', 'remoteAccess.enabled', 'remoteAccess.upnp', 'remoteAccess.publicPort'];
const date = (t) => (t ? when(Date.parse(t) / 1000) : '');

function reach(ra) {
  const st = ra.status || {};
  if (!ra.enabled) return ['off', 'Off', 'Devices can only connect the way they do now.'];
  if (st.remoteUrl && st.reachable) return ['ok', 'Reachable from anywhere', 'Video goes straight from this server to the viewer.'];
  if (st.localUrls?.length) return ['degraded', 'Secure at home only', 'Not reachable from outside yet.'];
  return ['off', 'Setting up', 'This can take a few minutes.'];
}

// Whether an address would carry sign-ins across the internet unencrypted:
// http://, and not somewhere on a home or Tailscale network.
export function exposedAddress(address) {
  let u;
  try { u = new URL(String(address || '').trim()); } catch { return false; }
  if (u.protocol !== 'http:') return false;
  const h = u.hostname.toLowerCase().replace(/^\[|\]$/g, '').replace(/\.$/, '');
  if (h.includes(':')) return !(h === '::1' || /^f[cd]/.test(h) || /^fe[89ab]/.test(h));
  const ip = /^(\d+)\.(\d+)\.\d+\.\d+$/.exec(h);
  if (ip) {
    const [a, b] = [Number(ip[1]), Number(ip[2])];
    return !(a === 10 || a === 127 || (a === 192 && b === 168) || (a === 172 && b >= 16 && b < 32) || (a === 169 && b === 254) || (a === 100 && b >= 64 && b < 128));
  }
  return h.includes('.') && !/\.(local|localhost|lan|home|internal|home\.arpa|ts\.net)$/.test(h);
}

function Remote() {
  const info = useApi('/api/server', { every: 15000 });
  const live = useApi('/api/admin/settings', { every: 15000 });
  const u = state.user;
  const ra = live.data?.remoteAccess;
  const [tone, verdict, detail] = ra ? reach(ra) : ['off', '', ''];
  const st = ra?.status || {};
  const home = st.localUrls?.length ? st.localUrls : info.data?.localUrls;
  return html`${ra && html`<${Panel} title="Right now">
      <p><${Status} state=${tone} label=${verdict} /></p><p class="muted">${detail}</p>
      ${st.problem && html`<${Note} tone="warn">${st.problem}</${Note}>`}
      <div class="set-facts"><${Facts} items=${[
        ['Address away from home', st.remoteUrl && html`<span class="mono">${st.remoteUrl}</span>`],
        ['Addresses at home', home?.map((x) => html`<span class="mono set-line">${x}</span>`)],
        ['Internet address', st.publicIp], ['Port', MAPPING[st.portMapping]],
        ['Certificate', st.certExpires && `Renews itself. Current one is good until ${date(st.certExpires)}`],
        ['Secure domain', st.domain], ['Last checked', date(st.checkedAt)]]} /></div>
    </${Panel}>`}
    <${SettingsForm} keys=${REMOTE}>${(form, s) => html`<${Panel} title="Remote access">
        ${s.remoteAccess ? html`<${Switch} form=${form} name="remoteAccess.enabled" label="Watch away from home" hint="Gives this server secure addresses for the web player and the apps." />
          <${Switch} form=${form} name="remoteAccess.upnp" label="Open the router port automatically" hint="Uses UPnP or NAT-PMP. Turn off if you forward the port yourself." />
          <${Setting} form=${form} name="remoteAccess.publicPort" label="Port you forwarded" hint="Only if you set it up on your router by hand." placeholder="Automatic" />`
    : html`<p class="muted">Remote access isn't available on this server.</p>`}
        <${Setting} form=${form} name="publicUrl" label="Your own address" hint="If you reach this server through your own domain. Webhooks use it too." placeholder="https://media.example.com" />
        ${exposedAddress(form.value.publicUrl) && html`<${Note} tone="warn">This address isn't encrypted. Away from home, sign-ins and video sent through it could be read on the way. Set up HTTPS and use an https:// address, or leave this empty and turn on “Watch away from home” for a secure one.</${Note}>`}
      </${Panel}>`}</${SettingsForm}>
    <${Panel} title="Account">
      <${Row} state="ok" title="Linked to a Wren TV account" sub=${`You're signed in as ${u.displayName || u.username}${u.role === 'owner' ? ', the owner' : ''}.`} />
      <${Row} href="/viewers" title="Who has access" sub="Invite people and set what they can watch" />
    </${Panel}>`;
}

// ---------- about ----------

function About() {
  const status = useApi('/api/admin/status');
  const restart = useApi('/api/admin/restart', { every: 5000 });
  const now = async (whenIdle) => {
    if (!whenIdle && !(await ask({ title: 'Restart now?', text: 'Anything playing stops for a moment.', ok: 'Restart server', danger: true }))) return;
    await act(() => post('/api/admin/restart', { whenIdle }), whenIdle ? 'It restarts when nobody is watching' : 'Restarting');
    restart.reload();
  };
  const cancel = async () => { await act(() => del('/api/admin/restart'), 'Restart cancelled'); restart.reload(); };
  return html`<${Panel} title="This server">
      <${Load} from=${status} rows=${1}>${(d) => html`<${Facts} items=${[['Name', state.server.name], ['Version', d.version], ['Server ID', html`<span class="mono">${state.server.machineId}</span>`]]} />`}</${Load}>
    </${Panel}>
    <${Panel} title="Updates"><p>To update, get the newest version from wherever you installed it, then restart. With Docker, pull the new image and start the container again.</p>
      <p class="muted small-gap">Your settings and history stay. <a href="/maintenance/backups"><b>Back up first</b></a> if you like.</p></${Panel}>
    <${Panel} title="Restart">
      <${Load} from=${restart} rows=${1}>${(r) => (!r.canRestart ? html`<p class="muted">This server can't restart itself. Stop and start it where it runs.</p>`
    : r.waiting ? html`<${Note} action=${html`<${Btn} small onClick=${cancel}>Cancel restart</${Btn}>`}>A restart is waiting to happen.</${Note}>`
      : html`<div class="toolbar"><${Btn} kind="primary" icon="refresh" onClick=${() => now(true)}>Restart when idle</${Btn}><${Btn} onClick=${() => now(false)}>Restart now</${Btn}></div>`)}</${Load}>
    </${Panel}>
    <${Panel} title="Getting help" flush>
      <${Row} href="/problems" title="Problems" sub="What's wrong and how to fix it" />
      <${Row} href="/problems/logs" title="Logs and support file" sub="Download a report with private details removed" />
    </${Panel}>
    <${Panel} title="Credits"><p class="muted">Wren TV uses Trakt but is not endorsed or certified by Trakt.</p></${Panel}>`;
}

export default function Settings({ tab, rest }) {
  // Older links point here for backups, which have their own page.
  useEffect(() => { if (rest[0] === 'backup') go('/maintenance/backups', { replace: true, force: true }); }, [rest[0]]);
  return html`<${Page} title="Settings" tabs=${tabsOf('/settings')}>
    ${tab === 'remote' ? html`<${Remote} />` : tab === 'about' ? html`<${About} />` : html`<${General} section=${rest[0]} />`}</${Page}>`;
}
