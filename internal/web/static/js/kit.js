// The pieces every page is built from: icons, menus, the little labels under
// round buttons, and settings rows.
import { esc, $, $$, el } from './ui.js';

const S = (d, extra = '') => `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"${extra}>${d}</svg>`;
const F = (d) => `<svg viewBox="0 0 24 24" fill="currentColor" aria-hidden="true">${d}</svg>`;
export const ic = {
  home: S('<path d="M4 10.5L12 4l8 6.500V19a1 1 0 01-1 1h-4.500v-5.500h-5V20H5a1 1 0 01-1-1z"/>'),
  movies: S('<rect x="3.500" y="5" width="17" height="14" rx="2.500"/><path d="M3.500 9.500h17M8 5L6.500 9.500M13 5l-1.500 4.500M18 5l-1.500 4.500"/>'),
  shows: S('<rect x="3" y="5" width="18" height="12" rx="2.500"/><path d="M8.500 20.500h7"/>'),
  live: S('<rect x="3" y="7" width="18" height="13" rx="2.500"/><path d="M8 3l4 4 4-4"/><path d="M10.500 11.200v4.600l4-2.300z" fill="currentColor"/>'),
  more: F('<circle cx="5" cy="12" r="2"/><circle cx="12" cy="12" r="2"/><circle cx="19" cy="12" r="2"/>'),
  search: S('<circle cx="11" cy="11" r="6.500"/><path d="M20 20l-4.200-4.200"/>'),
  play: F('<path d="M8 5.100v13.800a1 1 0 001.530.850l11-6.900a1 1 0 000-1.700l-11-6.900A1 1 0 008 5.100z"/>'),
  pause: F('<rect x="6" y="5" width="4.200" height="14" rx="1.200"/><rect x="13.800" y="5" width="4.200" height="14" rx="1.200"/>'),
  info: S('<circle cx="12" cy="12" r="9"/><path d="M12 11v5.500M12 7.600v.010"/>'),
  back: S('<path d="M15 5l-7 7 7 7"/>'),
  fwd: S('<path d="M9 5l7 7-7 7"/>'),
  down: S('<path d="M5 9l7 7 7-7"/>'),
  up: S('<path d="M5 15l7-7 7 7"/>'),
  arrow: S('<path d="M4 12h16M13 5l7 7-7 7"/>'),
  bookmark: S('<path d="M7 3.500h10a1 1 0 011 1V21l-6-4.300L6 21V4.500a1 1 0 011-1z"/>'),
  bookmarkOn: F('<path d="M7 3h10a1.500 1.500 0 011.500 1.500V22L12 17.400 5.500 22V4.500A1.500 1.500 0 017 3z"/>'),
  check: S('<path d="M5 12.500l4.500 4.500L19 7"/>', ' style="stroke-width:2.6"'),
  checkCircle: S('<circle cx="12" cy="12" r="9"/><path d="M8 12.300l2.700 2.700L16 9.500"/>'),
  uncheck: S('<circle cx="12" cy="12" r="9"/><path d="M9 9l6 6M15 9l-6 6"/>'),
  download: S('<path d="M12 4v11M7 10.500l5 5 5-5M5 20h14"/>'),
  settings: S('<circle cx="12" cy="12" r="3"/><path d="M12 2.800l1.200 2.900 2.700-.300 1 1.700 2.100 1.700-.500 2.700.500 2.700-2.100 1.700-1 1.700-2.700-.300L12 21.200l-1.200-2.900-2.700.300-1-1.700L5 15.200l.500-2.700L5 9.800l2.100-1.700 1-1.700 2.700.300z"/>'),
  server: S('<rect x="3.500" y="4.500" width="17" height="6.500" rx="2"/><rect x="3.500" y="13" width="17" height="6.500" rx="2"/><path d="M7.200 7.750h.010M7.200 16.250h.010"/>'),
  console: S('<path d="M4 6h16M4 12h16M4 18h16"/><circle cx="9" cy="6" r="2" fill="var(--bg-3)"/><circle cx="15" cy="12" r="2" fill="var(--bg-3)"/><circle cx="8" cy="18" r="2" fill="var(--bg-3)"/>'),
  signout: S('<path d="M14 4H6a1 1 0 00-1 1v14a1 1 0 001 1h8M10 12h10M16.500 8.500L20 12l-3.500 3.500"/>'),
  switch: S('<path d="M4 8h13M13.500 4.500L17 8l-3.500 3.500M20 16H7M10.500 12.500L7 16l3.500 3.500"/>'),
  people: S('<circle cx="9" cy="8.500" r="3.500"/><path d="M2.800 19.500a6.200 6.200 0 0112.400 0M16 5.200a3.500 3.500 0 010 6.600M17.800 14.200a6.200 6.200 0 013.400 5.300"/>'),
  person: S('<circle cx="12" cy="8.500" r="4"/><path d="M4.500 20.500a7.500 7.500 0 0115 0"/>'),
  pencil: S('<path d="M4 20l1-4.500L16.500 4l3.500 3.500L8.500 19z"/>'),
  plus: S('<path d="M12 5v14M5 12h14"/>'),
  minus: S('<circle cx="12" cy="12" r="9"/><path d="M8 12h8"/>'),
  close: S('<path d="M6 6l12 12M18 6L6 18"/>'),
  lock: F('<path d="M7 10V8a5 5 0 0110 0v2h.500A1.500 1.500 0 0119 11.500v7a1.500 1.500 0 01-1.500 1.500h-11A1.500 1.500 0 015 18.500v-7A1.500 1.500 0 016.500 10zm2.200 0h5.600V8a2.800 2.800 0 00-5.600 0z"/>'),
  stack: S('<rect x="4" y="9" width="16" height="11" rx="2"/><path d="M6.500 6h11M8.500 3h7"/>'),
  calendar: S('<rect x="3.500" y="5" width="17" height="15.500" rx="2.500"/><path d="M3.500 10h17M8 3v4M16 3v4"/>'),
  tag: S('<path d="M3.500 12V5A1.500 1.500 0 015 3.500h7l8.500 8.500-8.500 8.500z"/><circle cx="8" cy="8" r="1.200" fill="currentColor"/>'),
  sort: S('<path d="M3.500 6h10M3.500 12h7M3.500 18h4M18 5.500v13M14.800 15.300l3.200 3.200 3.200-3.200"/>'),
  eye: S('<path d="M2.500 12S6 5.500 12 5.500 21.500 12 21.500 12 18 18.500 12 18.500 2.500 12 2.500 12z"/><circle cx="12" cy="12" r="2.800"/>'),
  eyeOff: S('<path d="M4 4l16 16M9.500 6A9 9 0 0112 5.500C18 5.500 21.500 12 21.500 12a16 16 0 01-2.700 3.400M6 7.500A16 16 0 002.500 12S6 18.500 12 18.500a9 9 0 004-1"/>'),
  posters: S('<rect x="4" y="4" width="7" height="10" rx="1.500"/><rect x="14" y="4" width="6" height="7" rx="1.500"/><path d="M4 18h16"/>'),
  subs: S('<rect x="3" y="5" width="18" height="14" rx="2.500"/><path d="M7 14.500h4M14 14.500h3M7 11h2M12 11h5"/>'),
  audio: S('<path d="M3 11.200v1.600M6.600 8.700v6.600M10.200 5v14M13.800 9.800v4.400M17.400 7.200v9.600M21 11.200v1.600"/>'),
  restart: S('<path d="M4 12a8 8 0 102.600-5.900L4 8.500M4 3.500v5h5"/>'),
  refresh: S('<path d="M20 11.500a8 8 0 00-14.300-4L4 9.500M4 4.500v5h5M4 12.500a8 8 0 0014.300 4l1.700-2M20 19.500v-5h-5"/>'),
  film: S('<rect x="4" y="4" width="16" height="16" rx="2.500"/><path d="M8.500 4v16M15.500 4v16M4 9h4.500M4 15h4.500M15.500 9H20M15.500 15H20"/>'),
  versions: S('<path d="M12 3.500l9 4.700-9 4.700-9-4.700zM3 12.500l9 4.700 9-4.700M3 16.800l9 4.700 9-4.700"/>', ' style="stroke-width:1.8"'),
  shuffle: S('<path d="M3.500 7H7l9 10h4.500M3.500 17H7l2.500-2.800M13 9.800L16 7h4.500M18 4.500L20.500 7 18 9.500M18 14.500l2.500 2.500-2.500 2.500"/>'),
  clock: S('<circle cx="12" cy="12" r="9"/><path d="M12 7v5.300l3.300 2"/>'),
  tv: S('<rect x="3" y="5" width="18" height="12" rx="2.500"/><path d="M8.500 20.500h7"/>'),
  dice: S('<rect x="4" y="4" width="16" height="16" rx="4"/><path d="M8.500 8.500h.010M15.500 8.500h.010M12 12h.010M8.500 15.500h.010M15.500 15.500h.010" stroke-width="2.800"/>'),
  grip: S('<path d="M5 9h14M5 15h14"/>'),
  gauge: S('<path d="M4 17a8.500 8.500 0 1116 0M12 15l4-5"/>'),
  rows: S('<rect x="3.500" y="4.500" width="17" height="6" rx="1.500"/><rect x="3.500" y="13.500" width="17" height="6" rx="1.500"/>'),
  warn: S('<path d="M12 4l9 16H3zM12 10v4.500M12 17.300v.010"/>'),
  wand: S('<path d="M5 19L16 8M14 4v3M18.500 9.500h3M18 5l-1.500 1.500M5 19l1 1L17 9l-1-1z"/>'),
  chapters: S('<path d="M4 6h11M4 12h16M4 18h9"/>'),
  episodes: S('<rect x="3" y="5" width="13.500" height="10.500" rx="2"/><path d="M7.500 19H18a2.500 2.500 0 002.500-2.500V9"/>'),
  pip: S('<rect x="3" y="5" width="18" height="14" rx="2.500"/><rect x="12" y="11.500" width="6" height="4.500" rx="1" fill="currentColor"/>'),
  full: S('<path d="M4 9V4.500h4.500M20 9V4.500h-4.500M4 15v4.500h4.500M20 15v4.500h-4.500"/>'),
  unfull: S('<path d="M8.500 4.500V9H4M15.500 4.500V9H20M8.500 19.500V15H4M15.500 19.500V15H20"/>'),
  vol: S('<path d="M4 9.500v5h3.500L12 18.500v-13L7.500 9.500z" fill="currentColor"/><path d="M15.500 9a4.500 4.500 0 010 6M18.200 6.500a8 8 0 010 11"/>'),
  mute: S('<path d="M4 9.500v5h3.500L12 18.500v-13L7.500 9.500z" fill="currentColor"/><path d="M16 9.500l5 5M21 9.500l-5 5"/>'),
  back10: S('<path d="M4 12a8 8 0 102.600-5.900L4 8.500M4 3.500v5h5"/><text x="12.300" y="15.300" text-anchor="middle" font-size="7.600" font-weight="700" fill="currentColor" stroke="none">10</text>', ' style="stroke-width:1.7"'),
  fwd10: S('<path d="M20 12a8 8 0 11-2.600-5.900L20 8.500M20 3.500v5h-5"/><text x="11.700" y="15.300" text-anchor="middle" font-size="7.600" font-weight="700" fill="currentColor" stroke="none">10</text>', ' style="stroke-width:1.7"'),
  external: S('<path d="M14 4.500h5.500V10M19.500 4.500L11 13M18 14v4.500a1 1 0 01-1 1H5.500a1 1 0 01-1-1V7a1 1 0 011-1H10"/>'),
  trash: S('<path d="M4.500 7h15M9.500 7V4.500h5V7M6.500 7l1 13h9l1-13"/>'),
};

export const phone = () => innerWidth <= 760;
// Menus have to be inside whatever is full screen to be seen.
const layer = () => document.fullscreenElement || document.body;

// ---------------------------------------------------------------- menus

let openPop = null;
export function closeMenu() {
  const p = openPop;
  if (!p) return false;
  openPop = null;
  p.node.remove();
  p.bg?.remove();
  p.from?.classList.remove('open', 'menu-on');
  p.from?.setAttribute?.('aria-expanded', 'false');
  p.onClose?.();
  return true;
}
export const menuOpen = () => !!openPop;
document.addEventListener('pointerdown', (e) => {
  if (openPop && !openPop.node.contains(e.target) && !openPop.from?.contains?.(e.target)) closeMenu();
}, true);
addEventListener('resize', closeMenu);
addEventListener('popstate', closeMenu);
document.addEventListener('scroll', (e) => { if (openPop && !openPop.sheet && !openPop.node.contains(e.target)) closeMenu(); }, true);
document.addEventListener('keydown', (e) => {
  if (e.key === 'Escape' && openPop) { e.preventDefault(); e.stopImmediatePropagation(); const f = openPop.from; closeMenu(); f?.focus?.({ preventScroll: true }); }
}, true);

const row = (m, i, icons) => {
  if (m === '-') return '<hr>';
  if (m.head) return `<h5>${esc(m.head)}</h5>`;
  if (m.html !== undefined) return `<div data-html="${i}">${m.html}</div>`;
  return `<button type="button" class="mi${m.on ? ' on' : ''}${m.danger ? ' danger' : ''}" role="menuitem" data-i="${i}"${m.disabled ? ' aria-disabled="true"' : ''}>
    ${icons ? `<span class="ic">${m.on ? ic.check : m.icon ? ic[m.icon] || m.icon : ''}</span>` : ''}<span class="mt">${esc(m.label)}${m.detail ? `<small>${esc(m.detail)}</small>` : ''}</span>
    ${m.badge ? `<span class="new">${esc(m.badge)}</span>` : ''}${m.trail || m.sub ? `<span class="trail">${esc(m.trail || '')}${m.sub ? ic.fwd : ''}</span>` : ''}</button>`;
};

// menu opens a list by a button, or at a point: rows are {label, detail, icon,
// on, trail, danger, disabled, run, sub, keep}, '-' for a line, {head} for a
// heading, or {html, bind} for anything else. On a phone it comes up from the
// bottom. Again on the same button, it closes.
export function menu(anchor, items, { title, width = 200, cls = '', onClose, align = 'left' } = {}) {
  const at = anchor instanceof Element ? null : anchor;
  if (!at && openPop?.from === anchor) return closeMenu();
  closeMenu();
  const sheet = phone();
  const node = el(`<div class="pop ${cls}${sheet ? ' sheet' : ''}" role="menu" tabindex="-1"></div>`);
  const bg = sheet ? el('<div class="sheet-bg"></div>') : null;
  const from = at ? at.from : anchor;
  const draw = (list, heading, up) => {
    const icons = list.some((m) => m?.icon || m?.on !== undefined);
    node.innerHTML = (up ? `<button type="button" class="mi" data-up><span class="ic">${ic.back}</span><span class="mt">${esc(heading)}</span></button><hr>` : heading ? `<h4>${esc(heading)}</h4><hr>` : '')
      + list.map((m, i) => (m ? row(m, i, icons) : '')).join('');
    list.forEach((m, i) => m?.bind?.($(`[data-html="${i}"]`, node), closeMenu));
    node.onclick = (e) => {
      if (e.target.closest('[data-up]')) return draw(items, title);
      const b = e.target.closest('[data-i]');
      if (!b || b.getAttribute('aria-disabled')) return;
      const m = list[Number(b.dataset.i)];
      if (m.sub) return draw(typeof m.sub === 'function' ? m.sub() : m.sub, m.label, true);
      if (!m.keep) closeMenu();
      m.run?.(b);
    };
    place();
  };
  const place = () => {
    if (sheet) return;
    node.style.minWidth = `${width}px`;
    const r = at ? { left: at.x, right: at.x, top: at.y, bottom: at.y, width: 0 } : anchor.getBoundingClientRect();
    const w = node.offsetWidth, h = node.offsetHeight, gap = at ? 2 : 8;
    const below = innerHeight - r.bottom - gap - 10, above = r.top - gap - 10;
    const up = below < h && above > below;
    let left = align === 'right' ? r.right - w : align === 'center' ? r.left + r.width / 2 - w / 2 : r.left;
    if (at && left + w > innerWidth - 10) left = at.x - w;
    node.style.left = `${Math.max(10, Math.min(left, innerWidth - w - 10))}px`;
    node.style.maxHeight = `${Math.max(160, at ? innerHeight - 20 : up ? above : below)}px`;
    if (at) node.style.top = `${Math.max(10, Math.min(r.top + gap, innerHeight - h - 10))}px`;
    else if (up) { node.style.top = 'auto'; node.style.bottom = `${innerHeight - r.top + gap}px`; } else { node.style.bottom = 'auto'; node.style.top = `${r.bottom + gap}px`; }
    node.classList.toggle('up', up);
  };
  if (bg) { layer().append(bg); bg.onclick = closeMenu; }
  layer().append(node);
  openPop = { node, bg, from, onClose, sheet };
  from?.classList.add(at ? 'menu-on' : 'open');
  if (!at) anchor.setAttribute('aria-expanded', 'true');
  draw(items, title);
  if (at) node.focus({ preventScroll: true }); else ($('.mi.on', node) || node).focus({ preventScroll: true });
  $('.mi.on', node)?.scrollIntoView({ block: 'nearest' });
  hideTip();
  node.onkeydown = (e) => {
    if (!['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(e.key) || e.target.matches('input')) return;
    e.preventDefault();
    e.stopPropagation();
    const all = $$('.mi:not([aria-disabled])', node), i = all.indexOf(document.activeElement);
    (e.key === 'Home' ? all[0] : e.key === 'End' ? all.at(-1) : all[(i + (e.key === 'ArrowDown' ? 1 : i < 0 ? 0 : -1) + all.length) % all.length])?.focus();
  };
  return node;
}

// pickChip is a chip that opens a list of choices: [[value, label, icon?], …].
export function pickMenu(anchor, options, value, run, opts) {
  return menu(anchor, options.map(([v, label, detail]) => ({ label, detail, on: String(v) === String(value), run: () => run(v) })), opts);
}
export const pickChip = (id, options, value, { icon, caption } = {}) => `<button type="button" class="chip" id="${id}" aria-haspopup="menu">${icon ? ic[icon] : ''}${caption ? `<span class="muted">${esc(caption)}</span>` : ''}${esc(options.find(([v]) => String(v) === String(value))?.[1] || '')}<span class="chev">${ic.down}</span></button>`;

// ---------------------------------------------------------------- labels

let tip = null, tipTimer = 0, tipOn = null;
function hideTip() { clearTimeout(tipTimer); tip?.remove(); tip = tipOn = null; }
document.addEventListener('pointerover', (e) => {
  if (e.pointerType === 'touch') return;
  const b = e.target.closest?.('[data-tip]');
  if (b === tipOn) return;
  hideTip();
  if (!b || b.classList.contains('open')) return;
  tipOn = b;
  tipTimer = setTimeout(() => {
    if (!b.isConnected || openPop) return;
    tip = el(`<div class="tip-pop">${esc(b.dataset.tip)}</div>`);
    layer().append(tip);
    const r = b.getBoundingClientRect();
    const up = r.bottom + 40 > innerHeight || b.closest('.p-bot');
    tip.style.left = `${Math.max(8, Math.min(r.left + r.width / 2 - tip.offsetWidth / 2, innerWidth - tip.offsetWidth - 8))}px`;
    tip.style.top = up ? `${r.top - tip.offsetHeight - 8}px` : `${r.bottom + 8}px`;
  }, 70);
});
document.addEventListener('pointerdown', hideTip, true);
document.addEventListener('scroll', hideTip, true);

// A round button: its icon, and what it does as a label.
export const round = (icon, label, attrs = '', cls = '') => `<button type="button" class="rb ${cls}" data-tip="${esc(label)}" aria-label="${esc(label)}" ${attrs}>${ic[icon]}<small>${esc(attrs.match(/data-word="([^"]*)"/)?.[1] || label)}</small></button>`;

// ---------------------------------------------------------------- settings rows

export const section = (title, rows, { sub, foot, id } = {}) => `<section class="sec"${id ? ` id="${id}"` : ''}>${title ? `<h2>${esc(title)}${sub ? `<span>${esc(sub)}</span>` : ''}</h2>` : ''}
  <div class="cardbox">${rows.filter(Boolean).join('')}</div>${foot ? `<p class="foot">${esc(foot)}</p>` : ''}</section>`;
export const setRow = (title, detail, control = '', { icon, cls = '' } = {}) => `<div class="sr ${cls}">${icon ? ic[icon] : ''}<div class="tx"><b>${esc(title)}</b>${detail ? `<small>${esc(detail)}</small>` : ''}</div><div class="end">${control}</div></div>`;
export const linkRow = (title, href, { icon, detail, trail, attrs = '' } = {}) => `<a class="sr" href="${href}" ${attrs}>${icon ? ic[icon] : ''}<div class="tx"><b>${esc(title)}</b>${detail ? `<small>${esc(detail)}</small>` : ''}</div>${trail ? `<span class="trail">${esc(trail)}</span>` : ''}${ic.fwd.replace('<svg', '<svg class="chev"')}</a>`;
export const toggle = (id, on, label) => `<input type="checkbox" role="switch" class="tgl" id="${id}" aria-label="${esc(label)}"${on ? ' checked' : ''}>`;
export const segments = (id, options, value) => `<div class="seg" id="${id}" role="group">${options.map(([v, l]) => `<button type="button" data-v="${esc(v)}" class="${v === value ? 'on' : ''}" aria-pressed="${v === value}">${esc(l)}</button>`).join('')}</div>`;
export function bindSegments(node, run) {
  node.onclick = (e) => {
    const b = e.target.closest('[data-v]');
    if (!b || b.classList.contains('on')) return;
    for (const x of $$('[data-v]', node)) { x.classList.toggle('on', x === b); x.setAttribute('aria-pressed', x === b); }
    run(b.dataset.v);
  };
}
export const emptyState = (icon, title, text = '', extra = '') => `<div class="empty">${ic[icon] || ''}<h2>${esc(title)}</h2>${text ? `<p>${esc(text)}</p>` : ''}${extra}</div>`;
export const spinner = '<div class="loading-page"><div class="spinner"></div></div>';

// Range inputs draw how far along they are.
export const paintRange = (r) => r.style.setProperty('--v', `${((r.value - r.min) / (r.max - r.min)) * 100}%`);
document.addEventListener('input', (e) => { if (e.target.type === 'range') paintRange(e.target); }, true);
