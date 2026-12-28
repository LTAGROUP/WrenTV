// What's around every page: the menu across the top of a wide window, tabs
// along the bottom of a phone, search, and the menu under your face.
import * as host from './host.js';
import { api, state } from './api.js';
import { esc, $, $$, el, toast } from './ui.js';
import { ic, menu, closeMenu, linkRow, phone } from './kit.js';
import * as ambient from './ambient.js';
import * as profiles from './profiles.js';
import { posterSizes, posterSize } from './cards.js';
import { languages, langName } from './settings.js';
import { go, goBack, here, canStream, isAdmin, isKids, hasLive, getLibraries, savePrefs, refresh } from './app.js';

let frame = null, pageTitle = '';
export const title = () => pageTitle;
export function setTitle(t) {
  pageTitle = t;
  document.title = t && t !== 'Home' ? `${t} · Wren TV` : state.server?.name ? `${state.server.name} · Wren TV` : 'Wren TV';
}

export const libraryIcon = (l) => (l.type === 'shows' ? 'shows' : 'movies');
function places() {
  const out = [['/', 'Home', 'home']];
  if (canStream()) out.push(['/movies', 'Movies', 'movies'], ['/shows', 'TV Shows', 'shows']);
  else for (const l of getLibraries()) out.push([`/library/${l.id}`, l.name, libraryIcon(l)]);
  if (hasLive()) out.push(['/live', 'Live TV', 'live']);
  return out;
}
const everywhere = () => [...places(), ['/collections', 'Collections', 'stack'], ['/calendar', 'Calendar', 'calendar'], ['/watchlist', 'Watchlist', 'bookmark']];

// Which entry a page is under.
const under = (p, at) => (p === '/' ? at === '/' : at === p || at.startsWith(p + '/') || (p === '/collections' && at.startsWith('/collection/')));
// Pages reached from the menus, which need no way back.
const top = (at) => /^\/(live|collections|calendar|watchlist|more|search|movies|shows)?$/.test(at) || /^\/library\/[^/]+(\/(all|genres|collections))?$/.test(at) || /^\/settings/.test(at);
// The tab a deeper page was reached from stays lit.
let lastTab = '/';

// mount draws the frame, unless this server's and profile's is already up.
export function mount() {
  const mark = `${host.base()}|${state.profile?.id || state.user?.id}`;
  if (frame?.isConnected && frame.dataset.mark === mark) return false;
  closeMenu();
  const tabs = phoneTabs();
  frame = el(`<div class="shell" data-mark="${esc(mark)}">
    <header class="menu"><a class="home" href="/" aria-label="Home"><img src="/brand/wren-tv-horizontal-on-dark.svg" alt="Wren TV"></a>
      <nav aria-label="Pages">${everywhere().map(([p, l]) => `<a href="${p}" data-path="${p}">${esc(l)}</a>`).join('')}<button type="button" data-more aria-haspopup="menu" hidden>More ${ic.down}</button></nav>
      <form class="search" role="search">${ic.search}<input type="search" name="q" placeholder="Search" aria-label="Search movies and shows" autocomplete="off" enterkeyhint="search"></form>
      <button type="button" class="me" aria-label="Account" aria-haspopup="menu">${face()}</button></header>
    <button type="button" class="rb back" aria-label="Back" data-tip="Back">${ic.back}</button>
    <main id="page" class="page"></main>
    <nav class="tabs" aria-label="Pages">${tabs.map(([p, l, i]) => `<a href="${p}" data-path="${p}">${ic[i]}<span>${esc(l)}</span></a>`).join('')}</nav></div>`);
  $('#app').replaceChildren(frame);
  document.body.classList.add('framed');
  ambient.mount(frame);
  $('.back', frame).onclick = goBack;
  $('.me', frame).onclick = (e) => accountMenu(e.currentTarget);
  $('[data-more]', frame).onclick = (e) => menu(e.currentTarget, everywhere().filter(([p]) => $(`.menu nav [data-path="${p}"]`, frame).hidden)
    .map(([p, l, i]) => ({ label: l, icon: i, run: () => go(p) })));
  bindSearch($('.search', frame));
  fit();
  document.fonts?.ready.then(fit);
  return true;
}
const face = () => (state.profile ? profiles.face(state.profile) : `<span class="initial">${esc((viewerName()[0] || '?').toUpperCase())}</span>`);
export const viewerName = () => state.profile?.name || state.user?.displayName || state.user?.username || state.session?.user?.email || '';

function phoneTabs() {
  const p = places();
  const more = ['/more', 'More', 'more'];
  // Without a catalogue there can be any number of libraries.
  if (p.length > 4) return [...p.slice(0, hasLive() ? 3 : 4), ...(hasLive() ? [p.at(-1)] : []), more];
  return [...p, more];
}

// Pages that don't fit go under More, which is lit for the one that's open.
function fit() {
  tuck();
  if (frame?.isConnected) $('[data-more]', frame).classList.toggle('on', $$('.menu nav a.on', frame).some((a) => a.hidden));
}
function tuck() {
  if (!frame?.isConnected || phone()) return;
  const nav = $('.menu nav', frame), more = $('[data-more]', nav), links = $$('a', nav);
  for (const a of links) a.hidden = false;
  more.hidden = true;
  if (nav.scrollWidth <= nav.clientWidth) return;
  more.hidden = false;
  for (let i = links.length - 1; i > 0 && nav.scrollWidth > nav.clientWidth; i--) links[i].hidden = true;
}
addEventListener('resize', fit);

export function route(at) {
  closeMenu();
  for (const a of $$('.menu [data-path]', frame)) a.classList.toggle('on', under(a.dataset.path, at));
  $('[data-more]', frame).classList.toggle('on', $$('.menu nav a.on', frame).some((a) => a.hidden));
  const own = $$('.tabs a', frame).find((a) => under(a.dataset.path, at));
  if (own) lastTab = own.dataset.path;
  else if (/^\/(settings|watchlist|collection|calendar|layouts)/.test(at)) lastTab = '/more';
  for (const a of $$('.tabs a', frame)) { const on = a.dataset.path === lastTab; a.classList.toggle('on', on); on ? a.setAttribute('aria-current', 'page') : a.removeAttribute('aria-current'); }
  frame.classList.toggle('deep', !top(at));
  frame.classList.toggle('inner', !!$('.tabs a.on', frame) && $('.tabs a.on', frame).dataset.path !== at && at !== '/search');
  frame.classList.toggle('at-search', at === '/search');
  const input = $('.search input', frame);
  if (at !== '/search') input.value = '';
  $('.me', frame).innerHTML = face();
}

// swap puts another page in the frame, whole.
export function swap(page) {
  $('#page')?.replaceWith(page);
  return page;
}

// The bar turns solid once the page is under it: later over artwork.
export function scrolled() {
  if (!frame?.isConnected) return;
  const art = !!$('.hero, .title-hero', frame);
  $('.menu', frame).classList.toggle('solid', scrollY > (art ? 200 : 8));
}
addEventListener('scroll', scrolled, { passive: true });

// ---------------------------------------------------------------- search

function bindSearch(form) {
  const input = $('input', form);
  const at = () => here() === '/search';
  form.onsubmit = (e) => {
    e.preventDefault();
    const q = input.value.trim();
    if (!q) return;
    input.blur(); // puts a phone's keyboard away
    // Searching again replaces the results, so Back still leaves them.
    go('/search?q=' + encodeURIComponent(q), at());
  };
  // Results come as you type; emptying the box leaves them.
  let typing = 0;
  input.oninput = () => {
    clearTimeout(typing);
    const q = input.value.trim();
    if (!q) { if (at()) goBack(); return; }
    typing = setTimeout(() => { if (input.value.trim() === q) go('/search?q=' + encodeURIComponent(q), at()); }, 300);
  };
}
export function showQuery(q) {
  const input = $('.search input', frame);
  if (input && document.activeElement !== input) input.value = q;
}

document.addEventListener('keydown', (e) => {
  if (!frame?.isConnected || $('.player, .lv-player, .modal-bg, .door')) return;
  if ((e.key === 'f' && (e.metaKey || e.ctrlKey)) || (e.key === '/' && !e.target.closest('input, textarea'))) {
    e.preventDefault();
    $('.search input', frame).focus();
  } else if (e.key === 'Escape') {
    if (e.target.closest('input')) return e.target.blur();
    if (frame.classList.contains('deep')) goBack();
  }
});

// ---------------------------------------------------------------- the account

export function roleLine() {
  const u = state.user, p = state.profile;
  const role = u?.role === 'owner' ? 'Owner' : isAdmin() ? 'Admin' : '';
  if (p?.kids) return 'Kids’ profile';
  if (p) return [p.main ? 'Main profile' : 'Profile', role].filter(Boolean).join(' · ');
  return role || 'Member';
}

export function accountMenu(anchor) {
  const p = state.profile, prefs = state.prefs || {};
  const save = (patch) => savePrefs(patch).then(() => 'posterSize' in patch || refresh()).catch((e) => toast(e.message));
  const size = prefs.posterSize || posterSize();
  const rows = [
    { html: `<div class="who">${p ? profiles.face(p) : `<span class="mface">${face()}</span>`}<div><b>${esc(viewerName())}</b><small>${esc(roleLine())}</small></div></div>` }, '-',
    ...(state.profiles?.length > 1 ? [{ html: profiles.switchRow(), bind: profiles.bindSwitchRow }, '-'] : []),
    ...(p && !p.kids ? [{ label: p.main ? 'Manage profiles' : 'Edit my profile', icon: 'pencil', run: () => profiles.manage() }, '-'] : []),
    { label: 'Watchlist', icon: 'bookmark', run: () => go('/watchlist') },
  ];
  if (!isKids()) rows.push(
    { label: 'Settings', icon: 'settings', run: () => go('/settings') }, '-',
    { label: 'Poster size', icon: 'posters', trail: posterSizes.find(([k]) => k === size)?.[1], sub: posterSizes.map(([k, l]) => ({ label: l, on: k === size, run: () => save({ posterSize: k }) })) },
    { label: 'Subtitles', icon: 'subs', trail: langName(prefs.subtitleLanguage) || 'Off', sub: [['', 'Off'], ...languages()].map(([k, l]) => ({ label: l, on: k === (prefs.subtitleLanguage || ''), run: () => save({ subtitleLanguage: k }) })) }, '-',
    { head: 'Server' },
    { html: `<div class="srvline"><div><b>${esc(state.server.name || '')}</b><small>Connected</small></div>${ic.check}</div>` },
    ...(host.canSwitch() ? [{ label: 'Switch server', icon: 'server', run: host.switchServer }] : []),
    ...(profiles.canManageServer() ? [{ label: 'Manage server', icon: 'external', run: () => host.openConsole('/') }] : []), '-',
    { label: 'Sign out', icon: 'signout', run: host.signOut });
  menu(anchor, rows, { cls: 'acct', align: 'right' });
}

// ---------------------------------------------------------------- More, on a phone

export async function viewMore() {
  setTitle('More');
  const extra = everywhere().filter(([p]) => !['/collections', '/calendar', '/watchlist'].includes(p) && !phoneTabs().some(([t]) => t === p));
  const node = el(`<div class="plain more-page"><div class="page-head"><h1>More</h1></div><div class="pad groups">
    ${extra.length ? `<div class="cardbox">${extra.map(([p, l, i]) => linkRow(l, p, { icon: i })).join('')}</div>` : ''}
    <div class="cardbox">${linkRow('Collections', '/collections', { icon: 'stack' })}${linkRow('Calendar', '/calendar', { icon: 'calendar', attrs: 'id="m-cal"' })}${linkRow('Watchlist', '/watchlist', { icon: 'bookmark', attrs: 'id="m-list"' })}</div>
    ${isKids() ? '' : `<div class="cardbox">${linkRow('Settings', '/settings', { icon: 'settings' })}${linkRow('Sign in a TV', '/settings/tv', { icon: 'tv' })}</div>`}
    ${profiles.canManageServer() ? `<div class="cardbox"><button type="button" class="sr" id="m-srv">${ic.console}<div class="tx"><b>Manage server</b></div>${ic.external.replace('<svg', '<svg class="chev"')}</button></div>` : ''}
  </div></div>`);
  $('#m-srv', node)?.addEventListener('click', () => host.openConsole('/'));
  const say = (id, text) => { const row = $(id, node); if (text && row) $('.tx', row).after(el(`<span class="trail">${esc(text)}</span>`)); };
  const day = (d) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
  api('/api/watchlist').then((w) => say('#m-list', w.length ? String(w.length) : '')).catch(() => {});
  const today = day(new Date());
  api(`/api/calendar?${new URLSearchParams({ from: today, to: today, types: 'all', movies: 'library', tz: String(-new Date().getTimezoneOffset() * 60) })}`).then((c) => { const n = (c.entries || c.episodes || []).length; say('#m-cal', n ? `${n} today` : ''); }).catch(() => {});
  return node;
}
