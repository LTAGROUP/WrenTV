// Genres, collections, people and studios.
import { api, img } from './api.js';
import { esc, $, $$, el, toast } from './ui.js';
import { ic, emptyState } from './kit.js';
import * as ambient from './ambient.js';
import { openConsole } from './host.js';
import { setTitle, isAdmin, canStream, getLibraries } from './app.js';
import { posterCard, titleCard, collectionTile, shelf, lazyImg, endless, endlessRow, playAny } from './cards.js';
import { hero } from './hero.js';
import { pick, chip, navigate, libraryChips } from './pages.js';
import { studioTile } from './title.js';

const qs = () => new URLSearchParams(location.search);
const some = (n, one) => `${n.toLocaleString()} ${one}${n === 1 ? '' : 's'}`;

// ---------------------------------------------------------------- genres

export async function viewGenres(libId) {
  const lib = libId && getLibraries().find((l) => l.id === libId);
  setTitle(lib ? lib.name : 'Genres');
  const genres = await api('/api/genres' + (libId ? `?libraryId=${encodeURIComponent(libId)}` : ''));
  const sub = (g) => (libId ? some(g.count, lib?.type === 'shows' ? 'show' : 'movie') : [g.movies && some(g.movies, 'movie'), g.shows && some(g.shows, 'show')].filter(Boolean).join(' · '));
  return el(`<div class="plain"><div class="page-head"><h1>${esc(lib ? lib.name : 'Genres')}</h1><span class="count">${some(genres.length, 'genre')}</span>${libId ? `<div class="chips">${libraryChips(libId, 'genres')}</div>` : ''}</div>
    ${genres.length ? `<div class="tiles">${genres.map((g) => `<a class="tile" href="/genre?g=${encodeURIComponent(g.genre)}${libId ? `&lib=${libId}` : ''}">${g.backdropPath ? lazyImg(img(g.backdropPath, 'w500')) : ''}<b class="col">${esc(g.genre)}<small>${esc(sub(g))}</small></b></a>`).join('')}</div>`
      : emptyState('tag', 'No genres yet', 'Genres come from TMDB as titles are matched.')}</div>`);
}

const genreSorts = [['rating', 'Rating'], ['title', 'Title'], ['added', 'Recently added'], ['year', 'Newest'], ['year_asc', 'Oldest']];

export async function viewGenre() {
  const q = qs(), g = q.get('g') || '', lib = q.get('lib') || '', kind = q.get('kind') || '', sort = q.get('sort') || 'rating', hide = q.get('unwatched') === '1';
  setTitle(g);
  const p = new URLSearchParams({ genre: g, sort });
  if (lib) p.set('libraryId', lib);
  if (kind) p.set('kind', kind);
  if (hide) p.set('unwatched', '1');
  const res = await api('/api/genres/items?' + p);
  const node = el(`<div class="plain"><div class="page-head"><h1>${esc(g)}</h1><span class="count">${some(res.total, 'title')}</span>
    <div class="chips">${lib ? '' : [['', 'All'], ['movie', 'Movies'], ['show', 'TV Shows']].map(([k, l]) => chip(k === kind, l, `data-kind="${k}"`)).join('')}${chip(hide, 'Hide watched', 'id="hide"', hide ? 'eyeOff' : 'eye')}${pick('sort', 'Sort', genreSorts, sort)}</div></div>
    ${res.items.length ? `<div class="grid">${res.items.map((it) => posterCard(it)).join('')}</div>` : emptyState('tag', 'Nothing here')}</div>`);
  $('#sort', node).onchange = (e) => navigate('/genre', { sort: e.target.value });
  $('#hide', node).onclick = () => navigate('/genre', { unwatched: hide ? '' : '1' });
  for (const b of $$('[data-kind]', node)) b.onclick = () => navigate('/genre', { kind: b.dataset.kind });
  return node;
}

// ---------------------------------------------------------------- collections

function sourceLabel(r = {}) {
  const mt = r.mediaType === 'show' ? 'shows' : 'movies';
  return { collection: 'TMDB franchise', list: 'TMDB list', trending: `Trending ${mt}`, popular: `Popular ${mt}`, top_rated: `Top rated ${mt}`,
    now_playing: 'In theaters', upcoming: 'Coming soon', airing: 'On the air', mdblist: 'MDBList', simkl: 'Simkl', trakt: 'Trakt', bingecat: 'BingeCat', letterboxd: 'Letterboxd', anilist: 'AniList', stremio: 'Addon' }[r.source] || 'TMDB';
}
const kindLabel = (c) => (c.kind === 'manual' ? 'Hand-picked' : c.kind === 'smart' ? 'Smart' : sourceLabel(c.rules));
const fmtMD = (md) => {
  if (!md) return '';
  const [m, d] = md.split('-').map(Number);
  return new Date(2000, m - 1, d).toLocaleDateString(undefined, { month: 'short', day: 'numeric' });
};

export async function viewCollections(libId) {
  const lib = libId && getLibraries().find((l) => l.id === libId);
  setTitle(lib ? lib.name : 'Collections');
  const cs = await api('/api/collections' + (libId ? `?libraryId=${encodeURIComponent(libId)}` : ''));
  const films = cs.filter((c) => c.group === 'Franchises'), lists = cs.filter((c) => c.group !== 'Franchises');
  const grid = (list) => `<div class="colls">${list.map(collectionTile).join('')}</div>`;
  // Lists run in a row above the franchises; with only one kind, it fills the page.
  const body = films.length && lists.length ? `<div class="rows" style="margin-bottom:34px">${shelf('Lists and charts', lists.map(collectionTile).join(''), { sub: String(lists.length) })}</div>
      <div class="sect"><h2>Franchises</h2><span>${films.length}</span></div>${grid(films)}` : grid(cs);
  const node = el(`<div class="plain"><div class="page-head"><h1>${esc(lib ? lib.name : 'Collections')}</h1><span class="count">${some(cs.length, 'collection')}</span>${libId ? `<div class="chips">${libraryChips(libId, 'collections')}</div>` : ''}</div>
    ${cs.length ? body : emptyState('stack', 'No collections yet', isAdmin() ? 'Make collections in the server’s console: hand-picked, by rules, or kept up to date from TMDB.' : 'The server’s owner hasn’t made any collections yet.')}</div>`);
  // Servers that don't send posters with the list are asked for each
  // collection's first few when it's first pointed at.
  node.addEventListener('mouseover', async (e) => {
    const a = e.target.closest('.coll');
    if (!a || a.dataset.asked || $('.fan', a)) return;
    a.dataset.asked = '1';
    const d = await api(`/api${a.getAttribute('href').replace('/collection/', '/collections/')}?limit=3`).catch(() => null);
    const posters = (d?.entries || []).map((v) => v.posterPath).filter(Boolean);
    if (posters.length) { const fan = el(`<span class="fan">${posters.map((p) => `<img src="${img(p, 'w185')}" alt="">`).join('')}</span>`); $('.pic', a).append(fan); void fan.offsetWidth; }
  });
  return node;
}

const collSorts = [['', 'Collection order'], ['title', 'Title'], ['added', 'Recently added'], ['year', 'Year (newest)'], ['year_asc', 'Year (oldest)'], ['rating', 'Rating']];
const collPage = 40;

export async function viewCollection(id) {
  const sort = qs().get('sort') || '';
  const page = (offset) => api(`/api/collections/${id}?limit=${collPage}&offset=${offset}${sort ? `&sort=${sort}` : ''}`);
  const d = await page(0), c = d.collection, entries = d.entries || [];
  setTitle(c.name);
  const meta = [d.countLabel || some(d.total ?? entries.length, 'title'), kindLabel(c), c.visibleFrom && `Visible ${fmtMD(c.visibleFrom)} – ${fmtMD(c.visibleUntil)}`].filter(Boolean).join(' · ');
  const playable = entries.filter((v) => v.item || canStream());
  const controls = `${playable.length ? `<button type="button" class="btn primary lg" data-c="first">${ic.play}Play first</button><button type="button" class="btn lg" data-c="shuffle">${ic.shuffle}Shuffle</button>` : ''}
    ${isAdmin() && c.id.startsWith('tmdb-') ? `<button type="button" class="btn lg" data-c="keep">${ic.plus}Add to collections</button>` : ''} `;
  const node = el(`<div><div class="page-head tools"><div class="chips">${pick('sort', 'Sort', collSorts, sort)}</div><span class="count">${some(d.total ?? entries.length, 'title')}</span></div>
    ${c.syncError && isAdmin() ? `<p class="error small pad" style="margin-bottom:16px">Last sync failed: ${esc(c.syncError)}</p>` : ''}
    ${entries.length ? `<div class="grid">${entries.map((v) => titleCard(v)).join('')}</div>` : emptyState('stack', c.kind === 'tmdb' ? 'This collection is empty' : 'Nothing from your library yet', 'Titles appear as soon as the server has them.')}</div>`);
  const top = hero([{ entry: { hero: true, key: `collection:${c.id}`, title: c.name, meta, overview: c.description, backdrop: c.backdropPath || entries.find((v) => v.backdropPath)?.backdropPath, controls },
    label: c.group === 'Franchises' || c.id.startsWith('tmdb-') || c.rules?.source === 'collection' ? 'Franchise' : 'Collection' }], { cls: 'cine' });
  node.prepend(top);
  top.addEventListener('click', async (e) => {
    const b = e.target.closest('[data-c]');
    if (!b) return;
    if (b.dataset.c === 'keep') return openConsole(`/collections/new?from=collection&source=${encodeURIComponent(c.id.slice(5))}&name=${encodeURIComponent(c.name)}`);
    b.disabled = true;
    const v = b.dataset.c === 'first' ? playable[0] : playable[Math.floor(Math.random() * playable.length)];
    try { await playAny(v.item || v); } catch (x) { toast(x.message); }
    b.disabled = false;
  });
  $('#sort', node).onchange = (e) => navigate(`/collection/${id}`, { sort: e.target.value });
  const grid = $('.grid', node);
  let loaded = entries.length;
  if (grid && loaded < d.total) endless(grid, async () => {
    const add = (await page(loaded)).entries || [];
    loaded += add.length;
    grid.insertAdjacentHTML('beforeend', add.map((v) => titleCard(v)).join(''));
    return add.length > 0 && loaded < d.total;
  });
  return node;
}

// ---------------------------------------------------------------- people

const day = (d) => { const [y, m, dd] = d.split('-').map(Number); return new Date(y, m - 1, dd); };
const fmtDate = (d) => day(d).toLocaleDateString(undefined, { year: 'numeric', month: 'long', day: 'numeric' });
function ageAt(birth, end) {
  const b = day(birth), e = end ? day(end) : new Date();
  return e.getFullYear() - b.getFullYear() - (e < new Date(e.getFullYear(), b.getMonth(), b.getDate()) ? 1 : 0);
}

// viewPerson is an actor or crew member: their photo, details and biography,
// then rows of what they're in, with the part they played.
export async function viewPerson(id) {
  const p = await api(`/api/people/${id}`);
  setTitle(p.name);
  ambient.base(p.backdropPath);
  const facts = [p.birthday && `Born ${fmtDate(p.birthday)}${p.deathday ? '' : ` (age ${ageAt(p.birthday)})`}`,
    p.deathday && `Died ${fmtDate(p.deathday)}${p.birthday ? ` (aged ${ageAt(p.birthday, p.deathday)})` : ''}`, p.placeOfBirth].filter(Boolean);
  const initials = p.name.split(/\s+/).map((w) => w[0]).slice(0, 2).join('');
  const node = el(`<div class="plain"><div class="person-head"><div class="photo">${p.profilePath ? `<img src="${img(p.profilePath, 'w500')}" alt="">` : esc(initials)}</div>
    <div class="tx">${p.knownFor ? `<div class="known">${esc(p.knownFor)}</div>` : ''}<h1>${esc(p.name)}</h1>${facts.length ? `<div class="meta">${esc(facts.join(' · '))}</div>` : ''}
    ${p.biography ? `<p class="bio">${esc(p.biography)}</p>` : ''}
    <div class="person-links"><button type="button" class="link" data-more hidden>More</button>${p.imdbId ? `<a class="link" href="https://www.imdb.com/name/${esc(p.imdbId)}/" target="_blank" rel="noopener">IMDb ↗</a>` : ''}
      <a class="link" href="https://www.themoviedb.org/person/${p.id}" target="_blank" rel="noopener">TMDB ↗</a></div></div></div>
    ${p.rows?.length ? `<div class="rows">${p.rows.map((r) => shelf(r.title, r.credits.map((v) => titleCard(v)).join(''), { sub: String(r.credits.length) })).join('')}</div>` : emptyState('film', 'No movies or shows listed')}</div>`);
  const bio = $('.bio', node), more = $('[data-more]', node);
  if (bio) {
    requestAnimationFrame(() => { more.hidden = bio.scrollHeight <= bio.clientHeight + 4; });
    more.onclick = () => { more.textContent = bio.classList.toggle('open') ? 'Less' : 'More'; };
  }
  return node;
}

// ---------------------------------------------------------------- studios

export async function viewStudio(id) {
  const c = await api(`/api/companies/${id}`);
  setTitle(c.name);
  ambient.base(c.backdropPath);
  const facts = [c.headquarters, c.originCountry].filter(Boolean).join(' · ');
  const node = el(`<div class="plain"><div class="studio-head">${c.logoPath ? studioTile(c).replace(/^<a /, '<div ').replace(/href="[^"]*"/, '').replace(/<\/a>$/, '</div>') : ''}<div><h1>${esc(c.name)}</h1>${facts ? `<div class="meta">${esc(facts)}</div>` : ''}${c.description ? `<p class="bio">${esc(c.description)}</p>` : ''}</div></div>
    ${c.rows?.length ? `<div class="rows">${c.rows.map((r) => shelf(r.title, r.items.map((v) => titleCard(v)).join(''), { id: `studio-${r.id}` })).join('')}</div>` : emptyState('film', 'No movies or shows listed')}</div>`);
  for (const r of c.rows || []) {
    const row = $(`#studio-${r.id} .row`, node), have = new Set(r.items.map((v) => v.tmdbId));
    let page = 1, total = r.totalPages || 1;
    if (row && total > 1) endlessRow(row, async () => {
      const p = await api(`/api/discover/browse?${new URLSearchParams({ type: r.mediaType, sort: r.sort, company: id, page: page + 1 })}`);
      page = p.page || page + 1;
      total = p.totalPages || page;
      row.insertAdjacentHTML('beforeend', (p.items || []).filter((v) => !have.has(v.tmdbId) && have.add(v.tmdbId)).map((v) => titleCard(v)).join(''));
      return page < total;
    });
  }
  return node;
}
