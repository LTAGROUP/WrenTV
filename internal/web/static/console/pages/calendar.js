// What's coming out for this household: month, week and agenda, with the
// next two weeks beside them.
import { html, useState, useEffect, useRef, useMemo, useApi, useQuery, useRoute, go, img, cls, plural } from '../lib.js';
import { Page, Panel, Btn, Icon, Select, Segmented, Drawer, Badge, Avatar, Poster, Empty, Failed, Skeleton, Facts } from '../kit.js';

const DAY = 86400000;
const iso = (d) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
const parse = (s) => { const [y, m, d] = s.split('-').map(Number); return new Date(y, m - 1, d); };
const add = (d, n) => new Date(d.getFullYear(), d.getMonth(), d.getDate() + n);
// Weeks start where the viewer's own calendar does.
const firstDay = (() => { try { const l = new Intl.Locale(navigator.language); return ((l.getWeekInfo?.() || l.weekInfo)?.firstDay ?? 7) % 7; } catch { return 0; } })();
const weekStart = (d) => add(d, -((d.getDay() - firstDay + 7) % 7));
const fmt = (d, o) => d.toLocaleDateString(undefined, o);
const relative = (s, today) => { const n = Math.round((parse(s) - parse(today)) / DAY); return n === 0 ? 'Today' : n === 1 ? 'Tomorrow' : n === -1 ? 'Yesterday' : n > 1 && n < 7 ? `In ${n} days` : fmt(parse(s), { weekday: 'short', day: 'numeric', month: 'short' }); };

const STATE = { available: ['ok', 'Ready to watch'], today: ['live', 'Out today'], upcoming: ['next', 'Upcoming'], unavailable: ['warn', 'Not playable yet'] };
const BADGE = { seriesPremiere: 'Series premiere', seasonPremiere: 'Season premiere', finale: 'Finale' };
const WHY = { watching: 'Being watched', watchlist: 'On a watchlist', library: 'In the library', popular: 'Popular now' };
// One shape for every kind of release: title is the show's or the movie's.
const tidy = (e) => (e.kind === 'movie' ? e : { ...e, title: e.showTitle || e.show?.title || e.title, episodeTitle: e.title, season: e.seasonNumber, episode: e.episodeNumber, showId: e.show?.id });
const code = (e) => (e.kind === 'movie' ? '' : `S${e.season} E${e.episode}`);
const stateOf = (e) => (STATE[e.state] || STATE.upcoming);
const Mark = ({ e }) => html`<span class=${'cal-state ' + stateOf(e)[0]}><i></i>${stateOf(e)[1]}</span>`;
const Who = ({ e, size = 22 }) => e.viewers?.length ? html`<span class="cal-who">${e.viewers.slice(0, 3).map((v) => html`<${Avatar} name=${v.name} size=${size} />`)}${e.viewers.length > 3 && html`<small>+${e.viewers.length - 3}</small>`}</span>` : null;
const Art = ({ e, size = 'w780' }) => { const p = e.still || e.backdrop; const [bad, setBad] = useState(false); return p && !bad ? html`<img src=${img(p, size)} alt="" loading="lazy" onError=${() => setBad(true)} />` : html`<span class="cal-noart">${e.title.slice(0, 1)}</span>`; };

function Chip({ e, onOpen }) {
  return html`<button type="button" class=${cls('cal-chip', stateOf(e)[0], e.watched && 'seen')} title=${`${e.title} ${code(e)}: ${stateOf(e)[1]}`} onClick=${(x) => { x.stopPropagation(); onOpen(e); }}>
    <${Poster} path=${e.poster} title=${e.title} w=${15} size="w92" /><b>${e.title}</b><em>${code(e)}</em>${e.badges?.length ? html`<i class=${'pip ' + (e.badges.includes('finale') ? 'fin' : '')} title=${BADGE[e.badges[0]]}></i>` : ''}${e.watched && html`<${Icon} name="check" size=${12} />`}</button>`;
}

function Month({ days, by, today, month, onOpen, onDay }) {
  const grid = useRef(null); const [room, setRoom] = useState(3);
  useEffect(() => { const o = new ResizeObserver(([x]) => setRoom(Math.max(1, Math.floor((x.contentRect.height / 6 - 35) / 27)))); o.observe(grid.current); return () => o.disconnect(); }, []);
  return html`<div class="cal-month"><div class="cal-names">${days.slice(0, 7).map((d) => html`<span>${fmt(d, { weekday: 'short' })}</span>`)}</div>
    <div class="cal-grid" ref=${grid}>${days.map((d) => { const k = iso(d), list = by[k] || []; const fit = list.length > room ? room - 1 : room;
      return html`<div key=${k} class=${cls('cal-day', k === today && 'today', k < today && 'past', d.getMonth() !== month && 'other')} onClick=${() => list.length && onDay(k)}>
        <button type="button" class="cal-num" data-day=${k} aria-label=${`${fmt(d, { dateStyle: 'long' })}, ${plural(list.length, 'release')}`} onClick=${(e) => { e.stopPropagation(); onDay(k); }}>${d.getDate() === 1 ? fmt(d, { month: 'short', day: 'numeric' }) : d.getDate()}</button>
        <div class="cal-chips">${list.slice(0, fit).map((e) => html`<${Chip} e=${e} onOpen=${onOpen} />`)}${list.length > fit && html`<button type="button" class="cal-more" onClick=${(e) => { e.stopPropagation(); onDay(k); }}>+${list.length - fit} more</button>`}</div>
        <div class="cal-dots">${list.slice(0, 5).map((e) => html`<i class=${stateOf(e)[0]}></i>`)}</div></div>`; })}</div></div>`;
}

const Tile = ({ e, onOpen }) => html`<button type="button" class=${cls('cal-tile', e.watched && 'seen')} onClick=${() => onOpen(e)}><span class="art"><${Art} e=${e} size="w300" />${e.badges?.[0] && html`<${Badge}>${BADGE[e.badges[0]]}</${Badge}>`}${e.watched && html`<span class="seen-tick"><${Icon} name="check" size=${12} /></span>`}</span>
  <b>${e.title}</b><small>${e.kind === 'movie' ? 'Movie' : `${code(e)}${e.episodeTitle ? ' · ' + e.episodeTitle : ''}`}</small><span class="row"><${Mark} e=${e} /><${Who} e=${e} size=${20} /></span></button>`;
const Week = ({ days, by, today, onOpen }) => html`<div class="cal-week">${days.map((d) => { const k = iso(d), list = by[k] || []; return html`<section key=${k} class=${cls(k === today && 'today', k < today && 'past')}><header><span>${fmt(d, { weekday: 'short' })}</span><b>${d.getDate()}</b></header>${list.length ? list.map((e) => html`<${Tile} e=${e} onOpen=${onOpen} />`) : html`<p>Nothing out</p>`}</section>`; })}</div>`;

const Agenda = ({ days, by, today, onOpen }) => {
  const shown = days.filter((d) => by[iso(d)]?.length || iso(d) === today);
  if (!days.some((d) => by[iso(d)]?.length)) return html`<${Panel}><${Empty} icon="calendar" title="Nothing coming up here">Try a later date, or show more kinds of release.</${Empty}></${Panel}>`;
  return html`<div class="cal-agenda">${shown.map((d) => { const k = iso(d); return html`<section key=${k} class=${k === today ? 'today' : ''}><header><b>${d.getDate()}</b><div><strong>${relative(k, today)}</strong><small>${fmt(d, { weekday: 'long', month: 'long', day: 'numeric' })}</small></div></header>
    <div class="list">${(by[k] || []).map((e) => html`<${Release} e=${e} onOpen=${onOpen} />`)}${!by[k]?.length && html`<p class="muted">Nothing out today</p>`}</div></section>`; })}</div>`;
};
const Release = ({ e, onOpen }) => html`<button type="button" class=${cls('cal-release', e.watched && 'seen')} onClick=${() => onOpen(e)}><span class="art"><${Art} e=${e} size="w300" /></span><span class="grow"><b>${e.title}</b>${e.badges?.map((b) => html` <${Badge} tone=${b === 'finale' ? 'warn' : 'ember'}>${BADGE[b]}</${Badge}>`)}
  <small>${[e.kind === 'movie' ? 'Movie' : `${code(e)}${e.episodeTitle ? ' · ' + e.episodeTitle : ''}`, e.runtime && `${e.runtime} min`, e.contentRating].filter(Boolean).join('  ·  ')}</small>${e.overview && html`<p>${e.overview}</p>`}<span class="row"><${Mark} e=${e} />${e.reasons?.[0] && html`<small>${WHY[e.reasons[0]] || ''}</small>`}<${Who} e=${e} /></span></span></button>`;

const Next = ({ list, today, onOpen, failed }) => html`<aside class="cal-next"><h2>Up next</h2><div>${failed ? html`<p class="muted">This couldn't be loaded.</p>` : !list ? html`<${Skeleton} rows=${4} h=${96} />` : !list.length ? html`<p class="muted">Nothing in the next two weeks.</p>` : list.map((e) => html`<button type="button" class="cal-up" onClick=${() => onOpen(e)}><span class="art">${(e.backdrop || e.still) && html`<img src=${img(e.backdrop || e.still, 'w780')} alt="" loading="lazy" />`}</span>
  <${Poster} path=${e.poster} title=${e.title} w=${50} /><span class="grow"><em class=${e.date === today ? 'now' : ''}>${relative(e.date, today)}${e.badges?.[0] ? ' · ' + BADGE[e.badges[0]] : ''}</em><b>${e.title}</b><small>${e.kind === 'movie' ? 'Movie' : `${code(e)}${e.episodeTitle ? ' · ' + e.episodeTitle : ''}`}</small></span><${Who} e=${e} size=${20} /></button>`)}</div></aside>`;

function Details({ e, onClose }) {
  const title = e.showId || e.itemId; const href = title ? `/libraries/title/${title}` : null;
  return html`<${Drawer} title=${e.title} sub=${e.kind === 'movie' ? 'Movie' : `${code(e)}${e.episodeTitle ? ' · ' + e.episodeTitle : ''}`} onClose=${onClose} footer=${href && html`${href && html`<${Btn} href=${href}>Manage</${Btn}>`}${e.itemId && e.state === 'available' && html`<${Btn} kind="primary" icon="play" href=${'/watch/item/' + e.itemId}>Watch</${Btn}>`}`}>
    <div class="cal-hero"><${Art} e=${e} /></div><div class="toolbar"><${Mark} e=${e} />${e.badges?.map((b) => html`<${Badge}>${BADGE[b]}</${Badge}>`)}</div>${e.overview && html`<p>${e.overview}</p>`}
    <${Facts} items=${[['Date', fmt(parse(e.date), { dateStyle: 'full' })], ['Time', e.airAt && new Date(typeof e.airAt === 'number' ? e.airAt * 1000 : e.airAt).toLocaleTimeString([], { timeStyle: 'short' })], ['Length', e.runtime && `${e.runtime} min`], ['Rated', e.contentRating], ['Score', e.rating ? e.rating.toFixed(1) : null], ['Why it\'s here', e.reasons?.map((r) => WHY[r]).filter(Boolean).join(', ')], ['Collections', e.collectionNames?.join(', ')]]} />
    ${e.viewers?.length > 0 && html`<div><h3>Who's following it</h3><div class="toolbar">${e.viewers.map((v) => html`<span class="cell"><${Avatar} name=${v.name} size=${26} />${v.name}</span>`)}</div></div>`}</${Drawer}>`;
}

export default function Calendar({ tab }) {
  const { query } = useRoute();
  const phone = matchMedia('(max-width: 640px)').matches;
  const [asked, setAsked] = useQuery('view');
  const view = tab || (phone && !asked ? 'agenda' : 'month');
  const now = iso(new Date());
  const [date, setDate] = useQuery('date', now);
  const [who, setWho] = useQuery('viewer', 'all'); const [types, setTypes] = useQuery('types', 'all'); const [movies, setMovies] = useQuery('movies', 'watchlist');
  const [open, setOpen] = useState(null); const [day, setDay] = useState(null);
  const at = parse(/^\d{4}-\d\d-\d\d$/.test(date) ? date : now);
  const days = useMemo(() => {
    const start = view === 'month' ? weekStart(new Date(at.getFullYear(), at.getMonth(), 1)) : view === 'week' ? weekStart(at) : at;
    return Array.from({ length: view === 'month' ? 42 : view === 'week' ? 7 : 35 }, (_, i) => add(start, i));
  }, [view, iso(at)]);
  const q = `viewer=${encodeURIComponent(who)}&types=${types}&movies=${movies}`;
  const cal = useApi(`/api/admin/calendar?from=${iso(days[0])}&to=${iso(days.at(-1))}&${q}`, { every: 300000 });
  const next = useApi(`/api/admin/calendar?from=${now}&to=${iso(add(new Date(), 14))}&${q}`, { every: 300000 });
  const today = cal.data?.today || now;
  const by = useMemo(() => { const m = {}; for (const e of (cal.data?.entries || []).map(tidy)) (m[e.date] ||= []).push(e); return m; }, [cal.data]);
  const move = (n) => setDate(iso(view === 'month' ? new Date(at.getFullYear(), at.getMonth() + n, 1) : add(at, n * (view === 'week' ? 7 : 14))));
  const show = (v) => { const s = new URLSearchParams(location.search); v === 'month' && phone ? s.set('view', 'month') : s.delete('view'); go('/calendar' + (v === 'month' ? '' : '/' + v) + (s.size ? '?' + s : '')); };
  useEffect(() => {
    const key = (e) => {
      if (e.metaKey || e.ctrlKey || e.altKey || document.querySelector('.layer') || /INPUT|SELECT|TEXTAREA/.test(e.target.tagName)) return;
      const focused = e.target.dataset?.day;
      const step = { ArrowLeft: -1, ArrowRight: 1, ArrowUp: -7, ArrowDown: 7 }[e.key];
      if (focused && step) { e.preventDefault(); return document.querySelector(`[data-day="${iso(add(parse(focused), step))}"]`)?.focus(); }
      const f = { j: () => move(1), n: () => move(1), k: () => move(-1), p: () => move(-1), t: () => setDate(now), m: () => show('month'), w: () => show('week'), a: () => show('agenda') }[e.key.toLowerCase()];
      if (f) { e.preventDefault(); f(); }
    };
    document.addEventListener('keydown', key); return () => document.removeEventListener('keydown', key);
  });
  const end = days.at(-1);
  const title = view === 'month' ? fmt(at, { month: 'long', year: 'numeric' }) : `${fmt(days[0], { month: 'short', day: 'numeric' })} – ${fmt(end, { month: days[0].getMonth() === end.getMonth() ? undefined : 'short', day: 'numeric' })}`;
  const people = cal.data?.viewers || next.data?.viewers || [];
  return html`<${Page} title="Calendar" wide stale=${cal.stale} actions=${html`<${Segmented} label="View" value=${view} onChange=${show} options=${[['month', 'Month'], ['week', 'Week'], ['agenda', 'Agenda']]} />`}>
    <div class="cal"><div class="cal-main">
      <div class="toolbar cal-bar"><${Btn} small icon="left" title="Earlier (K)" onClick=${() => { move(-1); }} /><${Btn} small title="Today (T)" disabled=${date === now} onClick=${() => { setDate(now); }}>Today</${Btn}><${Btn} small icon="right" title="Later (J)" onClick=${() => { move(1); }} /><h2>${title}</h2>${cal.loading && cal.data && html`<span class="spin"></span>`}
        <span class="push"></span><${Select} aria-label="Whose" value=${who} onChange=${setWho} options=${[['all', 'Everyone'], ...people.map((p) => [p.id, p.name])]} /><${Select} aria-label="Kind" value=${types} onChange=${setTypes} options=${[['all', 'TV and movies'], ['tv', 'TV'], ['movies', 'Movies']]} />${types !== 'tv' && html`<${Select} aria-label="Which movies" value=${movies} onChange=${setMovies} options=${[['watchlist', 'Watchlisted movies'], ['library', 'Library movies'], ['popular', 'Popular movies'], ['none', 'No movies']]} />`}</div>
      ${cal.data ? (view === 'month' ? html`<${Month} days=${days} by=${by} today=${today} month=${at.getMonth()} onOpen=${setOpen} onDay=${setDay} />` : view === 'week' ? html`<${Week} days=${days} by=${by} today=${today} onOpen=${setOpen} />` : html`<${Agenda} days=${days} by=${by} today=${today} onOpen=${setOpen} />`)
        : cal.error ? html`<${Panel}><${Failed} error=${cal.error} retry=${cal.reload} /></${Panel}>` : html`<${Skeleton} rows=${5} h=${110} />`}
      ${view === 'month' && html`<div class="cal-legend">${Object.values(STATE).map(([c, l]) => html`<span class=${'cal-state ' + c}><i></i>${l}</span>`)}</div>`}
    </div><${Next} list=${next.data?.entries?.filter((e) => !e.watched).map(tidy).slice(0, 14)} failed=${next.error && !next.data} today=${today} onOpen=${setOpen} /></div>
    ${day && html`<${Drawer} title=${fmt(parse(day), { weekday: 'long', month: 'long', day: 'numeric' })} sub=${`${day === today ? 'Today · ' : ''}${plural((by[day] || []).length, 'release')}`} onClose=${() => setDay(null)}>${by[day]?.length ? html`<div class="cal-agenda"><div class="list">${by[day].map((e) => html`<${Release} e=${e} onOpen=${setOpen} />`)}</div></div>` : html`<${Empty} icon="calendar" title="Nothing out this day" />`}</${Drawer}>`}
    ${open && html`<${Details} e=${open} onClose=${() => setOpen(null)} />`}</${Page}>`;
}
