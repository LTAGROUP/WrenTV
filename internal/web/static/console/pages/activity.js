// What's playing now, every press of play and how it went, what gets watched,
// how it's sent, and how well it works for viewers.
import { html, useState, useRef, useEffect, useApi, useQuery, useRoute, post, act, go, img, ago, when, clock, hours, kbps, ms, pct, num, bytes, plural, cls, tz } from '../lib.js';
import { Page, Panel, Grid, Stack, Btn, Badge, Progress, Poster, Avatar, Kpi, Kpis, Empty, Load, Note, Row, Segmented, Select, Search, Table, Pager, Cell, Drawer, Facts, Status, Skeleton, Icon, ask } from '../kit.js';
import { Bars, Lines, Ranked, Split, HeatWeek, SERIES } from '../charts.js';
import { tabsOf } from '../nav.js';
import { NowCard, sessionsOf, stopPlaying, useTick, positionOf } from './overview.js';

// ---------- words for what the server says ----------

const HOW = { direct: ['ok', 'Original'], remux: ['info', 'Repackaged'], transcode: ['warn', 'Converted'] };
export const howOf = (p) => (p.method === 'transcode' && p.videoCopy ? ['info', 'Sound converted'] : HOW[p.method] || ['', p.method || 'Not started']);
const OUTCOME = { starting: ['', 'Starting'], playing: ['ember', 'Playing'], finished: ['ok', 'Finished'], stopped: ['', 'Stopped'],
  failed: ['bad', 'Failed'], gave_up: ['warn', 'Left before it started'], switched: ['info', 'Tried again'] };
export function Outcome({ a }) {
  const [tone, text] = a.errorClass === 'denied' ? ['warn', 'Refused'] : OUTCOME[a.outcome] || ['', a.outcome];
  return html`<${Badge} tone=${tone}>${text}</${Badge}>`;
}

const upper = (s) => (s || '').toUpperCase();
// The server's reasons are written for a log; these say the same to an owner.
const WHY = [
  [/^bitrate limit or forced transcode/, () => 'A quality or bandwidth limit applies, or this device is set to always convert.'],
  [/^over the bitrate limit/, () => 'The file is over the quality or bandwidth limit, so it is converted.'],
  [/^conversion asked for/, () => 'The player asked for a converted version, a resolution limit applies, or this device is set to always convert.'],
  [/^Dolby Vision profile 7/, () => 'This kind of Dolby Vision can\'t be shown here, so it plays as ordinary HDR.'],
  [/^native container and codecs/, () => 'The device plays the file as it is.'],
  [/^remux (\S+)/, (m) => `The device can't open ${upper(m[1])} files, so the file is repackaged. Picture and sound are not changed.`],
  [/^keep .* video native; (\S+) audio converted to (\S+)/, (m) => `The device can't play ${upper(m[1])} sound, so only the sound is converted (to ${m[2]}).`],
  [/^native engine can't play video: (.*)/, (m) => `The device's built-in player can't show this video (${m[1]}), so its second player is used.`],
  [/^native engine can't play audio: (.*)/, (m) => `The device's built-in player can't play ${upper(m[1])} sound, so its second player is used.`],
  [/^no engine can play the original video: (.*)/, (m) => `This device can't play the video (${m[1]}), so it is converted.`],
  [/^no keyframe index; transcoding/, () => 'The file has no seek index, so it has to be converted.'],
  [/^no keyframe index/, () => 'The file has no seek index, so it is played as it is instead of repackaged.'],
  [/^this device prefers direct play/, () => 'This device is set to prefer the original file.'],
];
export function plainReason(r) {
  for (const [re, say] of WHY) { const m = r.match(re); if (m) return say(m); }
  return r[0]?.toUpperCase() + r.slice(1);
}

// What the owner can do, by kind of failure.
const ADVICE = {
  no_stream: ['No source had a release that could be played. Check the title\'s releases, or add another indexer.', '/sources/indexers', 'Indexers'],
  source_down: ['A source stopped answering. Check that your sources are working.', '/sources', 'Sources'],
  unreadable: ['The file couldn\'t be read or played. Block this release so another one is chosen.'],
  wrong_title: ['The release was not the right title. Block it so another one is chosen.'],
  busy: ['The server was at its limit. Allow more streams or conversions, or lower this viewer\'s quality.', '/playback', 'Playback'],
  encoder: ['Converting failed. Test the encoders on the Playback page.', '/playback', 'Playback'],
  network: ['The connection to the player broke. If one device does this often, lower its quality limit.'],
  denied: ['A rule or limit on this viewer stopped it. If that wasn\'t meant, change their rules.'],
  restart: ['The server restarted during this play. Playing it again will work.'],
};

const STEP = { lookup: 'Finding a release', prepare: 'Preparing the release', open: 'Opening the file', probe: 'Reading the file', keyframes: 'Building the seek index', session: 'Starting the stream' };
const seconds = (at) => new Date(at * 1000).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit', second: '2-digit' });

export const Timeline = ({ events }) => events.length ? html`<ol class="history">${events.map((e) => html`<li key=${e.id}><i class=${'dot ' + (e.level === 'error' ? 'bad' : e.level === 'warn' || e.kind === 'play.stall' ? 'warn' : 'ok')}></i>
  <div><span>${e.message}</span><small>${seconds(e.at)}${e.fix ? ' · ' + e.fix : ''}</small></div></li>`)}</ol>` : html`<p class="muted">No steps were recorded, or they are older than the server keeps.</p>`;

export async function blockRelease(a) {
  const reason = await ask({ title: 'Block this release?', text: `${a.release || a.title} won't be chosen again. You can unblock it under Releases.`, input: 'Why (optional)', ok: 'Block release', danger: true });
  if (reason == null) return;
  return act(() => post(`/api/admin/attempts/${a.id}/bad-release`, { reason }), 'Release blocked');
}

// ---------- one press of play ----------

export function AttemptDrawer({ id, onClose }) {
  const from = useApi(`/api/admin/attempts/${encodeURIComponent(id)}`, { every: 10000 });
  const a = from.data?.attempt;
  const footer = a && html`${a.itemId && html`<${Btn} kind="ghost" href=${'/libraries/title/' + a.itemId}>Open title</${Btn}>`}${a.streamId && html`<${Btn} icon="ban" onClick=${() => blockRelease(a)}>Block this release</${Btn}>`}`;
  return html`<${Drawer} wide title=${a ? a.title : 'Play'} sub=${a && `${a.userName || 'Removed viewer'} · ${when(a.startedAt)}`} onClose=${onClose} footer=${footer}>
    <${Load} from=${from} rows=${4}>${({ attempt: p, events }) => {
      const [advice, link, where] = ADVICE[p.errorClass] || [];
      const to = p.errorClass === 'denied' ? `/viewers/${p.userId}?view=rules` : link;
      const steps = Object.entries(p.timings || {}).filter(([, v]) => v > 0);
      return html`<div class="toolbar"><${Outcome} a=${p} />${p.method && html`<${Badge} tone=${howOf(p)[0]}>${howOf(p)[1]}</${Badge}>`}</div>
        ${p.error && html`<${Note} tone=${p.outcome === 'failed' ? 'bad' : 'warn'}>${p.error}</${Note}>`}
        ${advice && html`<section><h3>What to do</h3><p>${advice}</p>${to && html`<p class="small-gap"><${Btn} small href=${to}>${where || 'Their rules'}</${Btn}></p>`}</section>`}
        ${!advice && p.outcome === 'gave_up' && html`<p class="muted">They left before the picture came. If this happens often, starting is too slow.</p>`}
        <section><h3>What happened</h3><${Timeline} events=${events} /></section>
        ${p.reasons && html`<section><h3>Why it was sent this way</h3>${p.reasons.split('; ').map((r) => html`<p>${plainReason(r)}</p>`)}</section>`}
        <${Facts} items=${[['Viewer', html`<a href=${'/viewers/' + p.userId}><b>${p.userName || 'Removed viewer'}</b></a>`], ['Player', p.client], ['Address', p.ip],
          ['Picture after', p.firstFrameMs > 0 && ms(p.firstFrameMs)], ['Ready after', p.readyMs > 0 && ms(p.readyMs)],
          ['Stalls', p.stalls > 0 ? `${num(p.stalls)}, ${ms(p.stallMs)} in all` : 'None'], ['Data sent', p.bytes > 0 && bytes(p.bytes)],
          ['Ended', p.endedAt && when(p.endedAt)], ['Quality', p.height > 0 && p.height + 'p'],
          ['Source', p.sourceProvider || p.sourceKind], ['Found by', p.sourceAddon], ['Release', p.release]]} />
        ${steps.length > 0 && html`<section><h3>Where the time went</h3><${Facts} items=${steps.map(([k, v]) => [STEP[k] || k, ms(v)])} /></section>`}
        ${p.prevId && html`<p class="muted">This was another try at an earlier play. <a href=${'/activity/history?play=' + p.prevId}><b>See the earlier one</b></a></p>`}`;
    }}</${Load}></${Drawer}>`;
}

// ---------- now playing ----------

const ENCODER = { running: 'Converting', ahead: 'Resting, well ahead of the viewer', paused: 'Paused with the viewer', done: 'Finished converting' };
const SOURCE_STATE = { closed: ['ok', 'Working'], open: ['down', 'Not answering'], 'half-open': ['degraded', 'Being tried again'], paused: ['off', 'Paused'] };
const res = (t) => (t.width && t.height ? `${t.width} × ${t.height}` : '');
const channels = (t) => t.audioLayout || (t.audioChannels ? `${t.audioChannels} channels` : '');
const DID = { direct: 'Unchanged', copy: 'Unchanged', transcode: 'Converted' };

// Source file beside what the player is actually sent.
function Tracks({ source: a = {}, stream: b = {} }) {
  const rows = [['Container', upper(a.container), upper(b.container)], ['Video', [upper(a.videoCodec), a.videoProfile].filter(Boolean).join(' '), [upper(b.videoCodec), b.videoProfile].filter(Boolean).join(' '), b.video],
    ['Resolution', res(a), res(b)], ['Frame rate', a.frameRate && `${Math.round(a.frameRate * 100) / 100} fps`, b.frameRate && `${Math.round(b.frameRate * 100) / 100} fps`],
    ['Dynamic range', a.videoCodec && (a.hdr || 'SDR'), b.videoCodec && (b.hdr || 'SDR')], ['Colour depth', a.bitDepth && `${a.bitDepth} bit`, b.bitDepth && `${b.bitDepth} bit`],
    ['Audio', [upper(a.audioCodec), channels(a)].filter(Boolean).join(' '), [upper(b.audioCodec), channels(b)].filter(Boolean).join(' '), b.audio],
    ['Language', [a.audioLanguage, a.audioTitle].filter(Boolean).join(' · '), ''], ['Bitrate', a.kbps && kbps(a.kbps), b.kbps && kbps(b.kbps)]].filter((r) => r[1] || r[2]);
  if (!rows.length) return html`<p class="muted">The file hasn't been read yet.</p>`;
  return html`<div class="table-wrap"><table class="table tracks"><thead><tr><th></th><th>In the file</th><th>Sent to the player</th></tr></thead>
    <tbody>${rows.map(([k, from, to, did]) => html`<tr><th scope="row">${k}</th><td>${from || '–'}</td><td>${to || (k === 'Language' ? '' : '–')}${did && html`<small>${DID[did] || did}</small>`}</td></tr>`)}</tbody></table></div>`;
}

function Stream({ s, ended, onClose, onStop }) {
  const attempt = useApi(s.attemptId ? `/api/admin/attempts/${encodeURIComponent(s.attemptId)}` : null, { every: ended ? 0 : 5000 });
  const a = attempt.data?.attempt; const d = s.delivery || {}; const pos = positionOf(s);
  const [state, label] = SOURCE_STATE[s.sourceState] || ['unknown', s.sourceState || 'Not checked'];
  const footer = html`${a?.streamId && html`<${Btn} kind="ghost" icon="ban" onClick=${() => blockRelease(a)}>Block this release</${Btn}>`}${s.itemId && html`<${Btn} kind="ghost" href=${'/libraries/title/' + s.itemId}>Open title</${Btn}>`}${!ended && html`<${Btn} kind="danger" icon="stop" onClick=${() => onStop(s)}>Stop playback</${Btn}>`}`;
  return html`<${Drawer} wide title=${s.title} sub=${[s.subtitle, `${s.user} on ${s.client || 'an unknown player'}`].filter(Boolean).join(' · ')} lead=${html`<${Poster} path=${s.posterPath} title=${s.title} />`} onClose=${onClose} footer=${footer}>
    ${ended && html`<${Note}>This stream has ended. What's shown is how it was last seen.</${Note}>`}
    <div class="toolbar">${s.live ? html`<${Status} state="live" />` : html`<${Badge}>${s.state === 'paused' ? 'Paused' : 'Playing'}</${Badge}>`}<${Badge} tone=${howOf(s)[0]}>${howOf(s)[1]}</${Badge}>${s.quality && html`<${Badge}>${s.quality}</${Badge}>`}<${Badge}>${s.local ? 'At home' : 'Away'}</${Badge}></div>
    ${!s.live && html`<div><${Progress} value=${s.duration ? (pos / s.duration) * 100 : 0} label="Position" /><small>${clock(pos)} of ${clock(s.duration)}</small></div>`}
    ${d.speed > 0 && d.speed < 1 && !d.encodeDone && html`<${Note} tone="warn">Converting is slower than the video plays, so this viewer may see buffering.</${Note}>`}
    ${s.reasons.length > 0 && html`<section><h3>${s.method === 'transcode' ? 'Why it\'s being converted' : 'Why it\'s sent this way'}</h3>${s.reasons.map((r) => html`<p>${plainReason(r)}</p>`)}</section>`}
    ${!s.live && html`<section><h3>Picture and sound</h3><${Tracks} source=${s.source} stream=${s.stream} /></section>`}
    <section><h3>Delivery</h3><${Facts} items=${[['Speed now', d.kbps > 0 && kbps(d.kbps)], ['Data sent', d.bytes > 0 && bytes(d.bytes)],
      ['Converting speed', d.speed > 0 && `${d.speed.toFixed(1)} times playback`], ['Ready ahead', d.bufferSeconds > 0 && `${Math.round(d.bufferSeconds)} s`],
      ['Converter', ENCODER[s.encoder]], ['Hardware', s.method === 'transcode' && !s.videoCopy && s.hw && `${s.hw}${s.hwDecode ? ', reading and writing' : ''}`],
      ['HDR to SDR', s.tonemap && 'Yes'], ['Dolby Vision', s.stripDolbyVision && 'Removed, plays as HDR'],
      ['Picture after', s.firstFrameMs > 0 && ms(s.firstFrameMs)], ['Stalls', !s.live && (s.stalls > 0 ? `${num(s.stalls)}, ${ms(s.stallMs)} in all` : 'None')],
      ['Started', when(s.started)], ['Address', s.ip], ['Library', s.library], ['Player software', s.engine === 'mpv' ? 'Second player (mpv)' : s.engine && 'Built-in'],
      ['Source', s.sourceName], ['Source status', s.sourceName && html`<${Status} state=${state} label=${label} />`], ['Release', s.release]]} /></section>
    ${s.attemptId && html`<section><h3>What happened so far</h3>${attempt.data ? html`<${Timeline} events=${attempt.data.events} />` : attempt.error ? html`<p class="muted">The history couldn't be loaded.</p>` : html`<${Skeleton} rows=${2} h=${30} />`}</section>`}
  </${Drawer}>`;
}

// The stream whose details are open. Its last state stays up once it has ended.
export function useStreamDetails(on, stop) {
  const [open, setOpen] = useQuery('stream');
  const last = useRef(null);
  const found = on.find((s) => s.id === open);
  if (found) last.current = found;
  const shown = found || (last.current?.id === open ? last.current : null);
  return [(s) => setOpen(s.id), shown && html`<${Stream} s=${shown} ended=${!found} onClose=${() => setOpen('')} onStop=${stop} />`];
}

function Now({ from }) {
  useTick();
  const on = sessionsOf(from.data);
  const t = from.data?.totals;
  const stop = (s) => stopPlaying(s).then(from.reload);
  const [openStream, details] = useStreamDetails(on, stop);
  return html`<${Load} from=${from} rows=${3} h=${130}>${() => html`
    ${t && t.streams > 0 && html`<${Kpis}><${Kpi} label="Streams" value=${num(t.streams)} note=${[t.direct && `${t.direct} original`, t.remux && `${t.remux} repackaged`, t.transcode && `${t.transcode} converted`].filter(Boolean).join(', ')} />
      <${Kpi} label="Bandwidth" value=${kbps(t.kbps)} note=${`${kbps(t.lanKbps)} at home, ${kbps(t.wanKbps)} away`} /><${Kpi} label="Converting" value=${num(t.transcode)} note=${t.transcode ? 'Using the server\'s processor or graphics card' : 'None'} /></${Kpis}>`}
    ${on.length ? html`<div class="now-list cards">${on.map((s) => html`<${NowCard} key=${s.id} s=${s} onOpen=${openStream} onStop=${stop} />`)}</div>`
      : html`<${Panel}><${Empty} icon="playback" title="Nothing is playing" action=${html`<${Btn} href="/activity/history">See what played before</${Btn}>`}>When someone presses play, it shows up here.</${Empty}></${Panel}>`}`}</${Load}>
    ${details}`;
}

// ---------- history ----------

const PERIODS = [['', 'All time'], ['1', 'Last 24 hours'], ['7', 'Last 7 days'], ['30', 'Last 30 days'], ['90', 'Last 90 days'], ['365', 'Last year']];
const METHODS = [['', 'Any playback'], ['direct', 'Original'], ['remux', 'Repackaged'], ['transcode', 'Converted']];
const PAGE = 50;

const who = (name, id) => html`<a href=${'/viewers/' + id}>${name || 'Removed viewer'}</a>`;
const titleOf = (h) => (h.kind === 'episode' && h.showTitle ? `${h.showTitle}: ${h.title}` : h.title);

function Watched({ h, onClose }) {
  const got = h.duration ? Math.min(100, Math.round((h.position / h.duration) * 100)) : 0;
  return html`<${Drawer} title=${titleOf(h)} sub=${`${h.userName} · ${when(h.startedAt)}`} lead=${html`<${Poster} path=${h.posterPath} title=${h.title} />`} onClose=${onClose}
    footer=${h.itemId && html`<${Btn} href=${'/libraries/title/' + h.itemId}>Open title</${Btn}>`}>
    ${h.failure && html`<${Note} tone=${h.outcome === 'failed' ? 'bad' : 'warn'}>${h.failure}</${Note}>`}
    <${Facts} items=${[['Viewer', who(h.userName, h.userId)], ['Watched', h.playedSeconds >= 60 ? hours(h.playedSeconds) : 'Under a minute'], ['Got to', h.duration > 0 && `${got}%`], ['Finished', h.completed ? 'Yes' : 'No'],
      ['Player', h.client], ['Address', h.ip], ['Sent as', howOf(h)[1]], ['Quality', h.quality], ['File', h.height > 0 && h.height + 'p'], ['Sent at', h.streamHeight > 0 && h.streamHeight !== h.height && h.streamHeight + 'p'],
      ['Picture after', h.firstFrameMs > 0 && ms(h.firstFrameMs)], ['Last played', when(h.lastSeenAt)]]} />
    ${h.reasons && html`<section><h3>Why it was sent this way</h3>${h.reasons.split('; ').map((r) => html`<p>${plainReason(r)}</p>`)}</section>`}</${Drawer}>`;
}

function History() {
  const [list, setList] = useQuery('list', 'plays');
  const [q, setQ] = useQuery('q'); const [user, setUser] = useQuery('user'); const [days, setDays] = useQuery('days'); const [method, setMethod] = useQuery('method');
  const [outcome, setOutcome] = useQuery('outcome'); const [kind, setKind] = useQuery('kind'); const [library, setLibrary] = useQuery('library'); const [item] = useQuery('item');
  const [page, setPage] = useQuery('page', '1'); const [play, setPlay] = useQuery('play');
  const [row, setRow] = useState(null);
  const watched = list === 'watched';
  const p = new URLSearchParams({ limit: PAGE, offset: (Math.max(1, Number(page)) - 1) * PAGE });
  for (const [k, v] of Object.entries({ q, user, days, method, item, ...(watched ? { kind, library } : { outcome }) })) if (v) p.set(k, v);
  const from = useApi(`/api/admin/${watched ? 'history' : 'attempts'}?${p}`, { every: 15000 });
  const viewers = useApi('/api/admin/viewers');
  const libs = useApi(watched ? '/api/libraries' : null);
  // Changing a filter starts again at the first page.
  const pick = (set) => (v) => { set(v); setPage('1'); };
  const filtered = q || user || days || method || outcome || kind || library || item;
  const clear = () => go('/activity/history' + (watched ? '?list=watched' : ''), { replace: true });
  const columns = watched ? [
    { key: 'title', label: 'Title', cell: (h) => html`<${Cell} lead=${html`<${Poster} path=${h.posterPath} title=${h.title} w=${32} />`} title=${titleOf(h)} sub=${h.quality} />` },
    { key: 'user', label: 'Viewer', cell: (h) => who(h.userName, h.userId) },
    { key: 'played', label: 'Watched', cell: (h) => html`${h.playedSeconds >= 60 ? hours(h.playedSeconds) : 'Under a minute'}${h.completed ? html` <${Badge} tone="ok">Finished</${Badge}>` : ''}`, hide: 'phone' },
    { key: 'method', label: 'Sent as', cell: (h) => howOf(h)[1], hide: 'tablet' },
    { key: 'client', label: 'Player', cell: (h) => h.client || '–', hide: 'tablet' },
    { key: 'when', label: 'When', cell: (h) => when(h.startedAt), hide: 'phone' },
  ] : [
    { key: 'title', label: 'Title', cell: (a) => html`<${Cell} title=${a.title} sub=${a.error || a.release} />` },
    { key: 'user', label: 'Viewer', cell: (a) => who(a.userName, a.userId) },
    { key: 'outcome', label: 'Result', cell: (a) => html`<${Outcome} a=${a} />` },
    { key: 'method', label: 'Sent as', cell: (a) => (a.method ? howOf(a)[1] : '–'), hide: 'tablet' },
    { key: 'client', label: 'Player', cell: (a) => a.client || '–', hide: 'tablet' },
    { key: 'when', label: 'When', cell: (a) => when(a.startedAt), hide: 'phone' },
  ];
  return html`<div class="toolbar"><${Segmented} label="Which list" value=${list} onChange=${pick(setList)} options=${[['plays', 'Every play'], ['watched', 'Watch history']]} />
      <${Search} value=${q} onInput=${pick(setQ)} placeholder=${watched ? 'Search titles, players, addresses' : 'Search titles and releases'} />
      <${Select} aria-label="Viewer" value=${user} onChange=${pick(setUser)} options=${[['', 'Everyone'], ...(viewers.data || []).map((v) => [v.userId, v.name])]} />
      ${!watched && html`<${Select} aria-label="Result" value=${outcome} onChange=${pick(setOutcome)} options=${[['', 'Any result'], ...Object.entries(OUTCOME).map(([k, v]) => [k, v[1]])]} />`}
      ${watched && html`<${Select} aria-label="Type" value=${kind} onChange=${pick(setKind)} options=${[['', 'Movies and TV'], ['movie', 'Movies'], ['episode', 'Episodes']]} />
        <${Select} aria-label="Library" value=${library} onChange=${pick(setLibrary)} options=${[['', 'All libraries'], ...(libs.data || []).map((l) => [l.id, l.name])]} />`}
      <${Select} aria-label="Playback" value=${method} onChange=${pick(setMethod)} options=${METHODS} />
      <${Select} aria-label="Date" value=${days} onChange=${pick(setDays)} options=${PERIODS} />
      ${filtered && html`<${Btn} small kind="ghost" onClick=${clear}>Clear filters</${Btn}>`}</div>
    <${Panel} flush><${Load} from=${from} rows=${8}>${({ rows, total }) => html`
      <${Table} columns=${columns} rows=${rows} onRow=${(r) => (watched ? setRow(r) : setPlay(r.id))}
        empty=${html`<${Empty} icon="activity" title=${filtered ? 'No plays match' : 'Nothing has played yet'} action=${filtered ? html`<${Btn} onClick=${clear}>Clear filters</${Btn}>` : null}>${filtered ? 'Try fewer filters or a longer date range.' : 'Each time someone presses play, it is listed here.'}</${Empty}>`} />
      ${total > 0 && html`<div class="pager"><span>${plural(total, 'play')}</span></div>`}<${Pager} page=${Number(page)} pages=${Math.ceil(total / PAGE)} onPage=${(n) => setPage(n)} />`}</${Load}></${Panel}>
    ${play && html`<${AttemptDrawer} key=${play} id=${play} onClose=${() => setPlay('')} />`}
    ${row && html`<${Watched} h=${row} onClose=${() => setRow(null)} />`}`;
}

// ---------- viewing statistics ----------

const day = (s) => new Date(s + 'T12:00').toLocaleDateString([], { day: 'numeric', month: 'short' });
const month = (s) => new Date(s + '-15T12:00').toLocaleDateString([], { month: 'short' });
const one = (v) => num(Math.round(v * 10) / 10);
const hourName = (h) => new Date(2000, 0, 1, h).toLocaleTimeString([], { hour: 'numeric' });
const WEEKDAY = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'];

// Each period choice is kept in the address, shared by the statistics tabs.
function usePeriod(options = [7, 30, 90, 365]) {
  const [days, setDays] = useQuery('days', '30');
  const el = html`<${Segmented} label="Period" value=${days} onChange=${setDays} options=${options.map((d) => [String(d), d === 365 ? '1 year' : `${d} days`])} />`;
  return [options.includes(Number(days)) ? Number(days) : 30, el];
}
const statsPath = (days) => `/api/admin/stats?days=${days}&tz=${new Date().getTimezoneOffset() * -60}`;

const Nothing = () => html`<p class="muted">Nothing in this period yet.</p>`;
const ranked = (rows, format = num) => (rows?.length ? html`<${Ranked} items=${rows} format=${format} />` : html`<${Nothing} />`);
const counts = (list) => ranked((list || []).map((c) => ({ label: c.name, value: c.count })));

function Titles({ movies, popularMovies, shows, popularShows }) {
  const [by, setBy] = useState('plays');
  const list = (rows) => ranked((rows || []).slice(0, 8).map((t) => ({ label: t.title, value: by === 'plays' ? t.plays : t.users, id: t.itemId, lead: html`<${Poster} path=${t.posterPath} title=${t.title} w=${28} />`,
    note: by === 'plays' ? hours(t.hours * 3600) : plural(t.plays, 'play') })), (v) => (by === 'plays' ? plural(v, 'play') : plural(v, 'viewer')));
  return html`<div class="toolbar"><h2 class="sect">Top titles</h2><${Segmented} label="Rank by" value=${by} onChange=${setBy} options=${[['plays', 'Most played'], ['people', 'Most people']]} /></div>
    <${Grid}><${Panel} title="Movies">${list(by === 'plays' ? movies : popularMovies)}</${Panel}><${Panel} title="Shows">${list(by === 'plays' ? shows : popularShows)}</${Panel}></${Grid}>`;
}

function Libraries({ lib, period }) {
  const columns = [
    { key: 'name', label: 'Library', cell: (l) => html`<${Cell} title=${l.name} sub=${l.lastPlayed && `Last played: ${l.lastPlayed}`} />`, sort: (l) => l.name },
    { key: 'items', label: 'Titles', cell: (l) => html`${num(l.items)}${l.type === 'shows' ? html`<small> ${plural(l.episodes || 0, 'episode')}</small>` : ''}`, sort: (l) => l.items, hide: 'phone', align: 'right' },
    { key: 'bytes', label: 'Size', cell: (l) => (l.bytes ? bytes(l.bytes) : '–'), sort: (l) => l.bytes, hide: 'tablet', align: 'right' },
    { key: 'recent', label: 'Plays in period', cell: (l) => num(period.find((p) => p.id === l.id)?.plays || 0), sort: (l) => period.find((p) => p.id === l.id)?.plays || 0, align: 'right' },
    { key: 'plays', label: 'All plays', cell: (l) => num(l.plays), sort: (l) => l.plays, hide: 'tablet', align: 'right' },
    { key: 'hours', label: 'Watched', cell: (l) => hours(l.hours * 3600), sort: (l) => l.hours, hide: 'phone', align: 'right' },
  ];
  return html`<h2 class="sect">Libraries</h2><${Kpis}><${Kpi} label="Movies" value=${num(lib.movies)} /><${Kpi} label="Shows" value=${num(lib.shows)} note=${plural(lib.episodes, 'episode')} />
      <${Kpi} label="On disk" value=${bytes(lib.bytes)} note=${plural(lib.files, 'file')} /><${Kpi} label="Length of everything" value=${hours(lib.hours * 3600)} /></${Kpis}>
    <${Panel} flush><${Table} columns=${columns} rows=${lib.libraries || []} onRow=${(l) => go('/libraries/' + l.id)} empty=${html`<${Empty} icon="libraries" title="No libraries yet" action=${html`<${Btn} href="/libraries">Add a library</${Btn}>`} />`} /></${Panel}>
    <${Grid} cols=${4}><${Panel} title="Resolution">${counts(lib.resolutions)}</${Panel}><${Panel} title="Dynamic range">${counts(lib.hdr)}</${Panel}><${Panel} title="Video format">${counts(lib.videoCodecs)}</${Panel}><${Panel} title="File type">${counts(lib.containers)}</${Panel}></${Grid}>`;
}

function Viewing() {
  const [days, period] = usePeriod();
  const [unit, setUnit] = useState('plays');
  const from = useApi(statsPath(days), { every: 60000 });
  return html`<div class="toolbar">${period}<${Segmented} label="Measure" value=${unit} onChange=${setUnit} options=${[['plays', 'Plays'], ['hours', 'Hours']]} /></div>
    <${Load} from=${from} rows=${4} h=${160}>${({ stats: s, library, recentlyAdded }) => {
      const plays = unit === 'plays';
      const series = plays ? [{ name: 'Movies' }, { name: 'TV' }, { name: 'Other' }] : [{ name: 'Hours' }];
      const other = (x) => Math.max(0, x.plays - x.movies - x.episodes);
      const some = (s.daily || []).some((x) => other(x) > 0);
      const daily = (s.daily || []).map((x) => ({ label: day(x.date), values: plays ? [x.movies, x.episodes, ...(some ? [other(x)] : [])] : [x.hours] }));
      const monthly = (s.monthly || []).map((m) => ({ label: month(m.month), values: plays ? [m.movies, m.episodes] : [m.hours] }));
      const used = plays && !some ? series.slice(0, 2) : series;
      const week = s.byWeekHour || [];
      return html`<${Kpis}><${Kpi} label="Plays" value=${num(s.plays)} /><${Kpi} label="Watched" value=${hours(s.hours * 3600)} note=${s.hours ? `${hours(s.movieHours * 3600)} movies, ${hours(s.episodeHours * 3600)} TV` : ''} />
          <${Kpi} label="Active viewers" value=${num(s.users)} /><${Kpi} label="Titles watched" value=${num(s.titles)} /><${Kpi} label="Most at once" value=${num(s.peakStreams)} note=${s.peakAt ? when(s.peakAt) : ''} /></${Kpis}>
        <${Panel} title=${plays ? 'Plays per day' : 'Hours per day'}>${s.plays ? html`<${Bars} label=${`${unit} per day`} series=${used} format=${one} data=${daily} />` : html`<${Nothing} />`}</${Panel}>
        <${Panel} title=${plays ? 'Plays per month' : 'Hours per month'} sub="Last 12 months">${monthly.some((m) => m.values.some((v) => v > 0)) ? html`<${Bars} label=${`${unit} per month`} series=${plays ? series.slice(0, 2) : series} format=${one} data=${monthly} />` : html`<${Nothing} />`}</${Panel}>
        <${Panel} title="When people watch" sub="Plays by day and hour">${s.plays ? html`<${HeatWeek} label="Plays by day of the week and hour" rows=${week} format=${(v) => plural(v, 'play')} />` : html`<${Nothing} />`}</${Panel}>
        <${Grid}><${Panel} title="By time of day">${s.plays ? html`<${Bars} height=${130} label="Plays by hour" series=${[{ name: 'Plays' }]} format=${one} data=${s.byHour.map((v, h) => ({ label: hourName(h), values: [v] }))} />` : html`<${Nothing} />`}</${Panel}>
          <${Panel} title="By day of the week">${s.plays ? html`<${Bars} height=${130} label="Plays by weekday" series=${[{ name: 'Plays' }]} format=${one} data=${s.byWeekday.map((v, i) => ({ label: WEEKDAY[i], values: [v] }))} />` : html`<${Nothing} />`}</${Panel}></${Grid}>
        <${Titles} movies=${s.topMovies} popularMovies=${s.popularMovies} shows=${s.topShows} popularShows=${s.popularShows} />
        <${Grid}><${Panel} title="Top viewers">${s.topUsers?.length ? html`<${Ranked} items=${s.topUsers.slice(0, 10).map((u) => ({ label: u.name, value: u.plays, note: hours(u.hours * 3600), id: u.userId, lead: html`<${Avatar} name=${u.name} size=${28} />` }))} format=${(v) => plural(v, 'play')} onPick=${(u) => go('/viewers/' + u.id)} />` : html`<${Nothing} />`}</${Panel}>
          <${Panel} title="Devices and apps">${counts((s.byClient || []).slice(0, 10))}</${Panel}></${Grid}>
        <${Libraries} lib=${library} period=${s.byLibrary || []} />
        ${recentlyAdded?.length > 0 && html`<${Panel} title="Recently added"><div class="strip">${recentlyAdded.map((a) => { const t = a.showTitle || a.title; return html`<a class="added" key=${a.itemId} href=${'/libraries/title/' + (a.showId || a.itemId)} title=${a.showTitle ? `${t}: ${a.title}` : t}><${Poster} path=${a.posterPath} title=${t} w=${92} /><b>${t}</b><small>${a.kind === 'episode' ? `S${a.season} E${a.episode}` : a.year || ''} · ${ago(a.addedAt)}</small></a>`; })}</div></${Panel}>`}`;
    }}</${Load}>`;
}

// ---------- delivery ----------

const KINDS = [{ name: 'Original' }, { name: 'Repackaged' }, { name: 'Converted' }];
const SOURCE_NAME = { usenet: 'Usenet', torbox: 'TorBox', realdebrid: 'Real-Debrid', alldebrid: 'AllDebrid', files: 'Your own files', unknown: 'Unknown', torrent: 'Addon link' };

// One bar per player or viewer, split by how their plays were sent.
function MethodRows({ rows }) {
  if (!rows?.length) return html`<${Nothing} />`;
  const total = (r) => r.direct + r.remux + r.transcode; const max = Math.max(...rows.map(total), 1);
  return html`<div class="legend">${KINDS.map((k, i) => html`<span><i style=${{ background: SERIES[i] }}></i>${k.name}</span>`)}</div>
    <div class="ranked">${rows.map((r) => html`<div class="rank"><div class="grow"><div class="top"><b>${r.name || 'Unknown'}</b><span>${plural(total(r), 'play')}</span></div>
      <div class="split-bar thin" role="img" aria-label=${`${r.direct} original, ${r.remux} repackaged, ${r.transcode} converted`} style=${{ width: (total(r) / max) * 100 + '%' }}>${[r.direct, r.remux, r.transcode].map((v, i) => v > 0 && html`<i title=${`${KINDS[i].name}: ${v}`} style=${{ flex: v, background: SERIES[i] }}></i>`)}</div></div></div>`)}</div>`;
}

function Sources({ s }) {
  const list = (rows, name = (n) => n) => ranked((rows || []).map((r) => ({ label: name(r.name) || 'Unknown', value: r.plays, note: `${hours(r.hours * 3600)}, ${plural(r.users, 'viewer')}` })), (v) => plural(v, 'play'));
  const news = s.newsServers || [];
  return html`<h2 class="sect">Where plays came from</h2><${Grid}><${Panel} title="Played through">${list(s.sources, (n) => SOURCE_NAME[n] || n)}</${Panel}>
    <${Panel} title="Usenet indexers">${list(s.indexers)}</${Panel}><${Panel} title="Torrent addons">${list(s.addons)}</${Panel}>
    <${Panel} title="News servers" sub="Data read">${ranked(news.map((n) => ({ label: n.server, value: n.bytes, note: plural(n.articles, 'article') })), bytes)}</${Panel}></${Grid}>`;
}

function ServerLoad() {
  const [range, setRange] = useState('1h');
  const from = useApi('/api/admin/system?range=' + range, { every: range === '1h' ? 10000 : 60000 });
  const time = (t) => new Date(t * 1000).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' });
  return html`<${Panel} title="Server load" actions=${html`<${Segmented} label="Range" value=${range} onChange=${setRange} options=${['1h', '6h', '24h']} />`}>
    <${Load} from=${from} rows=${2} h=${120}>${(d) => { const x = d.samples || [], info = d.info || {}; const proc = info.procLabel || 'Wren TV';
      const points = (a, b) => x.map((p) => ({ t: p.t, values: [p[a], p[b]] }));
      return html`<${Stack}>${x.length > 1 ? html`<${Grid}><div><h3 class="sub-h">Processor</h3><${Lines} label="Processor use" max=${100} time=${time} format=${(v) => Math.round(v) + '%'} points=${points('cpu', 'procCpu')} series=${[{ name: 'Whole machine' }, { name: proc }]} /></div>
          <div><h3 class="sub-h">Memory</h3><${Lines} label="Memory use" max=${info.memTotal || undefined} time=${time} format=${bytes} points=${points('mem', 'procMem')} series=${[{ name: 'Whole machine' }, { name: proc }]} /></div></${Grid}>` : html`<p class="muted">The first readings arrive in a few seconds.</p>`}
        <${Facts} items=${[['Wren TV', d.version], ['System', [info.os, info.arch].filter(Boolean).join(' ')], ['Processor cores', info.cpus && `${info.cpus}${info.cpuLimit ? `, limited to ${info.cpuLimit}` : ''}`],
          ['Memory', info.memTotal && `${bytes(info.memTotal)}${info.memLimit && info.memLimit < info.memTotal ? `, limited to ${bytes(info.memLimit)}` : ''}`],
          ['Converts with', d.hardware && [d.hardware.kind, d.hardware.h264Encoder, d.hardware.hwDecode && 'hardware reading'].filter(Boolean).join(', ')],
          ['HDR to SDR', d.hardware && (d.hardware.tonemap && d.hardware.tonemap !== 'none' ? `${d.hardware.tonemap}${d.hardware.dovi ? ', handles Dolby Vision' : ''}` : 'Not available')],
          ['Running for', d.uptime > 0 && (d.uptime >= 86400 ? plural(Math.floor(d.uptime / 86400), 'day') : hours(d.uptime))]]} />
        ${d.disks?.length > 0 && html`<div class="ranked">${d.disks.map((k) => { const used = k.total ? ((k.total - k.free) / k.total) * 100 : 0; return html`<div class="rank"><div class="grow"><div class="top"><b title=${k.path}>${k.label}</b><span>${bytes(k.free)} free of ${bytes(k.total)}</span></div><${Progress} value=${used} tone=${used > 90 ? 'bad' : 'plain'} label=${k.label + ' used'} /></div></div>`; })}</div>`}</${Stack}>`; }}</${Load}></${Panel}>`;
}

function Delivery() {
  const [days, period] = usePeriod();
  const from = useApi(statsPath(days), { every: 60000 });
  return html`<div class="toolbar">${period}</div><${Load} from=${from} rows=${3} h=${160}>${({ stats: s }) => {
    const part = (names) => (s.byMethod || []).filter((m) => names.includes(m.name)).reduce((a, m) => a + m.count, 0);
    const parts = [{ label: 'Original', value: part(['direct']) }, { label: 'Repackaged', value: part(['remux']) }, { label: 'Converted', value: part(['transcode']) }, { label: 'Sound converted', value: part(['audio transcode']) }];
    const daily = s.daily || [];
    return html`${s.plays ? html`<${Grid}><${Panel} title="How plays were sent"><${Split} parts=${parts} format=${num} /></${Panel}>
        <${Panel} title="Most streams at once, per day"><${Bars} height=${150} label="Most streams at once per day" series=${[{ name: 'Streams' }]} format=${one} data=${daily.map((x) => ({ label: day(x.date), values: [x.peak] }))} /></${Panel}></${Grid}>
      <${Panel} title="Sent as, per day"><${Bars} label="Plays per day by how they were sent" series=${KINDS} format=${one} data=${daily.map((x) => ({ label: day(x.date), values: [x.direct, x.remux, x.transcode] }))} /></${Panel}>
      <${Grid}><${Panel} title="Resolution of the files">${counts(s.sourceResolutions)}</${Panel}><${Panel} title="Resolution sent">${counts(s.streamResolutions)}</${Panel}>
        <${Panel} title="By player"><${MethodRows} rows=${s.clientMethods} /></${Panel}><${Panel} title="By viewer"><${MethodRows} rows=${s.userMethods} /></${Panel}></${Grid}>
      <${Sources} s=${s} />` : html`<${Panel}><${Empty} icon="activity" title="Nothing played in this period">Try a longer period.</${Empty}></${Panel}>`}
      <${ServerLoad} />`; }}</${Load}>`;
}

// ---------- experience ----------

function Groups({ title, label, rows }) {
  const columns = [
    { key: 'name', label, cell: (g) => html`<b>${SOURCE_NAME[g.name] || g.name}</b>`, sort: (g) => g.name },
    { key: 'attempts', label: 'Plays', cell: (g) => num(g.attempts), sort: (g) => g.attempts, align: 'right' },
    { key: 'failed', label: 'Failed', cell: (g) => (g.failed ? html`<${Badge} tone="bad">${num(g.failed)}</${Badge}>` : '0'), sort: (g) => g.failed, align: 'right' },
    { key: 'start', label: 'Typical start', cell: (g) => ms(g.startMedianMs), sort: (g) => g.startMedianMs, align: 'right' },
    { key: 'stalls', label: 'Stalls', cell: (g) => num(g.stalls), sort: (g) => g.stalls, hide: 'phone', align: 'right' },
  ];
  return html`<${Panel} title=${title} flush><${Table} keyOf=${(g) => g.name} columns=${columns} rows=${rows} empty=${html`<${Empty} title="Nothing in this period yet" />`} /></${Panel}>`;
}

function Experience() {
  const [days, period] = usePeriod([7, 30, 90]);
  const from = useApi('/api/admin/experience?days=' + days, { every: 60000 });
  return html`<div class="toolbar">${period}</div><${Load} from=${from} rows=${4}>${(d) => {
    if (!d.attempts) return html`<${Panel}><${Empty} icon="chart" title="No plays in this period">Start times, failures and stalls appear here once people watch.</${Empty}></${Panel}>`;
    const points = d.byDay || [];
    return html`<${Kpis}><${Kpi} label="Typical start" value=${ms(d.startMedianMs)} note=${`9 in 10 start within ${ms(d.startP90Ms)}`} />
        <${Kpi} label="Failed to start" value=${pct(d.failedStartsPct, 1)} tone=${d.failedStartsPct >= 5 ? 'bad' : ''} note=${`${num(d.failed)} of ${plural(d.attempts, 'play')}`} />
        <${Kpi} label="Gave up waiting" value=${num(d.gaveUp)} note="Left before the picture" />
        <${Kpi} label="Stalls per hour" value=${d.stallsPerHour} note=${`${plural(d.stalls, 'stall')} in all`} />
        <${Kpi} label="Original quality" value=${pct(d.directPct)} note="Sent without changes" /></${Kpis}>
      ${d.failed > 0 && html`<${Note} action=${html`<${Btn} small href="/activity/history?outcome=failed">See failed plays</${Btn}>`}>Open a failed play to see what went wrong and what to do.</${Note}>`}
      <${Grid}><${Panel} title="Plays and failures per day"><${Bars} label="Plays and failures per day" series=${[{ name: 'Worked' }, { name: 'Failed', color: 'var(--bad)' }]} format=${one} data=${points.map((p) => ({ label: day(p.date), values: [p.attempts - p.failed, p.failed] }))} /></${Panel}>
        <${Panel} title="Typical start time per day">${points.length > 1 ? html`<${Lines} height=${160} label="Typical start time per day" series=${[{ name: 'Start time' }]} format=${(v) => (v ? ms(v) : '0')}
          time=${(t) => new Date(t * 1000).toLocaleDateString([], { day: 'numeric', month: 'short' })} points=${points.map((p) => ({ t: Date.parse(p.date + 'T12:00') / 1000, values: [p.startMedianMs || null] }))} />` : html`<p class="muted">Needs two days of plays.</p>`}</${Panel}></${Grid}>
      <${Groups} title="By device" label="Device" rows=${d.byDevice || []} /><${Groups} title="By source" label="Source" rows=${d.bySource || []} />`;
  }}</${Load}>`;
}

export default function Activity({ tab, rest }) {
  const now = useApi('/api/admin/activity', { every: tab ? 15000 : 3000 });
  // Problems link straight to one play: /activity/attempts/<id>
  const attempt = rest[0] === 'attempts' ? rest[1] : '';
  useEffect(() => { if (attempt) go('/activity/history?play=' + encodeURIComponent(attempt), { replace: true }); }, [attempt]);
  const at = attempt ? 'history' : tab;
  const n = now.data?.sessions?.length || 0;
  return html`<${Page} title="Activity" wide tabs=${tabsOf('/activity', { '': n })} stale=${!at && now.stale}>
    ${at === 'history' ? html`<${History} />` : at === 'viewing' ? html`<${Viewing} />` : at === 'delivery' ? html`<${Delivery} />` : at === 'experience' ? html`<${Experience} />` : html`<${Now} from=${now} />`}</${Page}>`;
}
