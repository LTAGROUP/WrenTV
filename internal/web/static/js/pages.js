// Movies and TV Shows from TMDB, a library's titles, the watchlist, search,
// and Home on servers from before layouts.
import { api, state } from './api.js';
import { esc, $, $$, el, toast } from './ui.js';
import { ic, emptyState } from './kit.js';
import { go, setTitle, canStream, isAdmin, getLibraries, savePrefs, refresh } from './app.js';
import { posterCard, titleCard, wideCard, collectionTile, shelf, endless, isWatched, measure } from './cards.js';
import { hero, heroEntry } from './hero.js';
import { showQuery } from './shell.js';

const qs = () => new URLSearchParams(location.search);
// pick is a pill that opens a list of choices.
export const pick = (id, caption, options, value) => `<select id="${id}" data-caption="${esc(caption)}" aria-label="${esc(caption)}">${options.map(([v, l]) => `<option value="${esc(v)}"${String(v) === String(value) ? ' selected' : ''}>${esc(l)}</option>`).join('')}</select>`;
export const chip = (on, label, attr = '', icon = '') => `<button type="button" class="chip${on ? ' on' : ''}" aria-pressed="${on}" ${attr}>${icon ? ic[icon] : ''}${esc(label)}</button>`;
// Changing a choice changes the address, so going back and reloading keep it.
export function navigate(path, patch) {
  const n = qs();
  for (const [k, v] of Object.entries(patch)) v ? n.set(k, v) : n.delete(k);
  go(path + (n.toString() ? '?' + n : ''), true);
}

const needsTMDB = (what) => el(`<div class="plain">${emptyState('film', `${what} TMDB`, isAdmin() ? 'Add a TMDB API key in the server’s console.' : 'The server’s owner hasn’t set up TMDB yet.')}</div>`);

// ---------------------------------------------------------------- Home, from before layouts

export async function viewHome() {
  const home = await api(canStream() ? '/api/discover/home' : '/api/home');
  if (home.enabled === false) return needsTMDB('Discovery needs');
  if (!getLibraries().length && !canStream()) return el(`<div class="plain">${emptyState('film', 'No libraries yet', isAdmin() ? 'Add a library in the server’s console.' : 'Ask the server’s owner to share a library.')}</div>`);
  const cont = home.continueWatching || [], top = (home.hero || []).filter((v) => v.backdropPath);
  const lib = [...(home.topRated || []), ...(home.recentlyAdded || []).flatMap((s) => s.items)].filter((i) => i.backdropPath);
  const slides = [cont.find((i) => i.backdropPath || i.stillPath)].filter(Boolean).map((i) => ({ entry: heroEntry(i), label: 'Continue watching' }));
  for (const v of (top.length ? top : lib).slice(0, 5)) slides.push({ entry: heroEntry(v), label: top.length ? 'Trending this week' : 'From your library' });
  const rows = [cont.length && shelf('Continue Watching', cont.map((i) => wideCard(i, { row: 'continue' })).join('')),
    home.watchlist?.length && shelf('Watchlist', home.watchlist.map((i) => posterCard(i, { row: 'watchlist' })).join(''), { href: '/watchlist' }),
    ...(home.rows || []).map((r) => shelf(r.title, r.items.map((v, n) => titleCard(v, { rank: r.id === 'trending' && n < 10 ? n + 1 : 0 })).join(''), { href: r.collectionId ? `/collection/${r.collectionId}` : '' })),
    ...(home.collections || []).map((c) => shelf(c.collection.name, c.items.map((i) => posterCard(i)).join('') + (c.missing || []).map((v) => titleCard(v)).join(''), { href: `/collection/${c.collection.id}` })),
    ...(home.recentlyAdded || []).filter((s) => s.items.length).map((s) => shelf(`Recently Added in ${s.library.name}`, s.items.map((i) => posterCard(i)).join(''), { href: `/library/${s.library.id}?sort=added` })),
    home.recentlyWatched?.length && shelf('Recently Watched', home.recentlyWatched.map((i) => posterCard(i)).join('')),
    home.topRated?.length && shelf('Top Rated in Your Library', home.topRated.map((i) => posterCard(i)).join('')),
    ...(home.genres || []).map((g) => shelf(g.genre, g.items.map((i) => posterCard(i)).join('')))].filter(Boolean).join('');
  const node = el(`<div><div class="rows">${rows || emptyState('film', 'Nothing here yet', 'Your libraries are still being scanned.')}</div></div>`);
  const h = hero(slides);
  if (h) node.prepend(h); else node.classList.add('plain');
  return node;
}

// ---------------------------------------------------------------- everything on TMDB

const catalogSorts = [['popular', 'Popular'], ['top_rated', 'Top rated'], ['new', 'Newest']];

export async function viewCatalog(type) {
  const label = type === 'show' ? 'TV Shows' : 'Movies', path = `/${type === 'show' ? 'shows' : 'movies'}/all`;
  setTitle(label);
  const sort = qs().get('sort') || 'popular', genre = qs().get('genre') || '';
  const query = (page) => api(`/api/discover/browse?${new URLSearchParams({ type, sort, genre, page: String(page) })}`);
  const first = await query(1);
  if (!first.enabled) return needsTMDB(`${label} need`);
  const node = el(`<div class="plain"><div class="page-head"><h1>${label}</h1><div class="chips">${pick('genre', 'Genre', [['', 'All'], ...first.genres.map((g) => [g.id, g.name])], genre)}${pick('sort', 'Sort', catalogSorts, sort)}</div></div>
    ${first.items.length ? `<div class="grid">${first.items.map((v) => titleCard(v)).join('')}</div>` : emptyState('film', 'Nothing matches')}</div>`);
  $('#sort', node).onchange = (e) => navigate(path, { sort: e.target.value === 'popular' ? '' : e.target.value });
  $('#genre', node).onchange = (e) => navigate(path, { genre: e.target.value });
  const grid = $('.grid', node), seen = new Set(first.items.map((v) => v.tmdbId));
  let page = 1;
  if (grid && first.totalPages > 1) endless(grid, async () => {
    const r = await query(page + 1);
    page = r.page || page + 1;
    grid.insertAdjacentHTML('beforeend', r.items.filter((v) => !seen.has(v.tmdbId) && seen.add(v.tmdbId)).map((v) => titleCard(v)).join(''));
    return page < first.totalPages;
  });
  return node;
}

// ---------------------------------------------------------------- a library

const sorts = [['title', 'Title'], ['added', 'Recently added'], ['year', 'Year'], ['rating', 'Rating']];

// libraryChips switches between a library's titles, collections and genres.
export const libraryChips = (id, active) => {
  const l = getLibraries().find((x) => x.id === id);
  return [['all', l?.type === 'shows' ? 'TV Shows' : 'Movies'], ['collections', 'Collections'], ['genres', 'Genres']].map(([k, t]) => `<a class="chip${k === active ? ' on' : ''}" href="/library/${id}/${k}">${t}</a>`).join('');
};

const plainTitle = (t) => t.replace(/^(the|a|an)\s+/i, '');

export async function viewLibrary(id) {
  const lib = getLibraries().find((l) => l.id === id), path = `/library/${id}/all`;
  setTitle(lib?.name || 'Library');
  const sort = qs().get('sort') || 'title', genre = qs().get('genre') || '', hide = qs().get('unwatched') === '1';
  const params = new URLSearchParams({ sort, limit: '10000' });
  if (genre) params.set('genre', genre);
  if (hide) params.set('unwatched', '1');
  const [res, genres, rows] = await Promise.all([
    api(`/api/libraries/${id}/items?${params}`),
    api(`/api/genres?libraryId=${encodeURIComponent(id)}`).catch(() => []),
    genre || hide || sort !== 'title' ? [] : api(`/api/libraries/${id}/rows`).catch(() => []),
  ]);
  const noun = lib?.type === 'shows' ? 'show' : 'movie', count = (n) => `${n.toLocaleString()} ${noun}${n === 1 ? '' : 's'}`;
  const node = el(`<div class="plain"><div class="page-head"><h1>${esc(lib?.name || '')}</h1><span class="count">${count(res.total)}</span>
    <div class="chips">${libraryChips(id, 'all')}<span class="chips-gap"></span>${genres.length ? pick('genre', 'Genre', [['', 'All'], ...genres.map((g) => [g.genre, `${g.genre} (${g.count})`])], genre) : ''}
      ${chip(hide, 'Hide watched', 'id="hide"', hide ? 'eyeOff' : 'eye')}${pick('sort', 'Sort', sorts, sort)}<label class="filter">${ic.search}<input type="search" placeholder="Filter" aria-label="Filter"></label></div></div>
    ${rows.length ? `<div class="rows" style="margin-bottom:30px">${rows.map((c) => shelf(c.collection.name, c.items.map((it) => posterCard(it)).join('') + (c.missing || []).map((v) => titleCard(v)).join(''), { href: `/collection/${c.collection.id}` })).join('')}</div>` : ''}
    ${res.items.length ? `<div class="grid">${res.items.map((it) => posterCard(it)).join('')}</div>`
      : genre || hide ? emptyState('film', 'Nothing matches', 'Try a different genre, or turn off Hide watched.') : emptyState('film', 'This library is empty', 'Titles appear here as they’re found.')}</div>`);
  $('#sort', node).onchange = (e) => navigate(path, { sort: e.target.value === 'title' ? '' : e.target.value });
  $('#genre', node)?.addEventListener('change', (e) => navigate(path, { genre: e.target.value }));
  $('#hide', node).onclick = () => navigate(path, { unwatched: hide ? '' : '1' });
  const cards = $$('.grid > .card', node);
  $('.filter input', node).oninput = (e) => {
    const q = e.target.value.trim().toLowerCase();
    let n = 0;
    cards.forEach((c, i) => { const on = !q || res.items[i].title.toLowerCase().includes(q); c.hidden = !on; if (on) n++; });
    $('.count', node).textContent = q ? `${n} of ${count(res.total)}` : count(res.total);
  };
  // A to Z, once there's enough to jump through.
  if (sort === 'title' && res.items.length > 30) {
    const at = new Map();
    res.items.forEach((it, i) => { const c = plainTitle(it.title)[0]?.toUpperCase() || '#', k = /[A-Z]/.test(c) ? c : '#'; if (!at.has(k)) at.set(k, i); });
    const bar = el(`<div class="letters" role="group" aria-label="Jump to a letter">${[...at.keys()].map((k) => `<button type="button">${k}</button>`).join('')}</div>`);
    bar.onclick = (e) => { const c = cards[at.get(e.target.textContent)]; if (e.target.matches('button') && c) scrollTo({ top: c.getBoundingClientRect().top + scrollY - 110, behavior: 'smooth' }); };
    node.append(bar);
  }
  return node;
}

// ---------------------------------------------------------------- the watchlist

export async function viewWatchlist() {
  setTitle('Watchlist');
  const all = await api('/api/watchlist');
  const hide = state.prefs?.hideWatched !== false;
  const items = all.filter((it) => !hide || !isWatched(it)), movies = items.filter((it) => it.kind === 'movie'), shows = items.filter((it) => it.kind !== 'movie');
  const row = (title, list) => (list.length ? shelf(title, list.map((it) => posterCard(it, { row: 'watchlist' })).join(''), { sub: String(list.length) }) : '');
  const tools = all.length ? `<div class="chips pad">${chip(hide, 'Hide watched', 'id="hide"', hide ? 'eyeOff' : 'eye')}</div>` : '';
  const node = el(`<div><div class="rows">${tools}${row('Movies', movies)}${row('TV Shows', shows)}
    ${items.length ? '' : all.length ? emptyState('checkCircle', 'You’ve watched everything', 'Turn off Hide watched to see it all.') : emptyState('bookmark', 'Your watchlist is empty', 'Add movies and shows from their pages to find them here.')}</div></div>`);
  const first = items.find((it) => it.backdropPath), h = first && hero([{ entry: heroEntry(first), label: 'Watchlist' }], { cls: 'cine', follow: $('.rows', node) });
  if (h) node.prepend(h); else { node.classList.add('plain'); node.prepend(el(`<div class="page-head"><h1>Watchlist</h1></div>`)); }
  // Saved to the account, so every app hides the same titles.
  $('#hide', node)?.addEventListener('click', () => savePrefs({ hideWatched: !hide }).then(refresh).catch((e) => toast(e.message)));
  return node;
}

// ---------------------------------------------------------------- search

export async function viewSearch() {
  const q = qs().get('q') || '';
  setTitle('Search');
  showQuery(q);
  if (!q) return el(`<div class="plain">${emptyState('search', 'Search for a movie or show')}</div>`);
  const enc = encodeURIComponent(q);
  // Older servers list episodes too.
  const titles = api('/api/search?q=' + enc).then((l) => l.filter((it) => it.kind !== 'episode'));
  const [items, more, colls] = await Promise.all([titles, api('/api/discover/search?q=' + enc).catch(() => ({ items: [] })), api('/api/collections?q=' + enc).catch(() => [])]);
  // The library first; TMDB adds whatever the server doesn't have.
  const have = new Set(items.map((it) => it.id)), extra = (more.items || []).filter((v) => !v.item || !have.has(v.item.id));
  const here = [...items, ...extra.filter((v) => v.item).map((v) => v.item)], rest = extra.filter((v) => !v.item);
  const sect = (t, list) => (list.length ? `${t ? `<div class="sect"><h2>${t}</h2></div>` : ''}<div class="grid" style="margin-bottom:36px">${list.join('')}</div>` : '');
  const mine = here.map((it) => posterCard(it)), theirs = rest.map((v) => titleCard(v));
  const any = colls.length || mine.length || theirs.length;
  // Where everything plays, there's one list.
  const node = el(`<div class="plain">${any ? `<div class="page-head"><h1>Results for “${esc(q)}”</h1></div>
    ${colls.length ? `<div class="rows" style="margin-bottom:34px">${shelf('Collections', colls.map(collectionTile).join(''), { sub: String(colls.length) })}</div>` : ''}
    ${canStream() ? sect(colls.length ? 'Titles' : '', [...mine, ...theirs]) : sect('On this server', mine) + sect('Not on this server', theirs)}` : emptyState('search', `Nothing found for “${q}”`, 'Check the spelling, or try fewer words.')}</div>`);
  measure(node);
  return node;
}
