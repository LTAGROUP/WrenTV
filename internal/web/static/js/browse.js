// Browsing beyond libraries: genres, collections, and the viewer's own settings.
import { api, img, state } from './api.js';
import * as ambient from './ambient.js';
import { esc, $, $$, el, toast, icons } from './ui.js';
import { signOut, consoleLink } from './host.js';
import { go, here, setTitle, isAdmin, getLibraries, posterCard, titleCard, lazyImg, libraryTabs, bd, shelf, bindShelves, posterSize, setPosterSize, discoverHero, bindHero } from './app.js';

const qs = () => new URLSearchParams(location.search);

// ---------------------------------------------------------------- genres

export async function viewGenres(libId) {
  const lib = libId && getLibraries().find((l) => l.id === libId);
  setTitle(lib ? lib.name : 'Genres');
  const genres = await api('/api/genres' + (libId ? `?libraryId=${encodeURIComponent(libId)}` : ''));
  const link = (g) => `/genre?g=${encodeURIComponent(g.genre)}${libId ? `&lib=${libId}` : ''}`;
  const sub = (g) => libId ? `${g.count} ${lib?.type === 'shows' ? 'shows' : 'movies'}`
    : [g.movies && `${g.movies} movie${g.movies > 1 ? 's' : ''}`, g.shows && `${g.shows} show${g.shows > 1 ? 's' : ''}`].filter(Boolean).join(' · ');
  return `<div>${libId ? libraryTabs(libId, 'genres') : '<div class="page-head"><h1>Genres</h1></div>'}
    ${genres.length ? `<div class="genre-grid">${genres.map((g) => `<a class="genre-tile" href="${link(g)}">
      ${g.backdropPath ? lazyImg(img(g.backdropPath, 'w500')) : ''}<div><b>${esc(g.genre)}</b><span>${esc(sub(g))}</span></div></a>`).join('')}</div>`
      : '<div class="empty"><h2>No genres yet</h2><p>Genres come from TMDB as titles are matched.</p></div>'}</div>`;
}

const genreSorts = [['rating', 'Rating'], ['title', 'Title'], ['added', 'Recently added'], ['year', 'Newest'], ['year_asc', 'Oldest']];

export async function viewGenre() {
  const q = qs();
  const g = q.get('g') || '';
  const lib = q.get('lib') || '';
  const kind = q.get('kind') || '';
  const sort = q.get('sort') || 'rating';
  const unwatched = q.get('unwatched') === '1';
  setTitle(g);
  const p = new URLSearchParams({ genre: g, sort });
  if (lib) p.set('libraryId', lib);
  if (kind) p.set('kind', kind);
  if (unwatched) p.set('unwatched', '1');
  const res = await api('/api/genres/items?' + p);
  const libs = getLibraries();
  const node = el(`<div><div class="page-head"><h1>${esc(g)} <span class="muted small">${res.total} titles</span></h1>
    <div class="toolbar"><button class="chip${unwatched ? ' on' : ''}" id="unwatched" aria-pressed="${unwatched}">Unwatched</button>
    ${libs.length > 1 ? `<select id="lib" data-caption="In"><option value="">All libraries</option>${libs.map((l) => `<option value="${l.id}" ${l.id === lib ? 'selected' : ''}>${esc(l.name)}</option>`).join('')}</select>` : ''}
    ${lib ? '' : `<select id="kind" data-caption="Show"><option value="">Movies & shows</option><option value="movie" ${kind === 'movie' ? 'selected' : ''}>Movies</option><option value="show" ${kind === 'show' ? 'selected' : ''}>Shows</option></select>`}
    <select id="sort" data-caption="Sort">${genreSorts.map(([k, v]) => `<option value="${k}" ${k === sort ? 'selected' : ''}>${v}</option>`).join('')}</select></div></div>
    ${res.items.length ? `<div class="grid">${res.items.map((it) => posterCard(it)).join('')}</div>` : '<div class="empty"><h2>Nothing here</h2></div>'}</div>`);
  const nav = (patch) => {
    const n = qs();
    for (const [k, v] of Object.entries(patch)) v ? n.set(k, v) : n.delete(k);
    go('/genre?' + n, true);
  };
  bindShelves(node);
  $('#sort', node).onchange = (e) => nav({ sort: e.target.value });
  $('#lib', node)?.addEventListener('change', (e) => nav({ lib: e.target.value, kind: '' }));
  $('#kind', node)?.addEventListener('change', (e) => nav({ kind: e.target.value }));
  $('#unwatched', node).onclick = () => nav({ unwatched: unwatched ? '' : '1' });
  return node;
}

// ---------------------------------------------------------------- collections

const kindLabel = (c) => c.kind === 'manual' ? 'Hand-picked' : c.kind === 'smart' ? 'Smart' : sourceLabel(c.rules);

function sourceLabel(r) {
  const mt = r.mediaType === 'show' ? 'shows' : 'movies';
  return { collection: 'TMDB franchise', list: 'TMDB list', trending: `Trending ${mt}`, popular: `Popular ${mt}`, top_rated: `Top rated ${mt}`,
    now_playing: 'In theaters', upcoming: 'Coming soon', airing: 'On the air', mdblist: 'MDBList', simkl: 'Simkl', trakt: 'Trakt' }[r.source] || 'TMDB';
}

// Simkl charts and watchlists a collection can follow.
const simklRefs = [['trending/movies/today', 'Trending movies today'], ['trending/movies/week', 'Trending movies this week'],
  ['trending/movies/month', 'Trending movies this month'], ['trending/tv/today', 'Trending shows today'], ['trending/tv/week', 'Trending shows this week'],
  ['trending/tv/month', 'Trending shows this month'], ['trending/anime/week', 'Trending anime this week'], ['trending/anime/month', 'Trending anime this month'],
  ['watchlist/plantowatch', 'My Simkl: Plan to watch'], ['watchlist/watching', 'My Simkl: Watching'], ['watchlist/completed', 'My Simkl: Completed']];

// Trakt charts and the watchlist a collection can follow.
const traktRefs = [['trending/movies', 'Trending movies'], ['trending/shows', 'Trending shows'], ['popular/movies', 'Popular movies'],
  ['popular/shows', 'Popular shows'], ['anticipated/movies', 'Most anticipated movies'], ['anticipated/shows', 'Most anticipated shows'],
  ['watchlist', 'My Trakt watchlist']];

const fmtMD = (md) => {
  if (!md) return '';
  const [m, d] = md.split('-').map(Number);
  return new Date(2000, m - 1, d).toLocaleDateString(undefined, { month: 'short', day: 'numeric' });
};

// groupShelves is a shelf per kind of collection, in the server's order:
// its own, franchises, lists, charts, then smart collections.
function groupShelves(cs) {
  const groups = new Map();
  for (const c of cs) {
    const g = c.group || 'Collections';
    groups.set(g, [...(groups.get(g) || []), c]);
  }
  return [...groups].map(([g, list]) => shelf(g, list.map(collectionTile).join(''), { sub: `${list.length} collection${list.length === 1 ? '' : 's'}` })).join('');
}

// collectionTile is a collection's wide tile: its artwork with the name over it.
export function collectionTile(c) {
  const tags = [];
  if (!c.active) tags.push(`Hidden until ${fmtMD(c.visibleFrom)}`);
  const pic = c.backdropPath || c.posterPath;
  return `<a class="card wide coll-tile" href="/collection/${c.id}"${bd(c.backdropPath)}><div class="thumb">${pic ? lazyImg(img(pic, 'w780'), c.name) : '<div class="ph"></div>'}
    ${tags.length ? `<span class="flag">${esc(tags[0])}</span>` : ''}<b>${esc(c.name)}</b></div>
    <div class="s" style="margin-top:7px">${c.itemCount} title${c.itemCount === 1 ? '' : 's'} · ${esc(kindLabel(c))}</div></a>`;
}

export async function viewCollections(libId) {
  const lib = libId && getLibraries().find((l) => l.id === libId);
  setTitle(lib ? lib.name : 'Collections');
  const cs = await api('/api/collections' + (libId ? `?libraryId=${encodeURIComponent(libId)}` : ''));
  const admin = isAdmin();
  const node = el(`<div>${libId ? libraryTabs(libId, 'collections') : ''}
    <div class="page-head"><h1>${libId ? 'Collections' : 'Collections'} <span class="muted small">${cs.length}</span></h1>
    </div>
    ${cs.length ? groupShelves(cs)
      : `<div class="empty"><h2>No collections yet</h2><p>${admin ? 'Create collections in the server\'s web console: hand-picked, smart rules, or synced from TMDB.' : 'The server owner hasn\'t made any collections yet.'}</p></div>`}</div>`);
  bindShelves(node);
  return node;
}

const collSorts = [['', 'Collection order'], ['title', 'Title'], ['added', 'Recently added'], ['year', 'Year (newest)'], ['year_asc', 'Year (oldest)'], ['rating', 'Rating']];

// A collection is one shelf in its order, loaded a page at a time as it
// scrolls toward the end.
const collPage = 40;

export async function viewCollection(id) {
  const sort = qs().get('sort') || '';
  const page = (offset) => api(`/api/collections/${id}?limit=${collPage}&offset=${offset}` + (sort ? `&sort=${sort}` : ''));
  const d = await page(0);
  const c = d.collection;
  setTitle(c.name);
  ambient.base(c.backdropPath);
  const admin = isAdmin();
  const meta = [d.countLabel, kindLabel(c)].filter(Boolean);
  if (c.visibleFrom) meta.push(`Visible ${fmtMD(c.visibleFrom)} – ${fmtMD(c.visibleUntil)}`);
  const entries = d.entries || [];
  const hero = entries.filter((v) => v.backdropPath).slice(0, 10);
  const node = el(`<div>${hero.length ? discoverHero(hero, c.name) : ''}<div class="hero coll-hero">
    <div class="content">${c.posterPath ? `<div class="poster"><img src="${img(c.posterPath, 'w500')}" alt=""></div>` : ''}
    <div><div class="small" style="margin-bottom:6px"><a href="/collections">Collections</a></div><h1>${esc(c.name)}</h1>
    <div class="meta">${meta.map(esc).join('<span class="muted">·</span>')}</div>
    ${c.syncError && admin ? `<p class="error small">Last sync failed: ${esc(c.syncError)}</p>` : ''}
    ${c.description ? `<p class="overview">${esc(c.description)}</p>` : ''}
    <div class="actions"><select id="sort" data-caption="Sort">${collSorts.map(([k, v]) => `<option value="${k}" ${k === sort ? 'selected' : ''}>${v}</option>`).join('')}</select>
    ${admin && c.id.startsWith('tmdb-') ? `<a class="btn" ${consoleLink(`/collections/new?from=collection&source=${encodeURIComponent(c.id.slice(5))}&name=${encodeURIComponent(c.name)}`)} title="Keep it on this server">Add to collections</a>` : ''}</div></div></div></div>
    ${entries.length ? shelf(c.name, entries.map((v) => titleCard(v)).join(''), { sub: `${d.total}`, id: 'coll-shelf' })
      : `<div class="empty"><h2>${c.kind === 'tmdb' ? 'This collection is empty' : 'Nothing from your library yet'}</h2><p>Titles appear as soon as the server has them.</p></div>`}</div>`);
  if (hero.length) bindHero(node, hero, c.name);
  bindShelves(node);
  $('#sort', node).onchange = (e) => go(`/collection/${id}${e.target.value ? '?sort=' + e.target.value : ''}`, true);
  const row = $('#coll-shelf .row', node);
  if (!row) return node;
  // Fetch the next page once the view is within about 15 cards of the end,
  // one fetch at a time; a failed fetch leaves a card to retry it.
  let loaded = entries.length, busy = false;
  const more = async () => {
    if (busy || loaded >= d.total) return;
    busy = true;
    $('.retry', row)?.remove();
    try {
      const p = await page(loaded);
      const add = p.entries || [];
      if (!add.length) { loaded = d.total; return; }
      loaded += add.length;
      const frag = el(`<div>${add.map((v) => titleCard(v)).join('')}</div>`);
      row.append(...frag.children);
    } catch {
      const r = el('<button class="card retry" type="button"><div class="poster"><span>Couldn’t load more.<br>Retry</span></div></button>');
      r.onclick = () => more();
      row.append(r);
    } finally {
      busy = false;
    }
    near();
  };
  const near = () => {
    const w = row.firstElementChild?.offsetWidth || 160;
    if (row.scrollLeft + row.clientWidth >= row.scrollWidth - w * 15) more();
  };
  row.addEventListener('scroll', near, { passive: true });
  row.addEventListener('focusin', (e) => {
    const cards = [...row.children];
    if (cards.indexOf(e.target.closest('.card')) >= cards.length - 15) more();
  });
  requestAnimationFrame(near);
  return node;
}

const day = (d) => {
  const [y, m, dd] = d.split('-').map(Number);
  return new Date(y, m - 1, dd);
};
// ---------------------------------------------------------------- people

const fmtDate = (d) => day(d).toLocaleDateString(undefined, { year: 'numeric', month: 'long', day: 'numeric' });
function ageAt(birth, end) {
  const b = day(birth), e = end ? day(end) : new Date();
  return e.getFullYear() - b.getFullYear() - (e < new Date(e.getFullYear(), b.getMonth(), b.getDate()) ? 1 : 0);
}

// viewPerson is an actor or crew member: their photo, details and
// biography, then rows of what they're in (role under each title).
export async function viewPerson(id) {
  const p = await api(`/api/people/${id}`);
  setTitle(p.name);
  ambient.base(p.backdropPath);
  const facts = [];
  if (p.knownFor) facts.push(`Known for ${p.knownFor.toLowerCase()}`);
  if (p.birthday) facts.push(`Born ${fmtDate(p.birthday)}${p.deathday ? '' : ` (age ${ageAt(p.birthday)})`}`);
  if (p.deathday) facts.push(`Died ${fmtDate(p.deathday)}${p.birthday ? ` (aged ${ageAt(p.birthday, p.deathday)})` : ''}`);
  if (p.placeOfBirth) facts.push(p.placeOfBirth);
  const credit = (v) => {
    const n = el(titleCard(v));
    const s = $('.s', n);
    if (s) s.textContent = [v.role, v.year].filter(Boolean).join(' · ');
    return n.outerHTML;
  };
  const initials = p.name.split(/\s+/).map((w) => w[0]).slice(0, 2).join('');
  const node = el(`<div><div class="hero coll-hero person-hero">
    <div class="content"><div class="poster">${p.profilePath ? `<img src="${img(p.profilePath, 'w500')}" alt="">` : `<div class="ph">${esc(initials)}</div>`}</div>
    <div><h1>${esc(p.name)}</h1>
    ${facts.length ? `<div class="meta">${facts.map(esc).join('<span class="muted">·</span>')}</div>` : ''}
    ${p.biography ? `<p class="overview bio">${esc(p.biography)}</p><button class="btn ghost small" id="more" hidden>More</button>` : ''}
    <div class="actions">${p.imdbId ? `<a class="btn ghost" href="https://www.imdb.com/name/${esc(p.imdbId)}/" target="_blank" rel="noopener">IMDb ↗</a>` : ''}
      <a class="btn ghost" href="https://www.themoviedb.org/person/${p.id}" target="_blank" rel="noopener">TMDB ↗</a></div></div></div></div>
    ${p.rows.length ? `<div class="coll-rows">${p.rows.map((r) => shelf(r.title, r.credits.map(credit).join(''), { sub: `${r.credits.length}` })).join('')}</div>`
      : '<div class="empty"><h2>No movies or shows listed</h2></div>'}</div>`);
  bindShelves(node);
  // A biography longer than its five lines opens below the header, on a
  // plain panel of its own; each paragraph takes focus in turn, so a remote
  // reads down through it before reaching the rows.
  const bio = $('.bio', node), more = $('#more', node);
  if (bio) requestAnimationFrame(() => {
    if (bio.scrollHeight <= bio.clientHeight + 4) return;
    more.hidden = false;
    let panel = null;
    const close = () => {
      panel?.remove();
      panel = null;
      bio.hidden = false;
      more.textContent = 'More';
      more.focus({ preventScroll: true });
      $('.hero', node).scrollIntoView({ block: 'start', behavior: 'smooth' });
    };
    more.onclick = () => {
      if (panel) return close();
      const paras = p.biography.split(/\n\s*\n|\n/).map((t) => t.trim()).filter(Boolean);
      panel = el(`<section class="bio-read"><h2>Biography</h2>${paras.map((t) => `<p tabindex="0">${esc(t)}</p>`).join('')}
        <button class="btn ghost small" type="button">Show less</button></section>`);
      $('button', panel).onclick = close;
      $('.hero', node).after(panel);
      bio.hidden = true;
      more.textContent = 'Less';
      const first = $('p', panel);
      first.focus({ preventScroll: true });
      first.scrollIntoView({ block: 'start', behavior: 'smooth' });
    };
  });
  return node;
}

// ---------------------------------------------------------------- studio

// Each studio's shelves as far as they've been loaded, so Back comes to the
// same cards; history.state keeps where the page and each shelf were.
const studioRows = new Map();

export async function viewStudio(id) {
  const c = await api(`/api/companies/${id}`);
  setTitle(c.name);
  ambient.base(c.backdropPath);
  const back = history.state?.studio === id ? history.state : null;
  const kept = back && studioRows.get(id);
  const rows = c.rows.map((r) => ({ ...r, page: 1, ...(kept?.[r.id] || {}) }));
  studioRows.set(id, Object.fromEntries(rows.map((r) => [r.id, r])));
  const facts = [c.headquarters, c.originCountry].filter(Boolean);
  const node = el(`<div><div class="hero coll-hero studio-hero">
    <div class="content">${c.logoPath ? `<div class="studio-logo"><img src="${img(c.logoPath, 'w500')}" alt=""></div>` : ''}
    <div><h1>${esc(c.name)}</h1>
    ${facts.length ? `<div class="meta">${facts.map(esc).join('<span class="muted">·</span>')}</div>` : ''}
    ${c.description ? `<p class="overview">${esc(c.description)}</p>` : ''}</div></div></div>
    ${rows.length ? `<div class="coll-rows">${rows.map((r) => shelf(r.title, r.items.map((v) => titleCard(v)).join(''), { id: `studio-${r.id}` })).join('')}</div>`
      : '<div class="empty"><h2>No movies or shows listed</h2></div>'}</div>`);
  bindShelves(node);

  // Titles not yet on the server all link to /item/stream; their TMDB id tells them apart.
  const cardKey = (a) => (a.dataset.streamTitle ? `${a.dataset.media}:${a.dataset.streamTitle}` : a.getAttribute('href'));
  const write = (card = document.activeElement?.closest?.('.card')) => {
    if (!node.isConnected) return window.removeEventListener('scroll', save);
    if (here() !== `/studio/${id}`) return;
    const lefts = Object.fromEntries(rows.map((r) => [r.id, $(`#studio-${r.id} .row`, node)?.scrollLeft || 0]));
    history.replaceState({ studio: id, y: window.scrollY, lefts, focus: card && node.contains(card) ? cardKey(card) : null }, '');
  };
  let saving = 0;
  const save = () => {
    clearTimeout(saving);
    saving = setTimeout(write, 250);
  };
  // Opening a title saves at once, before the page changes under it.
  const now = (e) => {
    const card = e.target.closest?.('.card');
    if (card) { clearTimeout(saving); write(card); }
  };
  window.addEventListener('scroll', save, { passive: true });
  node.addEventListener('focusin', save);
  node.addEventListener('pointerdown', now, true);
  node.addEventListener('keydown', (e) => { if (e.key === 'Enter') now(e); }, true);

  for (const r of rows) {
    const row = $(`#studio-${r.id} .row`, node);
    if (!row) continue;
    row.addEventListener('scroll', save, { passive: true });
    let busy = false;
    const more = async () => {
      if (busy || r.page >= r.totalPages) return;
      busy = true;
      $('.retry', row)?.remove();
      try {
        const q = new URLSearchParams({ type: r.mediaType, sort: r.sort, company: id, page: r.page + 1 });
        const p = await api(`/api/discover/browse?${q}`);
        const have = new Set(r.items.map((v) => `${v.mediaType}:${v.tmdbId}`));
        const add = (p.items || []).filter((v) => !have.has(`${v.mediaType}:${v.tmdbId}`));
        r.items = r.items.concat(add);
        r.page = p.page || r.page + 1;
        r.totalPages = p.totalPages || r.page;
        row.append(...el(`<div>${add.map((v) => titleCard(v)).join('')}</div>`).children);
      } catch {
        const b = el('<button class="card retry" type="button"><div class="poster"><span>Couldn’t load more.<br>Retry</span></div></button>');
        b.onclick = () => more();
        row.append(b);
      } finally {
        busy = false;
      }
      near();
    };
    // Within about 15 cards of the end, the next page comes in.
    const near = () => {
      const w = row.firstElementChild?.offsetWidth || 160;
      if (row.scrollLeft + row.clientWidth >= row.scrollWidth - w * 15) more();
    };
    row.addEventListener('scroll', near, { passive: true });
    row.addEventListener('focusin', (e) => {
      const cards = [...row.children];
      if (cards.indexOf(e.target.closest('.card')) >= cards.length - 15) more();
    });
    requestAnimationFrame(near);
  }

  if (back) {
    // Once it's on the page: each shelf where it was, then the page, then the card.
    requestAnimationFrame(() => {
      for (const r of rows) {
        const row = $(`#studio-${r.id} .row`, node);
        if (row && back.lefts?.[r.id]) row.scrollLeft = back.lefts[r.id];
      }
      window.scrollTo(0, back.y || 0);
      const card = back.focus && [...$$('.card', node)].find((a) => cardKey(a) === back.focus);
      card?.focus({ preventScroll: true });
    });
  }
  return node;
}

// ---------------------------------------------------------------- account

const languages = ['en', 'es', 'fr', 'de', 'it', 'pt', 'ja', 'ko', 'zh', 'hi', 'ru', 'ar', 'nl', 'sv', 'no', 'da', 'fi', 'pl', 'tr', 'el', 'he', 'th', 'vi', 'id', 'cs', 'hu', 'ro', 'uk', 'ta', 'te', 'tl', 'fa'];

export async function viewAccount() {
  setTitle('Settings');
  const prefs = await api('/api/me/prefs');
  let names;
  try { names = new Intl.DisplayNames([navigator.language], { type: 'language' }); } catch {}
  const name = (c) => names?.of(c) || c;
  const sorted = [...languages].sort((a, b) => a === 'en' ? -1 : b === 'en' ? 1 : name(a).localeCompare(name(b)));
  const node = el(`<div><div class="page-head"><h1>Settings</h1></div>
    <div class="panel" style="max-width:640px;margin-bottom:18px"><h2>Account</h2>
      <p>Signed in as <b>${esc(state.user?.displayName || state.user?.username || '')}</b> on ${esc(state.server?.name || 'this server')}</p>
      <div class="actions"><a class="btn" href="/link">Sign in a TV</a><button class="btn" id="out">Sign out</button></div></div>
    <div class="panel" style="max-width:640px"><h2>Playback</h2>
      <div class="field"><label>Preferred audio language</label>
        <select id="audio">${`<option value="">File's default track</option>` + sorted.map((c) => `<option value="${c}" ${c === prefs.audioLanguage ? 'selected' : ''}>${esc(name(c))}</option>`).join('')}</select></div>
      <p class="small muted">Wren TV starts playback with an audio track in this language when the file has one.</p>
      <div class="field"><label>Subtitles</label>
        <select id="subs">${`<option value="">Off</option>` + sorted.map((c) => `<option value="${c}" ${c === prefs.subtitleLanguage ? 'selected' : ''}>${esc(name(c))}</option>`).join('')}</select></div>
      <p class="small muted">Subtitles in this language turn on by themselves when the file has them. These settings are saved to your account, so they apply on every device and browser you sign in with. You can still switch tracks while watching.</p>
      <div class="field"><label for="forced">Forced subtitles</label>
        <select id="forced"><option value="1" ${prefs.forcedSubtitles !== false ? 'selected' : ''}>Show automatically</option><option value="" ${prefs.forcedSubtitles === false ? 'selected' : ''}>Off</option></select></div>
      <p class="small muted">Forced tracks only cover foreign-language lines, like signs or a scene in another language. With subtitles off, Wren TV shows them in your subtitle or audio language.</p>
      <div class="field"><label for="foreign">Subtitles with foreign audio</label>
        <select id="foreign"><option value="1" ${prefs.foreignAudioSubtitles !== false ? 'selected' : ''}>Show automatically</option><option value="" ${prefs.foreignAudioSubtitles === false ? 'selected' : ''}>Off</option></select></div>
      <p class="small muted">When a title plays in a language other than your audio language, subtitles in your audio language turn on.</p>
      <div class="field"><label>Counts as watched at</label>
        <select id="watched">${[50, 60, 70, 75, 80, 85, 90, 95, 98].map((v) => `<option value="${v}" ${v === (prefs.watchedPercent || 90) ? 'selected' : ''}>${v}%</option>`).join('')}</select></div>
      <p class="small muted" style="margin:0">How far into a movie or episode you need to get before it's marked watched and drops off Continue Watching. Lower it if you usually stop when the credits start.</p>
      <div class="field" style="margin-top:16px"><label for="continue">Add to Continue Watching after</label>
        <select id="continue">${[[10, '10 seconds'], [30, '30 seconds'], [60, '1 minute'], [120, '2 minutes'], [300, '5 minutes'], [600, '10 minutes']].map(([v, l]) => `<option value="${v}" ${v === (prefs.continueAfter || 30) ? 'selected' : ''}>${l}</option>`).join('')}</select></div>
      <p class="small muted" style="margin:0">How long you need to watch a movie or episode before it shows on Continue Watching, so trying a few minutes of something doesn't put it there.</p>
    </div>
    <div class="panel" style="max-width:640px;margin-top:18px"><h2>Browsing</h2>
      <div class="field"><label for="posters">Poster size</label>
        <select id="posters">${[['small', 'Small'], ['medium', 'Medium'], ['large', 'Large']].map(([v, l]) => `<option value="${v}" ${v === (prefs.posterSize || posterSize()) ? 'selected' : ''}>${l}</option>`).join('')}</select></div>
      <p class="small muted" style="margin:0">How big posters and tiles are in rows and grids. It's saved to your account, so every app you sign in to uses it.</p>
      <div class="field" style="margin-top:16px"><label>Page layouts</label><div><a class="btn" href="/layouts">Choose rows</a></div></div>
      <p class="small muted" style="margin:0">Which rows Home and the other pages show, and in what order.</p>
    </div>
    <div class="panel" style="max-width:640px;margin-top:18px" id="simkl"></div>
    <div class="panel" style="max-width:640px;margin-top:18px" id="trakt"></div></div>`);
  const save = (key) => async (e) => {
    try {
      await api('/api/me/prefs', { method: 'PATCH', body: { [key]: e.target.value } });
      toast('Saved. New playback will use this setting.');
    } catch (err) { toast(err.message); }
  };
  $('#out', node).onclick = signOut;
  $('#audio', node).onchange = save('audioLanguage');
  $('#subs', node).onchange = save('subtitleLanguage');
  const toggle = (key) => async (e) => {
    try {
      await api('/api/me/prefs', { method: 'PATCH', body: { [key]: e.target.value === '1' } });
      toast('Saved. New playback will use this setting.');
    } catch (err) { toast(err.message); }
  };
  $('#forced', node).onchange = toggle('forcedSubtitles');
  $('#foreign', node).onchange = toggle('foreignAudioSubtitles');
  $('#watched', node).onchange = async (e) => {
    try {
      await api('/api/me/prefs', { method: 'PATCH', body: { watchedPercent: Number(e.target.value) } });
      toast('Saved.');
    } catch (err) { toast(err.message); }
  };
  $('#continue', node).onchange = async (e) => {
    try {
      await api('/api/me/prefs', { method: 'PATCH', body: { continueAfter: Number(e.target.value) } });
      toast('Saved.');
    } catch (err) { toast(err.message); }
  };
  $('#posters', node).onchange = async (e) => {
    setPosterSize(e.target.value);
    try {
      await api('/api/me/prefs', { method: 'PATCH', body: { posterSize: e.target.value } });
      toast('Saved.');
    } catch (err) { toast(err.message); }
  };
  trackerPanel($('#simkl', node), 'simkl');
  trackerPanel($('#trakt', node), 'trakt');
  return node;
}

// trackerPanel links a Simkl or Trakt account: scrobbling while you watch,
// and an import of the history you already have there.
async function trackerPanel(box, tracker) {
  const name = tracker === 'trakt' ? 'Trakt' : 'Simkl';
  const base = `/api/me/${tracker}`;
  let st;
  try { st = await api(base); } catch { box.remove(); return; }
  if (!st.available && !st.linked) { box.remove(); return; }
  const a = st.account;
  const ago = (t) => t ? new Date(t * 1000).toLocaleString() : '';
  let body;
  if (st.linked) {
    const imp = st.importing || a.importStatus === 'running' ? 'Importing your history…'
      : a.importStatus === 'done' ? `Last import ${ago(a.importAt)}: ${a.importMovies} movies and ${a.importEpisodes} episodes marked watched.`
      : a.importStatus ? `Import failed: ${esc(a.importStatus)}` : '';
    body = `<p>Linked to <b>${esc(a.username || `your ${name} account`)}</b>.</p>
      <label class="check"><input type="checkbox" data-a="scrobble" ${a.scrobble ? 'checked' : ''}> Send what I watch to ${name}</label>
      <p class="small muted">${name} shows what you're watching while you play, and marks it watched when you pass your “counts as watched” point. Marking something watched by hand updates ${name} too.</p>
      ${imp ? `<p class="small muted">${imp}</p>` : ''}
      <div style="display:flex;gap:8px;flex-wrap:wrap"><button class="btn" data-a="import" ${st.importing ? 'disabled' : ''}>Import history again</button>
      <button class="btn danger" data-a="unlink">Disconnect</button></div>`;
  } else if (st.pending && !st.pending.error) {
    const url = st.pending.urlComplete || st.pending.url;
    body = `<p>Open <a href="${esc(url)}" target="_blank" rel="noopener">${esc(st.pending.url.replace(/^https?:\/\//, ''))}</a> and enter</p>
      <p style="font-size:28px;font-weight:700;letter-spacing:2px;margin:6px 0 12px">${esc(st.pending.userCode)}</p>
      <p class="small muted">Waiting for you to approve it on ${name}…</p>
      <button class="btn" data-a="cancel">Cancel</button>`;
  } else {
    body = `<p class="small muted">Link your ${name} account to import what you've already watched and keep ${name} up to date as you watch here.</p>
      ${st.pending?.error ? `<p class="small" style="color:var(--danger,#e66)">${esc(st.pending.error)}</p>` : ''}
      <button class="btn primary" data-a="link">Connect ${name}</button>`;
  }
  box.innerHTML = `<h2>${name}</h2>${body}`;
  const again = () => trackerPanel(box, tracker);
  const act = (key, fn) => { const b = $(`[data-a=${key}]`, box); if (b) b.onclick = async () => { try { await fn(); } catch (err) { toast(err.message); } again(); }; };
  act('link', async () => {
    const p = await api(`${base}/link`, { method: 'POST' });
    if (p.urlComplete) window.open(p.urlComplete, '_blank', 'noopener');
  });
  act('cancel', () => api(`${base}/link`, { method: 'DELETE' }));
  act('unlink', () => api(base, { method: 'DELETE' }));
  act('import', () => api(`${base}/import`, { method: 'POST' }));
  const cb = $('[data-a=scrobble]', box);
  if (cb) cb.onchange = async () => { try { await api(base, { method: 'PATCH', body: { scrobble: cb.checked } }); toast('Saved.'); } catch (err) { toast(err.message); } };
  if ((st.pending && !st.pending.error) || st.importing || a?.importStatus === 'running') {
    setTimeout(() => { if (box.isConnected) again(); }, 3000);
  }
}
