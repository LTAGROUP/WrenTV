// How you get in to the player on the server's own address: signing in, claiming
// a new server, approving a TV and going to the console. watch.wrentv.com has
// its own version of this file (and api.js), with the same exports; every other
// file is the same in both.
import { api, account, claimServer, local, state, saveSession, isSupabase, usingAccount } from './api.js';
import { esc, $, $$, toast } from './ui.js';
import { go, here, render, loadMe, isAdmin, startOver } from './app.js';
import { mainFor } from './profiles.js';

const app = $('#app');

// The player lives under /watch; the console has the rest of the address space.
// /link stays where TVs and phones expect it.
export const base = () => '/watch';
export const outside = (path) => /^\/link(\?|$)/.test(path);
// This address is one server's: the others have their own.
export const canSwitch = () => false;
export const switchServer = () => {};

const managing = () => !state.server?.profiles || !state.profile || state.profile.main;
// openConsole goes to a page of the server's console, which shares this
// sign-in and is only the main profile's.
export function openConsole(path) {
  const to = () => location.assign(path);
  managing() ? to() : mainFor(to);
}

export async function boot() {
  try {
    state.server = await api('/api/server');
  } catch (e) {
    problem('Can’t reach the server', e.message);
    return;
  }
  document.title = state.server.name ? `${state.server.name} · Wren TV` : 'Wren TV';
  // A session from another server or auth mode is useless here.
  const s = state.session;
  if (s && !s.token && !(isSupabase() && s.access_token)) saveSession(null);
  render();
}
function problem(title, text) {
  authCard(`<h2>${esc(title)}</h2><p>${esc(text)}</p><div class="actions"><button type="button" class="btn primary" id="again">Try again</button></div>`);
  $('#again').onclick = () => (state.server ? render() : boot());
}

// Shows what stands between this browser and the pages, if anything. True when
// they can be drawn.
export async function enter() {
  const srv = state.server;
  if (!srv) return false;
  if (!state.session) { viewSignIn(); return false; }
  if (isSupabase() && srv.setupRequired) { viewClaim(); return false; }
  // Approving a TV skips the question of who's watching: ask it afterwards.
  if (!state.user || (state.skipped && here() !== '/link')) {
    try {
      await loadMe();
    } catch (e) {
      if (e.waiting) return false; // who's watching is being asked
      if (e.status === 401) { saveSession(null); render(); return false; }
      if (e.status === 409) { srv.setupRequired = true; render(); return false; }
      if (e.status === 403) { viewNoAccess(); return false; }
      problem('Something went wrong', e.message);
      return false;
    }
  }
  // A TV's sign-in code (from its QR code) is approved on its own page.
  if (here() === '/link') { viewLink(); return false; }
  return !toConsole();
}

// Signed in on the way to the console: carry on there, by way of the main
// profile if another one is open.
function toConsole() {
  const next = new URLSearchParams(location.search).get('next');
  if (!next) return false;
  let to = null;
  try { to = new URL(next, location.origin); } catch {}
  if (to?.origin !== location.origin) return false;
  const on = () => location.replace(to.pathname + to.search + to.hash);
  if (!managing()) { mainFor(on, { stay: () => go('/', true) }); return true; }
  if (!isAdmin()) return false;
  on();
  return true;
}

export function signOut() {
  (usingAccount() ? account.signOut() : Promise.resolve(saveSession(null))).finally(() => {
    startOver();
    go('/');
  });
}

// ---------------------------------------------------------------- auth screens

function authCard(inner) {
  app.innerHTML = `<div class="auth-page"><div class="auth"><div class="brand"><img class="lockup" src="/brand/wren-tv-horizontal-on-dark.svg" alt="Wren TV"></div>${inner}</div></div>`;
}

function bindForm(onSubmit) {
  const f = $('form', app);
  f.onsubmit = async (e) => {
    e.preventDefault();
    const btn = $('button[type=submit], button:not([type])', f);
    const err = $('.error', f);
    err.hidden = true;
    btn.disabled = true;
    try {
      await onSubmit(Object.fromEntries(new FormData(f)));
    } catch (ex) {
      err.textContent = ex.message;
      err.hidden = false;
    } finally {
      btn.disabled = false;
    }
  };
  $('input', f)?.focus();
}

function viewSignIn(mode = 'in') {
  const srv = state.server;
  if (!isSupabase() || mode === 'local') {
    authCard(`<p class="muted">${here() === '/link' ? 'Sign in to approve your TV.' : `Sign in to <b>${esc(srv.name)}</b>${isSupabase() ? ' with the username the server admin gave you' : ''}.`}</p>
      <form><div class="field"><label for="f-username">Username</label><input id="f-username" name="username" autocomplete="username" required></div>
      <div class="field"><label for="f-password">Password</label><input id="f-password" name="password" type="password" autocomplete="current-password" required></div>
      <p class="error" hidden></p><button class="btn primary lg wide">Sign in</button></form>
      ${isSupabase() ? '<p class="switch muted">Have a Wren TV account? <button type="button" class="link" data-acct>Sign in with it</button></p>' : ''}`);
    if (isSupabase()) $('[data-acct]', app).onclick = () => viewSignIn('in');
    return bindForm(async (v) => { await local.login(v.username, v.password); render(); });
  }
  const up = mode === 'up';
  const linking = here() === '/link';
  authCard(`<p class="muted">${up ? 'Create your Wren TV account.' : linking ? 'Sign in with your Wren TV account to sign in your TV.' : `Sign in with your Wren TV account to use <b>${esc(srv.name)}</b>.`}</p>
    <form>${up ? '<div class="field"><label for="f-name">Name</label><input id="f-name" name="name" autocomplete="name" required></div>' : ''}
    <div class="field"><label for="f-email">Email</label><input id="f-email" name="email" type="email" autocomplete="email" required></div>
    <div class="field"><label for="f-password">Password</label><input id="f-password" name="password" type="password" minlength="8" autocomplete="${up ? 'new-password' : 'current-password'}" required></div>
    <p class="error" hidden></p><button class="btn primary lg wide">${up ? 'Create account' : 'Sign in'}</button></form>
    <p class="switch muted">${up ? 'Already have an account? <button type="button" class="link" data-sw>Sign in</button>' : 'New to Wren TV? <button type="button" class="link" data-sw>Create an account</button>'}</p>
    ${srv.localAccounts ? '<p class="switch muted">Got a username from this server’s admin? <button type="button" class="link" data-local>Sign in with it</button></p>' : ''}`);
  $('[data-sw]', app).onclick = () => viewSignIn(up ? 'in' : 'up');
  if (srv.localAccounts) $('[data-local]', app).onclick = () => viewSignIn('local');
  bindForm(async (v) => {
    if (up) {
      const signedIn = await account.signUp(v.email.trim(), v.password, v.name.trim());
      if (!signedIn) {
        authCard(`<h2>Check your email</h2><p class="muted">We sent a confirmation link to <b>${esc(v.email)}</b>. Open it, then come back and sign in.</p>
          <button class="btn primary lg wide" style="margin-top:22px" id="back">Back to sign in</button>`);
        $('#back').onclick = () => viewSignIn('in');
        return;
      }
    } else {
      await account.signIn(v.email.trim(), v.password);
    }
    render();
  });
}

function viewClaim() {
  const email = state.session?.user?.email || '';
  authCard(`<h2>Claim ${esc(state.server.name)}</h2>
    <p class="muted">This server isn’t linked to an account yet. Enter the claim code from the server log to make <b>${esc(email)}</b> its owner.</p>
    <pre class="mono">docker logs wrentv 2>&1 | grep claim_code</pre>
    <form><div class="field"><label for="f-code">Claim code</label><input id="f-code" name="code" class="code-input" placeholder="XXXX-XXXX" autocomplete="off" required></div>
    <p class="error" hidden></p><button class="btn primary lg wide">Claim server</button></form>
    <p class="switch muted">Not you? <button type="button" class="link" data-out>Sign out</button></p>`);
  $('[data-out]', app).onclick = signOut;
  bindForm(async (v) => {
    await claimServer(v.code.trim());
    state.server = await api('/api/server');
    toast('Server claimed. Welcome to Wren TV!');
    location.assign('/libraries');
  });
}

// Signs a TV in as this account. A TV connected by address shows a code and a
// QR code of /link?code=…; one that doesn’t know a server yet shows an account
// code (watch.wrentv.com/link), which this page also takes when this server
// uses Wren TV accounts. Whoever approves here is who the TV is signed in as.
async function viewLink() {
  const params = new URLSearchParams(location.search);
  const code = (params.get('code') || '').toUpperCase().replace(/[^A-Z0-9]/g, '');
  const who = state.user?.displayName || state.user?.username || state.session?.user?.email || '';
  const pretty = (c) => c.length === 8 ? c.slice(0, 4) + '-' + c.slice(4) : c;
  if (!code) {
    authCard(`<h2>Sign in a TV</h2>
      <p class="muted">Enter the code shown on your TV.</p>
      <form><div class="field"><label for="f-code">Code</label><input id="f-code" name="code" class="code-input" placeholder="XXXX-XXXX" autocomplete="off" autocapitalize="characters" required></div>
      <p class="error" hidden></p><button class="btn primary lg wide">Continue</button></form>`);
    return bindForm(async (v) => go('/link?code=' + encodeURIComponent(v.code.trim()), true));
  }
  let info;
  let viaAccount = false;
  let accountErr;
  if (usingAccount()) {
    try {
      const d = await account.fn('link-device', { code, check: true });
      info = { device: d.deviceName || 'Your TV' };
      viaAccount = true;
    } catch (e) {
      accountErr = e;
    }
  }
  try {
    info ??= await api('/api/pair/' + code);
  } catch (ex) {
    const e = accountErr || ex;
    authCard(`<h2>Code expired</h2><p class="muted">${esc(e.message)}</p>
      <div class="actions"><button class="btn" id="other">Enter a code</button><a class="btn ghost" href="/">Open Wren TV</a></div>`);
    $('#other').onclick = () => go('/link', true);
    return;
  }
  authCard(`<h2>Sign in ${esc(info.device)}?</h2>
    <p class="muted">${esc(info.device)} will be signed in ${viaAccount ? `to your Wren TV account (<b>${esc(state.session?.user?.email || who)}</b>) and open your servers` : `to <b>${esc(state.server.name)}</b> as <b>${esc(who)}</b>`}. Only approve a code you see on your own TV.</p>
    <p class="link-code">${esc(pretty(code))}</p>
    <p class="error" hidden></p>
    <div class="actions"><button class="btn primary lg wide" id="approve">Sign in TV</button><a class="btn ghost lg" href="/">Not now</a></div>
    <p class="switch muted">Not you? <button type="button" class="link" data-out>Sign out</button></p>`);
  // Signing out stays on this page, so another account can approve.
  $('[data-out]', app).onclick = () => (usingAccount() ? account.signOut() : Promise.resolve(saveSession(null))).finally(() => { state.user = null; render(); });
  $('#approve').onclick = async (e) => {
    e.target.disabled = true;
    try {
      if (viaAccount) await account.fn('link-device', { code });
      else await api('/api/pair/' + code + '/approve', { method: 'POST' });
      authCard(`<h2>You’re all set</h2><p class="muted">${esc(info.device)} is signed in as <b>${esc(who)}</b>. You can close this page.</p>
        <div class="actions"><a class="btn primary lg wide" href="/">Open Wren TV</a></div>`);
    } catch (ex) {
      const err = $('.error', app);
      err.textContent = ex.message;
      err.hidden = false;
      e.target.disabled = false;
    }
  };
}

// An invite only gives access once it's accepted, so they're offered here.
async function viewNoAccess() {
  const email = state.session?.user?.email || '';
  const invites = await account.invites();
  authCard(`<h2>No access</h2>
    <p class="muted"><b>${esc(email)}</b> doesn’t have access to ${esc(state.server.name)}. ${invites.length ? 'If its owner invited you, accept the invite below' : 'Ask the owner to share it with this email address'}.</p>
    ${invites.map((i) => `<div class="field" data-invite="${esc(i.id)}"><div><b>${esc(i.server_name)}</b><br><span class="muted">From ${i.from_name ? `${esc(i.from_name)}, ` : ''}${esc(i.from_email)}. Only accept servers from people you know.</span></div>
      <div class="actions"><button class="btn primary" data-accept>Accept</button><button class="btn" data-decline>Decline</button></div></div>`).join('')}
    <p class="error" hidden></p>
    <div class="actions"><button class="btn" id="retry">Check again</button><button class="btn ghost" id="out">Sign out</button></div>`);
  $('#retry').onclick = () => render();
  for (const row of $$('[data-invite]', app)) for (const b of $$('button', row)) b.onclick = async () => {
    for (const x of $$('button', row)) x.disabled = true;
    try {
      await account.answerInvite(row.dataset.invite, 'accept' in b.dataset);
      render();
    } catch (ex) {
      const err = $('.error', app);
      err.textContent = ex.message;
      err.hidden = false;
      for (const x of $$('button', row)) x.disabled = false;
    }
  };
  $('#out').onclick = signOut;
}
