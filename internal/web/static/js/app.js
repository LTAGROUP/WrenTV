// Where everything meets: addresses and the pages they open, going back, who
// is signed in and what they may do.
import * as host from './host.js';
import { api, state, saveSession, ApiError } from './api.js';
import { esc, $, el } from './ui.js';
import { ic } from './kit.js';
import * as shell from './shell.js';
import * as ambient from './ambient.js';
import * as profiles from './profiles.js';
import { measure, forgetAll, setPosterSize } from './cards.js';
import * as pages from './pages.js';
import * as browse from './browse.js';
import * as layouts from './layouts.js';
import * as settings from './settings.js';
import { viewItem } from './title.js';
import { viewCalendar } from './calendar.js';
import { viewLive } from './live.js';

let libraries = [];
export const getLibraries = () => libraries;
export { posterSize, setPosterSize } from './cards.js';

export const isAdmin = () => !!state.user && (state.user.role === 'owner' || state.user.role === 'admin' || state.user.isAdmin);
export const isKids = () => !!state.profile?.kids;
export const canStream = () => !!(state.server?.streaming && state.limits?.canStream);
export const canDownload = () => !!state.limits?.canDownload;
export const hasLive = () => !!state.server?.liveTv && !isKids();

// ---------------------------------------------------------------- addresses

// Pages are named without the part of the address that comes before them
// ("/item/…"): only here() and go() add or take it away. See host.js.
export const here = () => {
  const base = host.base();
  return base && location.pathname.startsWith(base) ? location.pathname.slice(base.length) || '/' : location.pathname;
};

export const go = (path, replace = false) => goTo(host.outside(path) ? path : host.base() + (path === '/' ? '' : path), replace);

// How far into the player we've come, so Back knows whether there's a page of
// ours to go back to.
let depth = history.state?.depth || 0;

// An address of the site, rather than one of the player's pages.
export function goTo(address, replace = false) {
  popped = false;
  leaving();
  if (location.pathname + location.search !== address) {
    if (!replace) depth++;
    history[replace ? 'replaceState' : 'pushState']({ depth }, '', address);
  }
  render();
}
addEventListener('popstate', () => { popped = true; leaving(); depth = history.state?.depth || 0; render(); });
export function goBack() {
  if (depth > 0) history.back(); else go('/', true);
}

document.addEventListener('click', (e) => {
  const a = e.target.closest('a[href^="/"]');
  if (!a || e.defaultPrevented || e.metaKey || e.ctrlKey || e.shiftKey || a.target) return;
  e.preventDefault();
  ('site' in a.dataset ? goTo : go)(a.getAttribute('href'));
});

// readdress names the page's choices in its address when it has redrawn itself.
export function readdress(path) {
  history.replaceState(history.state, '', host.base() + path);
  shown = here() + location.search;
}

// The pages seen last are kept as they were, so going back puts each right
// back where it had been scrolled to. Live pages keep their own timers and
// streams, so they start afresh.
let popped = false;  // the last navigation was Back or Forward
let shown = '';      // the path of the page that has finished loading
const kept = new Map(); // path -> { title, nodes, y, cls }
const keeps = (path) => !/^\/(live|settings|layouts|link)(\/|\?|$)/.test(path);
function leaving() {
  const page = $('#page');
  if (!shown || !page || !keeps(shown)) return;
  kept.delete(shown);
  kept.set(shown, { title: shell.title(), y: scrollY, page, rows: [...page.querySelectorAll('.row')].map((r) => r.scrollLeft) });
  if (kept.size > 6) kept.delete(kept.keys().next().value);
}

const isSearch = (path) => /^\/search(\?|$)/.test(path);
const lib = (id) => libraries.find((l) => l.id === id);
const routes = [
  [/^\/$/, () => layouts.viewLayoutPage('home', 'Home', pages.viewHome)],
  [/^\/watchlist$/, pages.viewWatchlist],
  [/^\/watchlist\/(movies|shows)$/, pages.viewWatchlistGrid],
  [/^\/live$/, viewLive],
  [/^\/movies$/, () => (canStream() ? layouts.viewLayoutPage('movies', 'Movies', () => pages.viewCatalog('movie'), '/movies/all') : go('/', true))],
  [/^\/shows$/, () => (canStream() ? layouts.viewLayoutPage('shows', 'TV Shows', () => pages.viewCatalog('show'), '/shows/all') : go('/', true))],
  [/^\/movies\/all$/, () => pages.viewCatalog('movie')],
  [/^\/shows\/all$/, () => pages.viewCatalog('show')],
  [/^\/library\/([^/]+)$/, (id) => (location.search ? pages.viewLibrary(id)
    : layouts.viewLayoutPage(`library:${id}`, lib(id)?.name || 'Library', () => pages.viewLibrary(id), `/library/${id}/all`))],
  [/^\/library\/([^/]+)\/all$/, pages.viewLibrary],
  [/^\/library\/([^/]+)\/genres$/, browse.viewGenres],
  [/^\/library\/([^/]+)\/collections$/, browse.viewCollections],
  [/^\/hub\/([^/]+)$/, (id) => layouts.viewHub(decodeURIComponent(id))],
  [/^\/genres$/, () => browse.viewGenres()],
  [/^\/genre$/, browse.viewGenre],
  [/^\/collections$/, () => browse.viewCollections()],
  [/^\/collection\/([^/]+)$/, browse.viewCollection],
  [/^\/calendar$/, viewCalendar],
  [/^\/person\/(\d+)$/, browse.viewPerson],
  [/^\/studio\/(\d+)$/, browse.viewStudio],
  [/^\/item\/([^/]+)$/, viewItem],
  [/^\/search$/, pages.viewSearch],
  [/^\/more$/, shell.viewMore],
  [/^\/settings(?:\/([^/]+))?$/, settings.viewSettings],
  [/^\/account$/, () => go('/settings', true)],
  [/^\/layouts$/, () => layouts.viewLayouts()],
  [/^\/layouts\/([^/]+)$/, layouts.viewLayoutEditor],
];

// ---------------------------------------------------------------- drawing a page

let renderSeq = 0;
export async function render() {
  const seq = ++renderSeq;
  const current = () => seq === renderSeq;
  // Until someone is signed in to a server, its own screens are up instead.
  if (!(await host.enter(current)) || !current()) { if (current()) { shown = ''; kept.clear(); } return; }
  for (const [re, view] of routes) {
    const m = here().match(re);
    if (m) return draw(() => view(...m.slice(1)), current);
  }
  go('/', true);
}

// refresh brings the page up to date after something on it changed, without
// losing the place. Pages kept for going back are forgotten: they're out of date.
export async function refresh() {
  kept.clear();
  const y = scrollY, page = $('#page');
  const rows = page ? [...page.querySelectorAll('.row')].map((r) => r.scrollLeft) : [];
  popped = false;
  quiet = true;
  await render();
  scrollTo(0, y);
  restoreRows($('#page'), rows);
}
let quiet = false;
// The pages gone through are out of date, and the one on show isn't.
export const forgetPages = () => kept.clear();
const restoreRows = (page, rows) => { if (page) [...page.querySelectorAll('.row')].forEach((r, i) => { if (rows[i]) { r.style.scrollBehavior = 'auto'; r.scrollLeft = rows[i]; r.style.scrollBehavior = ''; } }); };

// Gone to another profile or server: nothing drawn before belongs to it.
export function startOver() {
  kept.clear();
  shown = '';
  forgetAll();
  state.user = null;
  $('#app').innerHTML = '';
}

async function draw(view, current) {
  const path = here() + location.search, still = quiet;
  quiet = false;
  if (shell.mount()) { shown = ''; kept.clear(); }
  shell.route(here());
  ambient.route(here());
  const back = popped && kept.get(path);
  if (back) {
    kept.delete(path);
    shell.swap(back.page);
    shell.setTitle(back.title);
    shown = path;
    scrollTo(0, back.y);
    restoreRows(back.page, back.rows);
    $('.hero', back.page)?.dispatchEvent(new Event('shown'));
    shell.scrolled();
    return;
  }
  // The last results stay up while the next ones load, and so does a page
  // that's only being brought up to date.
  let page = $('#page');
  if (!still && !(isSearch(path) && isSearch(shown))) {
    page = shell.swap(el('<main id="page" class="page"><div class="loading-page"><div class="spinner"></div></div></main>'));
    scrollTo(0, 0);
  }
  shown = '';
  try {
    const out = await view();
    if (!current()) return;
    if (typeof out === 'string') page.innerHTML = out;
    else if (out instanceof Node) page.replaceChildren(out);
    shown = path;
    measure(page);
  } catch (e) {
    if (!current()) return;
    if (e instanceof ApiError && e.status === 401) { if (!state.user) return; saveSession(null); state.user = null; return render(); }
    // The profile that was open is gone: whoever is here says who they are.
    if (e.profileGone) { startOver(); return render(); }
    page.innerHTML = `<div class="plain"><div class="empty">${ic.warn}<h2>Couldn’t load</h2><p>${esc(e.message)}</p><button type="button" class="btn" id="again">Try again</button></div></div>`;
    $('#again').onclick = () => render();
  }
  shell.scrolled();
}

export const setTitle = shell.setTitle;

// ---------------------------------------------------------------- who's here

// What this account may see on the server, once it's settled who's watching.
// While that's being asked it throws an error marked waiting.
export async function loadMe() {
  await profiles.door();
  const me = await api('/api/me');
  state.libraryIds = me.libraryIds;
  state.limits = me.limits || {};
  state.profile = me.profile || null;
  const [prefs, libs] = await Promise.all([api('/api/me/prefs').catch(() => ({})), api('/api/libraries')]);
  state.prefs = prefs || {};
  // Poster size follows the account; this browser's copy paints the first frame.
  setPosterSize(state.prefs.posterSize || 'medium');
  libraries = libs || [];
  state.user = me.user;
  profiles.settled();
}

// savePrefs changes some of the account's settings, everywhere at once.
export async function savePrefs(patch) {
  state.prefs = { ...state.prefs, ...patch };
  const p = await api('/api/me/prefs', { method: 'PATCH', body: patch });
  if (p) state.prefs = p;
  if ('posterSize' in patch) setPosterSize(patch.posterSize);
}

state.renew = () => { if (!state.user) return; startOver(); setTimeout(render); };

host.boot();
