// Subtitles as this app draws them: their look, which is kept on this device,
// and the lines themselves over a playing video.
import { esc, $, $$, el } from './ui.js';
import { bindSegments, paintRange } from './kit.js';

// ---------------------------------------------------------------- the look

const sizes = [[0.75, 'Small', 'S'], [1, 'Medium', 'M'], [1.3, 'Large', 'L'], [1.65, 'Extra large', 'XL']];
const tints = { white: '#ffffff', yellow: '#ffe64d', grey: '#c2c2c2', cyan: '#80edff', green: '#8cf594' };
const edges = [['outline', 'Outline'], ['shadow', 'Shadow'], ['none', 'None']];
const usual = { size: 1, tint: 'white', background: 0, edge: 'outline', raised: 0 };
const KEY = 'wrentv.subtitleStyle';
export let look = { ...usual };
try { look = { ...usual, ...JSON.parse(localStorage.getItem(KEY) || '{}') }; } catch {}
const watchers = new Set();
function save(patch) {
  look = { ...look, ...patch };
  try { localStorage.setItem(KEY, JSON.stringify(look)); } catch {}
  for (const w of watchers) w();
}
const outline = Array.from({ length: 12 }, (_, i) => { const a = (i / 12) * Math.PI * 2; return `${(Math.cos(a) * 0.055).toFixed(3)}em ${(Math.sin(a) * 0.055).toFixed(3)}em .02em #000`; }).join(',');

// captionStyle is a line's look over a picture this tall.
export const captionStyle = (height) => `font-size:${(height * 0.045 * look.size).toFixed(1)}px;color:${tints[look.tint] || '#fff'};background:rgb(0 0 0 / ${look.background});text-shadow:${look.edge === 'outline' ? outline : look.edge === 'shadow' ? '.05em .07em .12em #000d' : 'none'}`;

// styleRows are the controls that change it; short for a menu.
export function styleRows(short) {
  const seg = (id, list, v) => `<div class="seg" data-st="${id}">${list.map(([k, l]) => `<button type="button" data-v="${k}" class="${String(k) === String(v) ? 'on' : ''}">${l}</button>`).join('')}</div>`;
  const range = (id, max) => `<input type="range" min="0" max="${max}" step="0.01" value="${look[id]}" data-st="${id}" aria-label="${id === 'raised' ? 'Height' : 'Background'}">`;
  const rows = [['Size', seg('size', sizes.map(([v, l, s]) => [v, short ? s : l]), look.size)],
    ['Color', `<div class="swatches" data-st="tint">${Object.entries(tints).map(([k, c]) => `<button type="button" data-v="${k}" style="--c:${c}" class="${k === look.tint ? 'on' : ''}" aria-label="${k}"></button>`).join('')}</div>`],
    ['Background', range('background', 1)], ['Edge', seg('edge', edges, look.edge)], ['Height', range('raised', 0.3)]];
  return rows.map(([t, c]) => (short ? `<div class="ln"><b>${t}</b>${c}</div>` : `<div class="sr"><div class="tx"><b>${t}</b></div><div class="end">${c}</div></div>`)).join('');
}
export function bindStyle(node) {
  for (const s of $$('.seg[data-st], .swatches[data-st]', node)) bindSegments(s, (v) => save({ [s.dataset.st]: s.dataset.st === 'size' ? Number(v) : v }));
  for (const r of $$('input[data-st]', node)) { paintRange(r); r.oninput = () => save({ [r.dataset.st]: Number(r.value) }); }
}
export const resetStyle = () => save(usual);
export const isUsual = () => Object.keys(usual).every((k) => look[k] === usual[k]);
// onLook calls back when the look changes, for as long as node is on the page.
export function onLook(node, fn) {
  const w = () => (node.isConnected ? fn() : watchers.delete(w));
  watchers.add(w);
  requestAnimationFrame(fn);
}

// ---------------------------------------------------------------- the lines

// Cues from a WebVTT file. A file still being written may end mid-cue, so the
// last block is left for the next fetch unless the file is complete.
export function parseVTT(text, complete) {
  const blocks = text.replace(/\r/g, '').split(/\n\n+/);
  if (!complete) blocks.pop();
  const time = (t) => t.trim().split(':').map(Number).reduce((acc, x) => acc * 60 + x, 0);
  const out = [];
  for (const b of blocks) {
    const lines = b.split('\n');
    const at = lines.findIndex((l) => l.includes('-->'));
    if (at < 0) continue;
    const [a, z] = lines[at].split('-->');
    const start = time(a), end = time(z.trim().split(/\s+/)[0]);
    const body = lines.slice(at + 1).join('\n').trim();
    if (body && end > start) out.push({ start, end, text: body });
  }
  return out;
}

// Only italics, bold and underline are kept of a line's own markup.
const markup = (t) => esc(t.replace(/\{\\[^}]*\}/g, '').replace(/&lrm;|&rlm;/g, '').replace(/&nbsp;/g, ' ').replace(/&amp;/g, '&').replace(/&lt;/g, '\u0001').replace(/&gt;/g, '\u0002'))
  .replace(/&lt;(\/?)([ibu])(?:\.[^&]*)?&gt;/gi, '<$1$2>').replace(/&lt;\/?[^&]*?&gt;/g, '').replace(/\u0001/g, '&lt;').replace(/\u0002/g, '&gt;');

// Captions draws a video's lines in a box over it, clear of the controls.
export class Captions {
  constructor(video, root) {
    this.video = video;
    this.root = root;
    this.box = el('<div class="capbox" aria-live="off"></div>');
    ($(".shade", root) || video).after(this.box);
    this.cues = [];
    this.shown = '';
    this.sample = '';
    onLook(this.box, () => this.draw(true));
    this.resize = new ResizeObserver(() => this.draw(true));
    this.resize.observe(root);
    this.tick = () => { if (!this.box.isConnected) return this.resize.disconnect(); this.draw(); this.raf = requestAnimationFrame(this.tick); };
    this.raf = requestAnimationFrame(this.tick);
  }
  set(cues) { this.cues = cues.slice().sort((a, b) => a.start - b.start); this.draw(true); }
  // The picture itself, inside whatever black is around it.
  picture() {
    const w = this.root.clientWidth, h = this.root.clientHeight, r = this.video.videoWidth / this.video.videoHeight || 16 / 9;
    const ph = Math.min(h, w / r);
    return { height: ph, below: (h - ph) / 2 };
  }
  draw(force) {
    const t = this.video.currentTime;
    const now = this.cues.filter((c) => c.start <= t && c.end > t).slice(-3).map((c) => c.text).join('\n') || this.sample;
    const up = !this.root.classList.contains('idle');
    const key = `${now}|${up}`;
    if (!force && key === this.shown) return;
    this.shown = key;
    if (!now) { this.box.innerHTML = ''; return; }
    const { height, below } = this.picture();
    // A small picture still needs lines that can be read.
    const size = Math.max(height, 330);
    this.box.innerHTML = `<div class="capt" style="${captionStyle(size)}">${markup(now)}</div>`;
    const base = below + height * (0.045 + look.raised);
    const bar = up ? ($('.p-bot', this.root)?.offsetHeight || 0) + 10 : 0;
    this.box.style.bottom = `${Math.round(Math.max(base, bar))}px`;
  }
  stop() { cancelAnimationFrame(this.raf); this.resize.disconnect(); this.box.remove(); }
}
