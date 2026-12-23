// Small SVG charts: one axis, thin marks, quiet grid, a tooltip on every mark
// and a table for whoever can't see them.
import { html, useState, useRef, useEffect, cls } from './lib.js';

export const SERIES = ['#E5603F', '#3987e5', '#c98500', '#9085e9']; // checked for colour blindness on the panel colour, in this order

function useWidth() {
  const ref = useRef(null); const [w, setW] = useState(0);
  useEffect(() => { const o = new ResizeObserver(([e]) => setW(Math.round(e.contentRect.width))); o.observe(ref.current); return () => o.disconnect(); }, []);
  return [ref, w];
}
const nice = (m) => { if (m <= 0) return 1; const p = 10 ** Math.floor(Math.log10(m)); return [1, 2, 2.5, 5, 10].map((x) => x * p).find((x) => x >= m); };
const Tip = ({ x, w, children }) => html`<div class="tip" style=${x > w / 2 ? { right: w - x + 10 + 'px' } : { left: x + 10 + 'px' }}>${children}</div>`;
const Legend = ({ series }) => series.length > 1 ? html`<div class="legend">${series.map((s, i) => html`<span><i style=${{ background: s.color || SERIES[i] }}></i>${s.name}</span>`)}</div>` : null;
const DataTable = ({ label, head, rows }) => html`<table class="sr-only"><caption>${label}</caption><thead><tr>${head.map((h) => html`<th>${h}</th>`)}</tr></thead><tbody>${rows.map((r) => html`<tr>${r.map((c) => html`<td>${c}</td>`)}</tr>`)}</tbody></table>`;

// data: [{label, tip, values: [n per series]}]; more than one series stacks.
export function Bars({ data, series = [{ name: 'Value' }], height = 160, format = (v) => v, label, every }) {
  const [ref, w] = useWidth(); const [at, setAt] = useState(null);
  const max = nice(Math.max(0, ...data.map((d) => d.values.reduce((a, b) => a + b, 0))));
  const pad = { l: 40, b: 20, t: 8 }; const iw = Math.max(0, w - pad.l), ih = height - pad.b - pad.t; const step = data.length ? iw / data.length : 0; const bw = Math.max(2, Math.min(28, step - 2));
  const skip = every || Math.max(1, Math.ceil(56 / (step || 1)));
  return html`<figure class="chart" ref=${ref} style=${{ minHeight: height + 'px' }}><${Legend} series=${series} />${w > 0 && html`<svg width=${w} height=${height} role="img" aria-label=${label} onMouseLeave=${() => setAt(null)} onMouseMove=${(e) => { const x = e.offsetX - pad.l; setAt(x < 0 ? null : Math.min(data.length - 1, Math.floor(x / step))); }}>
    ${[0, 0.5, 1].map((f) => html`<g><line x1=${pad.l} x2=${w} y1=${pad.t + ih * (1 - f)} y2=${pad.t + ih * (1 - f)} class="grid-line" /><text x=${pad.l - 8} y=${pad.t + ih * (1 - f) + 4} text-anchor="end">${format(max * f)}</text></g>`)}
    ${data.map((d, i) => { let y = pad.t + ih; const x = pad.l + i * step + (step - bw) / 2; const top = d.values.reduce((k, v, j) => (v > 0 ? j : k), -1); return html`<g opacity=${at == null || at === i ? 1 : 0.45}>${d.values.map((v, j) => { const hh = (v / max) * ih; if (hh <= 0) return null; y -= hh; const r = j === top ? Math.min(4, bw / 2, hh) : 0; const gap = j > 0 && hh > 3 ? 2 : 0; return html`<path fill=${series[j].color || SERIES[j]} d=${`M${x},${y + hh - gap}V${y + r}Q${x},${y} ${x + r},${y}H${x + bw - r}Q${x + bw},${y} ${x + bw},${y + r}V${y + hh - gap}Z`} />`; })}${i % skip === 0 && html`<text x=${x + bw / 2} y=${height - 4} text-anchor="middle">${d.label}</text>`}</g>`; })}</svg>`}
    ${at != null && data[at] && html`<${Tip} x=${pad.l + at * step + step / 2} w=${w}><b>${data[at].tip || data[at].label}</b>${series.map((s, j) => html`<span>${series.length > 1 && html`<i style=${{ background: s.color || SERIES[j] }}></i>`}${s.name}<em>${format(data[at].values[j])}</em></span>`)}</${Tip}>`}
    <${DataTable} label=${label} head=${['', ...series.map((s) => s.name)]} rows=${data.map((d) => [d.tip || d.label, ...d.values.map(format)])} /></figure>`;
}

// points: [{t, values: [n per series]}], evenly spaced in time. A sparkline when `bare`.
export function Lines({ points, series = [{ name: 'Value' }], height = 120, max: fixed, format = (v) => v, label, bare, time = (t) => new Date(t * 1000).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' }) }) {
  const [ref, w] = useWidth(); const [at, setAt] = useState(null);
  const max = fixed || nice(Math.max(0, ...points.flatMap((p) => p.values.filter((v) => v != null))));
  const pad = bare ? { l: 0, b: 2, t: 4 } : { l: 44, b: 20, t: 8 }; const iw = Math.max(0, w - pad.l - (bare ? 0 : 6)), ih = height - pad.b - pad.t;
  const X = (i) => pad.l + (points.length > 1 ? (i / (points.length - 1)) * iw : 0), Y = (v) => pad.t + ih * (1 - Math.min(1, v / max));
  const line = (j) => { let d = '', up = true; points.forEach((p, i) => { const v = p.values[j]; if (v == null) { up = true; return; } d += `${up ? 'M' : 'L'}${X(i).toFixed(1)},${Y(v).toFixed(1)}`; up = false; }); return d; };
  return html`<figure class="chart" ref=${ref} style=${{ minHeight: height + 'px' }}>${!bare && html`<${Legend} series=${series} />`}${w > 0 && points.length > 1 && html`<svg width=${w} height=${height} role="img" aria-label=${label} onMouseLeave=${() => setAt(null)} onMouseMove=${(e) => setAt(Math.max(0, Math.min(points.length - 1, Math.round(((e.offsetX - pad.l) / iw) * (points.length - 1)))))}>
    ${!bare && [0, 0.5, 1].map((f) => html`<g><line x1=${pad.l} x2=${w} y1=${Y(max * f)} y2=${Y(max * f)} class="grid-line" /><text x=${pad.l - 8} y=${Y(max * f) + 4} text-anchor="end">${format(max * f)}</text></g>`)}
    ${!bare && [0, 0.5, 1].map((f) => { const i = Math.round(f * (points.length - 1)); return html`<text x=${X(i)} y=${height - 4} text-anchor=${f === 0 ? 'start' : f === 1 ? 'end' : 'middle'}>${time(points[i].t)}</text>`; })}
    ${series.map((s, j) => html`${series.length === 1 && html`<path d=${`${line(j)}L${X(points.length - 1)},${pad.t + ih}L${X(0)},${pad.t + ih}Z`} fill=${s.color || SERIES[j]} opacity=".12" />`}<path d=${line(j)} fill="none" stroke=${s.color || SERIES[j]} stroke-width="2" stroke-linejoin="round" />`)}
    ${at != null && html`<line x1=${X(at)} x2=${X(at)} y1=${pad.t} y2=${pad.t + ih} class="cross" />${series.map((s, j) => points[at].values[j] != null && html`<circle cx=${X(at)} cy=${Y(points[at].values[j])} r="4" fill=${s.color || SERIES[j]} stroke="var(--panel)" stroke-width="2" />`)}`}</svg>`}
    ${at != null && points[at] && html`<${Tip} x=${X(at)} w=${w}><b>${time(points[at].t)}</b>${series.map((s, j) => html`<span>${series.length > 1 && html`<i style=${{ background: s.color || SERIES[j] }}></i>`}${s.name}<em>${points[at].values[j] == null ? '–' : format(points[at].values[j])}</em></span>`)}</${Tip}>`}</figure>`;
}

// items: [{label, value, note, lead}] largest first
export const Ranked = ({ items, format = (v) => v, onPick }) => { const max = Math.max(1, ...items.map((i) => i.value)); return html`<div class="ranked">${items.map((i) => { const inner = html`${i.lead}<div class="grow"><div class="top"><b>${i.label}</b><span>${format(i.value)}${i.note && html`<small> ${i.note}</small>`}</span></div><div class="bar"><i style=${{ width: (i.value / max) * 100 + '%' }}></i></div></div>`; return onPick ? html`<button type="button" class="rank" onClick=${() => onPick(i)}>${inner}</button>` : html`<div class="rank">${inner}</div>`; })}</div>`; };
// parts: [{label, value}] of one whole, at most four plus Other
export const Split = ({ parts, format = (v) => v }) => { const sum = parts.reduce((a, p) => a + p.value, 0) || 1; const color = (p, i) => p.color || SERIES[i] || '#6d6775'; return html`<div class="split"><div class="split-bar">${parts.map((p, i) => p.value > 0 && html`<i title=${`${p.label}: ${format(p.value)}`} style=${{ flex: p.value, background: color(p, i) }}></i>`)}</div><div class="legend col">${parts.map((p, i) => html`<span><i style=${{ background: color(p, i) }}></i>${p.label}<em>${format(p.value)}</em><small>${Math.round((p.value / sum) * 100)}%</small></span>`)}</div></div>`; };
// rows: 7 arrays of 24 counts, Monday first
export const HeatWeek = ({ rows, label, format = (v) => v }) => { const max = Math.max(1, ...rows.flat()); const D = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun']; return html`<div class="heat" role="img" aria-label=${label}>${rows.map((r, d) => html`<span class="d">${D[d]}</span>${r.map((v, hr) => html`<i title=${`${D[d]} ${hr}:00 · ${format(v)}`} style=${{ background: v ? `color-mix(in oklab, var(--ember) ${Math.round(18 + (v / max) * 82)}%, var(--raise))` : 'var(--raise)' }}></i>`)}`)}<span></span>${Array.from({ length: 24 }, (_, hr) => html`<span class="hr">${hr % 6 === 0 ? hr : ''}</span>`)}</div>`; };
