// Wren TV server API + account (Supabase) client. No dependencies.

const LS = {
  get(k) { try { return JSON.parse(localStorage.getItem(k)); } catch { return null; } },
  set(k, v) { try { v == null ? localStorage.removeItem(k) : localStorage.setItem(k, JSON.stringify(v)); } catch {} },
};

export class ApiError extends Error {
  // more is what else the server answered with: field (the setting that was
  // refused), pinRequired and retryAfter, or profileGone.
  constructor(status, message, more) {
    super(message);
    this.status = status;
    for (const k of ['field', 'pinRequired', 'retryAfter', 'profileGone']) this[k] = more?.[k];
  }
}

export const state = {
  server: null,      // /api/server
  user: null,        // /api/me user
  libraryIds: null,
  // local account: {token}; Wren TV account: {access_token, refresh_token, expires_at, user}
  session: LS.get('wrentv.session'),
  // Set by the player once it knows a sign-in opens more than one profile, or
  // one with a PIN: a refused token then goes back to who's watching (renew)
  // rather than being quietly swapped for the main profile's.
  guarded: false,
  renew: null,
};

export function saveSession(s) {
  state.session = s;
  if (!s) LS.set(SERVER_TOKEN, null);
  LS.set('wrentv.session', s);
}

// The token this server gave the signed-in Wren TV account: {server, user,
// token, fresh}. It belongs to the profile that's open. fresh marks one from
// signing in, before anyone has said who's watching.
const SERVER_TOKEN = 'wrentv.serverToken';
const savedToken = () => {
  const t = LS.get(SERVER_TOKEN);
  return t?.token && t.server === state.server?.serverId && t.user === state.session?.user?.id ? t : null;
};
function keepToken(token, fresh) {
  if (state.session?.token) return saveSession({ token, ...(fresh ? { fresh } : {}) });
  LS.set(SERVER_TOKEN, { server: state.server.serverId, user: state.session?.user?.id, token, ...(fresh ? { fresh } : {}) });
}

// Keeps a token the server answered with, after opening a profile or signing
// out everywhere.
export const saveServerToken = (token) => keepToken(token);
export const isFresh = () => !!(state.session?.token ? state.session.fresh : savedToken()?.fresh);
// Who's watching has been settled for the token in use.
export function markOpened() {
  const token = state.session?.token || savedToken()?.token;
  if (token && isFresh()) keepToken(token);
}

export const isSupabase = () => state.server?.authMode === 'supabase';
// Signed in with a Wren TV account, not a local account on an account server.
export const usingAccount = () => isSupabase() && !state.session?.token;
const supa = () => state.server.supabase;

// ---------- account service (Supabase GoTrue / PostgREST / Functions) ----------

async function supaFetch(path, { method = 'GET', body, auth = true, headers = {} } = {}) {
  const h = { apikey: supa().publishableKey, 'Content-Type': 'application/json', ...headers };
  if (auth) h.Authorization = 'Bearer ' + (await accessToken());
  const res = await fetch(supa().url + path, { method, headers: h, body: body === undefined ? undefined : JSON.stringify(body) });
  const text = await res.text();
  let data = null;
  try { data = text ? JSON.parse(text) : null; } catch { data = text; }
  if (!res.ok) {
    const msg = data?.msg || data?.error_description || data?.message || data?.error || res.statusText;
    throw new ApiError(res.status, msg);
  }
  return data;
}

function acceptSession(d) {
  saveSession({ access_token: d.access_token, refresh_token: d.refresh_token, expires_at: d.expires_at || (Date.now() / 1000 + d.expires_in), user: d.user });
}

export const account = {
  async signIn(email, password) {
    acceptSession(await supaFetch('/auth/v1/token?grant_type=password', { method: 'POST', body: { email, password }, auth: false }));
  },
  async signUp(email, password, displayName) {
    const d = await supaFetch('/auth/v1/signup', { method: 'POST', body: { email, password, data: { display_name: displayName } }, auth: false });
    if (d?.access_token) {
      acceptSession(d);
      return true;
    }
    return false; // email confirmation required
  },
  async signOut() {
    try { await supaFetch('/auth/v1/logout', { method: 'POST' }); } catch {}
    saveSession(null);
  },
  rpc(fn, args = {}) { return supaFetch('/rest/v1/rpc/' + fn, { method: 'POST', body: args }); },
  // Servers shared with this email that haven't been accepted or declined yet.
  invites() { return account.rpc('my_invites').catch(() => []); },
  answerInvite(id, accept) { return account.rpc('answer_invite', { p_invite_id: id, p_accept: accept }); },
  // Edge functions (link-device approves a TV's account sign-in code).
  fn(name, body = {}) { return supaFetch('/functions/v1/' + name, { method: 'POST', body }); },
  select(table, query) { return supaFetch(`/rest/v1/${table}?${query}`); },
  insert(table, row) { return supaFetch(`/rest/v1/${table}`, { method: 'POST', body: row, headers: { Prefer: 'return=representation' } }); },
  update(table, query, patch) { return supaFetch(`/rest/v1/${table}?${query}`, { method: 'PATCH', body: patch, headers: { Prefer: 'return=representation' } }); },
  remove(table, query) { return supaFetch(`/rest/v1/${table}?${query}`, { method: 'DELETE' }); },
};

let refreshing = null;
async function accessToken() {
  const s = state.session;
  if (!s) return '';
  if (s.expires_at - 60 > Date.now() / 1000) return s.access_token;
  refreshing ??= supaFetch('/auth/v1/token?grant_type=refresh_token', { method: 'POST', body: { refresh_token: s.refresh_token }, auth: false })
    .then(acceptSession)
    .catch((e) => { saveSession(null); throw new ApiError(401, 'Your sign-in expired. Sign in again.'); })
    .finally(() => { refreshing = null; });
  await refreshing;
  return state.session.access_token;
}

// ---------- Wren TV server ----------

// Requests carry a token only this server accepts, as in every other app, never
// the account's own token: the account service issues a ticket for this server,
// good once and for two minutes, which the server trades for its own token.
let exchanging = null;

async function serverToken() {
  const s = state.session;
  if (!s) return '';
  if (s.token) return s.token; // local account
  const user = s.user?.id;
  const server = state.server?.serverId;
  if (!server || state.server.setupRequired) return '';
  const saved = savedToken();
  if (saved) return saved.token;
  exchanging ??= exchange(server, user).finally(() => { exchanging = null; });
  return exchanging;
}

async function exchange(server, user) {
  let ticket;
  try {
    ticket = await account.rpc('issue_server_ticket', { p_server_id: server });
  } catch (e) {
    if (/have access/i.test(e.message)) throw new ApiError(403, e.message);
    throw e;
  }
  const res = await fetch('/api/auth/exchange', {
    method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ticket, device: 'Web' }),
  });
  const d = await res.json().catch(() => null);
  if (!res.ok || !d?.token) throw new ApiError(res.ok ? 502 : res.status, d?.error || res.statusText);
  // Signed out, or in as someone else, while this was under way.
  if (state.session?.user?.id !== user) throw new ApiError(401, 'Sign in first.');
  keepToken(d.token, true);
  return d.token;
}

// One the server no longer takes (signed out elsewhere) is replaced once. A
// request can carry another profile's token instead, which is only its own.
async function serverFetch(path, { token: using, ...opts } = {}) {
  for (let retried = false; ; retried = true) {
    const tok = using || await serverToken();
    const res = await fetch(path, { ...opts, headers: { ...opts.headers, ...(tok ? { Authorization: 'Bearer ' + tok } : {}) } });
    if (res.status !== 401 || retried || !tok || using || state.session?.token) return res;
    if (savedToken()?.token === tok) LS.set(SERVER_TOKEN, null);
    if (state.guarded) {
      state.renew?.();
      throw new ApiError(401, 'Choose who’s watching again.');
    }
  }
}

// Claiming is the one request that needs the account's own token: the server
// registers itself with the account service as the person claiming it.
export async function claimServer(claimCode) {
  const res = await fetch('/api/setup/claim', {
    method: 'POST', headers: { 'Content-Type': 'application/json', Authorization: 'Bearer ' + (await accessToken()) }, body: JSON.stringify({ claimCode }),
  });
  const d = await res.json().catch(() => null);
  if (!res.ok) throw new ApiError(res.status, d?.error || res.statusText);
}

export async function api(path, { method = 'GET', body, form, keepalive, token } = {}) {
  const headers = {};
  let payload;
  if (form) payload = form;
  else if (body !== undefined) { headers['Content-Type'] = 'application/json'; payload = JSON.stringify(body); }
  const res = await serverFetch(path, { method, headers, body: payload, keepalive, token });
  if (res.status === 204) return null;
  const text = await res.text();
  let data = null;
  try { data = text ? JSON.parse(text) : null; } catch { data = text; }
  if (!res.ok) throw new ApiError(res.status, data?.error || res.statusText, data);
  return data;
}

// The bare response, for files the server makes.
export const fetchAuthed = (path, opts) => serverFetch(path, opts);

// Server-sent events (streams found, library changes), read with fetch so
// the sign-in goes in a header. Reconnects until the returned stop is called.
export function listenEvents(onEvent) {
  let stopped = false, ctrl = null;
  (async () => {
    while (!stopped) {
      ctrl = new AbortController();
      try {
        const res = await serverFetch('/api/events', { signal: ctrl.signal, headers: { Accept: 'text/event-stream' } });
        if (res.status === 401 || res.status === 403) return;
        if (!res.ok || !res.body) throw new Error('events');
        const reader = res.body.pipeThrough(new TextDecoderStream()).getReader();
        let buf = '';
        for (;;) {
          const { value, done } = await reader.read();
          if (done) break;
          buf += value.replace(/\r\n/g, '\n');
          let i;
          while ((i = buf.indexOf('\n\n')) >= 0) {
            const block = buf.slice(0, i);
            buf = buf.slice(i + 2);
            const data = block.split('\n').filter((l) => l.startsWith('data:')).map((l) => l.slice(5).trim()).join('\n');
            if (data) { try { onEvent(JSON.parse(data)); } catch {} }
          }
        }
      } catch {}
      if (!stopped) await new Promise((r) => setTimeout(r, 3000));
    }
  })();
  return () => { stopped = true; ctrl?.abort(); };
}

// A server path (a stream, subtitles, a channel's logo) as this page can reach it.
export const abs = (u) => u;
export const img = (path, size = 'w342') => (path ? `/api/images/${size}/${path.replace(/^\//, '')}` : '');

// ---------- local accounts ----------

export const local = {
  async login(username, password) {
    const d = await api('/api/auth/login', { method: 'POST', body: { username, password, device: 'Web' } });
    saveSession({ token: d.token, fresh: true });
  },
};

// Takes the main profile's PIN off with the account's password, and opens it.
export async function resetPin(password) {
  let body = { password };
  if (usingAccount()) {
    await account.signIn(state.session.user.email, password);
    body = { ticket: await account.rpc('issue_server_ticket', { p_server_id: state.server.serverId }) };
  }
  return api('/api/me/profiles/reset-pin', { method: 'POST', body });
}

// ---------- browser playback capabilities ----------

export function browserCaps() {
  const v = document.createElement('video');
  const mse = window.ManagedMediaSource || window.MediaSource;
  const can = (type) => {
    try { if (mse?.isTypeSupported(type)) return true; } catch {}
    return v.canPlayType(type) === 'probably';
  };
  const video = [];
  if (can('video/mp4; codecs="avc1.640028"')) video.push('h264');
  if (can('video/mp4; codecs="hvc1.2.4.L153.B0"') || can('video/mp4; codecs="hev1.2.4.L153.B0"')) video.push('hevc');
  if (can('video/mp4; codecs="av01.0.12M.10"')) video.push('av1');
  const audio = [];
  const a = { aac: 'mp4a.40.2', mp3: 'mp4a.6B', ac3: 'ac-3', eac3: 'ec-3', flac: 'flac', opus: 'opus', alac: 'alac' };
  for (const [name, codec] of Object.entries(a)) if (can(`audio/mp4; codecs="${codec}"`)) audio.push(name);
  if (!audio.includes('aac')) audio.push('aac');
  const hdrScreen = matchMedia('(dynamic-range: high)').matches;
  const dv = hdrScreen && can('video/mp4; codecs="dvh1.08.06"');
  const containers = ['mp4'];
  if (v.canPlayType('video/quicktime')) containers.push('mov');
  return {
    engines: ['avplayer'],
    nativeVideo: video,
    nativeAudio: audio,
    nativeContainers: containers,
    dolbyVision: dv,
    hdr: hdrScreen && video.includes('hevc'),
    maxKbps: 0,
    audioFallback: audio.includes('flac') ? 'flac' : 'aac',
  };
}
