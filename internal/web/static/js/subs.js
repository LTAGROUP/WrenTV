// Subtitles as this app draws them: their look, which is kept on this device,
// and the lines themselves over a playing video.
import { esc, $, $$, el } from './ui.js';
import { bindSegments, paintRange } from './kit.js';

// ---------------------------------------------------------------- the look

const sizes = [[0.4, 'Tiny', 'XXS'], [0.55, 'Extra small', 'XS'], [0.75, 'Small', 'S'], [1, 'Medium', 'M'], [1.3, 'Large', 'L'], [1.65, 'Extra large', 'XL']];
const tints = { white: '#ffffff', yellow: '#ffe64d', grey: '#c2c2c2', cyan: '#80edff', green: '#8cf594' };
const edges = [['outline', 'Outline'], ['shadow', 'Shadow'], ['none', 'None']];
// Where the lines rest: near the foot of the picture, or on the very bottom
// edge of the screen, in the black under a wide picture.
const places = [['picture', 'Picture'], ['screen', 'Screen edge']];
// hex, when set, is a color of the viewer's own in place of the tint.
const usual = { size: 1, tint: 'white', hex: '', background: 0, edge: 'outline', raised: 0, place: 'picture', bold: false };
const isHex = (v) => /^#[0-9a-f]{6}$/i.test(v);
// hexOf reads what someone typed: "f80", "#FF8800"; '' when it isn't a color.
export function hexOf(text) {
  let t = text.trim().replace(/^#/, '');
  if (/^[0-9a-f]{3}$/i.test(t)) t = [...t].map((c) => c + c).join('');
  return isHex('#' + t) ? '#' + t.toUpperCase() : '';
}
const colorOf = () => (isHex(look.hex) ? look.hex : tints[look.tint] || '#fff');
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
export const captionStyle = (height) => `font-size:${(height * 0.045 * look.size).toFixed(1)}px;font-weight:${look.bold ? 800 : 600};color:${colorOf()};background:rgb(0 0 0 / ${look.background});text-shadow:${look.edge === 'outline' ? outline : look.edge === 'shadow' ? '.05em .07em .12em #000d' : 'none'}`;

// styleRows are the controls that change it; short for a menu.
// tight is for a narrow page, where whole words don't fit.
export function styleRows(short, tight = short) {
  const seg = (id, list, v) => `<div class="seg" data-st="${id}">${list.map(([k, l]) => `<button type="button" data-v="${k}" class="${String(k) === String(v) ? 'on' : ''}">${l}</button>`).join('')}</div>`;
  const range = (id, max) => `<input type="range" min="0" max="${max}" step="0.01" value="${look[id]}" data-st="${id}" aria-label="${id === 'raised' ? 'Height' : 'Background'}">`;
  const rows = [['Size', seg('size', sizes.map(([v, l, s]) => [v, tight ? s : l]), look.size)],
    ['Bold', `<input type="checkbox" role="switch" class="tgl" data-st="bold" aria-label="Bold"${look.bold ? ' checked' : ''}>`],
    ['Color', `<div class="swatches" data-st="tint">${Object.entries(tints).map(([k, c]) => `<button type="button" data-v="${k}" style="--c:${c}" class="${!isHex(look.hex) && k === look.tint ? 'on' : ''}" aria-label="${k}"></button>`).join('')}</div>`],
    ['Custom color', `<span class="hexbox"><input type="color" data-hex="well" value="${colorOf()}" aria-label="Pick a color"><input type="text" data-hex="text" value="${esc(look.hex)}" placeholder="#FF8800" maxlength="7" spellcheck="false" autocomplete="off" aria-label="Color as a HEX code"></span>`],
    ['Background', range('background', 1)], ['Edge', seg('edge', edges, look.edge)], ['Rests on', seg('place', tight ? [['picture', 'Picture'], ['screen', 'Edge']] : places, look.place)], ['Height', range('raised', 0.3)]];
  return rows.map(([t, c]) => (short ? `<div class="ln"><b>${t}</b>${c}</div>` : `<div class="sr"><div class="tx"><b>${t}</b></div><div class="end">${c}</div></div>`)).join('');
}
export function bindStyle(node) {
  for (const s of $$('.seg[data-st], .swatches[data-st]', node)) bindSegments(s, (v) => { save({ [s.dataset.st]: s.dataset.st === 'size' ? Number(v) : v, ...(s.dataset.st === 'tint' && { hex: '' }) }); if (s.dataset.st === 'tint') hexes(); });
  const well = $('[data-hex=well]', node), text = $('[data-hex=text]', node);
  // hexes shows the color in use, in the well, the field and the swatches.
  const hexes = (typing) => {
    if (!well) return;
    well.value = colorOf();
    if (!typing) text.value = look.hex;
    for (const b of $$('.swatches [data-v]', node)) b.classList.toggle('on', !isHex(look.hex) && b.dataset.v === look.tint);
  };
  if (well) {
    well.oninput = () => { save({ hex: well.value.toUpperCase() }); hexes(); };
    text.oninput = () => { const h = hexOf(text.value); if (h && text.value.replace('#', '').length === 6) { save({ hex: h }); hexes(true); } };
    text.onchange = () => { const h = hexOf(text.value); if (h || !text.value.trim()) save({ hex: h }); hexes(); };
    text.onkeydown = (e) => { e.stopPropagation(); if (e.key === 'Enter') text.blur(); };
  }
  const bold = $('[data-st=bold]', node);
  if (bold) bold.onchange = () => save({ bold: bold.checked });
  for (const r of $$('input[type=range][data-st]', node)) { paintRange(r); r.oninput = () => save({ [r.dataset.st]: Number(r.value) }); }
}
export const resetStyle = () => save(usual);
export const isUsual = () => Object.keys(usual).every((k) => look[k] === usual[k]);
// onLook calls back when the look changes, for as long as node is on the page.
export function onLook(node, fn) {
  const w = () => (node.isConnected ? fn() : watchers.delete(w));
  watchers.add(w);
  requestAnimationFrame(fn);
}

// ---------------------------------------------------------------- moving them

const nudges = [[-1, '−1 s'], [-0.1, '−0.1 s'], [0.1, '+0.1 s'], [1, '+1 s']];

// shiftRows moves the subtitles that are on earlier or later. The server times
// them by itself; this is for when they're still a little off. get is how many
// seconds later they are, and set takes the new number.
export function shiftRows(node, get, set) {
  const draw = () => {
    const s = get();
    node.innerHTML = `<div class="time-in"><b>${s ? `${Math.abs(s).toFixed(1)} s ${s < 0 ? 'earlier' : 'later'}` : 'As they are'}</b>
      <div class="nudges">${nudges.map(([d, l]) => `<button type="button" class="btn small" data-by="${d}" aria-label="${Math.abs(d)} seconds ${d < 0 ? 'earlier' : 'later'}">${l}</button>`).join('')}</div>
      ${s ? '<button type="button" class="btn small" data-reset>Reset</button>' : ''}</div>`;
  };
  node.onclick = (e) => {
    const b = e.target.closest('button');
    if (!b) return;
    e.stopPropagation();
    const by = Number(b.dataset.by || 0);
    set(by ? Math.max(-300, Math.min(300, Math.round((get() + by) * 10) / 10)) : 0);
    draw();
    $(by ? `[data-by="${b.dataset.by}"]` : '[data-by]', node)?.focus({ preventScroll: true });
  };
  draw();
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
    // How many seconds later the viewer has moved them.
    this.shift = 0;
    this.shown = '';
    this.sample = '';
    onLook(this.box, () => this.draw(true));
    this.resize = new ResizeObserver(() => this.draw(true));
    this.resize.observe(root);
    this.tick = () => { if (!this.box.isConnected) return this.resize.disconnect(); this.draw(); this.raf = requestAnimationFrame(this.tick); };
    this.raf = requestAnimationFrame(this.tick);
  }
  set(cues) { this.cues = cues.slice().sort((a, b) => a.start - b.start); this.draw(true); }
  // agrees tells whether a newer copy has the line showing about now where this one does.
  agrees(cues) {
    if (!this.cues.length) return true;
    if (cues.length !== this.cues.length) return false;
    const i = Math.max(0, this.cues.findLastIndex((c) => c.start <= this.video.currentTime - this.shift));
    return Math.abs(this.cues[i].start - cues[i].start) < 0.2;
  }
  // The picture itself, inside whatever black is around it.
  picture() {
    const w = this.root.clientWidth, h = this.root.clientHeight, r = this.video.videoWidth / this.video.videoHeight || 16 / 9;
    const ph = Math.min(h, w / r);
    return { height: ph, below: (h - ph) / 2 };
  }
  draw(force) {
    const t = this.video.currentTime - this.shift;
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
    const base = look.place === 'screen' ? height * (0.008 + look.raised) : below + height * (0.045 + look.raised);
    const bar = up ? ($('.p-bot', this.root)?.offsetHeight || 0) + 10 : 0;
    this.box.style.bottom = `${Math.round(Math.max(base, bar))}px`;
  }
  stop() { cancelAnimationFrame(this.raf); this.resize.disconnect(); this.box.remove(); }
}
