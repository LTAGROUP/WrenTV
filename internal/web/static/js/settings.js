// Settings: the account, how things play and what's shown, saved to the
// profile (or account) so every app follows them.
import * as host from './host.js';
import { api, img, state, usingAccount } from './api.js';
import { esc, $, $$, el, toast, confirmDialog } from './ui.js';
import { ic, phone, section, setRow, linkRow, toggle, segments, bindSegments, pickMenu, emptyState, menu } from './kit.js';
import * as profiles from './profiles.js';
import { captionStyle, styleRows, bindStyle, resetStyle, isUsual, onLook, look } from './subs.js';
import { go, setTitle, isKids, savePrefs } from './app.js';
import { posterSizes, posterSize } from './cards.js';
import { roleLine, viewerName } from './shell.js';

const codes = ['en', 'es', 'fr', 'de', 'it', 'pt', 'ja', 'ko', 'zh', 'hi', 'ru', 'ar', 'nl', 'sv', 'no', 'da', 'fi', 'pl', 'tr', 'el', 'he', 'th', 'vi', 'id', 'cs', 'hu', 'ro', 'uk', 'ta', 'te', 'tl', 'fa'];
const names = (() => { try { return new Intl.DisplayNames([navigator.language], { type: 'language' }); } catch { return null; } })();
export const langName = (c) => { try { return (c && names?.of(c)) || c || ''; } catch { return c || ''; } };
export const languages = () => codes.map((c) => [c, langName(c)]).sort((a, b) => (a[0] === 'en' ? -1 : b[0] === 'en' ? 1 : a[1].localeCompare(b[1])));

const parts = [['account', 'Account', 'person'], ['playback', 'Playback', 'play'], ['subtitles', 'Subtitle style', 'subs'], ['watching', 'Watching', 'clock'], ['browsing', 'Browsing', 'posters'], ['catalogs', 'My catalogs', 'rows'], ['tv', 'Sign in a TV', 'tv']];
const picker = (key, value) => `<button type="button" class="chip" data-pick="${key}" aria-haspopup="menu"><span>${esc(value)}</span><span class="chev">${ic.down}</span></button>`;
const watchedAt = [50, 60, 70, 75, 80, 85, 90, 95, 98].map((v) => [v, `${v}%`]);
const after = [[10, '10 seconds'], [30, '30 seconds'], [60, '1 minute'], [120, '2 minutes'], [300, '5 minutes'], [600, '10 minutes']];
const saved = () => `Saved to your ${state.profile ? 'profile' : 'account'}, so it applies on every device.`;

export function viewSettings(which) {
  setTitle('Settings');
  if (isKids()) return el(`<div class="plain">${emptyState('settings', 'Not on kids’ profiles', 'Switch to another profile to change settings.')}</div>`);
  const small = phone();
  const at = parts.some(([k]) => k === which) ? which : small ? '' : 'account';
  const node = el(`<div class="plain"><div class="page-head"><h1>${small && at === 'tv' ? 'Sign in a TV' : small && at === 'catalogs' ? 'My catalogs' : 'Settings'}</h1></div><div class="set">
    ${small ? '' : `<nav class="set-nav" aria-label="Settings">${parts.map(([k, l, i]) => `<a href="/settings/${k}" class="${k === at ? 'on' : ''}">${ic[i]}${l}</a>`).join('')}</nav>`}<div class="set-body"></div></div></div>`);
  const body = $('.set-body', node);
  for (const [k] of at ? [[at]] : parts.filter(([p]) => p !== 'tv' && p !== 'catalogs')) {
    const box = el('<div class="set-body"></div>');
    body.append(box);
    draws[k](box);
  }
  return node;
}

// save keeps a setting and says so where it's shown.
async function save(patch, redraw) {
  const old = state.prefs;
  try { await savePrefs(patch); } catch (e) { state.prefs = old; toast(e.message); }
  redraw();
}
// picks opens each choice's list: {key: [options, value, save?]}.
function picks(box, lists, redraw) {
  for (const b of $$('[data-pick]', box)) b.onclick = () => {
    const [options, value, run] = lists[b.dataset.pick];
    pickMenu(b, options, value, (v) => (run ? run(v) : save({ [b.dataset.pick]: v }, redraw)), { align: 'right', title: b.closest('.sr').querySelector('b').textContent });
  };
}
const count = (n, word) => `${n || 0} ${word}${n === 1 ? '' : 's'}`;
const label = (options, v) => options.find(([k]) => String(k) === String(v))?.[1] || String(v ?? '');

const draws = {
  account(box) {
    const p = state.profile, email = usingAccount() ? state.session?.user?.email : '';
    const main = p?.main && state.canManage, list = state.profiles || [];
    box.innerHTML = section('Account', [
      `<div class="sr">${p ? `<span class="big-face">${profiles.face(p)}</span>` : `<span class="big-face"><span class="initial">${esc((viewerName()[0] || '?').toUpperCase())}</span></span>`}<div class="tx"><b>${esc(viewerName())}</b><small>${esc([roleLine(), email].filter(Boolean).join(' · '))}</small></div><div class="end"><button type="button" class="btn small" data-a="out">Sign out</button></div></div>`,
      setRow(state.server.name || 'Server', 'The server you’re watching from', `${host.canSwitch() ? '<button type="button" class="btn small" data-a="switch">Switch</button>' : ''}${profiles.canManageServer() ? '<button type="button" class="btn small" data-a="console">Manage server</button>' : ''}`),
    ]) + (main ? section('Profiles', [
      ...list.map((x) => `<button type="button" class="sr" data-edit="${esc(x.id)}"><span class="mid-face">${profiles.face(x, true)}</span><div class="tx"><b>${esc(x.name)}</b><small>${esc([x.main ? 'Main profile' : x.kids ? 'Kids' : 'Profile', x.hasPin && 'PIN'].filter(Boolean).join(' · '))}</small></div>${ic.fwd.replace('<svg', '<svg class="chev"')}</button>`),
      list.length < 10 && `<button type="button" class="sr" data-a="add"><span class="plusface">${ic.plus}</span><div class="tx"><b>Add profile</b></div></button>`,
      list.length > 1 && setRow('Ask who’s watching', profiles.asksWho() ? 'Every time Wren TV opens in this browser' : 'Wren TV opens on the last profile used here', toggle('ask', profiles.asksWho(), 'Ask who’s watching')),
    ], { foot: 'Only the main profile sees this list. Everyone else can change their own name, monster and PIN.' }) : p ? section('Your profile', [
      setRow('Name, monster and PIN', 'Only you and the main profile can change these', '<button type="button" class="btn small" data-a="mine">Edit</button>')]) : '') + '<div data-trackers class="set-body"></div>';
    box.onclick = (e) => {
      const a = e.target.closest('[data-a]')?.dataset.a, ed = e.target.closest('[data-edit]')?.dataset.edit;
      if (ed) profiles.edit(list.find((x) => x.id === ed));
      if (a === 'out') host.signOut();
      if (a === 'switch') host.switchServer();
      if (a === 'console') host.openConsole('/');
      if (a === 'add') profiles.edit(null);
      if (a === 'mine') profiles.manage();
    };
    const ask = $('#ask', box);
    if (ask) ask.onchange = () => { profiles.setAsksWho(ask.checked); draws.account(box); };
    trackers($('[data-trackers]', box));
  },

  playback(box) {
    const p = state.prefs || {}, again = () => draws.playback(box);
    const langs = [['', 'The file’s own'], ...languages()], subs = [['', 'Off'], ...languages()];
    box.innerHTML = section('Playback', [
      setRow('Audio language', 'Movies and episodes start in it when they have it', picker('audioLanguage', label(langs, p.audioLanguage || ''))),
      setRow('Subtitles', 'Found online when a file has none that fit', picker('subtitleLanguage', label(subs, p.subtitleLanguage || ''))),
      setRow('Forced subtitles', 'Foreign-language lines and signs, even with subtitles off', toggle('forced', p.forcedSubtitles !== false, 'Forced subtitles')),
      setRow('Subtitles with foreign audio', 'In your audio language, when a title plays in another', toggle('foreign', p.foreignAudioSubtitles !== false, 'Subtitles with foreign audio')),
    ], { foot: saved() });
    picks(box, { audioLanguage: [langs, p.audioLanguage || ''], subtitleLanguage: [subs, p.subtitleLanguage || ''] }, again);
    $('#forced', box).onchange = (e) => save({ forcedSubtitles: e.target.checked }, again);
    $('#foreign', box).onchange = (e) => save({ foreignAudioSubtitles: e.target.checked }, again);
  },

  subtitles(box) {
    box.innerHTML = `<section class="sec" id="look"><h2>Subtitle style</h2><div class="sub-preview"><span class="capt">This is how subtitles will look</span></div><div class="cardbox" style="margin-top:14px"></div><p class="foot">Kept in this browser.</p></section>`;
    const rows = () => {
      const card = $('#look .cardbox', box);
      card.innerHTML = styleRows(false, phone()) + (isUsual() ? '' : setRow('Back to the usual look', '', '<button type="button" class="btn small" data-reset>Reset</button>'));
      bindStyle(card);
      const r = $('[data-reset]', card);
      if (r) r.onclick = () => { resetStyle(); rows(); };
    };
    rows();
    const view = $('.sub-preview', box);
    let plain = isUsual();
    onLook(view, () => { $('.capt', view).style.cssText = `${captionStyle(420)};margin-bottom:${Math.round((look.place === 'screen' ? 2 : 14) + (parseFloat($('[data-st=raised]', box)?.value) || 0) * 300)}px`; if (plain !== isUsual() && !document.activeElement?.matches('[type=range]')) { plain = isUsual(); rows(); } });
  },

  watching(box) {
    const p = state.prefs || {}, again = () => draws.watching(box);
    box.innerHTML = section('Watching', [
      setRow('Counts as watched at', 'How far in a movie or episode is done', picker('watchedPercent', label(watchedAt, p.watchedPercent || 90))),
      setRow('Add to Continue Watching after', 'How long you watch before it’s there', picker('continueAfter', label(after, p.continueAfter || 30))),
    ], { foot: saved() });
    picks(box, { watchedPercent: [watchedAt, p.watchedPercent || 90], continueAfter: [after, p.continueAfter || 30] }, again);
  },

  browsing(box) {
    const p = state.prefs || {}, size = p.posterSize || posterSize();
    box.innerHTML = section('Browsing', [
      `<div class="sr col"><div class="split"><div class="tx"><b>Poster size</b><small>How big posters and tiles are</small></div>${segments('size', posterSizes, size)}</div><div class="samples">${'<span class="pic"></span>'.repeat(9)}</div></div>`,
      linkRow('My catalogs', '/settings/catalogs', { detail: 'Lists from addons, MDBList and others, on your pages only' }),
      linkRow('Page layouts', '/layouts', { detail: 'Choose the rows on Home, Movies and TV Shows, and their order' }),
    ], { foot: saved() });
    bindSegments($('#size', box), (v) => save({ posterSize: v }, () => {}));
    api('/api/watchlist').then((w) => (w.length > 4 ? w : api('/api/layouts/home?limit=3').then((l) => (l.rows || []).flatMap((r) => r.titles || r.items || []))))
      .then((l) => { const have = l.filter((x) => x.posterPath); $$('.samples .pic', box).forEach((s, i) => { if (have[i]) s.innerHTML = `<img src="${img(have[i].posterPath, 'w342')}" alt="">`; }); }).catch(() => {});
  },

  tv(box) {
    box.innerHTML = `<section class="sec">${phone() ? '' : '<h2>Sign in a TV</h2>'}<div class="cardbox"><form class="tv-form"><p>Open Wren TV on your TV. It shows a code: enter it here and the TV signs in as you.</p>
      <div class="ln"><input name="code" class="code-input" placeholder="XXXX-XXXX" aria-label="Code" autocomplete="off" autocapitalize="characters" maxlength="9" required><button class="btn primary">Continue</button></div></form></div>
      <p class="foot">Only enter a code you can see on your own TV.</p></section>`;
    $('form', box).onsubmit = (e) => { e.preventDefault(); go('/link?code=' + encodeURIComponent(e.target.code.value.trim())); };
  },
};

// ---------------------------------------------------------------- your own catalogs

// catalogs lists the viewer's own catalogs, and adds more: everything an
// addon has, a list by its address, or lists of the accounts they linked.
async function catalogs(box) {
  let have;
  try { have = await api('/api/me/catalogs'); } catch (e) {
    box.innerHTML = section('My catalogs', [setRow(e.status === 404 ? 'This server needs an update' : 'Couldn’t load your catalogs', e.status === 404 ? 'Its owner has to install the newest Wren TV first.' : e.message)]);
    return;
  }
  box.innerHTML = `<div data-mine></div><section class="sec"><h2>Add from an address</h2><div class="cardbox"><form class="find-form"><input type="url" name="url" placeholder="https://…/manifest.json" aria-label="Address" autocomplete="off" spellcheck="false" required><button class="btn">Find</button></form><div data-found></div></div>
    <p class="foot">Paste a Stremio addon’s address, or a list from MDBList, Letterboxd, AniList or TMDB. Only you see what you add.</p></section><div data-accounts class="set-body"></div>`;
  const mine = $('[data-mine]', box), found = $('[data-found]', box), accounts = $('[data-accounts]', box);
  let timer = 0;
  const detail = (c) => [c.from, c.error || (c.loading ? 'Reading its titles…' : count(c.titles, 'title'))].join(' · ');
  const drawMine = (r) => {
    have = r;
    mine.innerHTML = section('My catalogs', have.catalogs.length ? have.catalogs.map((c) => setRow(c.name, detail(c), `${toggle(`home-${c.id}`, c.showOnHome, `Show ${c.name} on Home`)}<button type="button" class="rb sm" data-more="${esc(c.id)}" aria-label="More for ${esc(c.name)}">${ic.more}</button>`))
      : [setRow('None yet', 'Add one below. It becomes a row on your Home, and a page of its own.')], { sub: have.catalogs.length ? 'On Home' : '', foot: have.catalogs.length ? 'Turned off, a catalog leaves Home and stays under Collections. Change the order in Page layouts.' : '' });
    for (const c of have.catalogs) {
      const at = `/api/me/catalogs/${c.id}`, run = async (method, path, body) => { try { await api(path, { method, body }); } catch (e) { toast(e.message); } await again(); };
      $(`#home-${CSS.escape(c.id)}`, mine).onchange = (e) => run('PATCH', at, { showOnHome: e.target.checked });
      $(`[data-more="${CSS.escape(c.id)}"]`, mine).onclick = (e) => menu(e.currentTarget, [
        { label: 'Open', icon: 'arrow', run: () => go(`/collection/${c.id}`) },
        { label: 'Rename', icon: 'pencil', run: () => rename(c, run, at) },
        { label: 'Refresh', icon: 'refresh', run: () => run('POST', `${at}/refresh`) },
        '-', { label: 'Remove', icon: 'trash', danger: true, run: async () => { if (await confirmDialog(`Remove ${c.name}?`, 'Its row and page go. Nothing changes where it comes from.', 'Remove', true)) run('DELETE', at); } },
      ], { align: 'right', title: c.name });
    }
    clearTimeout(timer);
    if (have.catalogs.some((c) => c.loading)) timer = setTimeout(() => { if (box.isConnected) again(); }, 2000);
  };
  const again = async () => { try { drawMine(await api('/api/me/catalogs')); } catch (e) { toast(e.message); } };
  const rename = (c, run, at) => {
    const b = $$('.sr', mine)[have.catalogs.indexOf(c)]?.querySelector('b');
    if (!b) return;
    const input = el(`<input type="text" class="cat-name" maxlength="120" aria-label="Name" value="${esc(c.name)}">`);
    b.replaceWith(input);
    input.focus();
    input.select();
    let done = false;
    const end = (save) => { if (done) return; done = true; const name = input.value.trim(); if (save && name && name !== c.name) run('PATCH', at, { name }); else drawMine(have); };
    input.onblur = () => end(true);
    input.onkeydown = (e) => { if (e.key === 'Enter') end(true); if (e.key === 'Escape') { e.stopPropagation(); end(false); } };
  };
  // offers draws what can be added, each with its button.
  const offers = (list) => list.map((f, i) => setRow(f.name, [f.detail, f.count ? count(f.count, 'title') : ''].filter(Boolean).join(' · '), f.added ? '<span class="trail">Added</span>' : `<button type="button" class="btn small" data-add="${i}">Add</button>`)).join('');
  const bindOffers = (node, list, redraw) => {
    for (const b of $$('[data-add]', node)) b.onclick = async () => {
      b.disabled = true;
      const f = list[b.dataset.add];
      try { drawMine(await api('/api/me/catalogs', { method: 'POST', body: { catalogs: [f] } })); f.added = true; } catch (e) { toast(e.message); }
      redraw();
    };
  };
  $('.find-form', box).onsubmit = async (e) => {
    e.preventDefault();
    const b = $('button', e.target);
    b.disabled = true;
    found.innerHTML = '<div class="sr"><div class="tx"><small>Looking…</small></div></div>';
    try {
      const r = await api('/api/me/catalogs/find', { method: 'POST', body: { url: e.target.url.value.trim() } });
      const draw = () => { found.innerHTML = offers(r.catalogs); bindOffers(found, r.catalogs, draw); };
      draw();
    } catch (x) { found.innerHTML = setRow('Nothing to add', x.message); }
    b.disabled = false;
  };
  drawMine(have);
  try {
    for (const a of (await api('/api/me/catalogs/lists')).accounts) {
      const node = el('<div></div>');
      accounts.append(node);
      const draw = () => { node.innerHTML = a.lists.length ? section(`From ${a.label}`, [offers(a.lists)], { foot: a.error || '' }) : section(`From ${a.label}`, [setRow('Couldn’t load your lists', a.error)]); bindOffers(node, a.lists, draw); };
      draw();
    }
  } catch {}
}
draws.catalogs = catalogs;

// ---------------------------------------------------------------- Simkl, Trakt, MDBList and BingeCat

// trackers draws the accounts the server's owner set up to be linked. An
// older server knows two and doesn't list them.
async function trackers(box) {
  let list;
  try { list = (await api('/api/me/trackers')).trackers.filter((t) => t.available || t.linked); } catch { list = [{ id: 'simkl', label: 'Simkl' }, { id: 'trakt', label: 'Trakt' }]; }
  for (const t of list) { const node = el('<div></div>'); box.append(node); tracker(node, t.id, t.label); }
}

// tracker links an account: what you watch is sent there, the history you
// already have there can be brought in, and the watchlists follow each other.
async function tracker(box, which, name) {
  const base = `/api/me/${which}`;
  let st;
  try { st = await api(base); } catch { return box.remove(); }
  if (!st.available && !st.linked) return box.remove();
  const a = st.account || {}, busy = st.importing || a.importStatus === 'running', rows = [];
  if (st.linked) {
    const past = busy ? 'Bringing in your history…' : a.importStatus === 'done' ? `Last brought in ${new Date(a.importAt * 1000).toLocaleDateString(undefined, { dateStyle: 'medium' })}: ${count(a.importMovies, 'movie')} and ${count(a.importEpisodes, 'episode')}`
      : a.importStatus ? `Couldn’t bring it in: ${a.importStatus}` : `Marks what you watched on ${name} as watched here`;
    rows.push(setRow(a.username || 'Connected', `Connected to ${name}`, '<button type="button" class="btn small danger" data-a="unlink">Disconnect</button>'),
      setRow(`Send what I watch to ${name}`, 'As you play, and when you mark something watched', toggle(`${which}-send`, a.scrobble, `Send what I watch to ${name}`)),
      a.watchlist !== undefined && setRow('Sync my watchlist', `Titles you add or remove here change on ${name} too, and the other way around`, toggle(`${which}-list`, a.watchlist, 'Sync my watchlist')),
      setRow('Your history', past, `<button type="button" class="btn small" data-a="import"${busy ? ' disabled' : ''}>Import again</button>`));
  } else if (st.pending && !st.pending.error) {
    rows.push(`<div class="sr"><div class="tx"><small>Open <a class="link" href="${esc(st.pending.urlComplete || st.pending.url)}" target="_blank" rel="noopener">${esc(st.pending.url.replace(/^https?:\/\//, ''))}</a> and enter</small><div class="link-code">${esc(st.pending.userCode)}</div><small>Waiting for you to approve it on ${name}…</small></div><div class="end"><button type="button" class="btn small" data-a="cancel">Cancel</button></div></div>`);
  } else rows.push(setRow(`Connect ${name}`, st.pending?.error || `Bring in what you’ve already watched, and keep ${name} and your watchlist up to date`, '<button type="button" class="btn small" data-a="link">Connect</button>'));
  // Trakt's API policy asks for this credit.
  box.innerHTML = section(name, rows, { foot: which === 'trakt' ? 'Wren TV uses Trakt but is not endorsed or certified by Trakt.' : '' });
  const again = () => tracker(box, which, name);
  const does = {
    link: async () => { const p = await api(`${base}/link`, { method: 'POST' }); if (p.urlComplete) window.open(p.urlComplete, '_blank', 'noopener'); },
    cancel: () => api(`${base}/link`, { method: 'DELETE' }),
    unlink: async () => { if (await confirmDialog(`Disconnect ${name}?`, `What you watch here is no longer sent to ${name}, and your watchlists stop following each other. Nothing already there or here is removed.`, 'Disconnect', true)) await api(base, { method: 'DELETE' }); },
    import: () => api(`${base}/import`, { method: 'POST' }),
  };
  for (const b of $$('[data-a]', box)) b.onclick = async (e) => { e.stopPropagation(); b.disabled = true; try { await does[b.dataset.a](); } catch (x) { toast(x.message); } again(); };
  const send = $(`#${which}-send`, box);
  if (send) send.onchange = () => api(base, { method: 'PATCH', body: { scrobble: send.checked } }).catch((x) => { toast(x.message); again(); });
  const list = $(`#${which}-list`, box);
  if (list) list.onchange = () => api(base, { method: 'PATCH', body: { watchlist: list.checked } }).catch((x) => { toast(x.message); again(); });
  if ((st.pending && !st.pending.error) || busy) setTimeout(() => { if (box.isConnected) again(); }, 3000);
}
