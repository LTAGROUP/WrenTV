// One screen that answers: who's watching, how is the machine doing, and is
// anything broken.
import { html, useState, useEffect, useApi, post, act, del, img, ago, clock, hours, kbps, num, bytes, plural, cls } from '../lib.js';
import { Page, Panel, Btn, Badge, Progress, Poster, Avatar, Kpi, Kpis, Empty, Load, Row, Status, Segmented, Icon, ask, Note, Logo } from '../kit.js';
import { Bars, Lines } from '../charts.js';
import { useStreamDetails } from './activity.js';

const METHOD = { direct: ['ok', 'Original'], remux: ['info', 'Repackaged'], transcode: ['warn', 'Converting'] };
export async function stopPlaying(s) {
  const msg = await ask({ title: `Stop ${s.title}?`, text: `${s.user} sees your message, and can't start it again for a minute.`, input: 'Message (optional)', ok: 'Stop playback', danger: true });
  if (msg == null) return;
  return act(() => del(`/api/sessions/${s.id}?kill=1&message=${encodeURIComponent(msg)}`), 'Playback stopped');
}
// Positions move on between refreshes, so a playing title never looks stuck.
export function useTick() { const [, t] = useState(0); useEffect(() => { const i = setInterval(() => document.hidden || t((n) => n + 1), 1000); return () => clearInterval(i); }, []); }
export const positionOf = (s) => Math.min(s.duration || Infinity, (s.position || 0) + (s.state === 'playing' && s.positionAt ? Math.max(0, Date.now() / 1000 - s.positionAt) : 0));

export function NowCard({ s, onOpen, onStop }) {
  const [tone, how] = METHOD[s.method] || ['', s.method]; const pos = positionOf(s);
  return html`<article class="now-card">${s.backdropPath && html`<img class="bg" src=${img(s.backdropPath, 'w780')} alt="" onError=${(e) => { e.target.hidden = true; }} />`}<button type="button" class="open" onClick=${() => onOpen?.(s)} aria-label=${`Details of ${s.title}`}></button>
    <${Poster} path=${s.posterPath} title=${s.title} w=${68} /><div class="grow"><b class="t">${s.title}</b><small>${s.subtitle || s.year || ''}</small>
      <span class="who"><${Avatar} name=${s.user || '?'} size=${22} />${s.user}<small>${s.client || ''}</small></span>
      ${s.live ? html`<${Status} state="live" />` : html`<div class="pos"><${Progress} value=${s.duration ? (pos / s.duration) * 100 : 0} buffered=${s.buffered ? (s.buffered / s.duration) * 100 : null} label="Position" /><small>${clock(pos)} / ${clock(s.duration)}</small></div>`}
      <div class="tags">${s.state !== 'playing' && html`<${Badge}>${s.state === 'paused' ? 'Paused' : 'Loading'}</${Badge}>`}<${Badge} tone=${tone} title=${(s.reasons || []).join('. ')}>${how}</${Badge}>${s.quality && html`<${Badge}>${s.quality}</${Badge}>`}${s.local === false && html`<${Badge}>Away</${Badge}>`}</div></div>
    ${onStop && html`<${Btn} kind="ghost" small icon="stop" title="Stop" onClick=${() => onStop(s)} />`}</article>`;
}
// The activity answer's sessions, in one shape whichever server fields exist.
export const sessionsOf = (d) => (d?.sessions || []).map((s) => ({ ...s, id: s.sessionId, user: s.userName, live: s.kind === 'live', reasons: s.reasons || [], kbps: s.stream?.kbps || 0 }));

// Readings averaged into slots of 30 seconds: a small graph can't show 720 of
// them. Slots are fixed to the clock, so the past doesn't wobble as it moves on.
// Just after a start, every reading shows.
const series = (s, k) => {
  const slots = new Map(), step = s?.length > 1 && s.at(-1).t - s[0].t > 600 ? 30 : 1;
  for (const p of s || []) { const t = Math.floor(p.t / step) * step, x = slots.get(t) || [0, 0]; if (p[k] != null) { x[0] += p[k]; x[1]++; } slots.set(t, x); }
  return [...slots].map(([t, [sum, n]]) => ({ t, values: [n ? sum / n : null] }));
};
const percent = (v) => Math.round(v) + '%', speed = (v) => kbps((v * 8) / 1000);
// Outside Machine: made anew inside it, every refresh would redraw the graph from nothing.
const Gauge = ({ samples, label, k, max, format }) => html`<div class="gauge"><span>${label}</span><b>${format(samples.at(-1)[k] || 0)}</b><${Lines} bare height=${44} max=${max} points=${series(samples, k)} format=${format} label=${label + ' over the last hour'} series=${[{ name: label }]} /></div>`;
export function Machine() {
  const sys = useApi('/api/admin/system?range=1h', { every: 5000 });
  return html`<${Panel} title="Server" icon="chart" sub="Last hour" class="machine"><${Load} from=${sys} rows=${2} h=${90}>${(d) => { const p = d.samples || [], total = d.info?.memTotal || 0; const last = p.at(-1) || {};
    if (!p.length) return html`<p class="muted">The first readings arrive in a few seconds.</p>`;
    const has = (k) => p.some((x) => x[k] != null);
    return html`<div class="gauges"><${Gauge} samples=${p} label="Processor" k="cpu" max=${100} format=${percent} /><${Gauge} samples=${p} label="Memory" k="mem" max=${total || undefined} format=${bytes} />
      ${has('gpu') && html`<${Gauge} samples=${p} label="Graphics" k="gpu" max=${100} format=${percent} />`}${has('netUp') && html`<${Gauge} samples=${p} label="Upload" k="netUp" format=${speed} />`}</div>
      ${last.procMem ? html`<p class="muted small-gap">Wren TV itself is using ${bytes(last.procMem)}${total ? ` of ${bytes(total)}` : ''}.</p>` : ''}`; }}</${Load}></${Panel}>`;
}

const RANK = { down: 0, degraded: 1, unknown: 3, off: 4, ok: 2 };
// What needs a look comes first; everything that passed folds into one line.
function Checks({ checks }) {
  const [all, setAll] = useState(false);
  const sorted = [...checks].sort((x, y) => (RANK[x.state] ?? 3) - (RANK[y.state] ?? 3));
  const good = sorted.filter((c) => c.state === 'ok'), rest = sorted.filter((c) => c.state !== 'ok');
  const line = (c) => html`<${Row} key=${c.id} href=${c.link || null} title=${c.label} sub=${c.detail} state=${c.state}>${c.state === 'down' || c.state === 'degraded' ? html`<${Badge} tone=${c.state === 'down' ? 'bad' : 'warn'}>${c.state === 'down' ? 'Down' : 'Check'}</${Badge}>` : ''}</${Row}>`;
  return html`${rest.map(line)}${good.length > 0 && html`<button type="button" class="line" aria-expanded=${all} onClick=${() => setAll(!all)}><span class="dot ok"></span><div class="grow"><b>${plural(good.length, 'check')} passed</b></div><${Icon} name=${all ? 'up' : 'down'} size=${16} /></button>`}${all && good.map(line)}`;
}
export default function Overview() {
  useTick();
  const o = useApi('/api/admin/overview?tz=' + new Date().getTimezoneOffset() * -60, { every: 60000 }); const a = useApi('/api/admin/activity', { every: 5000 }); const h = useApi('/api/admin/health', { every: 30000 });
  const [unit, setUnit] = useState('plays');
  const on = sessionsOf(a.data); const out = on.reduce((n, s) => n + s.kbps, 0);
  const stop = (s) => stopPlaying(s).then(a.reload);
  const [openStream, details] = useStreamDetails(on, stop);
  const steps = o.data?.nextSteps || []; const problems = o.data?.problems?.top || [];
  return html`<${Page} title="Overview" wide stale=${o.stale || a.stale}>
    ${steps.length > 0 && html`<div class="steps">${steps.slice(0, 4).map((s) => html`<a class="step" href=${s.link}><span class="grow"><b>${s.title}</b>${s.detail && html`<small>${s.detail}</small>`}</span><${Icon} name="right" size=${16} /></a>`)}</div>`}
    ${problems.length > 0 && html`<${Panel} title=${plural(o.data.problems.open, 'problem')} icon="problems" href="/problems" flush>${problems.slice(0, 3).map((p) => html`<${Row} href=${p.link || '/problems'} title=${p.message} sub=${[p.fix, ago(p.lastSeen)].filter(Boolean).join(' · ')} state=${p.level === 'error' ? 'down' : 'degraded'} />`)}</${Panel}>`}
    <div class="over"><div class="stack" style="gap:18px"><${Panel} title="Now playing" icon="playback" href="/activity" sub=${on.length ? `${plural(on.length, 'stream')} · ${kbps(out)}` : ''}><${Load} from=${a} rows=${2} h=${130}>${() => on.length ? html`<div class="now-list">${on.map((s) => html`<${NowCard} key=${s.id} s=${s} onOpen=${openStream} onStop=${stop} />`)}</div>` : html`<${Empty} icon="playback" title="Nothing is playing">When someone presses play, it shows up here.</${Empty}>`}</${Load}></${Panel}><${Machine} /></div>
    <${Panel} title="Last 30 days" icon="activity" href="/activity/viewing" actions=${html`<${Segmented} label="Measure" value=${unit} onChange=${setUnit} options=${[['plays', 'Plays'], ['hours', 'Hours']]} />`}><${Load} from=${o} rows=${2} h=${90}>${(d) => { const x = d.activity || {}; const days = x.days || []; const was = x.previousPlays; const f = (s) => new Date(s + 'T12:00').toLocaleDateString([], { day: 'numeric', month: 'short' });
      return html`<${Kpis}><${Kpi} label="Plays" value=${num(x.plays)} delta=${was ? ((x.plays - was) / was) * 100 : null} note=${was ? 'on the month before' : ''} /><${Kpi} label="Watched" value=${hours((x.hours || 0) * 3600)} /><${Kpi} label="Busiest day" value=${x.busiestDay ? f(x.busiestDay.date) : '–'} note=${x.busiestDay ? plural(x.busiestDay.plays, 'play') : ''} /></${Kpis}>
        <div style="margin-top:18px"><${Bars} label=${`${unit} per day`} series=${[{ name: unit === 'plays' ? 'Plays' : 'Hours' }]} format=${(v) => (unit === 'plays' ? num(Math.round(v * 10) / 10) : `${Math.round(v * 10) / 10}`)} data=${days.map((p) => ({ label: f(p.date), values: [unit === 'plays' ? p.plays : p.hours] }))} /></div>`; }}</${Load}></${Panel}>
    <${Panel} title="Health" icon="maintenance" flush class="health-list"><${Load} from=${h} rows=${7} h=${40}>${(d) => html`<${Checks} checks=${d.checks || []} />`}</${Load}></${Panel}></div>${details}</${Page}>`;
}
