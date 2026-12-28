// Profiles: who's watching, switching, and making and changing them. The
// server keeps them; only the open one's token is ever saved.
import * as host from './host.js';
import { api, state, isFresh, markOpened, saveServerToken, resetPin, usingAccount } from './api.js';
import { esc, $, $$, el, toast, confirmDialog } from './ui.js';
import { ic } from './kit.js';
import MON from './monsters.js';
import { go, render, startOver, refresh, isAdmin, isKids } from './app.js';

// ---------------------------------------------------------------- faces

// An egg is a profile that hasn't picked a monster yet.
export const HUES = ['#E04A2A', '#FFC145', '#35A862', '#12AFA2', '#3B79F7', '#6B4BD8', '#DB2F8D', '#33204F'];
const monster = (id) => MON.list.find((m) => m.id === id) || MON.list.find((m) => m.id === 'egg');
const monsters = MON.list.filter((m) => m.id !== 'egg');
const colorOf = (p) => p.color || monster(p.avatar).bg;
const nameOf = (id) => (monster(id).id === 'egg' ? 'An egg' : monster(id).name);
export const face = (p, lock = false) => `<span class="mface">${MON.svg(monster(p.avatar).id, p.color || undefined)}${lock && p.hasPin ? `<span class="lock">${ic.lock}</span>` : ''}</span>`;
const kidsLine = (p) => (p.main ? 'Main profile' : p.kids ? 'Kids' : '');

// ---------------------------------------------------------------- what this browser remembers

const get = (k) => { try { return localStorage.getItem(k); } catch { return null; } };
const set = (k, v) => { try { v == null ? localStorage.removeItem(k) : localStorage.setItem(k, v); } catch {} };
const askKey = 'wrentv.askWhosWatching';
export const asksWho = () => get(askKey) === '1';
export const setAsksWho = (on) => set(askKey, on ? '1' : null);
const tabKey = () => `wrentv.asked.${state.server?.serverId || state.server?.machineId || ''}`;
const asked = () => { try { return !!sessionStorage.getItem(tabKey()); } catch { return true; } };
const markAsked = () => { try { sessionStorage.setItem(tabKey(), '1'); } catch {} };

// Whether the main profile manages the server, which only it can say: the
// others offer "Manage server" too, by way of it.
const adminKey = () => `wrentv.mainAdmin.${state.server?.serverId || state.server?.machineId || ''}.${main()?.id || ''}`;
const main = () => state.profiles?.find((p) => p.main);
export const canManageServer = () => !isKids() && (isAdmin() || (!!state.profile && !state.profile.main && get(adminKey()) === '1'));

// ---------------------------------------------------------------- at the door

const waiting = () => Object.assign(new Error('waiting'), { waiting: true });
let atDoor = false;  // the pages fill the window, with nothing under them
let using = null;    // the token to ask with, while it isn't the saved one
const ask = (path, opts = {}) => api(path, { ...opts, token: using || undefined });
const loadList = async () => {
  const d = await ask('/api/me/profiles');
  state.profiles = d.profiles || [];
  state.canManage = !!d.canManage;
  return d;
};

// door settles who's watching before anything of theirs is loaded. It returns
// when that's known, or puts its own page up and throws an error marked waiting.
export async function door() {
  if (!state.server?.profiles) { state.profiles = null; state.canManage = false; state.guarded = false; return; }
  // Signing in a TV says nothing about who's watching here.
  state.skipped = location.pathname === '/link';
  if (state.skipped) return;
  using = null;
  // Asked again once the list is here: loading it can be what signs in.
  const mustAsk = () => isFresh() || (asksWho() && !asked());
  let d;
  try { d = await loadList(); } catch (e) {
    // Never slip past the question because the list didn't load.
    if (mustAsk() || e.status === 401) throw e;
    return;
  }
  const list = state.profiles;
  state.guarded = list.length > 1 || list.some((p) => p.hasPin);
  if (!list.some((p) => p.current)) { atDoor = true; viewWho('That profile was deleted on another device.'); throw waiting(); }
  if (d.canManage && d.setup) { atDoor = true; viewSetup(); throw waiting(); }
  if (mustAsk() && state.guarded) { atDoor = true; viewWho(); throw waiting(); }
  markOpened();
  markAsked();
}

// Everything is loaded: remember what the main profile may do.
export function settled() {
  if (state.profile?.main) set(adminKey(), isAdmin() ? '1' : null);
  setTimeout(news, 900);
}

// ---------------------------------------------------------------- the pages' frame

let layer = null;
function screen(body, { back, glow, top, foot = '' } = {}) {
  const node = el(`<div class="door${atDoor ? '' : ' over'}"${glow ? ` style="--glow:${glow}"` : ''} role="${atDoor ? 'main' : 'dialog'}">
    ${back ? `<button type="button" class="rb back2" aria-label="Back">${ic.back}</button>` : ''}<img class="lockup" src="/brand/wren-tv-horizontal-on-dark.svg" alt="Wren TV">
    <div class="mid${top ? ' top' : ''}">${body}</div>${foot ? `<div class="foot">${foot}</div>` : ''}</div>`);
  if (back) $('.back2', node).onclick = back;
  node.goBack = back;
  if (atDoor) $('#app').replaceChildren(node);
  else { layer ? layer.replaceWith(node) : document.body.append(node); document.body.classList.add('locked'); }
  layer = node;
  scrollTo(0, atDoor ? 0 : scrollY);
  return node;
}
function leave() {
  if (!atDoor) { layer?.remove(); document.body.classList.remove('locked'); }
  layer = null;
}
document.addEventListener('keydown', (e) => {
  if (e.key !== 'Escape' || !layer?.isConnected || $('.modal-bg')) return;
  e.preventDefault();
  e.stopImmediatePropagation();
  layer.goBack?.();
}, true);

// ---------------------------------------------------------------- opening one

// openProfile gets its token, asking for its PIN if it has one. Back resolves null.
function openProfile(p, { back }) {
  if (!p.hasPin) return ask(`/api/me/profiles/${p.id}/open`, { method: 'POST', body: {} }).then((d) => d.token, (e) => (e.pinRequired ? pinPage(p, back) : Promise.reject(e)));
  return pinPage(p, back);
}

const greet = (p) => {
  const n = el(`<div class="hello" style="--glow:${colorOf(p)}">${face(p)}<h1>Hi, ${esc(p.name)}</h1></div>`);
  document.body.append(n);
  setTimeout(() => { n.classList.add('out'); setTimeout(() => n.remove(), 360); }, 1100);
};

// watchAs makes a profile the one that's open here, and starts its pages afresh.
async function watchAs(p, token) {
  saveServerToken(token);
  markAsked();
  using = null;
  greet(p);
  const door = atDoor;
  await new Promise((ok) => setTimeout(ok, 200));
  leave();
  atDoor = false;
  startOver();
  // Someone else's page isn't where a switch should land; a link opened by
  // signing in is.
  door ? render() : go('/');
}

// choose opens a profile from a list of faces.
async function choose(p, again) {
  try {
    const token = await openProfile(p, { back: again });
    if (token) await watchAs(p, token);
  } catch (e) { again(); toast(e.message); }
}

// Switching from the menu.
export async function switchTo(p) {
  if (p.current) return;
  atDoor = false;
  try {
    const token = await openProfile(p, { back: leave });
    if (token) await watchAs(p, token);
  } catch (e) { leave(); toast(e.message); }
}
export const switchRow = () => `<div class="faces-row">${state.profiles.filter((p) => p.id !== state.profile?.id).map((p) => `<button type="button" data-p="${esc(p.id)}" aria-label="Switch to ${esc(p.name)}">${face(p, true)}<span class="nm">${esc(p.name)}</span></button>`).join('')}</div>`;
export function bindSwitchRow(node, close) {
  for (const b of $$('[data-p]', node)) b.onclick = () => { close(); switchTo(state.profiles.find((p) => p.id === b.dataset.p)); };
}

// ---------------------------------------------------------------- who's watching

const faceButton = (p, sub) => `<button type="button" data-p="${esc(p.id)}">${face(p, true)}<b>${esc(p.name)}</b>${sub ? `<small>${esc(sub)}</small>` : ''}</button>`;
const grid = (list, sub, add) => `<div class="facegrid${list.length > 6 ? ' many' : ''}">${list.map((p) => faceButton(p, sub(p))).join('')}${add ? `<button type="button" data-add><span class="plus">${ic.plus}</span><b>Add profile</b></button>` : ''}</div>`;

function viewWho(note = '') {
  const list = state.profiles;
  const n = screen(`<h1>Who’s watching?</h1>${note ? `<div class="notepill">${esc(note)}</div>` : ''}${grid(list, (p) => (p.kids ? 'Kids' : ''), list.length < 10)}`,
    { foot: `<button type="button" class="btn" data-manage>${ic.pencil}Manage profiles</button><button type="button" class="btn ghost" data-out>Sign out</button>` });
  for (const b of $$('[data-p]', n)) b.onclick = () => choose(list.find((p) => p.id === b.dataset.p), () => viewWho(note));
  $('[data-manage]', n).onclick = () => asMain(viewManage, () => viewWho(note));
  $('[data-add]', n)?.addEventListener('click', () => asMain(() => viewEdit(null, { back: () => viewWho(note), done: () => viewWho(note) }), () => viewWho(note)));
  $('[data-out]', n).onclick = () => { atDoor = false; using = null; host.signOut(); };
  $('.facegrid button', n)?.focus({ preventScroll: true });
}

// asMain opens the main profile first, which is the only one that can change
// the others, without making it who's watching.
async function asMain(then, back) {
  if (state.canManage && !main()?.hasPin) return then();
  try {
    const token = await openProfile(main(), { back });
    if (!token) return;
    using = token;
    await loadList();
    then();
  } catch (e) { back(); toast(e.message); }
}

// mainFor asks for the main profile on the way to the console, which only it
// can use, then carries on there.
export function mainFor(then, { stay } = {}) {
  const m = main();
  atDoor = !!stay;
  const again = () => mainFor(then, { stay });
  const no = () => { leave(); atDoor = false; stay?.(); };
  const n = screen(`<h1>Switch to ${esc(m?.name || 'the main profile')}?</h1><p class="lead">Only the main profile can manage the server.</p>
    <div class="facegrid">${m ? faceButton(m, '') : ''}</div>`,
    { back: no, glow: m && colorOf(m), foot: '<button type="button" class="btn primary lg" data-yes>Switch and manage</button><button type="button" class="btn lg" data-no>Not now</button>' });
  $('[data-no]', n).onclick = no;
  const yes = async () => {
    try {
      const token = await openProfile(m, { back: again });
      if (!token) return;
      saveServerToken(token);
      markAsked();
      then();
    } catch (e) { again(); toast(e.message); }
  };
  $('[data-yes]', n).onclick = yes;
  $('[data-p]', n)?.addEventListener('click', yes);
}

// ---------------------------------------------------------------- managing them

export function manage() {
  atDoor = false;
  state.profile?.main ? viewManage() : viewEdit(state.profiles.find((p) => p.id === state.profile.id) || state.profile, { back: leave, done: finish });
}
export function edit(p) { atDoor = false; viewEdit(p, { back: leave, done: finish }); }
// Back to the page underneath, with whatever changed.
async function finish() {
  leave();
  await reload();
}
async function reload() {
  try {
    await loadList();
    const me = state.profiles.find((p) => p.current);
    if (me) state.profile = me;
  } catch {}
  refresh();
}

function viewManage() {
  const door = atDoor;
  const back = door ? () => { viewWho(); } : finish;
  const list = state.profiles;
  const n = screen(`<h1>Manage profiles</h1><p class="lead">Pick one to change it.</p>${grid(list, kidsLine, list.length < 10)}`, { back, foot: '<button type="button" class="btn primary lg" data-done>Done</button>' });
  const opts = { back: viewManage, done: viewManage };
  for (const b of $$('[data-p]', n)) b.onclick = () => viewEdit(list.find((p) => p.id === b.dataset.p), opts);
  $('[data-add]', n)?.addEventListener('click', () => viewEdit(null, opts));
  $('[data-done]', n).onclick = back;
}

const ratings = [['TV-Y7', 'TV-Y7'], ['TV-G', 'G and TV-G'], ['TV-PG', 'PG and TV-PG'], ['PG-13', 'PG-13'], ['TV-14', 'TV-14']];
const sameRating = { G: 'TV-G', PG: 'TV-PG' };

// viewEdit makes a profile, or changes one. draft carries what's been typed
// over to the monster and PIN pages and back.
function viewEdit(p, { back, done }, draft = null) {
  const d = draft || (p ? { name: p.name, avatar: p.avatar, color: p.color || '', kids: !!p.kids, kidsRating: sameRating[p.kidsRating] || p.kidsRating || 'TV-PG', hasPin: !!p.hasPin }
    : { name: '', avatar: 'egg', color: '', kids: false, kidsRating: 'TV-PG', hasPin: false });
  const again = () => viewEdit(p, { back, done }, d);
  const m = main();
  const own = !p || !p.main;
  const n = screen(`<div class="stage small">${face(d)}</div><button type="button" class="btn small" data-pick style="margin-top:16px">${p && d.avatar !== 'egg' ? 'Change monster' : 'Pick a monster'}</button>
    <form class="form"><div class="cardbox"><div class="sr"><div class="tx"><b>Name</b></div><div class="end"><input type="text" name="name" maxlength="24" placeholder="Their name" autocomplete="off" value="${esc(d.name)}" aria-label="Name"></div></div></div>
    ${own && state.canManage ? `<div class="cardbox"><div class="sr"><div class="tx"><b>Kids’ profile</b><small>Hides titles above a rating, unrated titles, Live TV and Settings</small></div><div class="end"><input type="checkbox" role="switch" class="tgl" data-kids aria-label="Kids’ profile"${d.kids ? ' checked' : ''}></div></div>
      ${d.kids ? `<div class="sr"><div class="tx"><b>Highest rating</b></div><div class="end"><select data-rating aria-label="Highest rating">${ratings.map(([v, l]) => `<option value="${v}"${v === d.kidsRating ? ' selected' : ''}>${l}</option>`).join('')}</select></div></div>` : ''}</div>` : ''}
    ${own && d.kids && m && !m.hasPin ? `<div class="warnbox">${ic.warn}<span>${esc(m.name)}’s profile has no PIN, so ${esc(d.name.trim() || 'they')} could open it.</span><button type="button" class="btn small" data-mainpin>Add PIN</button></div>` : ''}
    <div class="cardbox"><div class="sr"><div class="tx"><b>PIN</b><small>${d.hasPin ? 'Asked for each time this profile opens' : 'Anyone on this account can open this profile'}</small></div>
      <div class="end">${d.hasPin ? '<button type="button" class="btn small" data-newpin>Change PIN</button>' : ''}<input type="checkbox" role="switch" class="tgl" data-pin aria-label="PIN"${d.hasPin ? ' checked' : ''}></div></div></div>
    <p class="small muted" style="margin:12px 4px 0">${p?.main ? 'This is the main profile. It adds and removes the others, and it’s the only one that can manage the server.' : p ? '' : 'Starts with an empty history, watchlist and settings.'}</p>
    <div class="err" role="alert"></div>
    <div class="bar2"><button class="btn primary lg">${p ? 'Save' : 'Create'}</button><button type="button" class="btn lg" data-cancel>Cancel</button></div>
    ${p && own && state.canManage ? '<div class="bar2"><button type="button" class="btn danger ghost" data-del>Delete profile</button></div>' : ''}</form>`,
    { back, glow: colorOf(d), top: true });
  $('h1', n) || $('.stage', n).before(el(`<h1 class="edit-h">${p ? 'Edit profile' : 'New profile'}</h1>`));
  const name = $('[name=name]', n);
  name.oninput = () => { d.name = name.value; };
  $('[data-pick]', n).onclick = () => viewPick(d, { name: d.name.trim(), skip: p?.id, back: again, done: again });
  $('.stage', n).onclick = $('[data-pick]', n).onclick;
  $('[data-cancel]', n).onclick = back;
  $('[data-kids]', n)?.addEventListener('change', (e) => { d.kids = e.target.checked; again(); });
  $('[data-rating]', n)?.addEventListener('change', (e) => { d.kidsRating = e.target.value; });
  const newPin = () => choosePin({ back: again, done: (pin) => { d.pin = pin; d.hasPin = true; again(); } });
  $('[data-newpin]', n)?.addEventListener('click', newPin);
  $('[data-pin]', n).onchange = (e) => { if (e.target.checked) newPin(); else { d.pin = ''; d.hasPin = false; again(); } };
  $('[data-mainpin]', n)?.addEventListener('click', () => choosePin({ back: again, done: async (pin) => {
    try { await ask(`/api/me/profiles/${m.id}`, { method: 'PATCH', body: { pin } }); await loadList(); toast('Saved'); } catch (e) { toast(e.message); }
    again();
  } }));
  $('[data-del]', n)?.addEventListener('click', async () => {
    if (!await confirmDialog(`Delete ${p.name}?`, `${p.name}’s history, watchlist, settings and Simkl link are deleted. This can’t be undone.`, 'Delete')) return;
    try { await ask(`/api/me/profiles/${p.id}`, { method: 'DELETE' }); await loadList(); toast(`${p.name} was deleted`); done(); } catch (e) { $('.err', n).textContent = e.message; }
  });
  $('form', n).onsubmit = async (e) => {
    e.preventDefault();
    const b = $('.btn.primary', n);
    if (!d.name.trim()) { $('.err', n).textContent = 'Give the profile a name.'; return name.focus(); }
    b.disabled = true;
    const body = { name: d.name.trim(), avatar: d.avatar, color: d.color };
    if (d.pin !== undefined) body.pin = d.pin;
    if (own && state.canManage) { body.kids = d.kids; if (d.kids) body.kidsRating = d.kidsRating; }
    try {
      await ask(p ? `/api/me/profiles/${p.id}` : '/api/me/profiles', { method: p ? 'PATCH' : 'POST', body });
      await loadList();
      toast(p ? 'Saved' : `${body.name} is ready`);
      done();
    } catch (x) { $('.err', n).textContent = x.message; b.disabled = false; }
  };
  if (!p && !d.name && innerWidth > 760) name.focus();
}

// ---------------------------------------------------------------- picking a monster

function viewPick(d, { name, skip, back, done, setup }) {
  let cur = { avatar: d.avatar || 'egg', color: d.color || '' };
  const others = (state.profiles || []).filter((p) => p.id !== skip);
  const has = (id) => others.find((p) => p.avatar === id)?.name || '';
  const n = screen(`<h1>Pick a monster${name ? `, ${esc(name)}` : ''}</h1>
    <div class="picker2"><div class="left-col"><div class="stage"></div><h2></h2><p class="muted line"></p><div class="swatches" role="group" aria-label="Color"></div>
      <div class="bar2"><button type="button" class="btn lg" data-any aria-label="Surprise me">${ic.dice}<span>Surprise me</span></button><button type="button" class="btn primary lg" data-ok></button></div></div>
    <div class="pick-grid">${[monster('egg'), ...monsters].map((m) => `<button type="button" data-m="${m.id}" aria-label="${esc(nameOf(m.id))}">${face({ avatar: m.id })}<small>${esc(has(m.id))}</small></button>`).join('')}</div></div>`, { back, top: true });
  const stage = $('.stage', n);
  const paint = () => {
    const m = monster(cur.avatar), egg = m.id === 'egg';
    n.style.setProperty('--glow', colorOf(cur));
    stage.innerHTML = face(cur);
    $('h2', n).textContent = nameOf(m.id);
    $('.line', n).textContent = m.line;
    const hues = ['', ...HUES.filter((h) => h.toLowerCase() !== m.bg.toLowerCase()).slice(0, 6)];
    $('.swatches', n).innerHTML = hues.map((h) => `<button type="button" data-c="${h}" style="--c:${h || m.bg}" class="${h === cur.color ? 'on' : ''}" aria-label="Color ${h || 'its own'}"></button>`).join('');
    $('[data-ok]', n).textContent = setup ? (egg ? 'Stay an egg' : 'Continue') : egg ? 'Keep the egg' : `Use ${m.name}`;
    for (const b of $$('[data-m]', n)) b.classList.toggle('on', b.dataset.m === m.id);
  };
  // From an egg, the monster hatches.
  const pick = async (id) => {
    if (id === cur.avatar) return;
    const hatch = cur.avatar === 'egg' && id !== 'egg' && !matchMedia('(prefers-reduced-motion: reduce)').matches;
    cur = { avatar: id, color: '' };
    if (hatch) {
      stage.classList.add('shake');
      await new Promise((ok) => setTimeout(ok, 660));
      stage.classList.remove('shake');
      if (!n.isConnected) return;
    }
    paint();
    stage.classList.remove('hatch');
    void stage.offsetWidth;
    stage.classList.add('hatch');
    if (hatch) for (let i = 0; i < 10; i++) {
      const a = (i / 10) * Math.PI * 2, bit = el(`<i style="--x:${Math.round(Math.cos(a) * 170)}px;--y:${Math.round(Math.sin(a) * 150)}px;--r:${i * 77}deg"></i>`);
      stage.append(bit);
      setTimeout(() => bit.remove(), 720);
    }
  };
  $('.pick-grid', n).onclick = (e) => { const b = e.target.closest('[data-m]'); if (b) pick(b.dataset.m); };
  $('.swatches', n).onclick = (e) => { const b = e.target.closest('[data-c]'); if (b) { cur.color = b.dataset.c; paint(); } };
  $('[data-any]', n).onclick = () => {
    const free = monsters.filter((m) => m.id !== cur.avatar && !has(m.id)), from = free.length ? free : monsters;
    pick(from[Math.floor(Math.random() * from.length)].id);
  };
  $('[data-ok]', n).onclick = () => { Object.assign(d, cur); done(d); };
  paint();
}

// ---------------------------------------------------------------- PINs

const dots = (k) => `<div class="pin-dots" aria-hidden="true">${[0, 1, 2, 3].map((i) => `<i class="${i < k ? 'on' : ''}"></i>`).join('')}</div>`;

// keypad collects four numbers from the page's keys or a keyboard. enter gets
// them, and says whether to start again with a message.
function keypad(n, enter, back) {
  let pin = '', busy = false, until = 0, ticking = 0;
  const err = $('.err', n), row = $('.pin-dots', n);
  const show = () => $$('i', row).forEach((i, k) => i.classList.toggle('on', k < pin.length));
  const wait = (sec) => {
    until = Date.now() + sec * 1000;
    clearInterval(ticking);
    const tick = () => {
      const s = Math.ceil((until - Date.now()) / 1000);
      if (s <= 0 || !n.isConnected) { clearInterval(ticking); err.textContent = ''; return; }
      err.textContent = `Too many tries. Wait ${s} second${s === 1 ? '' : 's'}.`;
    };
    ticking = setInterval(tick, 500);
    tick();
  };
  const press = async (k) => {
    if (busy || Date.now() < until) return;
    if (k === 'back') { pin = pin.slice(0, -1); return show(); }
    if (pin.length >= 4) return;
    pin += k;
    err.textContent = '';
    show();
    if (pin.length < 4) return;
    busy = true;
    const bad = await enter(pin);
    busy = false;
    if (!bad) return;
    pin = '';
    row.classList.remove('no');
    void row.offsetWidth;
    row.classList.add('no');
    show();
    bad.wait ? wait(bad.wait) : (err.textContent = bad.message);
  };
  $('.keys', n).onclick = (e) => { const b = e.target.closest('button'); if (!b) return; b.dataset.k === 'cancel' ? back() : press(b.dataset.k); b.blur(); };
  const key = (e) => {
    if (!n.isConnected) return document.removeEventListener('keydown', key);
    if (/^\d$/.test(e.key)) press(e.key); else if (e.key === 'Backspace') press('back'); else return;
    e.preventDefault();
  };
  document.addEventListener('keydown', key);
}
const keys = `<div class="keys">${[1, 2, 3, 4, 5, 6, 7, 8, 9].map((k) => `<button type="button" data-k="${k}">${k}</button>`).join('')}<button type="button" class="word" data-k="cancel">Cancel</button><button type="button" data-k="0">0</button><button type="button" class="word" data-k="back">Delete</button></div>`;

// pinPage resolves to the profile's token, or null when they go back.
function pinPage(p, back) {
  return new Promise((resolve) => {
    const out = () => { resolve(null); back(); };
    const show = () => {
      const n = screen(`<div class="stage small">${face(p)}</div><h1 style="margin-top:18px">Hi, ${esc(p.name)}</h1><p class="lead">Type your PIN</p>${dots(0)}${keys}<div class="err" role="alert"></div>`,
        { back: out, glow: colorOf(p), foot: '<button type="button" class="btn ghost" data-forgot>Forgot PIN?</button>' });
      keypad(n, async (pin) => {
        try { const d = await ask(`/api/me/profiles/${p.id}/open`, { method: 'POST', body: { pin } }); resolve(d.token); return null; } catch (e) {
          return e.retryAfter ? { wait: e.retryAfter } : { message: e.pinRequired ? 'That’s not it. Try again.' : e.message };
        }
      }, out);
      $('[data-forgot]', n).onclick = () => forgot(p, show, resolve);
    };
    show();
  });
}

function forgot(p, back, opened) {
  const m = main();
  if (!p.main) {
    const n = screen(`<div class="stage small">${face(p)}</div><h1 style="margin-top:18px">Forgot PIN?</h1><p class="lead">${esc(m?.name || 'The main profile')} can remove it: open ${esc(m?.name || 'the main')}${m ? '’s' : ''} profile, then Manage profiles, then ${esc(p.name)}.</p>`,
      { back, glow: colorOf(p), foot: '<button type="button" class="btn primary lg" data-ok>OK</button>' });
    $('[data-ok]', n).onclick = back;
    return;
  }
  const n = screen(`<div class="stage small">${face(p)}</div><h1 style="margin-top:18px">Forgot PIN?</h1><p class="lead">Type the ${usingAccount() ? 'Wren TV account’s' : 'account’s'} password to remove it.</p>
    <form class="form" style="max-width:340px"><input type="password" name="password" autocomplete="current-password" aria-label="Password" placeholder="Password" required><div class="err" role="alert"></div>
    <div class="bar2"><button class="btn primary lg">Remove PIN</button></div></form>`, { back, glow: colorOf(p) });
  $('input', n).focus();
  $('form', n).onsubmit = async (e) => {
    e.preventDefault();
    const b = $('.btn.primary', n);
    b.disabled = true;
    try { const d = await resetPin($('input', n).value); toast('PIN removed'); opened(d.token); } catch (x) {
      $('.err', n).textContent = /password|credentials|grant/i.test(x.message) ? 'That password isn’t right.' : x.message;
      b.disabled = false;
    }
  };
}

function choosePin({ back, done, note = '' }) {
  const n = screen(`<h1>Choose a PIN</h1><p class="lead">4 numbers. You’ll need it to open this profile.</p>${dots(0)}${keys}<div class="err" role="alert">${esc(note)}</div>`, { back });
  keypad(n, async (first) => {
    const n2 = screen(`<h1>Type it again</h1><p class="lead">So we know it’s right</p>${dots(0)}${keys}<div class="err" role="alert"></div>`, { back });
    keypad(n2, async (second) => { second === first ? done(first) : choosePin({ back, done, note: 'Those didn’t match. Start again.' }); return null; }, back);
    return null;
  }, back);
}

// ---------------------------------------------------------------- the first time

function viewSetup() {
  const m = main();
  const d = { name: m.name || '', avatar: m.avatar || 'egg', color: m.color || '' };
  const step1 = () => {
    const n = screen(`<h1>What should we call you?</h1><p class="lead">This is your profile. You can change it any time.</p>
      <form class="form" style="max-width:360px"><input type="text" name="name" maxlength="24" autocomplete="off" value="${esc(d.name)}" aria-label="Your name" style="text-align:center;height:52px;font-size:18px"><div class="err" role="alert"></div><div class="bar2"><button class="btn primary lg">Continue</button></div></form>`);
    $('input', n).select();
    $('form', n).onsubmit = (e) => {
      e.preventDefault();
      d.name = $('input', n).value.trim();
      if (!d.name) { $('.err', n).textContent = 'Type a name first.'; return; }
      step2();
    };
  };
  const step2 = () => viewPick(d, { name: d.name, skip: m.id, back: step1, setup: true, done: async () => {
    try { await ask(`/api/me/profiles/${m.id}`, { method: 'PATCH', body: { name: d.name, avatar: d.avatar, color: d.color } }); await loadList(); step3(); } catch (e) { toast(e.message); }
  } });
  const step3 = () => {
    const others = state.profiles.filter((p) => !p.main);
    const n = screen(`<h1>Does anyone else watch here?</h1><p class="lead">Give them a profile, so their shows and history stay out of yours.</p>${grid(state.profiles, (p) => (p.kids ? 'Kids' : ''), false)}`,
      { foot: `<button type="button" class="btn lg" data-more>${ic.plus}Add someone</button><button type="button" class="btn primary lg" data-go>${others.length ? 'Start watching' : 'Just me for now'}</button>` });
    const add = () => viewEdit(null, { back: step3, done: step3 });
    $('[data-more]', n).onclick = add;
    for (const b of $$('[data-p]', n)) b.onclick = () => viewEdit(state.profiles.find((p) => p.id === b.dataset.p), { back: step3, done: step3 });
    $('[data-go]', n).onclick = async () => {
      const me = main();
      markOpened();
      markAsked();
      set(newsKey(), '1');
      atDoor = false;
      layer = null;
      greet(me);
      setTimeout(render, 200);
    };
  };
  step1();
}

// ---------------------------------------------------------------- news

const newsKey = () => `wrentv.profilesNews.${state.user?.id || main()?.id || ''}`;
function news() {
  if (!state.canManage || state.profiles?.length !== 1 || get(newsKey()) || layer || !$('.shell') || $('.player, .modal-bg')) return;
  set(newsKey(), '1');
  const bg = el(`<div class="modal-bg"><div class="modal news" role="dialog" aria-modal="true"><div class="three">${['oogle', 'chomp', 'derp'].map((a) => face({ avatar: a })).join('')}</div>
    <h2>Everyone gets a profile</h2><div class="body">Give each person their own history, watchlist and Simkl. Yours stays exactly as it is.</div>
    <div class="foot"><button type="button" class="btn" data-no>Not now</button><button type="button" class="btn primary" data-yes>Set up profiles</button></div></div></div>`);
  const close = () => { bg.remove(); document.removeEventListener('keydown', key); };
  const key = (e) => { if (e.key === 'Escape') close(); };
  document.addEventListener('keydown', key);
  bg.onmousedown = (e) => { if (e.target === bg) close(); };
  $('[data-no]', bg).onclick = close;
  $('[data-yes]', bg).onclick = () => { close(); manage(); };
  document.body.append(bg);
  $('[data-yes]', bg).focus();
}
