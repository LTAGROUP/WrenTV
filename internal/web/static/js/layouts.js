// Pages built from the server's layout rows (Home, Movies, TV Shows and each
// library), hub pages, and the editor that picks a page's rows.
import { api, img, ApiError } from './api.js';
import { esc, $, $$, el, toast } from './ui.js';
import { ic, menu, linkRow, section, emptyState } from './kit.js';
import { setTitle, isAdmin, isKids, canStream, getLibraries, render } from './app.js';
import { posterCard, titleCard, wideCard, moreCard, shelf, lazyImg, endless, measure } from './cards.js';
import { hero, heroEntry } from './hero.js';
import { serviceTile, dress } from './service.js';

const uniq = (list, key) => {
  const seen = new Set();
  return (list || []).filter((x) => { const k = key(x); return seen.has(k) ? false : seen.add(k); });
};
const titleKey = (v) => v.mediaType + v.tmdbId;
const byId = (i) => i.id;
const pageRows = 6;

// ---------------------------------------------------------------- rows

// A hub's tile: its artwork with the name over it, or a service's mark.
function hubTile(h, logos) {
  const href = `/hub/${encodeURIComponent(h.id)}`;
  if (logos && h.logoPath) return serviceTile(h, href);
  return `<a class="tile" href="${href}">${h.backdropPath ? lazyImg(img(h.backdropPath, 'w500')) : ''}<b>${esc(h.name)}</b></a>`;
}

// drawRows draws each row the way its kind asks. A collection's or hub's row
// ends in a card that opens the rest of it.
export function drawRows(rows) {
  return rows.map((row) => {
    let cards;
    switch (row.kind) {
      case 'landscape': cards = uniq(row.items, byId).map((it) => wideCard(it, { row: row.id === 'continue' ? 'continue' : '' })); break;
      case 'hubs': cards = uniq(row.hubs, byId).map((h) => hubTile(h, row.style === 'logos')); break;
      case 'titles': cards = uniq(row.titles, titleKey).map((v, n) => titleCard(v, { rank: row.ranked && n < 10 ? n + 1 : 0 })); break;
      default: cards = [...uniq(row.items, byId).map((it) => posterCard(it, { row: row.id === 'watchlist' ? 'watchlist' : '' })), ...uniq(row.missing, titleKey).map((v) => titleCard(v))];
    }
    if (!cards.length) return '';
    let href = row.id === 'watchlist' ? '/watchlist' : '';
    if (row.collection) {
      href = `/collection/${row.collection.id}`;
      if (row.more) cards.push(moreCard('View all', href));
    } else if (row.hubId) {
      href = `/hub/${encodeURIComponent(row.hubId)}`;
      cards.push(moreCard(`Open ${row.title}`, href));
    }
    return shelf(row.title, cards.join(''), { href, sub: row.subtitle || '' });
  }).join('');
}

// Everything there is, then the genres, right under Continue Watching.
function browseRow(rows, title, href) {
  const all = rows.flatMap((r) => r.items || r.titles || []).filter((x) => x.posterPath), fan = uniq(all, (x) => x.posterPath).slice(0, 6);
  const genres = rows.find((r) => r.id.startsWith('category:genres'))?.hubs || [];
  return `<section class="shelf"><div class="shelf-head"><h2>Browse</h2><div class="arrows"><button type="button" class="rb" data-dir="-1" aria-label="Scroll left">${ic.back}</button><button type="button" class="rb" data-dir="1" aria-label="Scroll right">${ic.fwd}</button></div></div>
    <div class="row"><a class="tile all" href="${href}"><span class="fan">${fan.map((x) => `<img src="${img(x.posterPath, 'w185')}" alt="" loading="lazy">`).join('')}</span><b>${esc(title)}${ic.fwd}</b></a>${genres.map((h) => hubTile(h)).join('')}</div></section>`;
}

// What a page's hero turns through: what's part watched, then what's trending.
function slides(rows, scope) {
  const out = [];
  if (scope === 'home') {
    const c = rows.find((r) => r.id === 'continue')?.items?.find((i) => i.backdropPath || i.stillPath);
    if (c) out.push({ entry: heroEntry(c), label: 'Continue watching' });
  }
  const trend = rows.find((r) => /trending/i.test(r.id) && r.titles?.length) || rows.find((r) => r.kind === 'titles' && r.titles?.length > 2);
  const label = trend && /trending/i.test(trend.id) ? (scope === 'movies' ? 'Trending movies' : scope === 'shows' ? 'Trending series' : 'Trending this week') : trend?.title;
  for (const v of uniq(trend?.titles, titleKey).filter((x) => x.backdropPath).slice(0, 6 - out.length)) out.push({ entry: heroEntry(v), label });
  if (out.length < 3) {
    const have = new Set(out.map((s) => s.entry.key));
    const rest = uniq(rows.filter((r) => r.id !== 'continue' && r.kind !== 'landscape').flatMap((r) => (r.items || []).map((i) => ({ i, t: r.title }))), (x) => x.i.id).filter((x) => x.i.backdropPath && x.i.kind !== 'episode' && !have.has(x.i.id));
    for (const x of rest.slice(0, 6 - out.length)) out.push({ entry: heroEntry(x.i), label: x.t });
  }
  return out;
}

// viewLayoutPage draws scope's rows under a hero. Servers from before layouts
// answer 404 and get fallback instead.
export async function viewLayoutPage(scope, title, fallback, browseAll) {
  setTitle(title);
  // The page loads a few rows at a time, the rest as it's scrolled to.
  const page = (offset) => api(`/api/layouts/${scope}?limit=${pageRows}&offset=${offset}`);
  let layout;
  try { layout = await page(0); } catch (e) {
    if (e instanceof ApiError && e.status === 404) return fallback();
    throw e;
  }
  const rows = layout.rows || [];
  if (!rows.length && layout.nextOffset == null) {
    return el(`<div class="plain">${emptyState('film', 'Nothing here yet', isKids() ? 'Nothing on the server is rated for this profile.' : getLibraries().length ? 'Titles appear here as they’re found.' : isAdmin() ? 'Add a library in the server’s console.' : 'Ask the server’s owner to share a library.')}</div>`);
  }
  const node = el('<div><div class="rows"></div></div>'), live = $('.rows', node);
  const home = scope === 'home';
  const top = hero(slides(rows, scope), home ? {} : { cls: 'cine', follow: live });
  if (top) node.prepend(top); else node.classList.add('plain');
  const seen = new Set();
  let html = '', browse = home ? '' : browseRow(rows, scope === 'movies' ? 'All Movies' : scope === 'shows' ? 'All TV Shows' : `All of ${title}`, browseAll);
  const add = (list) => {
    const fresh = list.filter((r) => !seen.has(r.id) && seen.add(r.id) && (home || !r.id.startsWith('category:genres')));
    if (browse && fresh[0]?.id === 'continue') { html = drawRows([fresh.shift()]) + browse; browse = ''; } else { html = browse; browse = ''; }
    live.insertAdjacentHTML('beforeend', html + drawRows(fresh));
    dress(live);
    measure(live);
  };
  add(rows);
  let next = layout.nextOffset;
  if (next != null) endless(live, async () => {
    const l = await page(next);
    next = l.nextOffset;
    add(l.rows || []);
    return next != null;
  });
  return node;
}

// viewHub is a genre, a streaming service or an admin's own hub, as shelves.
export async function viewHub(id) {
  const page = await api(`/api/hubs/${encodeURIComponent(id)}`);
  const h = page.hub;
  setTitle(h.name);
  const kind = { genre: 'Genre', service: 'Streaming service', channel: 'TV channel' }[h.kind] || 'Hub';
  const first = (page.rows || []).flatMap((r) => r.titles || r.items || []).find((x) => x.backdropPath);
  const own = { hero: true, key: `hub:${h.id}`, title: h.name, overview: h.tagline, backdrop: h.backdropPath || first?.backdropPath, controls: ' ' };
  const node = el(`<div><div class="rows">${drawRows(page.rows || []) || emptyState('stack', 'Nothing here yet', 'None of this hub’s shelves found any titles.')}</div></div>`);
  node.prepend(hero([{ entry: own, label: kind }], { cls: 'cine', follow: $('.rows', node) }));
  dress(node);
  return node;
}

// ---------------------------------------------------------------- choosing rows

export const layoutPages = () => [['home', 'Home', 'home'], ...(canStream() ? [['movies', 'Movies', 'movies'], ['shows', 'TV Shows', 'shows']] : [])];

// viewLayouts lists the pages whose rows can be chosen.
export function viewLayouts() {
  setTitle('Page layouts');
  const link = ([scope, title, icon]) => linkRow(title, `/layouts/${encodeURIComponent(scope)}?title=${encodeURIComponent(title)}`, { icon });
  const libs = getLibraries().map((l) => [`library:${l.id}`, l.name, l.type === 'shows' ? 'shows' : 'movies']);
  return el(`<div class="plain"><div class="page-head"><h1>Page layouts</h1></div><div class="pad narrow set-body">${section('Pages', layoutPages().map(link))}${libs.length ? section('Libraries', libs.map(link)) : ''}</div></div>`);
}

// viewLayoutEditor moves, hides, removes and adds one page's rows, for this
// viewer. Everyone's default is set in the server's console.
export async function viewLayoutEditor(scope) {
  scope = decodeURIComponent(scope);
  const title = new URLSearchParams(location.search).get('title') || 'Page';
  setTitle(`${title} layout`);
  let c = await api(`/api/layouts/${scope}/config?target=me`);
  const key = (e) => `${e.type}|${e.ref}`;
  const node = el('<div class="plain"></div>');
  const save = async (next) => {
    const old = c;
    c = { ...c, entries: next, custom: true };
    draw();
    try {
      await api(`/api/layouts/${scope}?target=me`, { method: 'PUT', body: { entries: next.map((e) => ({ type: e.type, ref: e.ref, hidden: !!e.hidden })) } });
      c = await api(`/api/layouts/${scope}/config?target=me`);
    } catch (e) { c = old; toast(e.message); }
    draw();
  };
  const draw = () => {
    const entries = c.entries || [];
    node.innerHTML = `<div class="page-head"><h1>${esc(title)} layout</h1><div class="chips"><button type="button" class="btn small" data-add>${ic.plus}Add a row</button>${c.custom ? '<button type="button" class="btn small" data-reset>Use the default</button>' : ''}</div></div>
      <div class="pad narrow">${entries.length ? `<div class="cardbox" data-list>${entries.map((e, i) => `<div class="sr${e.hidden ? ' off' : ''}" data-i="${i}"><span class="drag" aria-hidden="true">${ic.grip}</span>
        <div class="tx"><b>${esc(e.title || e.ref)}</b>${e.detail ? `<small>${esc(e.detail)}</small>` : ''}</div>
        <div class="end"><button type="button" class="rb sm" data-act="up" aria-label="Move up"${i ? '' : ' disabled'}>${ic.up}</button><button type="button" class="rb sm" data-act="down" aria-label="Move down"${i < entries.length - 1 ? '' : ' disabled'}>${ic.down}</button>
        <input type="checkbox" role="switch" class="tgl" aria-label="Show ${esc(e.title || e.ref)}"${e.hidden ? '' : ' checked'}><button type="button" class="rb sm" data-act="remove" aria-label="Remove">${ic.close}</button></div></div>`).join('')}</div>`
        : emptyState('rows', 'No rows', 'Add one to fill the page.')}
      <p class="small muted" style="margin:12px 4px">${c.custom ? 'Your own layout, on every device.' : c.hasDefault ? 'Showing the server’s default. Changing anything makes it your own.' : 'Showing Wren TV’s built-in layout. Changing anything makes it your own.'}</p></div>`;
    const moved = (from, to) => { const n = entries.slice(); n.splice(to, 0, n.splice(from, 1)[0]); save(n); };
    node.onclick = (ev) => {
      const t = ev.target;
      if (t.closest('[data-add]')) {
        const have = new Set(entries.map(key)), left = (c.options || []).filter((o) => !have.has(key(o)));
        return menu(t.closest('[data-add]'), left.length ? left.map((o) => ({ label: o.title || o.ref, detail: o.detail, run: () => save([...entries, o]) })) : [{ label: 'Every row is on the page', disabled: true }], { align: 'right', width: 280 });
      }
      if (t.closest('[data-reset]')) return api(`/api/layouts/${scope}?target=me`, { method: 'DELETE' }).then(() => render(), (e) => toast(e.message));
      const b = t.closest('[data-act]');
      if (!b) return;
      const i = Number(b.closest('[data-i]').dataset.i);
      if (b.dataset.act === 'up') moved(i, i - 1);
      if (b.dataset.act === 'down') moved(i, i + 1);
      if (b.dataset.act === 'remove') save(entries.filter((_, k) => k !== i));
    };
    node.onchange = (ev) => {
      const row = ev.target.closest('[data-i]');
      if (row) save(entries.map((e, k) => (k === Number(row.dataset.i) ? { ...e, hidden: !ev.target.checked } : e)));
    };
    const list = $('[data-list]', node);
    if (list) dragRows(list, moved);
  };
  draw();
  return node;
}

// dragRows moves a row by its handle, with a mouse or a finger.
function dragRows(list, moved) {
  for (const h of $$('.drag', list)) h.onpointerdown = (e) => {
    e.preventDefault();
    const row = h.closest('[data-i]'), rows = $$('[data-i]', list), from = rows.indexOf(row), y0 = e.clientY + scrollY, size = row.offsetHeight;
    let to = from;
    row.classList.add('dragging');
    h.setPointerCapture(e.pointerId);
    h.onpointermove = (m) => {
      const dy = m.clientY + scrollY - y0;
      if (m.clientY > innerHeight - 70) scrollBy(0, 9); else if (m.clientY < 90) scrollBy(0, -9);
      to = Math.max(0, Math.min(rows.length - 1, from + Math.round(dy / size)));
      row.style.transform = `translateY(${dy}px)`;
      rows.forEach((r, i) => { if (r !== row) r.style.transform = i > from && i <= to ? `translateY(${-size}px)` : i < from && i >= to ? `translateY(${size}px)` : ''; });
    };
    h.onpointerup = h.onpointercancel = () => {
      h.onpointermove = h.onpointerup = h.onpointercancel = null;
      row.classList.remove('dragging');
      for (const r of rows) r.style.transform = '';
      if (to !== from) moved(from, to);
    };
  };
}
