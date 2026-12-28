// How video reaches players: what this machine can convert, how much at once,
// each device's exceptions, languages, subtitles and skip buttons.
import { html, useState, useApi, useQuery, post, patch, del, act, ago, plural } from '../lib.js';
import { Page, Panel, Btn, Badge, Field, Input, Select, Toggle, Load, Row, Facts, Progress, Table, Cell, Drawer, Empty, ask } from '../kit.js';
import { tabsOf } from '../nav.js';
import { SettingsForm, Setting, Key, Switch, Out } from './settings.js';

const KINDS = { nvenc: 'NVIDIA graphics', qsv: 'Intel Quick Sync', vaapi: 'Linux graphics (VA-API)', videotoolbox: 'Apple graphics', amf: 'AMD graphics', software: 'The processor only' };
const HWACCEL = [['auto', 'Choose automatically'], ['nvenc', 'NVIDIA'], ['qsv', 'Intel Quick Sync'], ['vaapi', 'VA-API (Linux)'], ['videotoolbox', 'Apple'], ['amf', 'AMD'], ['none', 'Processor only']];

// ---------- hardware and its test ----------

const TESTS = { h264: 'Ordinary HD video', hevc10: '10-bit HEVC, common for HDR', '4k': '4K shrunk to 1080p', software: 'HD without the graphics card' };
// A trial's result in words: speed is how many times faster than playback.
function verdict(t) {
  if (!t.ok) return ['down', 'Doesn\'t work'];
  if (!t.speed) return ['ok', 'Works'];
  if (t.speed < 1) return ['down', `Too slow: ${t.speed}× playback speed, so it would keep stopping`];
  if (t.speed < 1.5) return ['degraded', `Only just keeps up, at ${t.speed}× playback speed`];
  return ['ok', `Works, at ${t.speed}× playback speed`];
}

function Hardware({ from }) {
  const [tests, setTests] = useState(null);
  const run = async () => {
    const r = await act(() => post('/api/admin/playback/test-encoders?redetect=1'), 'Test finished');
    if (r) { setTests(r.tests); from.reload(); }
  };
  return html`<${Panel} title="Video conversion" actions=${html`<${Btn} small icon="refresh" onClick=${run}>${tests ? 'Test again' : 'Run test'}</${Btn}>`}>
    <${Load} from=${from} rows=${2}>${({ hardware: h }) => html`
      <p><b>${KINDS[h.kind] || h.kind}</b> ${h.kind === 'software' ? html`<${Badge} tone="warn">No graphics acceleration</${Badge}>` : html`<${Badge} tone="ok">Accelerated</${Badge}>`}</p>
      <div class="set-facts"><${Facts} items=${[['Encoder', html`<span class="mono">${h.h264Encoder}</span>`], ['Decoding on the graphics card', h.hwDecode ? 'Yes' : 'No'], ['HDR to standard', h.tonemap === 'none' ? 'Not available' : 'Available'], ['Dolby Vision', h.dovi ? 'Available' : 'Not available']]} /></div>`}</${Load}>
    <div aria-live="polite">${tests ? html`<div class="play-tests">${tests.map((t) => {
      const [s, words] = verdict(t);
      return html`<div key=${t.name}><${Row} state=${s} title=${TESTS[t.name] || t.label} sub=${words} />${t.error && html`<details class="play-error"><summary>What went wrong</summary><p class="mono">${t.error}</p></details>`}</div>`;
    })}</div>` : html`<p class="muted small-gap">The test converts a few seconds of sample video and takes up to two minutes.</p>`}</div>
  </${Panel}>`;
}

// Capacity is counted in units, two to a 1080p conversion.
const hd = (units) => Math.max(1, Math.floor(units / 2));
function Busy({ from }) {
  return html`<${Panel} title="Converting now" actions=${html`<${Btn} small href="/activity">Who's watching</${Btn}>`}>
    <${Load} from=${from} rows=${1}>${({ slots: s }) => html`
      <p><b>${s.running ? plural(s.running, 'conversion') : 'Nothing is being converted'}</b>${s.waiting > 0 && html` <${Badge} tone="warn">${s.waiting} waiting</${Badge}>`}</p>
      <${Progress} value=${(100 * s.used) / Math.max(1, s.capacity)} label="Conversion capacity in use" tone=${s.used >= s.capacity ? 'warn' : ''} />
      <p class="muted small-gap">Room for about ${plural(hd(s.capacity), '1080p video')} at once. 4K counts as four.</p>`}</${Load}>
  </${Panel}>`;
}

const LIMITS = ['hwaccel', 'transcode.maxTranscodes', 'transcode.aheadSec', 'transcode.keepBehindSec', 'playback.maxSwitches', 'storage.thumbMaxGB'];
const Limits = () => html`<${SettingsForm} keys=${LIMITS}>${(form) => html`<${Panel} title="Conversion settings">
    <${Field} row label="Convert video with" hint="Applies after a restart, or straight away if you run the test above." error=${form.errors.hwaccel}>
      <${Select} ...${form.pick('hwaccel')} options=${HWACCEL} /></${Field}>
    <${Setting} form=${form} name="transcode.maxTranscodes" label="Conversions at once" hint="Counted as 1080p videos. Leave empty to match this machine." placeholder="Automatic" />
    <${Setting} form=${form} name="transcode.aheadSec" label="Prepare ahead" hint="How far past what's on screen to convert." suffix="seconds" placeholder="120" />
    <${Setting} form=${form} name="transcode.keepBehindSec" label="Keep behind" hint="Watched video kept for rewinding." suffix="seconds" placeholder="180" />
    <${Setting} form=${form} name="playback.maxSwitches" label="Version switches per play" hint="How often a failing title may move to another copy before giving up." placeholder="6" />
    <${Setting} form=${form} name="storage.thumbMaxGB" label="Seek preview space" hint="The small pictures shown while skipping through. The least recently watched go first." suffix="GB" placeholder="5" />
  </${Panel}>`}</${SettingsForm}>`;

// ---------- devices ----------

const HEIGHTS = [[0, 'No limit'], [2160, '4K'], [1080, '1080p'], [720, '720p'], [480, '480p']];
const size = (n) => ({ 2160: '4K', 1080: '1080p', 720: '720p', 480: '480p' })[n] || '';
// What the server noted as "kind:codec:height" after failed plays.
function failure(f) {
  const [kind, codec, h] = f.what.split(':');
  const video = `${(codec || '').toUpperCase()} ${size(Number(h))}`.trim();
  return kind === 'video' ? `Can't play ${video}, so it's converted` : kind === 'direct' ? `Can't play ${video} as it is, so it's repackaged` : `Stumbled once on ${video}`;
}
const special = (o = {}) => [o.maxHeight && `Up to ${size(o.maxHeight) || o.maxHeight + 'p'}`, o.maxKbps && `Up to ${o.maxKbps / 1000} Mbps`, o.forceTranscode && 'Always converted', o.preferDirect && 'Original preferred'].filter(Boolean);

function Device({ d, onClose, onChange }) {
  const [o, setO] = useState({ maxHeight: 0, maxKbps: 0, forceTranscode: false, preferDirect: false, ...d.overrides });
  const set = (k, v) => setO((x) => ({ ...x, [k]: v }));
  const send = async (body, done) => { const r = await act(() => patch('/api/admin/playback/devices/' + encodeURIComponent(d.id), body), done); if (r) onChange(); return r; };
  const save = async () => { if (await send({ overrides: o }, 'Device saved')) onClose(); };
  const forget = async () => {
    if (!(await ask({ title: `Forget ${d.name}?`, text: 'Its settings and history of problems are removed. It comes back if it plays again.', ok: 'Forget device', danger: true }))) return;
    if (await act(() => del(`/api/admin/viewers/${d.userId}/devices/${encodeURIComponent(d.id)}`), 'Device forgotten')) { onChange(); onClose(); }
  };
  return html`<${Drawer} title=${d.name || 'Device'} sub=${d.userName} onClose=${onClose} footer=${html`<${Btn} kind="danger" onClick=${forget}>Forget device</${Btn}><${Btn} kind="primary" onClick=${save}>Save</${Btn}>`}>
    <${Facts} items=${[['App', d.client], ['Version', d.version], ['Last used', ago(d.lastSeen)], ['First seen', ago(d.firstSeen)], ['Address', d.ip]]} />
    <div>
      <${Field} row label="Largest picture"><${Select} value=${o.maxHeight} onChange=${(v) => set('maxHeight', v)} options=${HEIGHTS} /></${Field}>
      <${Field} row label="Top speed" hint="Empty for no limit."><${Input} type="number" min="0" step="any" suffix="Mbps" value=${o.maxKbps ? o.maxKbps / 1000 : ''} onInput=${(v) => set('maxKbps', Math.round((Number(v) || 0) * 1000))} /></${Field}>
      <${Field} row label="Always convert" hint="For a player that can't cope with original files."><${Toggle} value=${o.forceTranscode} onChange=${(v) => set('forceTranscode', v)} label="Always convert" /></${Field}>
      <${Field} row label="Prefer the original file" hint="Play it untouched where the player can read it."><${Toggle} value=${o.preferDirect} onChange=${(v) => set('preferDirect', v)} label="Prefer the original file" /></${Field}>
    </div>
    ${d.failures?.length > 0 && html`<div><h3>Learned from failed plays</h3>${d.failures.map((f) => html`<${Row} state="degraded" title=${failure(f)} sub=${ago(f.at)} />`)}
      <div class="toolbar small-gap"><${Btn} small onClick=${() => send({ clearFailures: true }, 'Problems forgotten')}>Try these again</${Btn}></div></div>`}
  </${Drawer}>`;
}

function Devices({ from }) {
  const [open, setOpen] = useQuery('device');
  return html`<${Panel} title="Devices" sub="How each player is treated" flush>
    <${Load} from=${from} rows=${3}>${({ devices }) => {
      const list = devices || [];
      const d = list.find((x) => x.id === open);
      return html`<${Table} rows=${list} onRow=${(x) => setOpen(x.id)} empty=${html`<${Empty} icon="device" title="No devices yet">Each player shows up here after it plays something.</${Empty}>`} columns=${[
        { key: 'name', label: 'Device', sort: (x) => x.name || '', cell: (x) => html`<${Cell} title=${x.name || 'Device'} sub=${x.userName} />` },
        { key: 'how', label: 'Special handling', cell: (x) => { const s = special(x.overrides); const n = x.failures?.length || 0;
          return html`${s.map((t) => html`<${Badge}>${t}</${Badge}> `)}${n > 0 && html`<${Badge} tone="warn">${plural(n, 'problem')}</${Badge}>`}${!s.length && !n && html`<span class="muted">None</span>`}`; } },
        { key: 'seen', label: 'Last used', hide: 'phone', sort: (x) => x.lastSeen, cell: (x) => ago(x.lastSeen) },
      ]} />${d && html`<${Device} key=${d.id} d=${d} onClose=${() => setOpen('')} onChange=${from.reload} />`}`;
    }}</${Load}>
  </${Panel}>`;
}

function Transcoding() {
  const from = useApi('/api/admin/playback', { every: 5000 });
  return html`<${Hardware} from=${from} /><${Busy} from=${from} /><${Limits} /><${Devices} from=${from} />
    <${Panel} title="Set elsewhere" flush>
      <${Row} href="/releases/profiles" title="Quality profiles" sub="Which quality each person gets" />
      <${Row} href="/viewers/defaults" title="Viewer limits" sub="Streams at once per person" />
    </${Panel}>`;
}

// ---------- languages and subtitles ----------

const CODES = [['en', 'English'], ['es', 'Spanish'], ['fr', 'French'], ['de', 'German'], ['it', 'Italian'], ['pt', 'Portuguese'], ['nl', 'Dutch'], ['sv', 'Swedish'], ['no', 'Norwegian'], ['da', 'Danish'],
  ['fi', 'Finnish'], ['pl', 'Polish'], ['tr', 'Turkish'], ['ru', 'Russian'], ['ja', 'Japanese'], ['ko', 'Korean'], ['zh', 'Chinese'], ['hi', 'Hindi'], ['ar', 'Arabic']];
// A code set by hand stays selectable.
const languages = (v) => [['', 'No preference'], ...(v && !CODES.some(([c]) => c === v) ? [[v, v]] : []), ...CODES];

const LANGS = ['playback.audioLanguage', 'playback.subtitleLanguage', 'subtitles.openSubtitlesApiKey', 'subtitles.openSubtitlesUsername', 'subtitles.openSubtitlesPassword', 'subtitles.subdlApiKey', 'subtitles.first'];
const SITES = [['best', 'Best match from either'], ['subdl', 'SubDL first'], ['opensubtitles', 'OpenSubtitles first']];
const Languages = () => html`<${SettingsForm} keys=${LANGS}>${(form, s) => html`
  <${Panel} title="Default languages" sub="For viewers who haven't chosen their own">
    <${Field} row label="Audio" error=${form.errors['playback.audioLanguage']}><${Select} ...${form.pick('playback.audioLanguage')} options=${languages(form.value['playback.audioLanguage'])} /></${Field}>
    <${Field} row label="Subtitles" error=${form.errors['playback.subtitleLanguage']}><${Select} ...${form.pick('playback.subtitleLanguage')} options=${languages(form.value['playback.subtitleLanguage'])} /></${Field}>
  </${Panel}>
  <${Panel} title="Online subtitles" sub="Searched when a file has none in the right language">
    <${Key} form=${form} name="subtitles.openSubtitlesApiKey" saved=${s.subtitles?.openSubtitlesKeySet} label="OpenSubtitles key" hint=${html`A "consumer" key from <${Out} href="https://www.opensubtitles.com/en/consumers">opensubtitles.com</${Out}>.`} />
    <${Setting} form=${form} name="subtitles.openSubtitlesUsername" label="OpenSubtitles username" hint="Optional: raises the daily download limit." />
    <${Key} form=${form} name="subtitles.openSubtitlesPassword" saved=${s.subtitles?.openSubtitlesPasswordSet} label="OpenSubtitles password" />
    <${Key} form=${form} name="subtitles.subdlApiKey" saved=${s.subtitles?.subdlKeySet} label="SubDL key" hint=${html`Optional. Free from <${Out} href="https://subdl.com/panel/api">subdl.com</${Out}>.`} />
    <${Field} row label="Order" hint="The other is still used when the first one's subtitles don't fit, or its downloads run out for the day." error=${form.errors['subtitles.first']}>
      <${Select} ...${form.pick('subtitles.first')} options=${SITES} /></${Field}>
  </${Panel}>`}</${SettingsForm}>`;

// ---------- skip buttons ----------

const Markers = () => html`<${SettingsForm} keys=${['markerFingerprinting', 'markerCommunity']}>${(form) => html`
  <${Panel} title="Skip intro and credits" sub="Chapters in a file are always used">
    <${Switch} form=${form} name="markerFingerprinting" label="Find them by listening to episodes" hint="Compares the sound of a season's episodes, in the background." />
    <${Switch} form=${form} name="markerCommunity" label="Use shared timings from IntroDB" hint="Fills gaps, including recaps. Sends the title's IMDb number to IntroDB." />
  </${Panel}>`}</${SettingsForm}>`;

export default function Playback({ tab }) {
  return html`<${Page} title="Playback" tabs=${tabsOf('/playback')}>
    ${tab === 'languages' ? html`<${Languages} />` : tab === 'markers' ? html`<${Markers} />` : html`<${Transcoding} />`}</${Page}>`;
}
