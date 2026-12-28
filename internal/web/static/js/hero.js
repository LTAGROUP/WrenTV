// The artwork across the top of a page: a few titles taking turns on Home, or
// whichever title the pointer rests on everywhere else.
import { api, img } from './api.js';
import { esc, $, $$, el, toast, fmtRuntime } from './ui.js';
import { ic } from './kit.js';
import { canStream } from './app.js';
import { remember, entryFor, resumeAt, timeLeft, comingDay, epLabel, play, playAny, tmdbPage, nextFor } from './cards.js';

// ---------------------------------------------------------------- logos

// Titles the server doesn't have are asked after thirty at a time.
const logos = new Map(), asked = new Set();
let pending = [], sending = false;
async function wantLogo(id) {
  if (logos.has(id) || asked.has(id)) return;
  asked.add(id);
  pending.push(id);
  if (sending) return;
  sending = true;
  await new Promise((ok) => setTimeout(ok, 60)); // let the rest of the row ask
  while (pending.length) {
    const batch = pending.splice(0, 30);
    try {
      const got = await api('/api/discover/logos?ids=' + encodeURIComponent(batch.join(',')));
      for (const id of batch) id in got ? logos.set(id, got[id]) : asked.delete(id);
    } catch { batch.forEach((id) => asked.delete(id)); }
  }
  sending = false;
  for (const h of heroes) h.logoCame();
}
const heroes = new Set();

// ---------------------------------------------------------------- entries

const score = (r) => (r > 0 ? `★ ${r.toFixed(1)}` : '');
export function heroEntry(x) {
  if (!x) return null;
  if (x.hero) return x;
  const it = x.kind ? x : x.item;
  if (it) {
    remember(it);
    const ep = it.kind === 'episode';
    return { hero: true, key: it.id, title: ep ? it.showTitle || it.title : it.title, logo: ep ? null : it.logoPath, item: it, overview: it.overview,
      meta: [ep && `${epLabel(it)} · ${it.title}`, it.year, it.contentRating, it.genres?.[0], fmtRuntime(it.runtimeMin), score(it.rating)].filter(Boolean).join(' · '),
      backdrop: it.backdropPath || x.backdropPath || it.stillPath, coming: x.comingSoon ? comingDay(x.availableOn) : null };
  }
  if (x.mediaType === 'collection') return { hero: true, key: `collection:${x.id}`, title: x.name, meta: `${x.itemCount || 0} title${x.itemCount === 1 ? '' : 's'}`, overview: x.description, backdrop: x.backdropPath, href: `/collection/${x.id}` };
  remember(x);
  return { hero: true, key: `${x.mediaType}:${x.tmdbId}`, title: x.title, view: x, overview: x.overview, backdrop: x.backdropPath,
    meta: [x.year, x.mediaType === 'show' ? 'Series' : 'Movie', score(x.rating)].filter(Boolean).join(' · '), coming: x.comingSoon ? comingDay(x.availableOn) : null };
}

export const soonPill = (day) => `<span class="pill-soon">${ic.clock}Coming soon${day ? ` · ${esc(day)}` : ''}</span>`;
// How far through something is, inside its Resume button.
export const resumeBar = (p) => (p && timeLeft(p) ? `<span class="left"><i style="--p:${Math.min(100, (p.position / p.duration) * 100)}%"></i>${timeLeft(p)}</span>` : '');

function buttons(e, next) {
  if (e.controls) return e.controls;
  if (e.href) return `<a class="btn primary lg" href="${e.href}">${ic.stack}Open collection</a>`;
  if (!e.item && !e.view) return '';
  const it = next || e.item, p = it && resumeAt(it) ? it.progress : null;
  const word = p ? 'Resume' : 'Play';
  const main = e.coming != null ? soonPill(e.coming)
    : e.item || canStream() ? `<button type="button" class="btn primary lg" data-hero-play>${ic.play}${word}${next ? ` ${epLabel(next)}` : ''}${p ? resumeBar(p) : ''}</button>` : '';
  const more = e.item ? `<a class="btn lg" href="/item/${esc(e.item.id)}">${ic.info}Details</a>`
    : canStream() ? `<a class="btn lg" href="/item/stream" data-stream-title="${e.view.tmdbId}" data-media="${esc(e.view.mediaType)}">${ic.info}Details</a>`
    : `<a class="btn lg" href="${tmdbPage(e.view)}" target="_blank" rel="noopener">${ic.info}Details</a>`;
  return main + more;
}

function words(e, label, next) {
  const logo = e.logo || logos.get(e.key);
  return `<div class="hero-in">${label ? `<div class="label">${esc(label)}</div>` : ''}
    ${logo ? `<img class="logo" src="${img(logo, 'w500')}" alt="${esc(e.title)}">` : `<h1>${esc(e.title)}</h1>`}
    ${e.meta ? `<div class="meta">${esc(e.meta)}</div>` : ''}${e.overview ? `<p class="overview">${esc(e.overview)}</p>` : ''}
    <div class="actions">${buttons(e, next)}</div></div>`;
}

const show8 = 8000;

// hero draws one over [slides]: {entry, label}. With several they take turns;
// with follow, it shows whatever card in the page the pointer rests on.
export function hero(slides, { cls = '', follow = null, fixed = false } = {}) {
  slides = slides.filter((s) => s.entry);
  if (!slides.length) return null;
  const node = el(`<section class="hero ${cls}"><div class="art"></div><div class="hero-text"></div>
    ${slides.length > 1 ? `<div class="dots">${slides.map((s, i) => `<button type="button" data-dot="${i}" aria-label="${esc(s.entry.title)}"></button>`).join('')}</div>` : ''}</section>`);
  const art = $('.art', node), box = $('.hero-text', node);
  let at = -1, cur = null, next = null, seq = 0, timer = 0, left = show8, since = 0;

  const paint = (path) => {
    const n = ++seq;
    const old = $$('div', art);
    if (!path) { for (const o of old) { o.classList.remove('on'); setTimeout(() => o.remove(), 900); } return; }
    const pic = new Image();
    pic.onload = pic.onerror = () => {
      if (n !== seq) return;
      const d = el(`<div style="background-image:url('${img(path, 'w1280')}')"></div>`);
      art.append(d);
      void d.offsetWidth;
      d.classList.add('on');
      for (const o of old) { o.classList.remove('on'); setTimeout(() => o.remove(), 900); }
    };
    pic.src = img(path, 'w1280');
  };
  const draw = () => box.replaceChildren(el(words(cur.entry, cur.label, next)));
  const set = (s) => {
    if (s.entry.key === cur?.entry.key) return;
    if (s.entry.backdrop !== cur?.entry.backdrop) paint(s.entry.backdrop);
    cur = s;
    next = null;
    draw();
    if (s.entry.view) wantLogo(s.entry.key);
    // A show's button says which episode is next.
    if (s.entry.item?.kind === 'show') setTimeout(async () => {
      if (cur !== s || !node.isConnected) return;
      const n = await nextFor(s.entry.item).catch(() => null);
      if (cur !== s || !n) return;
      next = n;
      $('.actions', box).innerHTML = buttons(s.entry, n);
    }, 300);
  };
  const turn = (i) => {
    at = (i + slides.length) % slides.length;
    set(slides[at]);
    $$('[data-dot]', node).forEach((d, k) => { d.classList.remove('on'); void d.offsetWidth; d.classList.toggle('on', k === at); d.classList.toggle('done', k < at); });
    const after = slides[(at + 1) % slides.length].entry.backdrop;
    if (after) new Image().src = img(after, 'w1280');
    left = show8;
    run();
  };
  const run = () => { clearTimeout(timer); if (slides.length < 2) return; since = Date.now(); node.classList.remove('paused'); timer = setTimeout(() => (node.isConnected ? document.hidden ? run() : turn(at + 1) : 0), left); };
  const hold = () => { if (slides.length < 2 || node.classList.contains('paused')) return; clearTimeout(timer); left = Math.max(400, left - (Date.now() - since)); node.classList.add('paused'); };
  node.addEventListener('mouseenter', hold);
  node.addEventListener('mouseleave', run);
  node.addEventListener('shown', run); // back on screen after going back to it
  node.addEventListener('click', async (e) => {
    const d = e.target.closest('[data-dot]');
    if (d) return turn(Number(d.dataset.dot));
    const b = e.target.closest('[data-hero-play]');
    if (!b) return;
    b.disabled = true;
    try { next ? await play(next.id) : await playAny(cur.entry.item || cur.entry.view); } catch (x) { toast(x.message); }
    b.disabled = false;
  });
  // Swiped, on a phone.
  let x0 = null;
  node.addEventListener('touchstart', (e) => { x0 = e.touches[0].clientX; }, { passive: true });
  node.addEventListener('touchend', (e) => { const dx = e.changedTouches[0].clientX - x0; if (slides.length > 1 && Math.abs(dx) > 50) turn(at + (dx < 0 ? 1 : -1)); }, { passive: true });

  if (follow && !fixed && matchMedia('(hover: hover)').matches) {
    let resting = 0;
    const rest = (e) => {
      const entry = heroEntry(entryFor(e.target.closest?.('.card, .coll')));
      clearTimeout(resting);
      if (!entry?.backdrop) return;
      if (entry.view) wantLogo(entry.key);
      // Skimming along a row shouldn't flash every title past.
      resting = setTimeout(() => set({ entry, label: cur?.label }), 220);
    };
    follow.addEventListener('mouseover', rest);
    follow.addEventListener('focusin', rest);
  }
  const self = { node, logoCame() { if (!node.isConnected && at >= 0) return heroes.delete(self); if (cur && !cur.entry.logo && logos.get(cur.entry.key) && !$('.logo', box)) draw(), next && ($('.actions', box).innerHTML = buttons(cur.entry, next)); } };
  heroes.add(self);
  if (slides.length > 1) turn(0); else { at = 0; set(slides[0]); }
  node.setHero = set;
  return node;
}
