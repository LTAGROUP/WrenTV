// What takes up the disk and memory, how big each part may get, and emptying
// it.
import { html, useMemo, useApi, post, act, ago, num, bytes, plural } from '../lib.js';
import { Page, Panel, Btn, Field, Input, Select, Toggle, Segmented, Load, Note, Progress, Kpi, Kpis, SaveBar, useForm, ask } from '../kit.js';
import { Split } from '../charts.js';
import { useSettings } from './streaming-shared.js';

// id: [name, what it is, what clearing does, the word for its files]
const ITEMS = {
  images: ['Posters and artwork', 'Pictures from TMDB.', 'Each is fetched again when it\'s next shown.', 'file'],
  thumbs: ['Seek previews', 'The pictures shown while scrubbing.', 'They\'re made again when a title is next watched.', 'file'],
  nzb: ['Usenet download files', 'NZB files, so a post isn\'t asked for twice.', 'Files a saved stream plays from are kept.', 'file'],
  articles: ['Usenet video cache', 'Parts already read, for rewinds and other viewers.', 'Anything playing reads them again from your news server.', 'file'],
  transcode: ['Converting space', 'Temporary video made for devices that need converting.', 'What someone is watching right now is kept.', 'file'],
  lookups: ['Release history', 'Why each release was chosen.', 'What plays doesn\'t change; the history starts again.', 'lookup'],
  database: ['Database', 'Libraries, watch history and settings.', '', 'file'],
  themes: ['Theme music', 'Played on a show\'s page.', 'It\'s fetched again when next wanted.', 'file'],
  livetv: ['Live TV guide', 'Playlists and the programme guide.', '', 'file'],
  subtitles: ['Downloaded subtitles', 'Subtitles viewers searched for online.', '', 'file'],
  backups: ['Backups', 'Copies of the database and settings.', '', 'file'],
};
const GIB = 1 << 30;

function Item({ x, reload }) {
  const [name, what, after, word] = ITEMS[x.id] || [x.id, '', '', 'file'];
  const clear = async () => {
    if (!await ask({ title: `Clear ${name.toLowerCase()}?`, text: after, ok: 'Clear', danger: true })) return;
    await act(() => post(`/api/admin/cache/${x.id}/clear`), (r) => (x.id === 'lookups' ? `${plural(r.removed, 'lookup')} cleared` : `${bytes(r.freed) === '0 GB' ? 'Nothing needed clearing' : bytes(r.freed) + ' freed'}`));
    reload();
  };
  const tidy = () => act(() => post('/api/admin/maintenance/optimize/run'), 'Tidying up the database');
  return html`<div class="line cache-line">
    <div class="grow"><b>${name}</b><small>${what}</small></div>
    <div class="cache-size"><b>${x.bytes ? bytes(x.bytes) : 'Empty'}</b>
      <small>${[x.files > 0 && plural(x.files, word), x.memoryBytes > 0 && `${bytes(x.memoryBytes)} in memory`, x.limitBytes > 0 && `limit ${bytes(x.limitBytes)}`].filter(Boolean).join(' · ')}</small>
      ${x.limitBytes > 0 && html`<${Progress} tone=${x.bytes > x.limitBytes ? 'warn' : 'plain'} value=${(x.bytes / x.limitBytes) * 100} label=${`${name}: share of its limit`} />`}</div>
    <div class="cache-act">${x.clearable ? html`<${Btn} small disabled=${!x.files && !x.memoryBytes} onClick=${clear}>Clear</${Btn}>`
      : x.id === 'database' ? html`<${Btn} small onClick=${tidy}>Tidy up</${Btn}>`
      : x.id === 'backups' ? html`<${Btn} small href="/maintenance/backups">Manage</${Btn}>` : ''}</div></div>`;
}

function Usage({ from }) {
  return html`<${Load} from=${from} rows=${5} h=${64}>${(d) => {
    const used = d.items.reduce((n, x) => n + x.bytes, 0);
    const sorted = [...d.items].sort((a, b) => b.bytes - a.bytes).filter((x) => x.bytes > 0);
    const parts = sorted.slice(0, 3).map((x) => ({ label: ITEMS[x.id]?.[0] || x.id, value: x.bytes }));
    const rest = sorted.slice(3).reduce((n, x) => n + x.bytes, 0);
    if (rest) parts.push({ label: 'Everything else', value: rest });
    const low = d.disk && d.disk.free < d.disk.floor;
    return html`${low && html`<${Note} tone="bad">The disk is nearly full, so nothing new is being saved. Clear something below or free space on the disk.</${Note}>`}
      <${Panel}><${Kpis}>
        <${Kpi} label="Free on the disk" value=${d.disk ? bytes(d.disk.free) : '–'} tone=${low ? 'bad' : ''} note=${d.disk ? `of ${bytes(d.disk.total)}; ${bytes(d.disk.floor)} is always left free` : ''} />
        <${Kpi} label="Used by Wren TV" value=${bytes(used)} note="Not counting your media" />
        ${d.memory && html`<${Kpi} label="Memory in use" value=${bytes(d.memory.process)} note=${d.memory.total ? `of ${bytes(d.memory.total)}` : ''} />`}
        ${d.scratchDisk && d.disk && d.scratchDisk.total !== d.disk.total && html`<${Kpi} label="Free for converting" value=${bytes(d.scratchDisk.free)} note="On its own disk" />`}</${Kpis}>
        ${parts.length > 0 && html`<div class="cache-split"><${Split} parts=${parts} format=${bytes} /></div>`}</${Panel}>
      <${Panel} title="What's stored" sub=${`Measured ${ago(d.measuredAt).toLowerCase()}`} flush>${d.items.map((x) => html`<${Item} key=${x.id} x=${x} reload=${from.reload} />`)}</${Panel}>`;
  }}</${Load}>`;
}

// ---------- limits ----------

// key: [where it lives, label, hint, unit, what an empty box means]
const LIMITS = {
  imageMaxGB: ['storage', 'Posters and artwork', 'The oldest are removed past this.', 'GB', '20'],
  thumbMaxGB: ['storage', 'Seek previews', 'The least recently used are removed past this.', 'GB', '5'],
  nzbMaxGB: ['storage', 'Usenet download files', 'Unused ones are removed past this.', 'GB', '2'],
  usenetDiskCacheGB: ['streaming', 'Usenet video cache on disk', 'Empty keeps none on disk.', 'GB', 'Off'],
  usenetCacheMB: ['streaming', 'Usenet video cache in memory', null, 'MB', '256'],
  minFreeGB: ['storage', 'Always leave free', 'Caches stop growing before the disk is this full.', 'GB', '10 or 5%'],
  memoryMB: ['storage', 'Server memory target', 'Wren TV tries to stay under this.', 'MB', 'Automatic'],
  historyDays: ['storage', 'Keep activity history', 'Events and failed plays.', 'days', '90'],
};
const COPIES = [
  ['downloadQuotaGB', 'Space for saved copies', 'No more are downloaded past this.', 'No limit'],
  ['downloadFreeGB', 'Keep this much free when downloading', null, 'No minimum'],
];
const QUALITIES = [['2160p', '4K'], ['1080p', '1080p'], ['720p', '720p']];

function Settings({ settings, save, onSaved }) {
  const st = settings.streaming;
  const libs = useApi('/api/libraries');
  const saved = useMemo(() => ({
    ...Object.fromEntries(Object.entries(LIMITS).map(([k, [group]]) => [k, (group === 'storage' ? settings.storage[k] : st[k]) || ''])),
    downloadQuotaGB: st.limits?.downloadQuotaGB || '', downloadFreeGB: st.limits?.minFreeGB || '',
    mode: st.mode === 'download' ? 'download' : 'stream', movieLibrary: st.movieLibrary || '', showLibrary: st.showLibrary || '', downloadQuality: st.downloadQuality || '1080p', downloadWhilePlaying: !!st.downloadWhilePlaying,
  }), [settings]);
  const form = useForm(saved, async (changed) => {
    const storage = {}, streaming = {};
    for (const [k, v] of Object.entries(changed)) {
      if (LIMITS[k]) (LIMITS[k][0] === 'storage' ? storage : streaming)[k] = Number(v) || 0;
      else if (k === 'downloadQuotaGB') streaming.limits = { ...st.limits, ...streaming.limits, downloadQuotaGB: Number(v) || 0 };
      else if (k === 'downloadFreeGB') streaming.limits = { ...st.limits, ...streaming.limits, minFreeGB: Number(v) || 0 };
      else streaming[k] = v;
    }
    const r = await save({ ...(Object.keys(storage).length && { storage }), ...(Object.keys(streaming).length && { streaming }) });
    onSaved();
    return r;
  });
  const number = (k, label, hint, unit, empty) => html`<${Field} row label=${label} hint=${hint} error=${form.errors['storage.' + k]}><${Input} type="number" min="0" step=${unit === 'GB' ? 0.5 : 1} suffix=${unit} placeholder=${empty} ...${form.bind(k)} /></${Field}>`;
  const library = (k, label, type) => html`<${Field} row label=${label}><${Select} value=${form.value[k]} onChange=${(v) => form.set(k, v)} options=${[['', 'Choose a library'], ...(libs.data || []).filter((l) => l.source !== 'stream' && l.type === type).map((l) => [l.id, l.name])]} /></${Field}>`;
  return html`<${Panel} title="Limits">${Object.entries(LIMITS).map(([k, [, label, hint, unit, empty]]) => number(k, label, hint, unit, empty))}</${Panel}>
    <${Panel} title="Copies of streamed titles">
      <${Field} row label="Save what's watched" hint=${form.value.mode === 'download' ? 'Each streamed title is also downloaded and becomes a normal file.' : 'Nothing is written to your media folders. Admins can still download single titles.'}><${Toggle} label="Save what's watched" value=${form.value.mode === 'download'} onChange=${(on) => form.set('mode', on ? 'download' : 'stream')} /></${Field}>
      ${library('movieLibrary', 'Movies go to', 'movies')}${library('showLibrary', 'Shows go to', 'shows')}
      <${Field} row label="Quality to download"><${Select} value=${form.value.downloadQuality} onChange=${(v) => form.set('downloadQuality', v)} options=${QUALITIES} /></${Field}>
      <${Field} row label="Download while people are watching" hint=${form.value.downloadWhilePlaying ? 'Downloads start right away. A title that is being watched is fetched once and shared with its viewer where possible.' : 'New downloads wait until nobody is watching.'}><${Toggle} label="Download while people are watching" value=${form.value.downloadWhilePlaying} onChange=${(on) => form.set('downloadWhilePlaying', on)} /></${Field}>
      ${COPIES.map(([k, label, hint, empty]) => number(k, label, hint, 'GB', empty))}</${Panel}>
    <${SaveBar} form=${form} />`;
}

export default function CachePage() {
  const from = useApi('/api/admin/cache', { every: 60000 });
  const { from: set, settings, save } = useSettings();
  return html`<${Page} title="Cache" stale=${from.stale}><${Usage} from=${from} />
    <${Load} from=${set} rows=${4}>${() => html`<${Settings} settings=${settings} save=${save} onSaved=${from.reload} />`}</${Load}></${Page}>`;
}
