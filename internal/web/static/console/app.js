// The server console: managing the server, not watching. The player is its
// own app under /watch, which also does the signing in for both.
import { html, render, useState, useEffect, useRef, useMemo, useRoute, useApi, api, state, go, cls, listenEvents, store } from './lib.js';
import { Icon, Btn, Avatar, Asks, Toasts, Skeleton, Failed, Dot, Page } from './kit.js';
import { NAV, PAGES, match } from './nav.js';
import { saveSession, account, usingAccount, isSupabase, isFresh } from '/js/api.js';

const toPlayer = (path) => location.replace('/watch' + path);
const signIn = () => toPlayer('/?next=' + encodeURIComponent(location.pathname + location.search));
export async function signOut() {
  try { if (usingAccount()) await account.signOut(); else saveSession(null); } finally { signIn(); }
}

const palette = store(false);
// Events from the server, for pages that want them: onEvent(type, fn).
const listeners = new Set();
export function useEvents(fn) { const f = useRef(fn); f.current = fn; useEffect(() => { const l = (e) => f.current(e); listeners.add(l); return () => listeners.delete(l); }, []); }

const loaded = new Map();
function View() {
  const { path } = useRoute();
  const m = match(path);
  const [, redraw] = useState(0);
  const [failed, setFailed] = useState(null);
  const key = m?.page.path;
  useEffect(() => {
    setFailed(null);
    if (m && !loaded.has(key)) m.page.load().then((x) => { loaded.set(key, x.default); redraw((n) => n + 1); }, setFailed);
  }, [key]);
  if (!m) return html`<${Page} title="Page not found"><p class="muted">There's nothing at this address. <a href="/"><b>Back to the overview</b></a></p></${Page}>`;
  const C = loaded.get(key);
  if (failed) return html`<div class="page"><${Failed} error=${failed} retry=${() => location.reload()} /></div>`;
  return C ? html`<${C} key=${key} tab=${m.tab} rest=${m.rest} path=${path} />` : html`<div class="page"><${Skeleton} rows=${3} h=${110} /></div>`;
}

function Palette() {
  const open = palette.use();
  const [q, setQ] = useState(''); const [at, setAt] = useState(0); const [found, setFound] = useState([]); const box = useRef(null);
  useEffect(() => {
    const key = (e) => { if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') { e.preventDefault(); palette.set((o) => !o); } };
    document.addEventListener('keydown', key); return () => document.removeEventListener('keydown', key);
  }, []);
  useEffect(() => { setQ(''); setAt(0); setFound([]); if (open) { const was = document.activeElement; box.current?.focus(); return () => was?.focus?.(); } }, [open]);
  useEffect(() => {
    setAt(0);
    if (q.trim().length < 2) return setFound([]);
    let on = true;
    const t = setTimeout(async () => {
      const [people, titles] = await Promise.all([api('/api/users').catch(() => null), api('/api/search?q=' + encodeURIComponent(q)).catch(() => null)]);
      if (!on) return;
      const users = (people?.users || people || []).filter?.((u) => (u.displayName || u.username || '').toLowerCase().includes(q.toLowerCase())).slice(0, 4) || [];
      const items = (titles?.items || titles?.results || (Array.isArray(titles) ? titles : [])).slice(0, 5);
      setFound([...users.map((u) => ({ group: 'Viewers', label: u.displayName || u.username, icon: 'viewers', href: '/viewers/' + u.id })),
        ...items.filter((i) => i.id).map((i) => ({ group: 'Titles', label: i.title, note: i.year || '', icon: 'movie', href: '/libraries/title/' + i.id }))]);
    }, 220);
    return () => { on = false; clearTimeout(t); };
  }, [q]);
  const hits = useMemo(() => {
    const words = q.toLowerCase().split(/\s+/).filter(Boolean);
    const all = PAGES.flatMap((p) => [{ group: 'Pages', label: p.label, icon: p.icon, href: p.path, text: p.label + ' ' + (p.words || '') },
      ...(p.tabs || []).slice(1).map(([s, l, w]) => ({ group: 'Pages', label: l, note: p.label, icon: p.icon, href: `${p.path}/${s}`, text: `${p.label} ${l} ${w || ''}` })),
      ...(p.tabs?.[0]?.[2] ? [{ group: 'Pages', label: p.tabs[0][1], note: p.label, icon: p.icon, href: p.path, text: `${p.tabs[0][1]} ${p.tabs[0][2]}`, only: true }] : [])]);
    const pages = all.filter((x) => (words.length ? words.every((w) => x.text.toLowerCase().includes(w)) : !x.note && !x.only));
    const seen = new Set();
    return [...pages.filter((x) => !seen.has(x.href) && seen.add(x.href)).slice(0, words.length ? 8 : 20), ...found];
  }, [q, found]);
  if (!open) return null;
  const pick = (h) => { palette.set(false); if (h) go(h.href); };
  return html`<div class="layer"><div class="scrim" onMouseDown=${() => palette.set(false)}></div><div class="palette" role="dialog" aria-modal="true" aria-label="Search">
    <input ref=${box} value=${q} placeholder="Search pages, settings, viewers and titles" aria-label="Search" onInput=${(e) => setQ(e.target.value)} onKeyDown=${(e) => {
      if (e.key === 'Escape') palette.set(false); else if (e.key === 'ArrowDown') { e.preventDefault(); setAt((a) => Math.min(hits.length - 1, a + 1)); } else if (e.key === 'ArrowUp') { e.preventDefault(); setAt((a) => Math.max(0, a - 1)); } else if (e.key === 'Enter') pick(hits[at]); else if (e.key === 'Tab') e.preventDefault(); }} />
    <div class="hits">${hits.length ? hits.map((h, i) => html`${(i === 0 || hits[i - 1].group !== h.group) && html`<h3>${h.group}</h3>`}<a href=${h.href} class=${i === at ? 'on' : ''} onMouseMove=${() => setAt(i)} onClick=${(e) => { e.preventDefault(); pick(h); }}><${Icon} name=${h.icon} /><b>${h.label}</b>${h.note && html`<small>${h.note}</small>`}</a>`) : html`<p class="muted" style="padding:16px 12px">Nothing matches “${q}”.</p>`}</div></div></div>`;
}

function Shell() {
  const { path } = useRoute();
  const [open, setOpen] = useState(false);
  const health = useApi('/api/admin/health', { every: 30000 });
  useEffect(() => setOpen(false), [path]);
  useEffect(() => listenEvents((e) => { for (const l of listeners) l(e); }), []);
  const cur = match(path)?.page.path;
  const u = state.user, name = u.displayName || u.username || '';
  const issues = useApi('/api/admin/problems?status=open&limit=1', { every: 30000 });
  const problems = issues.data?.open || 0;
  const bad = health.error ? 'down' : health.data?.state || 'unknown';
  const verdict = health.error ? 'Can\'t reach the server' : !health.data ? 'Checking' : problems ? `${problems} ${problems === 1 ? 'problem' : 'problems'}` : bad === 'ok' ? 'Everything is working' : 'Needs a look';
  const link = (i) => html`<a href=${i.path} class=${cur === i.path ? 'on' : ''} aria-current=${cur === i.path ? 'page' : null}><${Icon} name=${i.icon} />${i.label}${i.path === '/problems' && problems > 0 && html`<span class="count">${problems}</span>`}</a>`;
  return html`<div class=${cls('shell', open && 'open')} onClick=${(e) => { if (open && !e.target.closest('.side,.phone-nav')) setOpen(false); }}>
    <aside class="side"><a class="brand" href="/"><img src="/brand/wren-symbol-small-on-dark.svg" alt="" /><span>${state.server.name || 'Wren TV'}</span></a>
      <nav aria-label="Main">${NAV.map((g) => html`${g.title && html`<h3>${g.title}</h3>`}${g.items.map(link)}`)}</nav>
      <div class="foot"><${Avatar} name=${name} /><div class="grow"><b>${name}</b><small>${u.role === 'owner' ? 'Owner' : 'Admin'}</small></div><${Btn} kind="ghost" small icon="signout" title="Sign out" onClick=${signOut} /></div></aside>
    <div class="right"><div class="top"><button class="jump" type="button" onClick=${() => palette.set(true)}><${Icon} name="search" size=${16} />Search or jump to<kbd>${/Mac|iPhone|iPad/.test(navigator.platform) ? '⌘' : 'Ctrl '}K</kbd></button>
      <a class="health push" href=${problems ? '/problems' : '/'} title=${verdict}><${Dot} state=${problems && bad === 'ok' ? 'degraded' : bad} /><span>${verdict}</span></a>
      <${Btn} href="/watch" icon="play" small>Watch</${Btn}></div>
      <main class="main"><${View} /></main></div>
    <nav class="phone-nav" aria-label="Main">${[PAGES[0], PAGES[1], PAGES[2]].map(link)}<button type="button" onClick=${() => setOpen(true)}><${Icon} name="menu" />More</button></nav></div>`;
}

async function boot() {
  const root = document.getElementById('root');
  const say = (e) => render(html`<div class="boot"><${Failed} error=${e} retry=${() => location.reload()} /></div>`, root);
  try { state.server = await api('/api/server'); } catch (e) { return say(e); }
  const s = state.session;
  if (!s || (!s.token && !(isSupabase() && s.access_token)) || (isSupabase() && state.server.setupRequired)) return signIn();
  let me;
  try { me = await api('/api/me'); state.user = me.user; state.limits = me.limits || {}; } catch (e) { return [401, 403, 409].includes(e.status) ? signIn() : say(e); }
  // Only the main profile manages the server. The player asks for it, and who's
  // watching first after signing in.
  if (state.server.profiles && ((me.profile && !me.profile.main) || isFresh())) return signIn();
  // Viewers have no business here: the address they came for is in the player.
  if (!(state.user.isAdmin || ['owner', 'admin'].includes(state.user.role))) return toPlayer(location.pathname + location.search);
  root.innerHTML = '';
  render(html`<${Shell} /><${Palette} /><${Asks} /><${Toasts} />`, root);
}
boot();
