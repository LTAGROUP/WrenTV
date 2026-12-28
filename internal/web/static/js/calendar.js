// What's coming out: a month, a week or an agenda of episodes and movies,
// with the next two weeks beside it. A phone starts on the agenda, and its
// month shows a dot for each release over the picked day's list.
import { api, img } from './api.js';
import { esc, $, $$, el } from './ui.js';
import { ic } from './kit.js';
import { go, here, setTitle, canStream } from './app.js';
import { lazyImg } from './cards.js';

const day = (d) => { const [y, m, n] = d.split('-').map(Number); return new Date(y, m - 1, n); };
const iso = (t) => `${t.getFullYear()}-${String(t.getMonth() + 1).padStart(2, '0')}-${String(t.getDate()).padStart(2, '0')}`;
const add = (d, n) => { const t = day(d); t.setDate(t.getDate() + n); return iso(t); };
const addMonths = (d, n) => { const t = day(d); return iso(new Date(t.getFullYear(), t.getMonth() + n, 1)); };
// Weeks start where the viewer's own calendar does.
const firstDay = (() => { try { const l = new Intl.Locale(navigator.language); return ((l.getWeekInfo?.() || l.weekInfo)?.firstDay ?? 7) % 7; } catch { return 0; } })();
const weekOf = (d) => add(d, -((day(d).getDay() - firstDay + 7) % 7));
const fmt = (d, o) => day(d).toLocaleDateString(undefined, o);
const range = (n, from) => Array.from({ length: n }, (_, i) => add(from, i));

const STATE = { available: ['good', 'Ready to watch'], today: ['now', 'Out today'], upcoming: ['soon', 'Upcoming'], unavailable: ['warn', 'Not playable yet'] };
const BADGE = { seriesPremiere: 'Series premiere', seasonPremiere: 'Season premiere', finale: 'Finale' };
const KINDS = [['all', 'TV and movies'], ['tv', 'TV'], ['movies', 'Movies']];

const isMovie = (e) => e.kind === 'movie';
const name = (e) => (isMovie(e) ? e.title : e.showTitle || e.show?.title || e.title);
const detail = (e) => (isMovie(e) ? 'Movie' : `S${e.seasonNumber} E${e.episodeNumber}${e.title ? ` · ${e.title}` : ''}`);
const art = (e) => e.still || e.stillPath || e.backdrop || e.show?.backdropPath;
const mine = (e) => e.watching || (e.reasons || []).some((r) => r === 'watching' || r === 'watchlist');
const standing = (e, today) => STATE[e.state] || STATE[e.itemId ? 'available' : e.date > today ? 'upcoming' : e.date === today ? 'today' : 'unavailable'];
const near = (d, today) => ({ [today]: 'Today', [add(today, 1)]: 'Tomorrow', [add(today, -1)]: 'Yesterday' }[d]);

// open wraps an entry in a link to its title, its show, or TMDB's page for it
// when the server streams.
function open(e, cls, inner, today) {
  const tip = `${name(e)}\n${detail(e)}\n${standing(e, today)[1]}`;
  const id = e.itemId || e.show?.id;
  const c = `${cls}${e.watched ? ' seen' : ''}`;
  if (id) return `<a class="${c}" href="/item/${esc(id)}" title="${esc(tip)}">${inner}</a>`;
  if (canStream() && e.tmdbId) return `<a class="${c}" href="/item/stream" data-stream-title="${e.tmdbId}" data-media="${isMovie(e) ? 'movie' : 'show'}" title="${esc(tip)}">${inner}</a>`;
  return `<div class="${c}" title="${esc(tip)}">${inner}</div>`;
}
const dot = (e, today) => `<i class="cl-dot ${standing(e, today)[0]}"></i>`;
const pic = (e, size) => `<span class="cl-art">${art(e) ? lazyImg(img(art(e), size)) : ''}</span>`;
const tags = (e) => (e.badges || []).filter((b) => BADGE[b]).map((b) => `<span class="cl-tag">${BADGE[b]}</span>`).join('');
const row = (e, today) => open(e, 'cl-row', `${pic(e, 'w300')}<span class="cl-text"><b>${esc(name(e))}</b><small>${esc(detail(e))}</small>
  <small>${dot(e, today)}${standing(e, today)[1]}${tags(e)}</small></span>`, today);
const head = (d, today) => `<h2 class="cl-day${d === today ? ' today' : ''}">${near(d, today) || fmt(d, { weekday: 'long' })} <span>${fmt(d, { month: 'long', day: 'numeric' })}</span></h2>`;

function month(span, by, today, at) {
  return `<div class="cl-month"><div class="cl-names">${span.slice(0, 7).map((d) => `<span>${fmt(d, { weekday: 'short' })}</span>`).join('')}</div>
    <div class="cl-grid">${span.map((d) => {
      const list = by.get(d) || [];
      const n = list.length > 3 ? 2 : list.length;
      return `<div class="cl-cell${d === today ? ' today' : ''}${d.slice(0, 7) === at.slice(0, 7) ? '' : ' other'}${d === at ? ' at' : ''}">
        <button type="button" class="cl-num" data-day="${d}" aria-label="${esc(fmt(d, { dateStyle: 'long' }))}, ${list.length} release${list.length === 1 ? '' : 's'}">${d.endsWith('-01') ? fmt(d, { month: 'short', day: 'numeric' }) : day(d).getDate()}</button>
        <div class="cl-names-in">${list.slice(0, n).map((e) => open(e, 'cl-chip', `${dot(e, today)}<b>${esc(name(e))}</b>`, today)).join('')}
          ${list.length > n ? `<button type="button" class="cl-more" data-day="${d}">+${list.length - n} more</button>` : ''}</div>
        <div class="cl-dots">${list.slice(0, 4).map((e) => dot(e, today)).join('')}</div></div>`;
    }).join('')}</div></div>
    <section class="cl-picked">${head(at, today)}${(by.get(at) || []).map((e) => row(e, today)).join('') || '<p class="muted">Nothing out</p>'}</section>`;
}

const week = (span, by, today) => `<div class="cl-week">${span.map((d) => `<section><header${d === today ? ' class="today"' : ''}><small>${fmt(d, { weekday: 'short' })}</small><b>${day(d).getDate()}</b></header>
  ${(by.get(d) || []).map((e) => open(e, 'cl-tile', `${pic(e, 'w300')}<b>${esc(name(e))}</b><small>${esc(detail(e))}</small><small>${dot(e, today)}${standing(e, today)[1]}</small>`, today)).join('')
    || '<p class="muted small">Nothing out</p>'}</section>`).join('')}</div>`;

function agenda(span, by, today) {
  const shown = span.filter((d) => by.get(d)?.length);
  if (!shown.length) return '<div class="empty"><h2>Nothing coming up here</h2><p>Try a later date, or show more kinds of release.</p></div>';
  return `<div class="cl-agenda">${shown.map((d) => `<section>${head(d, today)}${by.get(d).map((e) => row(e, today)).join('')}</section>`).join('')}</div>`;
}

const store = (v) => { try { if (v) localStorage.setItem('wren.calendar', v); return localStorage.getItem('wren.calendar'); } catch { return null; } };

export async function viewCalendar() {
  setTitle('Calendar');
  const q = new URLSearchParams(location.search);
  const today = iso(new Date());
  const phone = innerWidth <= 760;
  const asked = q.get('view') || store();
  const view = ['month', 'week', 'agenda'].includes(asked) ? (phone && asked === 'week' ? 'agenda' : asked) : phone ? 'agenda' : 'month';
  const types = KINDS.some(([k]) => k === q.get('types')) ? q.get('types') : 'all';
  const only = q.get('mine') === '1';
  const at = /^\d{4}-\d{2}-\d{2}$/.test(q.get('at') || '') && !isNaN(day(q.get('at'))) ? q.get('at') : today;
  const span = view === 'month' ? range(42, weekOf(addMonths(at, 0))) : view === 'week' ? range(7, weekOf(at)) : range(35, at);

  const ask = (from, to) => api(`/api/calendar?${new URLSearchParams({ from, to, types, movies: 'library', tz: String(-new Date().getTimezoneOffset() * 60) })}`)
    .then((c) => (c.entries || c.episodes || []).filter((e) => !only || mine(e)));
  const [list, soon] = await Promise.all([ask(span[0], span.at(-1)), phone ? [] : ask(today, add(today, 14)).catch(() => [])]);
  const by = new Map();
  for (const e of list) by.set(e.date, [...(by.get(e.date) || []), e]);
  const next = soon.filter((e) => !e.watched).slice(0, 14);

  // Every choice is in the address, so Back and reload keep it.
  const move = (o) => {
    const v = { view, types, mine: only, at, ...o };
    const p = new URLSearchParams();
    if (o.view) store(o.view);
    p.set('view', v.view);
    if (v.types !== 'all') p.set('types', v.types);
    if (v.mine) p.set('mine', '1');
    if (v.at !== today) p.set('at', v.at);
    go(`${here()}?${p}`, true);
  };
  const chip = (on, label, attr) => `<button type="button" class="chip${on ? ' on' : ''}" aria-pressed="${on}" ${attr}>${label}</button>`;
  const title = view === 'month' ? fmt(at, { month: 'long', year: 'numeric' })
    : `${fmt(span[0], { month: 'short', day: 'numeric' })} – ${fmt(span.at(-1), { month: 'short', day: 'numeric' })}`;
  const node = el(`<div class="plain"><div class="page-head"><h1>Calendar</h1></div>
    <div class="chips pad">${['month', 'week', 'agenda'].map((v) => chip(v === view, v[0].toUpperCase() + v.slice(1), `data-v="${v}"`)).join('')}<span class="chips-gap"></span>
      ${chip(!only, 'Everything', 'data-mine="0"')}${chip(only, 'My shows', 'data-mine="1"')}
      <select id="types" data-caption="Show">${KINDS.map(([k, l]) => `<option value="${k}"${k === types ? ' selected' : ''}>${l}</option>`).join('')}</select></div>
    <div class="cl pad${phone ? '' : ' with-next'}"><div class="cl-main"><div class="cl-bar"><h2>${esc(title)}</h2>
      ${at === today ? '' : chip(false, 'Today', 'data-today')}
      <button type="button" class="rb sm" data-step="-1" aria-label="Earlier">${ic.back}</button><button type="button" class="rb sm" data-step="1" aria-label="Later">${ic.fwd}</button></div>
      ${view === 'month' ? month(span, by, today, at) : view === 'week' ? week(span, by, today) : agenda(span, by, today)}</div>
      ${phone ? '' : `<aside class="cl-next"><h2>Up next</h2>${next.map((e) => open(e, 'cl-row', `<span class="cl-poster">${e.poster || e.show?.posterPath ? lazyImg(img(e.poster || e.show.posterPath, 'w154')) : ''}</span>
        <span class="cl-text"><small class="${e.date === today ? 'today' : ''}">${near(e.date, today) || fmt(e.date, { weekday: 'short', month: 'short', day: 'numeric' })}</small><b>${esc(name(e))}</b><small>${esc(detail(e))}</small></span>`, today)).join('')
        || '<p class="muted">Nothing in the next two weeks.</p>'}</aside>`}</div></div>`);
  $('#types', node).onchange = (e) => move({ types: e.target.value });
  node.addEventListener('click', (e) => {
    const b = e.target.closest('button');
    if (!b) return;
    const d = b.dataset;
    if (d.v) move({ view: d.v });
    else if (d.mine) move({ mine: d.mine === '1' });
    else if ('today' in d) move({ at: today });
    else if (d.day) move({ at: d.day });
    else if (d.step) move({ at: view === 'month' ? addMonths(at, Number(d.step)) : add(at, Number(d.step) * (view === 'week' ? 7 : 14)) });
  });
  return node;
}
