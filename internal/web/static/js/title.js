// A movie, show, season or episode, filling the window.
import { api, img, listenEvents } from './api.js';
import { esc, $, el, toast, fmtRuntime, fmtSize } from './ui.js';
import { ic, menu, round, phone } from './kit.js';
import { setTitle, isAdmin, canStream, refresh, forgetPages } from './app.js';
import { titleCard, shelf, skeletonShelf, lazyImg, measure, remember, isFinished, resumeAt, seasonName, epLabel, timeLeft, comingDay, play,
  setWatchlist, setWatched, download, addToCollection, findVersions, itemMenu } from './cards.js';
import { soonPill, resumeBar } from './hero.js';

// ---------------------------------------------------------------- what's shown about it

// Quality badges for a file: resolution, HDR format, audio.
export function badgesFor(f) {
  const b = [], w = f.width || 0;
  if (w >= 3200) b.push('4K'); else if (w >= 1800) b.push('1080p'); else if (w >= 1200) b.push('720p'); else if (w) b.push('SD');
  if (f.hdr === 'DV' || f.hdr === 'DV+HDR10') b.push('Dolby Vision'); else if (f.hdr) b.push(f.hdr);
  const a = f.info?.audio?.find((x) => x.default) || f.info?.audio?.[0];
  if (a?.atmos || a?.profile?.includes('Atmos')) b.push('Atmos');
  if (a?.channels >= 6) b.push(a.channels === 8 ? '7.1' : '5.1');
  return b;
}
// The file a version label describes: its own label, else quality and size.
export const versionName = (f) => f.label || [badgesFor(f)[0], fmtSize(f.size)].filter(Boolean).join(' · ') || f.fileName;

const votes = (n) => (!n ? '' : n >= 1e6 ? (n / 1e6).toFixed(1) + 'M' : n >= 1e3 ? Math.round(n / 1e3) + 'K' : String(n));
const tomato = (fresh) => (fresh
  ? '<svg viewBox="0 0 20 20" aria-hidden="true"><circle cx="10" cy="11" r="7.5" fill="#E04A2A"/><path d="M7 3.5c1.2.4 2.2 1.2 3 2.3.8-1.1 1.8-1.9 3-2.3-.4 1.4-1.4 2.4-3 2.8-1.6-.4-2.6-1.4-3-2.8z" fill="#4cc38a"/></svg>'
  : '<svg viewBox="0 0 20 20" aria-hidden="true"><path d="M10 2l2 4 4-1-1 4 4 2-4 2 1 4-4-1-2 4-2-4-4 1 1-4-4-2 4-2-1-4 4 1z" fill="#4cc38a"/></svg>');
function ratingsHtml(r = {}) {
  const out = [];
  if (r.rottenTomatoes) out.push(`<span class="rating" title="Rotten Tomatoes (critics)">${tomato(r.rottenTomatoes >= 60)}${r.rottenTomatoes}%</span>`);
  if (r.imdb) out.push(`<span class="rating" title="IMDb"><span class="src imdb">IMDb</span>${r.imdb.toFixed(1)}${r.imdbVotes ? ` <span class="votes">${votes(r.imdbVotes)}</span>` : ''}</span>`);
  if (r.metacritic) out.push(`<span class="rating" title="Metacritic"><span class="src">MC</span>${r.metacritic}</span>`);
  if (r.tmdb) out.push(`<span class="rating" title="TMDB users"><span class="src tmdb">TMDB</span>${Math.round(r.tmdb * 10)}%</span>`);
  return out.join('');
}

const artHtml = (path) => (path ? `<div class="art" style="background-image:url('${img(path, 'w1280')}')"></div>` : '');
const metaText = (it, kind) => [it.year, it.contentRating, kind, fmtRuntime(it.runtimeMin), it.rating > 0 && `★ ${it.rating.toFixed(1)}`].filter(Boolean).map(esc).join(' · ');

// openingPage is a TMDB title's page while the server adds it.
export const openingPage = (v) => `<div data-opening><section class="title-hero">${artHtml(v.backdropPath)}<div class="title-in"><h1>${esc(v.title || '')}</h1>
  <div class="meta">${metaText(v, v.mediaType === 'show' ? 'Series' : 'Movie')}</div>${v.overview ? `<p class="overview">${esc(v.overview)}</p>` : ''}
  <div class="actions"><button type="button" class="btn primary lg" disabled><span class="spinner tiny dark"></span>Getting it ready…</button></div></div></section></div>`;

// YouTube refuses embeds that arrive without a Referer (error 153), and the
// app's same-origin referrer policy strips it, so the iframe sends its origin.
export function openTrailer(t) {
  const key = encodeURIComponent(t.youtubeKey);
  const q = new URLSearchParams({ autoplay: '1', rel: '0', playsinline: '1', origin: location.origin });
  const bg = el(`<div class="modal-bg"><div style="display:grid;gap:10px;justify-items:end"><div class="trailer"><iframe allow="autoplay; encrypted-media; picture-in-picture; fullscreen" allowfullscreen
    referrerpolicy="strict-origin-when-cross-origin" src="https://www.youtube-nocookie.com/embed/${key}?${q}" title="${esc(t.name)}"></iframe></div>
    <div class="actions"><a class="btn small" href="https://www.youtube.com/watch?v=${key}" target="_blank" rel="noopener">Open on YouTube${ic.external}</a><button type="button" class="btn small" data-x>Close</button></div></div></div>`);
  const close = () => { bg.remove(); document.removeEventListener('keydown', key2, true); };
  const key2 = (e) => { if (e.key === 'Escape') { e.preventDefault(); e.stopImmediatePropagation(); close(); } };
  bg.addEventListener('mousedown', (e) => e.target === bg && close());
  $('[data-x]', bg).onclick = close;
  document.addEventListener('keydown', key2, true);
  document.body.append(bg);
}

// ---------------------------------------------------------------- episodes

export function episodeCard(e, { tag } = {}) {
  remember(e);
  const pic = e.stillPath || e.backdropPath, seen = e.progress?.watched, p = e.progress;
  return `<a class="card${tag ? ' next' : ''}${seen && !tag ? ' seen' : ''}" href="/item/${esc(e.id)}" data-id="${esc(e.id)}"${tag ? ' data-current' : ''}><span class="pic">${pic ? lazyImg(img(pic, 'w500'), e.title) : `<span class="ph">${esc(e.title)}</span>`}
    ${tag ? `<span class="tag">${esc(tag)}</span>` : ''}${seen ? `<span class="tick" title="Watched">${ic.check}</span>` : ''}${p && p.position > 0 && p.duration ? `<span class="bar"><i style="width:${Math.min(100, (p.position / p.duration) * 100)}%"></i></span>` : ''}
    <button type="button" class="go" data-play="${esc(e.id)}" tabindex="-1" aria-label="Play ${esc(e.title)}">${ic.play}</button></span>
    <span class="tx"><span class="t">${e.episodeNumber}. ${esc(e.title)}</span><span class="s">${esc((resumeAt(e) && timeLeft(p)) || (e.runtimeMin ? `${e.runtimeMin} min` : ''))}</span>${e.overview ? `<span class="o">${esc(e.overview)}</span>` : ''}</span></a>`;
}
const upcomingCard = (u) => `<div class="card coming"><span class="pic">${u.stillPath ? lazyImg(img(u.stillPath, 'w500')) : ''}<span class="tag quiet">${esc(comingDay(u.airDate) || 'Coming soon')}</span></span>
  <span class="tx"><span class="t">${u.episodeNumber}. ${esc(u.title || `Episode ${u.episodeNumber}`)}</span><span class="s soon">Coming soon</span></span></div>`;
const loadingCards = '<div class="card"><span class="pic sk"></span></div>'.repeat(6);

// seasonStrip is one season's episodes in a row (a list on a phone), under a
// bar that changes season. onPick is told which one is showing.
export function seasonStrip(seasons, { first, current, tag = 'Next up', extra = '' } = {}) {
  const node = el(`<section class="eps shelf"><div class="season-bar"></div><div class="row">${loadingCards}</div></section>`);
  const bar = $('.season-bar', node), row = $('.row', node);
  let at = Math.max(0, seasons.findIndex((s) => s.id === first)), seq = 0;
  const head = (count) => {
    const s = seasons[at], many = seasons.length > 1;
    bar.innerHTML = `${many ? `<button type="button" class="name" aria-haspopup="menu">${esc(seasonName(s))}${ic.down}</button>` : `<span class="name">${esc(seasonName(s))}</span>`}
      ${count != null ? `<span class="count">${count} episode${count === 1 ? '' : 's'}</span>` : ''}
      <div class="end">${many ? `<button type="button" class="rb sm" data-by="-1" aria-label="Previous season"${at ? '' : ' disabled'}>${ic.back}</button><button type="button" class="rb sm" data-by="1" aria-label="Next season"${at < seasons.length - 1 ? '' : ' disabled'}>${ic.fwd}</button>` : ''}${extra}</div>`;
  };
  const load = async () => {
    const n = ++seq;
    head(seasons[at].childCount);
    row.innerHTML = loadingCards;
    try {
      const d = await api('/api/items/' + seasons[at].id);
      if (n !== seq) return;
      const eps = d.children || [];
      head(eps.length);
      row.innerHTML = eps.map((e) => episodeCard(e, { tag: e.id === current ? tag : '' })).join('') + (d.upcoming || []).map(upcomingCard).join('') || '<p class="muted">No episodes yet.</p>';
      requestAnimationFrame(() => { const c = $('[data-current]', row); row.style.scrollBehavior = 'auto'; row.scrollLeft = c && row.scrollWidth > row.clientWidth + 4 ? Math.max(0, c.offsetLeft - row.clientWidth * 0.06 - 20) : 0; row.style.scrollBehavior = ''; });
    } catch (e) { if (n === seq) row.innerHTML = `<p class="error">${esc(e.message)}</p>`; }
  };
  bar.onclick = (e) => {
    const by = e.target.closest('[data-by]'), name = e.target.closest('button.name');
    if (by) { at += Number(by.dataset.by); load(); }
    if (name) menu(name, seasons.map((s, i) => ({ label: seasonName(s), on: i === at, trail: s.childCount ? String(s.childCount) : '', run: () => { at = i; load(); } })), { width: 200 });
  };
  load();
  return node;
}

// ---------------------------------------------------------------- the page

const personCard = (c) => {
  const tag = c.id ? `a class="person" href="/person/${c.id}"` : 'div class="person"';
  return `<${tag}><div class="face">${c.profilePath ? lazyImg(img(c.profilePath, 'w185'), c.name) : esc(c.name.split(/\s+/).map((w) => w[0]).slice(0, 2).join(''))}</div>
    <div class="n">${esc(c.name)}</div>${c.character ? `<div class="c">${esc(c.character)}</div>` : ''}</${c.id ? 'a' : 'div'}>`;
};
// A studio's logo on a light tile (most are dark on clear), or its name.
export const studioTile = (c) => `<a class="studio" href="/studio/${c.id}" title="${esc(c.name)}">${c.logoPath ? `<img src="${img(c.logoPath, 'w300')}" alt="${esc(c.name)}" loading="lazy">` : `<span>${esc(c.name)}</span>`}</a>`;

function mediaLine(f) {
  const v = f.videoCodec && `${f.videoCodec.toUpperCase()}${f.width ? ` ${f.width}×${f.height}` : ''}${f.hdr ? ` ${f.hdr}` : ''}${f.dvProfile ? ` P${f.dvProfile}` : ''}`;
  const a = f.info?.audio?.find((x) => x.default) || f.info?.audio?.[0];
  const audio = a && [a.codec?.toUpperCase(), a.channels >= 6 ? (a.channels === 8 ? '7.1' : '5.1') : a.channels === 2 ? 'Stereo' : '', a.atmos ? 'Atmos' : '', a.language].filter(Boolean).join(' ');
  return [v, audio, fmtSize(f.size), f.streamId && isAdmin() ? (f.release ? `Stream · ${f.release}` : 'Stream') : ''].filter(Boolean);
}
const filesHtml = (files) => (!files?.length ? '' : `<section class="files"><h2>Media files</h2>${files.map((f) => `<div class="file"><code>${esc(f.fileName)}</code><div>${mediaLine(f).map(esc).join(' · ')}${f.info?.chapters?.length ? ` · ${f.info.chapters.length} chapters` : ''}</div></div>`).join('')}</section>`);

export async function viewItem(id) {
  let d = await api('/api/items/' + id);
  const it = remember(d.item), show = d.show && remember(d.show);
  const top = it.kind === 'movie' || it.kind === 'show', playable = it.kind === 'movie' || it.kind === 'episode';
  const canLook = canStream() && d.streaming && playable;
  setTitle(it.kind === 'episode' || it.kind === 'season' ? show?.title || it.title : it.title);
  const heading = it.kind === 'season' ? seasonName(it) : it.kind === 'episode' ? `${epLabel(it)} · ${it.title}` : it.title;
  const logo = it.logoPath || show?.logoPath;
  let picked = null, trailer = null, looking = !!d.looking, note = '';

  const node = el(`<div><section class="title-hero">${artHtml(it.backdropPath || show?.backdropPath || it.stillPath)}<div class="title-in${top ? '' : ' sub'}">
    ${top ? (logo ? `<img class="logo" src="${img(logo, 'w500')}" alt="${esc(it.title)}">` : `<h1>${esc(it.title)}</h1>`)
      : `<a href="/item/${esc(it.showId)}">${logo ? `<img class="show-logo" src="${img(logo, 'w500')}" alt="${esc(show?.title)}">` : `<span class="crumb">${esc(show?.title || '')}</span>`}</a><h1>${esc(heading)}</h1>`}
    <div class="meta"></div>${top ? `<div class="ratings">${ratingsHtml({ tmdb: it.rating })}</div>` : ''}
    ${it.tagline ? `<div class="tagline">${esc(it.tagline)}</div>` : ''}${it.overview ? `<p class="overview">${esc(it.overview)}</p>` : ''}
    <div class="actions"></div><p class="note" role="status"></p></div></section><div class="below"></div></div>`);
  const acts = $('.actions', node), below = $('.below', node);

  // The version chosen here, else the one chosen last time ('' is Auto).
  const version = () => picked ?? (d.files?.some((f) => f.id === d.pickedFileId) ? d.pickedFileId : '');
  const meta = () => {
    const f = d.files?.find((x) => x.id === version()) || d.files?.[0];
    $('.meta', node).innerHTML = `<span>${metaText(it, it.kind === 'show' && d.children?.length ? `${d.children.length} season${d.children.length === 1 ? '' : 's'}` : '')}</span>
      ${top ? (it.genres || []).slice(0, 3).map((g) => `<a class="gchip" href="/genre?g=${encodeURIComponent(g)}" title="More ${esc(g)}">${esc(g)}</a>`).join('') : ''}
      ${f ? badgesFor(f).map((b) => `<span class="q">${esc(b)}</span>`).join('') : ''}`;
  };
  const say = (t) => { note = t; $('.note', node).textContent = t || (d.comingSoon ? 'This isn’t out to watch at home yet. Add it to your watchlist to find it when it is.' : ''); };
  const actions = () => {
    const at = resumeAt(it), next = d.nextEpisode, seen = isFinished(it);
    const word = (x) => `${ic.play}${resumeAt(x) ? 'Resume' : 'Play'}${x === it ? '' : ` ${epLabel(x)}`}${resumeAt(x) ? resumeBar(x.progress) : ''}`;
    let h = d.comingSoon ? soonPill(comingDay(d.availableOn)) : playable ? `<button type="button" class="btn primary lg main" data-a="play">${word(it)}</button>`
      : next ? `<button type="button" class="btn primary lg main" data-a="next">${word(next)}</button>` : '';
    h += `<span class="tools">${at && playable && !d.comingSoon ? round('restart', 'Start over', 'data-a="over"') : ''}`;
    if (trailer) h += round('film', trailer.name ? `Trailer: ${trailer.name}` : 'Trailer', 'data-a="trailer" data-word="Trailer"');
    if (d.onWatchlist !== undefined && top) h += round(d.onWatchlist ? 'bookmarkOn' : 'bookmark', d.onWatchlist ? 'Remove from watchlist' : 'Add to watchlist', 'data-a="list" data-word="Watchlist"', d.onWatchlist ? 'on' : '');
    if (!d.comingSoon) {
      h += round('check', seen ? 'Mark as unwatched' : 'Mark as watched', 'data-a="seen" data-word="Watched"', seen ? 'on' : '');
      if (playable && d.canDownload && (d.files?.length || d.streaming)) h += round('download', 'Download', 'data-a="save"');
    }
    if (top && isAdmin()) h += round('plus', 'Add to collection', 'data-a="coll" data-word="Collection"', 'wide-only');
    h += `${round('more', 'More', 'data-a="more"', 'phone-only')}</span>`;
    if (d.comingSoon) { if (canLook) h += `<button type="button" class="btn lg" data-a="look"${looking ? ' disabled' : ''}>${ic.refresh}${looking ? 'Checking…' : 'Check again'}</button>`; }
    else if (playable && (d.files?.length > 1 || canLook)) {
      const f = d.files?.find((x) => x.id === version());
      h += `<button type="button" class="btn lg ver" data-a="version" aria-haspopup="menu"><span class="muted">Version</span><span class="vn">${esc(f ? versionName(f) : 'Auto')}</span>${looking ? '<span class="spinner tiny"></span>' : ic.down}</button>`;
    }
    acts.innerHTML = h;
  };
  const draw = () => { meta(); actions(); say(note); };

  const opts = () => ({ fileId: version() || (picked === '' && d.pickedFileId ? 'auto' : undefined) });
  const versionMenu = (b) => menu(b, [
    { label: 'Auto', detail: 'Picks what plays best on this device', on: !version(), run: () => { picked = ''; draw(); } },
    ...(d.files || []).map((f) => ({ label: versionName(f), detail: f.label ? '' : f.fileName, on: f.id === version(), badge: fresh.has(f.id) ? 'New' : '', run: () => { picked = f.id; draw(); } })),
    ...(canLook ? ['-', { label: looking ? 'Looking for new versions…' : 'Look for new versions', detail: 'If none of these is right, or won’t play', icon: 'refresh', disabled: looking, run: look }] : []),
  ], { width: 300, title: 'Version' });
  const fresh = new Set();
  // What's found shows as it comes, marked new.
  const reload = async () => {
    const n = await api('/api/items/' + id).catch(() => null);
    if (!n || !node.isConnected) return;
    const had = new Set((d.files || []).map((f) => f.id));
    if (had.size) for (const f of n.files || []) if (!had.has(f.id)) fresh.add(f.id);
    d = n;
    draw();
    const box = $('[data-files]', node);
    if (box) box.innerHTML = filesHtml(d.files);
  };
  const look = async () => {
    looking = true;
    draw();
    await findVersions(it, { onChange: reload, say: (t) => { say(t); } });
    looking = false;
    await reload();
    draw();
    setTimeout(() => { if (node.isConnected) say(''); }, 8000);
  };
  acts.onclick = async (e) => {
    const b = e.target.closest('[data-a]');
    if (!b) return;
    try {
      switch (b.dataset.a) {
        case 'play': return play(it.id, opts());
        case 'over': return play(it.id, { ...opts(), resume: false, start: 0 });
        case 'next': return play(d.nextEpisode.id);
        case 'trailer': return openTrailer(trailer);
        case 'list': d.onWatchlist = !d.onWatchlist; draw(); await setWatchlist(it, d.onWatchlist); forgetPages(); return;
        case 'seen': await setWatched(it, !isFinished(it)); return refresh();
        case 'save': return download(it, version() || undefined, (t) => (/^Downloading/.test(t) ? (say(''), toast(t)) : say(t)));
        case 'coll': return addToCollection(it, b);
        case 'look': return look();
        case 'version': return versionMenu(b);
        case 'more': return menu(b, itemMenu(it, { listed: d.onWatchlist, open: true, onVersions: reload, anchor: b }), { title: heading });
      }
    } catch (x) { toast(x.message); if (b.dataset.a === 'list') { d.onWatchlist = !d.onWatchlist; draw(); } }
  };
  $('.title-hero', node).addEventListener('contextmenu', (e) => {
    if (e.shiftKey || e.target.closest('a, button')) return;
    e.preventDefault();
    const at = { x: e.clientX, y: e.clientY };
    menu(at, itemMenu(it, { listed: d.onWatchlist, open: true, onVersions: reload, anchor: at }), { title: heading, width: 236 });
  });
  const over = $('.overview', node);
  if (over) over.onclick = () => over.classList.toggle('open');

  if (it.kind === 'show' && d.children?.length) {
    const next = d.nextEpisode?.parentId;
    below.append(seasonStrip(d.children, { first: next || (d.children.find((s) => s.seasonNumber > 0) || d.children[0]).id, current: d.nextEpisode?.id }));
  } else if (it.kind === 'season') below.append(seasonStrip([it], { first: it.id, current: d.nextEpisode?.id }));
  else if (it.kind === 'episode' && it.parentId) below.append(seasonStrip([{ id: it.parentId, seasonNumber: it.seasonNumber, title: '' }], { current: it.id, tag: 'This episode' }));
  if (top) {
    // Cast and what's like it arrive later; placeholders hold their room.
    below.append(el(`<div data-extras class="below">${shelf('Cast', Array.from({ length: 8 }, () => '<div class="person"><div class="face sk"></div><div class="sk sk-line"></div></div>').join(''))}${skeletonShelf('More like this')}</div>`));
    api(`/api/items/${it.id}/extras`).catch(() => null).then((x) => extras(x));
  }
  below.append(el(`<div data-files>${filesHtml(d.files)}</div>`));

  const extras = (x) => {
    const box = $('[data-extras]', node);
    if (!x) return box.remove();
    $('.ratings', node).innerHTML = ratingsHtml(x.ratings);
    if (x.trailer) { trailer = x.trailer; draw(); }
    const inSeries = new Set((x.franchise?.titles || []).map((t) => t.mediaType + t.tmdbId));
    const seen = new Set();
    const like = (x.moreLikeThis || []).filter((t) => { const k = t.mediaType + t.tmdbId; return !inSeries.has(k) && !seen.has(k) && seen.add(k); });
    box.innerHTML = [x.cast?.length && shelf('Cast', x.cast.map(personCard).join('')),
      x.franchise?.titles?.length > 1 && shelf(x.franchise.name, x.franchise.titles.map((v) => titleCard(v)).join(''), { sub: `${x.franchise.titles.length} films` }),
      like.length && shelf('More like this', like.map((v) => titleCard(v)).join('')),
      x.studios?.length && shelf('Production', x.studios.map(studioTile).join(''))].filter(Boolean).join('');
    if (!box.childElementCount) box.remove();
    measure(node);
  };
  draw();
  if (d.streaming && playable) follow(it.id, node, reload);
  if (looking) followLook();
  async function followLook() {
    for (let i = 0; i < 45 && looking; i++) {
      await new Promise((ok) => setTimeout(ok, 2000));
      if (!node.isConnected) return;
      const v = await api(`/api/items/${it.id}/versions`).catch(() => null);
      if (v && (v.versions?.length || 0) !== (d.files?.length || 0)) await reload();
      if (v && !v.looking) break;
    }
    looking = false;
    draw();
  }
  return node;
}

// follow adds versions to an open page as the server finds them.
function follow(itemId, node, reload) {
  let timer = 0;
  const gone = () => !node.isConnected && !document.contains(node);
  const stop = listenEvents((ev) => {
    if (ev.itemId !== itemId || !['item.updated', 'stream.updated'].includes(ev.type) || gone()) return;
    clearTimeout(timer);
    timer = setTimeout(reload, 600); // several versions often land together
  });
  const watch = setInterval(() => { if (gone()) { stop(); clearInterval(watch); clearTimeout(timer); } }, 5000);
}
