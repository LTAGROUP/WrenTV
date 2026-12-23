// What every console page is built from: rendering, routing, server data and
// number formatting. No build step: Preact and htm are served as they are.
import { h, render, Fragment } from './vendor/preact.js';
import { useState, useEffect, useRef, useMemo, useCallback, useLayoutEffect } from './vendor/hooks.js';
import htm from './vendor/htm.js';
import { api, state, ApiError, listenEvents, img } from '/js/api.js';

export const html = htm.bind(h);
export { render, Fragment, useState, useEffect, useRef, useMemo, useCallback, useLayoutEffect, api, state, ApiError, listenEvents, img };

// ---------- small stores ----------

function store(value) {
  const subs = new Set();
  return {
    get: () => value,
    set(v) { value = typeof v === 'function' ? v(value) : v; for (const f of [...subs]) f(value); },
    use() {
      const [v, set] = useState(value);
      useEffect(() => { subs.add(set); set(() => value); return () => subs.delete(set); }, []);
      return v;
    },
  };
}
export { store };

// ---------- routing ----------
// The page, its tab, the filters and the open record are all in the address,
// so any view can be linked, reloaded and gone back to.

const here = () => location.pathname + location.search;
const route = store(here());
let guard = null; // unsaved changes: asked before leaving
export const setGuard = (g) => { guard = g; };

export async function go(path, { replace = false, force = false } = {}) {
  if (path === here()) return;
  const leaving = path.split('?')[0] !== location.pathname;
  if (guard && leaving && !force && !(await guard())) return;
  if (leaving) guard = null;
  history[replace ? 'replaceState' : 'pushState'](null, '', path);
  route.set(here());
  if (leaving && !replace) document.querySelector('.main')?.scrollTo(0, 0);
}
window.addEventListener('popstate', () => route.set(here()));
window.addEventListener('beforeunload', (e) => { if (guard) e.preventDefault(); });
document.addEventListener('click', (e) => {
  const a = e.target.closest('a[href^="/"]');
  if (!a || e.defaultPrevented || e.button || e.metaKey || e.ctrlKey || e.shiftKey || a.target || a.hasAttribute('download')) return;
  if (/^\/(watch|link|api|stream)(\/|\?|$)/.test(a.getAttribute('href'))) return; // the player is another app
  e.preventDefault();
  go(a.getAttribute('href'));
});
export function useRoute() {
  const r = route.use();
  return useMemo(() => {
    const [path, q = ''] = r.split('?');
    return { path, query: new URLSearchParams(q) };
  }, [r]);
}
// One filter kept in the address: const [days, setDays] = useQuery('days', '30')
export function useQuery(key, def = '') {
  const { query } = useRoute();
  const set = useCallback((v) => {
    const q = new URLSearchParams(location.search);
    if (v == null || v === '' || String(v) === String(def)) q.delete(key); else q.set(key, v);
    const s = q.toString();
    go(location.pathname + (s ? '?' + s : ''), { replace: true });
  }, [key, def]);
  return [query.get(key) ?? def, set];
}

// ---------- server data ----------

const cache = new Map(); // the last good answer per path, so pages open at once
export const forget = (prefix) => { for (const k of cache.keys()) if (k.startsWith(prefix)) cache.delete(k); };

// useApi loads a path and keeps it fresh every `every` ms while the tab is
// visible. A failed refresh keeps the last good data and says so (`stale`).
export function useApi(path, { every = 0 } = {}) {
  const [s, set] = useState(() => ({ data: path ? cache.get(path) : undefined, error: null, loading: true }));
  const seq = useRef(0);
  const load = useCallback(async () => {
    if (!path) return;
    const n = ++seq.current;
    try {
      const data = await api(path);
      cache.set(path, data);
      if (cache.size > 80) cache.delete(cache.keys().next().value);
      if (n === seq.current) set({ data, error: null, loading: false });
    } catch (error) {
      if (n === seq.current) set((o) => ({ data: o.data, error, loading: false }));
    }
  }, [path]);
  useEffect(() => {
    set({ data: path ? cache.get(path) : undefined, error: null, loading: !!path });
    load();
    let t;
    if (every && path) t = setInterval(() => document.hidden || load(), every);
    const seen = () => { if (!document.hidden && every) load(); };
    document.addEventListener('visibilitychange', seen);
    return () => { seq.current++; clearInterval(t); document.removeEventListener('visibilitychange', seen); };
  }, [path, every]);
  return { ...s, stale: !!(s.error && s.data !== undefined), reload: load, set: (data) => { cache.set(path, data); set({ data, error: null, loading: false }); } };
}

// ---------- toasts ----------

export const toasts = store([]);
let toastId = 0;
export function toast(text, kind = 'ok') {
  const id = ++toastId;
  toasts.set((l) => [...l.slice(-2), { id, text, kind }]);
  setTimeout(() => toasts.set((l) => l.filter((t) => t.id !== id)), kind === 'bad' ? 7000 : 3500);
}

// act runs a change, says how it went, and returns its result (undefined on failure).
export async function act(fn, done) {
  try {
    const r = await fn();
    if (done) toast(typeof done === 'function' ? done(r) : done);
    return r ?? true;
  } catch (e) {
    toast(e.message || 'That didn\'t work.', 'bad');
    return undefined;
  }
}
export const post = (path, body) => api(path, { method: 'POST', body: body ?? {} });
export const patch = (path, body) => api(path, { method: 'PATCH', body });
export const put = (path, body) => api(path, { method: 'PUT', body });
export const del = (path, body) => api(path, { method: 'DELETE', body });

// A file the server makes, fetched with the sign-in and saved.
export async function download(path, name) {
  const { fetchAuthed } = await import('/js/api.js');
  const res = await fetchAuthed(path);
  if (!res.ok) throw new Error((await res.json().catch(() => null))?.error || res.statusText);
  const url = URL.createObjectURL(await res.blob());
  const a = Object.assign(document.createElement('a'), { href: url, download: name });
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 30000);
}

// ---------- formatting ----------

const loc = undefined;
export const num = (n) => (n ?? 0).toLocaleString(loc);
export const pct = (n, digits = 0) => `${(n ?? 0).toFixed(digits)}%`;
export function bytes(b) {
  if (!b) return '0 GB';
  const u = ['B', 'KB', 'MB', 'GB', 'TB'];
  let i = 0;
  while (b >= 1024 && i < 4) { b /= 1024; i++; }
  return `${b.toFixed(b < 10 && i > 2 ? 1 : 0)} ${u[i]}`;
}
export const kbps = (k) => (!k ? '0 Mbps' : k >= 1000 ? `${(k / 1000).toFixed(k < 10000 ? 1 : 0)} Mbps` : `${Math.round(k)} kbps`);
export const ms = (n) => (!n ? '–' : n < 1000 ? `${Math.round(n)} ms` : `${(n / 1000).toFixed(1)} s`);
export function hours(sec) {
  const hrs = (sec || 0) / 3600;
  return hrs >= 10 ? `${num(Math.round(hrs))} h` : hrs >= 1 ? `${hrs.toFixed(1)} h` : `${Math.round((sec || 0) / 60)} min`;
}
export function clock(sec) {
  sec = Math.max(0, Math.round(sec || 0));
  const hr = Math.floor(sec / 3600), m = Math.floor((sec % 3600) / 60), s = String(sec % 60).padStart(2, '0');
  return hr ? `${hr}:${String(m).padStart(2, '0')}:${s}` : `${m}:${s}`;
}
export function ago(unix) {
  if (!unix) return 'Never';
  const d = Date.now() / 1000 - unix;
  if (d < 45) return 'Just now';
  if (d < 3600) return `${Math.max(1, Math.round(d / 60))} min ago`;
  if (d < 86400) return `${Math.round(d / 3600)} h ago`;
  if (d < 7 * 86400) return `${Math.round(d / 86400)} d ago`;
  return new Date(unix * 1000).toLocaleDateString(loc, { day: 'numeric', month: 'short', year: d > 300 * 86400 ? 'numeric' : undefined });
}
export const until = (unix) => {
  const d = unix - Date.now() / 1000;
  return d <= 0 ? 'now' : d < 3600 ? `in ${Math.ceil(d / 60)} min` : d < 86400 ? `in ${Math.round(d / 3600)} h` : `in ${Math.round(d / 86400)} d`;
};
export const when = (unix) => (unix ? new Date(unix * 1000).toLocaleString(loc, { day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit' }) : '–');
export const plural = (n, one, many = one + 's') => `${num(n)} ${n === 1 ? one : many}`;
export const cls = (...c) => c.filter(Boolean).join(' ');
export const tz = Intl.DateTimeFormat().resolvedOptions().timeZone;
