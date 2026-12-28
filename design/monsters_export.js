#!/usr/bin/env node
// Writes the profile monsters in monsters.js for the web player, as they are,
// and as plain shapes the apps can draw: every curve absolute, every transform applied, and the eyes marked so
// they can blink. Run it after changing a drawing:
//
//     node design/monsters_export.js
//
// A shape is [path, fill, stroke, stroke width, eye]. Paths use only M, L, C
// and Z on a 200 x 200 square. Lines have round ends and corners. `eye` is a
// place in the monster's `eyes`, the points its eyelids close toward, or -1.
const fs = require('fs'), path = require('path');
const MON = require('./monsters.js');
const root = path.dirname(__dirname);
const OUT = ['apps/ios/Wren Tv/Model/Monsters.json', 'apps/android/core/src/main/res/raw/monsters.json'];

const mul = (a, b) => [a[0] * b[0] + a[2] * b[1], a[1] * b[0] + a[3] * b[1], a[0] * b[2] + a[2] * b[3], a[1] * b[2] + a[3] * b[3],
  a[0] * b[4] + a[2] * b[5] + a[4], a[1] * b[4] + a[3] * b[5] + a[5]];
const ID = [1, 0, 0, 1, 0, 0];

function transform(t) {
  let m = ID;
  for (const [, f, v] of (t || '').matchAll(/(\w+)\(([^)]*)\)/g)) {
    const n = v.trim().split(/[\s,]+/).map(Number);
    if (f == 'rotate') {
      const r = n[0] * Math.PI / 180, [x, y] = [n[1] || 0, n[2] || 0];
      m = mul(mul(mul(m, [1, 0, 0, 1, x, y]), [Math.cos(r), Math.sin(r), -Math.sin(r), Math.cos(r), 0, 0]), [1, 0, 0, 1, -x, -y]);
    } else if (f == 'translate') m = mul(m, [1, 0, 0, 1, n[0], n[1] || 0]);
    else throw Error('transform ' + f);
  }
  return m;
}

// An SVG arc as cubics, by the formulas in the SVG specification.
function arc(x1, y1, rx, ry, phi, large, sweep, x2, y2) {
  const p = phi * Math.PI / 180, c = Math.cos(p), s = Math.sin(p), dx = (x1 - x2) / 2, dy = (y1 - y2) / 2;
  const X = c * dx + s * dy, Y = -s * dx + c * dy;
  const k = X * X / (rx * rx) + Y * Y / (ry * ry);
  if (k > 1) { rx *= Math.sqrt(k); ry *= Math.sqrt(k); }
  const q = Math.max(0, (rx * rx * ry * ry - rx * rx * Y * Y - ry * ry * X * X) / (rx * rx * Y * Y + ry * ry * X * X));
  const f = (large == sweep ? -1 : 1) * Math.sqrt(q), cx = f * rx * Y / ry, cy = -f * ry * X / rx;
  const ox = c * cx - s * cy + (x1 + x2) / 2, oy = s * cx + c * cy + (y1 + y2) / 2;
  const a = Math.atan2((Y - cy) / ry, (X - cx) / rx);
  let d = Math.atan2((-Y - cy) / ry, (-X - cx) / rx) - a;
  if (sweep && d < 0) d += 2 * Math.PI;
  if (!sweep && d > 0) d -= 2 * Math.PI;
  const n = Math.max(1, Math.ceil(Math.abs(d) / (Math.PI / 2) - 1e-6)), t = 4 / 3 * Math.tan(d / n / 4), out = [];
  const at = (u, v) => [ox + c * rx * u - s * ry * v, oy + s * rx * u + c * ry * v];
  for (let i = 0; i < n; i++) {
    const p0 = a + d * i / n, p1 = a + d * (i + 1) / n;
    out.push(['C', ...at(Math.cos(p0) - t * Math.sin(p0), Math.sin(p0) + t * Math.cos(p0)),
      ...at(Math.cos(p1) + t * Math.sin(p1), Math.sin(p1) - t * Math.cos(p1)), ...(i == n - 1 ? [x2, y2] : at(Math.cos(p1), Math.sin(p1)))]);
  }
  return out;
}

const LEN = { M: 2, L: 2, H: 1, V: 1, C: 6, S: 4, Q: 4, T: 2, A: 7, Z: 0 };

function absolute(d) {
  const out = [];
  let x = 0, y = 0, sx = 0, sy = 0, last = null;
  for (const [, op, rest] of d.matchAll(/([a-zA-Z])([^a-zA-Z]*)/g)) {
    const U = op.toUpperCase(), rel = op != U, v = [];
    let r = rest;
    while ((r = r.replace(/^[\s,]+/, ''))) {
      // An arc's two flags may be written with nothing after them.
      const flag = U == 'A' && [3, 4].includes(v.length % 7), m = r.match(flag ? /^[01]/ : /^[-+]?(\d+\.?\d*|\.\d+)(e[-+]?\d+)?/i);
      if (!m) throw Error('path ' + d);
      v.push(+m[0]); r = r.slice(m[0].length);
    }
    if (U == 'Z') { out.push(['Z']); x = sx; y = sy; last = null; continue; }
    const n = LEN[U];
    if (!n || v.length % n) throw Error('path ' + op + ' ' + d);
    for (let i = 0; i < v.length; i += n) {
      const a = v.slice(i, i + n), px = x, py = y;
      if (rel) for (let j = U == 'A' ? 5 : 0; j < n; j++) a[j] += U == 'H' ? x : U == 'V' ? y : (j - (U == 'A' ? 5 : 0)) % 2 ? y : x;
      let ctrl = null;
      if (U == 'M' && !i) { [x, y] = a; sx = x; sy = y; out.push(['M', x, y]); }
      else if (U == 'M' || U == 'L') { [x, y] = a; out.push(['L', x, y]); }
      else if (U == 'H') { x = a[0]; out.push(['L', x, y]); }
      else if (U == 'V') { y = a[0]; out.push(['L', x, y]); }
      else if (U == 'C') { out.push(['C', ...a]); ctrl = ['C', a[2], a[3]]; [x, y] = a.slice(4); }
      else if (U == 'S') { const c = last && last[0] == 'C' ? [2 * x - last[1], 2 * y - last[2]] : [x, y]; out.push(['C', ...c, ...a]); ctrl = ['C', a[0], a[1]]; [x, y] = a.slice(2); }
      else if (U == 'Q' || U == 'T') {
        const q = U == 'Q' ? a.slice(0, 2) : last && last[0] == 'Q' ? [2 * x - last[1], 2 * y - last[2]] : [x, y];
        [x, y] = a.slice(-2);
        out.push(['C', px + 2 / 3 * (q[0] - px), py + 2 / 3 * (q[1] - py), x + 2 / 3 * (q[0] - x), y + 2 / 3 * (q[1] - y), x, y]); ctrl = ['Q', ...q];
      } else if (U == 'A') { [x, y] = a.slice(5); out.push(...arc(px, py, ...a)); }
      last = ctrl;
    }
  }
  return out;
}

const round = (x, y, a, b) => `M${x - a} ${y}A${a} ${b} 0 0 1 ${x + a} ${y}A${a} ${b} 0 0 1 ${x - a} ${y}Z`;
function outline(tag, a) {
  const n = k => +(a[k] || 0);
  if (tag == 'circle') return round(n('cx'), n('cy'), n('r'), n('r'));
  if (tag == 'ellipse') return round(n('cx'), n('cy'), n('rx'), n('ry'));
  if (tag == 'path') return a.d;
  if (tag == 'rect') {
    const x = n('x'), y = n('y'), w = n('width'), h = n('height'), r = Math.min(n('rx'), w / 2, h / 2), c = `A${r} ${r} 0 0 1 `;
    return r ? `M${x + r} ${y}H${x + w - r}${c}${x + w} ${y + r}V${y + h - r}${c}${x + w - r} ${y + h}H${x + r}${c}${x} ${y + h - r}V${y + r}${c}${x + r} ${y}Z` : `M${x} ${y}h${w}v${h}h${-w}Z`;
  }
  throw Error('shape ' + tag);
}

function color(c, o) {
  if (!c || c == 'none') return '';
  let h = c.slice(1);
  if (h.length < 6) h = [...h].map(x => x + x).join('');
  const a = Math.round((h.length > 6 ? parseInt(h.slice(6), 16) : 255) * o);
  return ('#' + h.slice(0, 6) + (a < 255 ? a.toString(16).padStart(2, '0') : '')).toUpperCase();
}

function flatten(id) {
  const svg = MON.svg(id), shapes = [], eyes = [], stack = [];
  let m = ID, eye = -1, opacity = 1, first = true;
  for (const [, close, tag, attrs] of svg.matchAll(/<(\/?)(\w+)([^>]*?)\/?>/g)) {
    if (tag == 'svg') continue;
    if (close) { if (tag == 'g') [m, eye, opacity] = stack.pop(); continue; }
    const a = Object.fromEntries([...attrs.matchAll(/([\w-]+)="([^"]*)"/g)].map(x => [x[1], x[2]]));
    if (a['clip-path'] || a['fill-rule'] || a['stroke-dasharray'] || a['fill-opacity']) throw Error(id + ': not supported: ' + attrs);
    if (tag == 'g') {
      stack.push([m, eye, opacity]);
      m = mul(m, transform(a.transform)); opacity *= +(a.opacity || 1);
      if (a.class == 'ey') { const [, x, y] = a.style.match(/([-\d.]+)px ([-\d.]+)px/); eye = eyes.length; eyes.push([+x, +y].reduce((p, _, i, v) => i ? [m[0] * v[0] + m[2] * v[1] + m[4], m[1] * v[0] + m[3] * v[1] + m[5]].map(q => +q.toFixed(1)) : p, 0)); }
      continue;
    }
    if (first) { first = false; continue; } // the ground, which people choose
    const t = mul(m, transform(a.transform)), o = opacity * +(a.opacity || 1);
    const d = absolute(outline(tag, a)).map(([op, ...v]) => { let s = op; for (let i = 0; i < v.length; i += 2) s += (i ? ' ' : '') + [t[0] * v[i] + t[2] * v[i + 1] + t[4], t[1] * v[i] + t[3] * v[i + 1] + t[5]].map(q => +q.toFixed(1)).join(' '); return s; }).join('');
    shapes.push([d, color(a.fill || '#000', o), color(a.stroke, o), a.stroke ? +(a['stroke-width'] || 1) : 0, eye]);
  }
  return { shapes, eyes };
}

const all = MON.list.map(m => ({ id: m.id, name: m.name, line: m.line, color: m.bg, ...flatten(m.id) }));
const text = '[\n' + all.map(m => JSON.stringify(m)).join(',\n') + '\n]\n';
for (const f of OUT) fs.writeFileSync(path.join(root, f), text);
// The browser draws the SVG itself, so it takes the drawings as a module.
const source = fs.readFileSync(path.join(__dirname, 'monsters.js'), 'utf8').replace(/if\(typeof module.*\n?$/, 'export default MON;\n');
fs.writeFileSync(path.join(root, 'internal/web/static/js/monsters.js'), '// Generated by design/monsters_export.js from design/monsters.js. Don\'t edit.\n' + source);
if (require.main === module) console.log(all.length + ' monsters, ' + Math.round(text.length / 1024) + ' KB');
module.exports = all;
