// Cards, rows of them, and what can be done to a title: the right-click menu
// (held down on a phone) and the actions behind it.
import * as host from './host.js';
import { api, img, abs } from './api.js';
import { esc, $, $$, el, toast, fmtRuntime, fmtDuration } from './ui.js';
import { ic, menu, menuOpen } from './kit.js';
import { openPlayer } from './player.js';
import { canStream, canDownload, isAdmin, go, refresh } from './app.js';

// ---------------------------------------------------------------- what cards stand for

// Every item and TMDB title drawn, by id, so a card's menu, the hero and the
// title page can say something about it before asking the server.
const known = new Map();
export const remember = (x) => { known.set(x.kind ? x.id : `${x.mediaType}:${x.tmdbId}`, x); return x; };
export const recall = (key) => known.get(key);
export const forgetAll = () => known.clear();
const keyOf = (a) => a?.dataset.id || (a?.dataset.streamTitle ? `${a.dataset.media}:${a.dataset.streamTitle}` : a?.dataset.key);
export const entryFor = (card) => known.get(keyOf(card));

export const isWatched = (it) => (it.kind === 'show' || it.kind === 'season') ? it.childCount > 0 && !it.unwatchedCount : !!it.progress?.watched;
export const resumeAt = (it) => ((it.kind === 'movie' || it.kind === 'episode') && it.progress && it.progress.position > 30 ? it.progress.position : 0);
// Watched, and not partway through again: a rewatch can be marked as watched too.
export const isFinished = (it) => isWatched(it) && !resumeAt(it);
export const seasonName = (it) => (it.title && !/^season \d+$/i.test(it.title) ? it.title : it.seasonNumber === 0 ? 'Specials' : `Season ${it.seasonNumber}`);
export const epLabel = (it) => `S${it.seasonNumber} · E${it.episodeNumber}`;

// "52m left" for something partly watched.
export function timeLeft(p) {
  const left = p ? p.duration - p.position : 0;
  return p && p.duration > 0 && left > 60 ? `${fmtRuntime(Math.max(1, Math.round(left / 60)))} left` : '';
}

// The day something comes out, unless that's past: Today, Tomorrow or Dec 31.
export function comingDay(day) {
  const m = /^(\d{4})-(\d\d)-(\d\d)/.exec(day || '');
  if (!m) return '';
  const d = new Date(m[1], m[2] - 1, m[3]), now = new Date();
  const n = Math.round((d - new Date(now.getFullYear(), now.getMonth(), now.getDate())) / 864e5);
  if (n < 0) return '';
  return n === 0 ? 'Today' : n === 1 ? 'Tomorrow' : d.toLocaleDateString(undefined, { month: 'short', day: 'numeric', ...(d.getFullYear() === now.getFullYear() ? {} : { year: 'numeric' }) });
}

// ---------------------------------------------------------------- cards

// Images fade in once loaded instead of popping.
export const lazyImg = (src, alt = '') => `<img loading="lazy" class="loading" data-load="loaded" data-error="remove" src="${esc(src)}" alt="${esc(alt)}">`;

// setPosterSize scales posters and tiles: small, medium or large. The account
// keeps the choice; localStorage remembers it for the next page load.
export const posterSizes = [['small', 'Small'], ['medium', 'Medium'], ['large', 'Large']];
export const posterSize = () => { try { return localStorage.getItem('wren.posterSize') || 'medium'; } catch { return 'medium'; } };
export function setPosterSize(size) {
  try { size && size !== 'medium' ? localStorage.setItem('wren.posterSize', size) : localStorage.removeItem('wren.posterSize'); } catch {}
  document.documentElement.style.setProperty('--ps', { small: '.85', large: '1.25' }[size] || '1');
}

const bar = (p) => (p && p.duration && p.position >= 30 ? `<span class="bar"><i style="width:${Math.min(100, (p.position / p.duration) * 100).toFixed(1)}%"></i></span>` : '');
const tick = `<span class="tick" title="Watched">${ic.check}</span>`;
const picture = (path, title, size) => (path ? lazyImg(img(path, size), title) : `<span class="ph">${esc(title)}</span>`);
const text = (t, s, soon) => `<div class="t">${esc(t)}</div><div class="s${soon ? ' soon' : ''}">${esc(s || '')}</div>`;

export function posterCard(it, { rank, row } = {}) {
  remember(it);
  const title = it.kind === 'season' ? seasonName(it) : it.title;
  const sub = it.kind === 'show' || it.kind === 'season' ? (it.childCount ? `${it.childCount} episode${it.childCount === 1 ? '' : 's'}` : it.year) : it.kind === 'episode' ? [epLabel(it), it.showTitle].filter(Boolean).join(' · ') : it.year;
  const corner = isWatched(it) ? tick : it.unwatchedCount ? `<span class="badge">${it.unwatchedCount}</span>` : '';
  return `<a class="card" href="/item/${esc(it.id)}" data-id="${esc(it.id)}"${row ? ` data-row="${row}"` : ''}><span class="pic">${picture(it.posterPath, title)}${rank ? `<span class="rank">${rank}</span>` : ''}${corner}${bar(it.progress)}</span>${text(title, sub)}</a>`;
}

export const tmdbPage = (v) => `https://www.themoviedb.org/${v.mediaType === 'show' ? 'tv' : 'movie'}/${v.tmdbId}`;

// titleCard is a TMDB title: the library's copy when the server has it. Without
// it, streaming servers open it to play; others link to TMDB.
export function titleCard(v, { rank } = {}) {
  const soon = v.comingSoon ? (comingDay(v.availableOn) ? `At home ${comingDay(v.availableOn)}` : 'Coming soon') : '';
  if (v.item) {
    if (!v.role && !soon) return posterCard(v.item, { rank });
    remember(v.item);
  } else remember(v);
  const it = v.item;
  const sub = soon || [v.role, v.year].filter(Boolean).join(' · ');
  const r = rank ? `<span class="rank">${rank}</span>` : '';
  const seen = it ? isWatched(it) : v.watched;
  const link = it ? `href="/item/${esc(it.id)}" data-id="${esc(it.id)}"`
    : canStream() ? `href="/item/stream" data-stream-title="${v.tmdbId}" data-media="${esc(v.mediaType)}"`
    : `href="${tmdbPage(v)}" target="_blank" rel="noopener" title="Not on this server. Opens TMDB." data-key="${esc(v.mediaType)}:${v.tmdbId}"`;
  return `<a class="card${it || canStream() ? '' : ' ext'}" ${link}><span class="pic">${picture(v.posterPath, v.title)}${r}${seen ? tick : ''}${it || canStream() ? bar(it?.progress) : '<span class="not-here">Not on this server</span>'}</span>${text(v.title, sub, !!soon)}</a>`;
}

export function wideCard(it, { row } = {}) {
  remember(it);
  const title = it.kind === 'episode' ? it.showTitle || it.title : it.title;
  const sub = [it.kind === 'episode' ? `${epLabel(it)} · ${it.title}` : it.year, timeLeft(it.progress)].filter(Boolean).join(' · ');
  return `<a class="card wide" href="/item/${esc(it.id)}" data-id="${esc(it.id)}"${row ? ` data-row="${row}"` : ''}><span class="pic">${picture(it.stillPath || it.backdropPath, title, 'w780')}
    ${bar(it.progress)}<button type="button" class="go" data-play="${esc(it.id)}" tabindex="-1" aria-label="Play">${ic.play}</button></span>${text(title, sub)}</a>`;
}

// posters, when there are four, go behind the words.
export const moreCard = (label, href, sub = '', posters = []) => `<a class="card more" href="${href}"><span class="pic">${posters.length > 3 ? `<span class="mosaic">${posters.slice(0, 4).map((p) => `<img loading="lazy" data-error="remove" src="${img(p, 'w300')}" alt="">`).join('')}</span>` : ''}${ic.arrow}<span>${esc(label)}${sub ? `<small>${esc(sub)}</small>` : ''}</span></span></a>`;

export function collectionTile(c) {
  remember(Object.assign(c, { mediaType: 'collection', tmdbId: c.id }));
  const pic = c.backdropPath || c.posterPath;
  return `<a class="coll" href="/collection/${esc(c.id)}" data-key="collection:${esc(c.id)}"><span class="pic">${pic ? lazyImg(img(pic, 'w780')) : ''}
    ${c.posters?.length ? `<span class="fan">${c.posters.slice(0, 3).map((p) => `<img loading="lazy" data-error="remove" src="${img(p, 'w185')}" alt="">`).join('')}</span>` : ''}
    ${c.active === false ? '<span class="flag">Out of season</span>' : ''}</span>
    <div class="t">${esc(c.name.replace(/ Collection$/, ''))}</div><div class="s">${c.itemCount || 0} title${c.itemCount === 1 ? '' : 's'}</div></a>`;
}

// ---------------------------------------------------------------- rows

const arrows = `<div class="arrows"><button type="button" class="rb" data-dir="-1" aria-label="Scroll left">${ic.back}</button><button type="button" class="rb" data-dir="1" aria-label="Scroll right">${ic.fwd}</button></div>`;

export function shelf(title, cards, { href, sub, id, cls = '' } = {}) {
  return `<section class="shelf ${cls}"${id ? ` id="${id}"` : ''}><div class="shelf-head"><h2>${href ? `<a href="${href}">${esc(title)}${ic.fwd}</a>` : esc(title)}</h2>
    ${sub ? `<span class="sub">${esc(sub)}</span>` : ''}${arrows}</div><div class="row">${cards}</div></section>`;
}
export const skeletonShelf = (title, id, n = 8) => shelf(title, '<div class="card"><span class="pic sk"></span><div class="sk sk-line" style="width:80%"></div></div>'.repeat(n), { id });

document.addEventListener('click', (e) => {
  const b = e.target.closest('.arrows [data-dir]');
  const row = b && $('.row', b.closest('.shelf, .eps, .p-shelf'));
  row?.scrollBy({ left: Number(b.dataset.dir) * row.clientWidth * 0.85 });
});
// A row that all fits has nowhere to scroll to.
export function measure(root = document) {
  requestAnimationFrame(() => { for (const s of $$('.shelf', root)) { const r = $('.row', s); $('.arrows', s)?.classList.toggle('none', !r || r.scrollWidth <= r.clientWidth + 4); } });
}
addEventListener('resize', () => measure());

// endless keeps a grid or row filling as its end comes near. more() resolves
// false at the end; one that fails leaves a button to try again.
export function endless(after, more, { root = null } = {}) {
  const end = el('<div class="more"></div>');
  after.after(end);
  let busy = false, over = false;
  const near = () => end.isConnected && end.getBoundingClientRect().top < innerHeight + 900;
  const io = new IntersectionObserver((x) => { if (x.some((i) => i.isIntersecting)) load(); }, { root, rootMargin: '900px' });
  const load = async () => {
    if (busy || over) return;
    busy = true;
    end.innerHTML = '<div class="spinner tiny"></div>';
    try {
      do { if (await more() === false) over = true; } while (!over && near());
      end.innerHTML = '';
    } catch {
      end.innerHTML = `<button type="button" class="btn small">${ic.refresh}Couldn’t load more. Try again</button>`;
      $('button', end).onclick = () => { busy = false; load(); };
      return;
    }
    busy = false;
    if (over) { io.disconnect(); end.remove(); }
  };
  io.observe(end);
  return { stop() { over = true; io.disconnect(); end.remove(); } };
}

// endlessRow does the same for a row that scrolls sideways.
export function endlessRow(row, more) {
  let busy = false, over = false;
  const near = async () => {
    if (busy || over || !row.isConnected || row.scrollLeft + row.clientWidth < row.scrollWidth - 15 * (row.firstElementChild?.offsetWidth || 160)) return;
    busy = true;
    $('.retry', row)?.remove();
    try { if (await more() === false) over = true; } catch {
      const b = el(`<button type="button" class="card more retry"><span class="pic">${ic.refresh}<span>Couldn’t load more. Try again</span></span></button>`);
      b.onclick = () => { busy = false; near(); };
      row.append(b);
      return;
    }
    busy = false;
    near();
  };
  row.addEventListener('scroll', near, { passive: true });
  row.addEventListener('focusin', near);
  requestAnimationFrame(near);
}

// ---------------------------------------------------------------- playing

export const play = (id, opts = {}) => openPlayer(id, { resume: true, onClose: refresh, ...opts });

// Titles that aren't on the server yet are added to it on first open. One quiet
// retry: a slow or failed first answer usually clears, while a refusal (can't
// stream, unknown title) is shown as it is.
export async function addTitle(v) {
  const add = () => api('/api/streaming/titles', { method: 'POST', body: { tmdbId: Number(v.tmdbId), mediaType: v.mediaType } });
  return remember(await add().catch((ex) => (ex.status >= 400 && ex.status < 500 ? Promise.reject(ex) : add())));
}

// playAny plays a movie or episode, or a show's or season's next episode.
export async function playAny(x) {
  const it = x.kind ? x : x.item || await addTitle(x);
  if (it.kind === 'movie' || it.kind === 'episode') return play(it.id);
  const next = await nextFor(it);
  if (!next) return go('/item/' + it.id);
  return play(next.id);
}
export async function nextFor(it) {
  const d = await api('/api/items/' + it.id);
  return d.nextEpisode || (it.kind === 'season' ? (d.children || []).find((e) => !e.progress?.watched) || d.children?.[0] : null) || null;
}

document.addEventListener('click', (e) => {
  const b = e.target.closest('[data-play]');
  if (!b) return;
  e.preventDefault();
  e.stopImmediatePropagation();
  play(b.dataset.play);
}, true);

// ---------------------------------------------------------------- actions

export async function setWatchlist(it, on) {
  await api(`/api/items/${it.id}/watchlist`, { method: on ? 'PUT' : 'DELETE' });
  toast(on ? 'Added to your watchlist' : 'Removed from your watchlist');
}
export async function setWatched(it, watched) {
  await api(`/api/items/${it.id}/watched`, { method: 'POST', body: { watched } });
  toast(watched ? 'Marked as watched' : 'Marked as unwatched');
}

// findVersions asks for a fresh look for a title's streams, then says how it
// went. onChange hears of each new one.
const looking = new Set();
export async function findVersions(it, { onChange, say = toast } = {}) {
  if (looking.has(it.id)) return;
  looking.add(it.id);
  const count = async () => api(`/api/items/${it.id}/versions`).catch(() => null);
  const single = it.kind === 'movie' || it.kind === 'episode';
  const before = single ? (await count())?.versions?.length || 0 : 0;
  try {
    await api(`/api/items/${it.id}/find-versions`, { method: 'POST' });
    say('Looking for new versions…', 8000);
    if (!single) return;
    let n = before;
    for (let i = 0; i < 45; i++) {
      await new Promise((ok) => setTimeout(ok, 2000));
      const d = await count();
      if (!d) continue;
      if ((d.versions?.length || 0) !== n) { n = d.versions.length; onChange?.(d.versions); }
      if (!d.looking) break;
    }
    say(n > before ? `Found ${n - before} new version${n - before === 1 ? '' : 's'}.` : 'Nothing new was found. You have the best there is right now.', 8000);
    return n - before;
  } catch (e) {
    say(e.status === 404 || e.status === 405 ? 'This server needs an update to look for new versions.' : e.message);
  } finally { looking.delete(it.id); }
}

// Downloads: the server hands out a short-lived link to the original file (or
// stream) and the browser saves it.
export async function download(it, fileId, say = toast) {
  try {
    for (let i = 0; ; i++) {
      const r = await api(`/api/items/${it.id}/download`, { method: 'POST', body: { fileId } });
      if (r.status !== 'pending') {
        const a = document.createElement('a');
        a.href = abs(r.url);
        a.download = r.fileName || '';
        document.body.append(a);
        a.click();
        a.remove();
        return say(`Downloading ${r.fileName}`);
      }
      if (i >= 20) throw new Error('No stream found yet. Try again in a minute.');
      say(r.message || 'Finding a stream…', 6000);
      await new Promise((ok) => setTimeout(ok, 3000));
    }
  } catch (e) { say(e.message); }
}

// addToCollection lists the server's hand-picked collections, ticked where the
// title already is.
export async function addToCollection(it, anchor) {
  try {
    const [all, mine] = await Promise.all([api('/api/collections'), api(`/api/items/${it.id}/collections`)]);
    const has = new Set((mine || []).map((c) => c.id || c));
    const rows = all.filter((c) => c.kind === 'manual').map((c) => ({ label: c.name, on: has.has(c.id), run: async () => {
      try {
        await (has.has(c.id) ? api(`/api/collections/${c.id}/items/${it.id}`, { method: 'DELETE' }) : api(`/api/collections/${c.id}/items`, { method: 'POST', body: { itemIds: [it.id] } }));
        toast(has.has(c.id) ? `Removed from ${c.name}` : `Added to ${c.name}`);
      } catch (e) { toast(e.message); }
    } }));
    menu(anchor, [...rows, rows.length ? '-' : null, { label: 'New collection…', icon: 'plus', run: () => newCollection(it) }].filter(Boolean), { title: 'Add to collection', width: 240 });
  } catch (e) { toast(e.message); }
}
async function newCollection(it) {
  const { modal } = await import('./ui.js');
  const done = await modal('New collection', '<div class="field"><label>Name</label><input name="name" required maxlength="80"></div>', { ok: 'Create', onOk: async (f) => {
    const name = new FormData(f).get('name').trim();
    await api('/api/collections', { method: 'POST', body: { name, itemIds: [it.id] } });
    return name;
  } });
  if (done) toast(`Added to ${done}`);
}

// after runs an action, says what went wrong if it did, and brings the page up to date.
const after = (fn) => async () => { try { await fn(); refresh(); } catch (e) { toast(e.message); } };

// itemMenu is everything a title can have done to it.
export function itemMenu(it, { listed, row, open, onVersions, anchor } = {}) {
  const playable = it.kind === 'movie' || it.kind === 'episode', top = it.kind === 'movie' || it.kind === 'show', at = resumeAt(it);
  const out = [];
  if (playable) {
    out.push({ label: at ? `Resume from ${fmtDuration(at)}` : 'Play', icon: 'play', run: () => play(it.id) });
    if (at) out.push({ label: 'Start over', icon: 'restart', run: () => play(it.id, { resume: false, start: 0 }) });
    out.push('-');
  }
  if (!open) out.push({ label: 'Open details', icon: 'info', run: () => go('/item/' + it.id) });
  if (it.kind === 'episode') {
    if (it.showId) out.push({ label: 'Go to show', icon: 'tv', run: () => go('/item/' + it.showId) });
    if (it.parentId) out.push({ label: 'Go to season', icon: 'stack', run: () => go('/item/' + it.parentId) });
  }
  if (!open || it.kind === 'episode') out.push('-');
  if (!isFinished(it)) out.push({ label: 'Mark as watched', icon: 'checkCircle', run: after(() => setWatched(it, true)) });
  // Part way through counts too: unwatching clears where it left off.
  if (isWatched(it) || it.progress?.position > 0 || (it.kind !== 'movie' && it.kind !== 'episode' && it.childCount > (it.unwatchedCount || 0))) out.push({ label: 'Mark as unwatched', icon: 'uncheck', run: after(() => setWatched(it, false)) });
  if (top) {
    out.push({ label: listed ? 'Remove from watchlist' : 'Add to watchlist', icon: listed ? 'bookmarkOn' : 'bookmark', run: after(() => setWatchlist(it, !listed)) });
    if (isAdmin()) out.push({ label: 'Add to collection…', icon: 'plus', run: () => addToCollection(it, anchor) });
  }
  if (playable && canDownload()) out.push({ label: 'Download', icon: 'download', run: () => download(it) });
  if (canStream() && it.kind !== 'season') out.push('-', { label: it.kind === 'show' ? 'Look for new episodes and versions' : 'Look for new versions', icon: 'refresh', run: () => findVersions(it, { onChange: onVersions }) });
  if (isAdmin()) out.push('-', { label: 'Manage on the server', icon: 'console', run: () => host.openConsole('/libraries/title/' + encodeURIComponent(it.id)) });
  if (row === 'continue') out.push('-', { label: 'Remove from Continue Watching', icon: 'close', danger: true, run: after(async () => { await api(`/api/items/${it.id}/continue`, { method: 'DELETE' }); }) });
  return out;
}

const titleMenu = (v) => [
  { label: 'Open details', icon: 'info', run: () => openTitle(v) },
  { label: 'Add to watchlist', icon: 'bookmark', run: after(async () => setWatchlist(await addTitle(v), true)) },
];

function cardMenu(card, x, y) {
  const it = entryFor(card);
  if (!it || it.mediaType === 'collection' || (!it.kind && !canStream())) return false;
  const at = { x, y, from: card };
  if (!it.kind) { menu(at, titleMenu(it), { title: it.title, width: 236 }); return true; }
  const title = it.kind === 'season' ? seasonName(it) : it.title;
  const open = (listed) => menu(at, itemMenu(it, { listed, row: card.dataset.row, anchor: at }), { title, width: 236 });
  const listed = card.dataset.row === 'watchlist';
  open(listed);
  // Whether it's on the watchlist comes a moment later.
  if (!listed && (it.kind === 'movie' || it.kind === 'show')) api('/api/items/' + it.id).then((d) => { if (d.onWatchlist && menuOpen() && card.classList.contains('menu-on')) open(true); }).catch(() => {});
  return true;
}
document.addEventListener('contextmenu', (e) => {
  const card = e.target.closest?.('.card[data-id], .card[data-stream-title]');
  if (card && !e.shiftKey && cardMenu(card, e.clientX, e.clientY)) e.preventDefault();
});
// Held down on a phone, which iPhones don't call a right click.
let hold = 0, held = false;
document.addEventListener('touchstart', (e) => {
  const card = e.target.closest?.('.card[data-id], .card[data-stream-title]');
  clearTimeout(hold);
  held = false;
  if (!card || e.touches.length > 1) return;
  const t = e.touches[0];
  hold = setTimeout(() => { held = !menuOpen() && cardMenu(card, t.clientX, t.clientY); }, 480);
}, { passive: true });
for (const t of ['touchmove', 'touchend', 'touchcancel']) document.addEventListener(t, () => clearTimeout(hold), { passive: true });
document.addEventListener('click', (e) => { if (held && e.target.closest('.card')) { held = false; e.preventDefault(); e.stopImmediatePropagation(); } }, true);

// ---------------------------------------------------------------- opening a TMDB title

// openTitle shows what's known of it straight away while the server adds it.
let opening = 0;
export async function openTitle(v, card) {
  const n = ++opening, from = location.href;
  card?.classList.add('busy');
  const still = () => n === opening && location.href === from;
  const { openingPage } = await import('./title.js');
  const page = $('#page'), was = [...page.childNodes], y = scrollY;
  page.replaceChildren(el(openingPage(v)));
  scrollTo(0, 0);
  try {
    const it = await addTitle(v);
    if (still()) go('/item/' + it.id);
  } catch (ex) {
    toast(ex.message);
    if (still()) { page.replaceChildren(...was); scrollTo(0, y); }
  } finally { card?.classList.remove('busy'); }
}
document.addEventListener('click', (e) => {
  const a = e.target.closest('[data-stream-title]');
  if (!a || e.metaKey || e.ctrlKey) return;
  e.preventDefault();
  e.stopImmediatePropagation();
  openTitle(recall(`${a.dataset.media}:${a.dataset.streamTitle}`) || { tmdbId: a.dataset.streamTitle, mediaType: a.dataset.media, title: a.dataset.name || '' }, a);
}, true);

// A poster the pointer or focus rests on gets its page readied on the server
// (details, artwork, cast), so opening it doesn't wait on TMDB.
const warmed = new Set();
let settling = 0, settlingOn = null;
function settle(e) {
  const a = e.target.closest?.('[data-stream-title]');
  if (a === settlingOn) return;
  settlingOn = a;
  clearTimeout(settling);
  if (!a) return;
  const id = `${a.dataset.media === 'tv' ? 'show' : a.dataset.media}:${a.dataset.streamTitle}`;
  if (warmed.has(id)) return;
  settling = setTimeout(() => {
    warmed.add(id);
    api(`/api/discover/warm?ids=${encodeURIComponent(id)}`, { method: 'POST' }).catch(() => warmed.delete(id));
  }, 500);
}
document.addEventListener('mouseover', settle);
document.addEventListener('focusin', settle);
