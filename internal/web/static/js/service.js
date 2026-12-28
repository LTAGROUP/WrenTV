// A streaming service's tile: its mark lifted off the square app icon it comes
// as and set on the service's own colour, or, where the icon is a picture, the
// icon with its edges carried out to fill the tile.
import { img } from './api.js';
import { esc } from './ui.js';

// Icons whose mark is neither white on a flat colour nor worth carrying out.
const special = {
  Hulu: { color: [18, 154, 87], floor: 175, gain: 3.4 },
  'Disney+': { color: [7, 90, 112], floor: 120, gain: 2 },
  'Apple TV': { color: [22, 22, 22], floor: 75, gain: 2.4, keep: true },
  'Apple TV+': { color: [22, 22, 22], floor: 75, gain: 2.4, keep: true },
  Peacock: { color: [31, 28, 29], floor: 75, gain: 2.4, keep: true },
  'Peacock Premium': { color: [31, 28, 29], floor: 75, gain: 2.4, keep: true },
};
const N = 300;
const made = new Map(); // logo path -> { kind, canvas, bg }
const rgb = (c) => `rgb(${c.map(Math.round).join(' ')})`;

function make(pic, name, tint) {
  const c = document.createElement('canvas');
  c.width = c.height = N;
  const g = c.getContext('2d', { willReadFrequently: true });
  g.fillStyle = '#fff';
  g.fillRect(0, 0, N, N);
  g.drawImage(pic, 0, 0, N, N);
  const px = g.getImageData(0, 0, N, N), d = px.data;
  const at = (x, y) => { const i = (Math.floor(y * (N - 1)) * N + Math.floor(x * (N - 1))) * 4; return [d[i], d[i + 1], d[i + 2]]; };
  const left = [0.1, 0.5, 0.88].map((y) => at(0.08, y)), right = [0.1, 0.5, 0.88].map((y) => at(0.92, y));
  const sp = special[name];
  if (sp) {
    for (let y = 0; y < N; y++) for (let x = 0; x < N; x++) {
      const i = (y * N + x) * 4, u = x / N, v = y / N;
      const inside = u > 0.07 && u < 0.95 && v > 0.1 && v < 0.9 && Math.abs(2 * u - 1) * Math.abs(2 * v - 1) < 0.55;
      const k = sp.keep ? Math.max(d[i], d[i + 1], d[i + 2]) : Math.min(d[i], d[i + 1], d[i + 2]);
      d[i + 3] = inside ? Math.max(0, Math.min(255, (k - sp.floor) * sp.gain)) : 0;
      if (!sp.keep) d[i] = d[i + 1] = d[i + 2] = 255;
    }
    g.putImageData(px, 0, 0);
    return { canvas: c, bg: rgb(sp.color) };
  }
  // A mark on white goes white on the service's colour.
  if (Math.min(...left[1], ...right[1]) >= 240) {
    for (let i = 0; i < d.length; i += 4) {
      d[i + 3] = Math.max(0, Math.min(255, (248 - Math.min(d[i], d[i + 1], d[i + 2])) * 1.7));
      d[i] = d[i + 1] = d[i + 2] = 255;
    }
    g.putImageData(px, 0, 0);
    return { canvas: c, bg: tint };
  }
  const side = (s) => `linear-gradient(${s.map(rgb).join(', ')})`;
  return { canvas: c, edges: true, bg: `${side(left)} left / 50.5% 100% no-repeat, ${side(right)} right / 50.5% 100% no-repeat` };
}

export const serviceTile = (h, href) => `<a class="tile svc" href="${href}" title="${esc(h.name)}" style="--tint:${esc(h.color || '#3a3640')}" data-logo="${esc(h.logoPath)}" data-name="${esc(h.name)}" data-tint="${esc(h.color || '#3a3640')}"><span>${esc(h.name)}</span></a>`;

// dress swaps each tile's name for its mark once the icon is here. An icon
// this page may show but not read (another address) keeps the name.
export function dress(root) {
  for (const t of root.querySelectorAll('.tile.svc[data-logo]')) {
    const path = t.dataset.logo;
    delete t.dataset.logo;
    const show = (m) => {
      if (!m) return;
      const c = document.createElement('canvas');
      c.width = c.height = N;
      c.getContext('2d').drawImage(m.canvas, 0, 0);
      c.setAttribute('role', 'img');
      c.setAttribute('aria-label', t.dataset.name);
      t.style.background = m.bg;
      t.classList.toggle('edges', !!m.edges);
      t.replaceChildren(c);
    };
    if (made.has(path)) { show(made.get(path)); continue; }
    const pic = new Image();
    pic.crossOrigin = 'anonymous';
    pic.onload = () => { let m = null; try { m = make(pic, t.dataset.name, t.dataset.tint); } catch {} made.set(path, m); show(m); };
    pic.src = img(path, 'w300');
  }
}
