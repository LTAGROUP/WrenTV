// Full-screen web player: <video> + hls.js (native HLS on Safari), with its
// own controls for chapters, skip recap/intro/credits and up next.
import { api, abs, browserCaps, img, state, ApiError } from './api.js';
import { esc, $, el, fmtDuration, pictureInPicture } from './ui.js';
import { ic, menu, menuOpen, closeMenu, paintRange } from './kit.js';
import { Captions, parseVTT, styleRows, bindStyle, resetStyle, isUsual, shiftRows } from './subs.js';

const qualities = [
  ['orig', 'Original quality', 0, 0],
  ['20', '1080p, 20 Mbps', 20000, 1920],
  ['8', '1080p, 8 Mbps', 8000, 1920],
  ['4', '720p, 4 Mbps', 4000, 1280],
  ['2', '720p, 2 Mbps', 2000, 1280],
];

const lsGet = (k, d) => { try { return localStorage.getItem(k) ?? d; } catch { return d; } };
const lsSet = (k, v) => { try { localStorage.setItem(k, v); } catch {} };
const langNames = (() => { try { return new Intl.DisplayNames([navigator.language], { type: 'language' }); } catch { return null; } })();
const languageName = (c) => { try { return (c && c !== 'und' && langNames?.of(c)) || c || ''; } catch { return c || ''; } };
// "eng" and "en" are the same language.
const sameLang = (a, b) => !!a && !!b && languageName(a) === languageName(b);

// UPNEXT_LEAD is how many seconds before an unmarked episode ends the
// next-episode card appears.
const UPNEXT_LEAD = 30;
const ONLINE = 10000; // subtitles from this number up were found online

let current = null;

export async function openPlayer(itemId, opts = {}) {
  const carry = current && document.fullscreenElement === $('#player-root');
  current?.close(false, carry);
  const p = new Player(itemId, opts);
  current = p;
  await p.start();
}
export const closePlayer = () => current?.close(false);

// Nothing answered, or a proxy in front did for a server that isn't there.
const unreachable = (e) => !e.status || e.status === 502 || e.status === 504 || e.status >= 520;

const pb = (name, icon, label, cls = '') => `<button type="button" class="pb ${cls}" data-b="${name}" data-tip="${label}" aria-label="${label}">${ic[icon]}</button>`;

// FileSpeed tells how fast a file played as it is comes in, for the stats. The
// browser doesn't say, so it goes by how much more of the film is loaded each
// time. Once enough is, the browser only reads as fast as the film plays, which
// says nothing about the connection: the last speed seen while it was filling
// stays. A fast line fills up in a moment, so it looks often at the start and
// after a jump.
class FileSpeed {
  speed = 0; // bits a second; 0 until enough has come in to tell

  constructor(video, bitrate) {
    this.video = video;
    this.bitrate = bitrate;
    this.watch();
  }

  // watch looks often for a while.
  watch() {
    this.until = performance.now() + 3000;
    this.timer ||= setInterval(() => {
      this.sample();
      if (performance.now() > this.until) this.stop();
    }, 20);
  }

  stop() { clearInterval(this.timer); this.timer = 0; }

  sample() {
    const v = this.video, now = performance.now(), last = this.last;
    let start = -1, end = 0;
    for (let i = 0; i < v.buffered.length; i++) if (v.buffered.start(i) <= v.currentTime + 1) { start = v.buffered.start(i); end = v.buffered.end(i); }
    if (last && start >= 0 && end === last.end) return;
    this.last = { now, end };
    const bits = this.bitrate();
    // Somewhere else in the film, or nothing asked for in between.
    if (!bits || start < 0 || !last || start > last.end || end < last.end || now - last.now > 1500) { this.media = this.ms = 0; return; }
    // Topped up after a wait, with plenty loaded.
    const took = now - last.now;
    if (last.end - v.currentTime > 10 && took > 100) { this.media = this.ms = 0; return; }
    this.media += end - last.end;
    this.ms += took;
    // The first figure is shown as it settles; after that, only whole ones.
    const whole = this.ms >= 1000;
    if (!whole && (this.settled || this.media * bits < 8e6)) return;
    this.speed = (this.media * bits * 1000) / this.ms;
    if (whole) { this.settled = true; this.media = this.ms = 0; }
  }
}

class Player {
  constructor(itemId, opts) {
    this.itemId = itemId;
    this.opts = opts;
    this.quality = lsGet('wrentv.quality', 'orig');
    this.audioIndex = undefined;
    // A version the viewer picked sticks; otherwise the server picks the best
    // one for the quality setting (e.g. the 1080p file rather than transcoding 4K).
    this.fileId = opts.fileId;
    this.pinnedFile = !!opts.fileId && opts.fileId !== 'auto';
    this.sid = null;
    this.hls = null;
    this.lastReport = 0;
    this.closed = false;
    this.chapters = [];
    this.markers = {};
    this.subs = null;            // the subtitle track showing
    this.dismissed = new Set(); // skip prompts the viewer closed
    this.root = el(`<div class="player" role="dialog" aria-label="Player">
      <video playsinline autoplay crossorigin="anonymous"></video>
      <div class="shade"></div>
      <div class="p-wait"><div class="spinner"></div><div class="msg muted" role="status">Starting…</div></div>
      <div class="p-top"><button type="button" class="rb" data-b="close" aria-label="Back" data-tip="Back (Esc)">${ic.back}</button><div class="ttl"><b></b><small></small></div>${pb('pip2', 'pip', 'Picture in picture', 'on-phone')}${pb('full2', 'full', 'Full screen', 'on-phone')}</div>
      <div class="p-bot">
        <div class="tl" role="slider" tabindex="0" aria-label="Position" aria-valuemin="0"><div class="tr"><div class="buf"></div><div class="zones"></div><div class="done"></div><div class="gaps"></div></div><div class="knob"></div><div class="bub"></div></div>
        <div class="p-row">
          <div><span class="p-time"><b data-now>0:00</b> <span data-left></span></span><div class="vol">${pb('mute', 'vol', 'Mute (M)')}<input type="range" min="0" max="1" step="0.02" aria-label="Volume"></div></div>
          <div class="mid">${pb('back', 'back10', 'Back 10 seconds')}${pb('toggle', 'pause', 'Pause (Space)', 'big')}${pb('fwd', 'fwd10', 'Forward 10 seconds')}</div>
          <div class="end">${pb('episodes', 'episodes', 'Episodes (E)')}${pb('chapters', 'chapters', 'Chapters')}${pb('audio', 'audio', 'Audio')}${pb('subs', 'subs', 'Subtitles')}${pb('version', 'versions', 'Version and quality')}${pb('stats', 'info', 'Stats (I)')}${pb('pip', 'pip', 'Picture in picture (P)', 'off-phone')}${pb('full', 'full', 'Full screen (F)', 'off-phone')}</div>
        </div></div></div>`);
    this.video = $('video', this.root);
    this.video.volume = Math.min(1, Math.max(0, Number(lsGet('wrentv.volume', '1')) || 0));
    for (const b of ['episodes', 'chapters', 'audio', 'subs']) this.b(b).hidden = true;
  }

  b(name) { return $(`[data-b="${name}"]`, this.root); }

  async start() {
    $('#player-root').replaceChildren(this.root);
    document.body.classList.add('locked');
    const r = this.root, v = this.video;
    this.caption = new Captions(v, r);
    this.pip = pictureInPicture(v, this.b('pip'));
    this.b('pip2').hidden = this.b('pip').hidden;
    const does = {
      close: () => this.close(), toggle: () => this.toggle(), back: () => this.seek(this.now() - 10), fwd: () => this.seek(this.now() + 10),
      mute: () => { v.muted = !v.muted; }, full: () => this.toggleFullscreen(), full2: () => this.toggleFullscreen(), pip: () => this.pip.toggle(), pip2: () => this.pip.toggle(),
      stats: () => this.toggleStats(), episodes: () => this.toggleEpisodes(), chapters: (b) => this.chaptersMenu(b), audio: (b) => this.audioMenu(b), subs: (b) => this.subsMenu(b), version: (b) => this.versionMenu(b),
    };
    r.addEventListener('click', (e) => { const b = e.target.closest('[data-b]'); if (!b) return; does[b.dataset.b]?.(b); if (e.detail) b.blur(); });
    const vol = $('.vol input', r);
    vol.oninput = () => { v.volume = Number(vol.value); v.muted = v.volume === 0; lsSet('wrentv.volume', v.volume); };
    const loud = () => { vol.value = v.muted ? 0 : v.volume; paintRange(vol); const b = this.b('mute'); b.innerHTML = v.muted || !v.volume ? ic.mute : ic.vol; b.dataset.tip = v.muted ? 'Unmute (M)' : 'Mute (M)'; };
    loud();
    this.setVolume = (x) => { v.volume = Math.min(1, Math.max(0, x)); v.muted = v.volume === 0; lsSet('wrentv.volume', v.volume); };
    this.bindTimeline();

    this.onKey = (e) => {
      if (menuOpen() || $('.modal-bg') || e.metaKey || e.ctrlKey || e.altKey) return;
      if (e.target.closest?.('input:not([type=range])')) return;
      const k = e.key.length === 1 ? e.key.toLowerCase() : e.key;
      if (k === 'Escape') {
        if ($('.p-stats', r)) this.toggleStats();
        else if ($('.p-shelf', r)) this.closeEpisodes();
        else if (!document.fullscreenElement) this.close();
      } else if (k === 'f') this.toggleFullscreen();
      else if (k === 'p') { if (!this.b('pip').hidden) this.pip.toggle(); }
      else if (k === ' ' && e.target.closest?.('button') && e.target.matches(':focus-visible')) return;
      else if (k === ' ' || k === 'k') this.toggle();
      else if (k === 'ArrowRight') this.seek(this.now() + 10);
      else if (k === 'ArrowLeft') this.seek(this.now() - 10);
      else if (k === 'ArrowUp') this.setVolume((v.muted ? 0 : v.volume) + 0.1);
      else if (k === 'ArrowDown') this.setVolume((v.muted ? 0 : v.volume) - 0.1);
      else if (k === 'm') v.muted = !v.muted;
      else if (k === 'e') { if (this.item?.kind !== 'episode') return; this.toggleEpisodes(); }
      else if (k === 'i') this.toggleStats();
      else if (k === 's') $('.skip', r)?.click();
      else return;
      e.preventDefault();
      e.stopImmediatePropagation();
      this.poke();
    };
    document.addEventListener('keydown', this.onKey, true);
    // Hide the controls while playing and idle.
    let idle = 0;
    this.poke = () => {
      r.classList.remove('idle');
      clearTimeout(idle);
      idle = setTimeout(() => (this.holding() ? this.poke() : r.classList.add('idle')), 3000);
    };
    // A tap on a phone brings the controls up, or puts them away; a mouse
    // click plays and pauses.
    let touch = 0;
    r.addEventListener('pointermove', (e) => { if (e.pointerType !== 'touch') this.poke(); });
    r.addEventListener('pointerdown', (e) => { if (e.pointerType === 'touch') touch = performance.now(); }, true);
    const surface = (e) => {
      if (menuOpen()) return;
      if (performance.now() - touch < 700) { if (r.classList.contains('idle')) this.poke(); else if (!this.holding()) r.classList.add('idle'); return; }
      // Leaving room for a double click, which is for full screen.
      clearTimeout(this.clicked);
      if (e.detail === 1) this.clicked = setTimeout(() => this.toggle(), 210);
      this.poke();
    };
    v.addEventListener('click', surface);
    v.addEventListener('dblclick', () => { clearTimeout(this.clicked); if (performance.now() - touch > 700) this.toggleFullscreen(); });
    this.onFull = () => { const on = !!document.fullscreenElement; for (const n of ['full', 'full2']) { this.b(n).innerHTML = on ? ic.unfull : ic.full; this.b(n).dataset.tip = on ? 'Exit full screen (F)' : 'Full screen (F)'; } closeMenu(); this.caption.draw(true); };
    document.addEventListener('fullscreenchange', this.onFull);
    this.onFull();

    v.addEventListener('timeupdate', () => { this.report(false); this.update(); });
    v.addEventListener('progress', () => { this.update(); this.fileSpeed?.sample(); });
    v.addEventListener('durationchange', () => this.drawMarks());
    v.addEventListener('play', () => { this.update(); this.poke(); });
    v.addEventListener('pause', () => { r.classList.remove('idle'); this.report(true); this.update(); });
    v.addEventListener('volumechange', loud);
    let waiting = 0, sought = 0;
    v.addEventListener('seeking', () => { sought = performance.now(); this.fileSpeed?.watch(); });
    // The spot asked for is held until the picture gets there.
    v.addEventListener('seeked', () => { this.asked = null; this.update(); });
    v.addEventListener('playing', () => {
      if (!this.firstFrameMs) this.firstFrameMs = Math.round(performance.now() - this.pressedAt);
      if (waiting) this.stallMs += performance.now() - waiting;
      waiting = 0;
      r.classList.remove('buffering');
    });
    v.addEventListener('waiting', () => {
      r.classList.add('buffering');
      // Waiting after a seek is expected; only a picture that stops counts.
      if (!this.firstFrameMs || v.seeking || performance.now() - sought < 5000 || waiting) return;
      waiting = performance.now();
      this.stalls++;
    });
    v.addEventListener('canplay', () => r.classList.remove('buffering'));
    v.addEventListener('ended', () => this.ended());
    v.addEventListener('error', () => this.mediaError());

    try {
      const d = await api('/api/items/' + this.itemId);
      this.item = d.item;
      this.show = d.show;
      const ep = this.item.kind === 'episode';
      $('.ttl b', r).textContent = ep ? this.show?.title || this.item.title : this.item.title;
      $('.ttl small', r).textContent = ep ? `S${this.item.seasonNumber} · E${this.item.episodeNumber} · ${this.item.title}` : this.item.year || '';
      this.b('episodes').hidden = !ep;
      const bg = this.item.backdropPath || this.show?.backdropPath;
      if (bg) v.poster = img(bg, 'w1280');
    } catch {}
    if (!this.closed) await this.play(this.opts.start);
  }

  // Something that keeps the controls up for as long as it lasts.
  holding() { return this.video.paused || this.dragging || menuOpen() || !!$('.p-shelf, .p-err', this.root) || !$('.p-wait', this.root).hidden; }

  caps() {
    const c = browserCaps();
    const q = qualities.find((x) => x[0] === this.quality) || qualities[0];
    c.maxKbps = q[2];
    return { caps: c, maxWidth: q[3] };
  }

  async play(startAt) {
    this.setWait('Starting…');
    // How long the picture took and what stopped it, for the server's owner.
    this.pressedAt = performance.now();
    this.firstFrameMs = this.stalls = this.stallMs = 0;
    const { caps, maxWidth } = this.caps();
    let res;
    // A play started again after a failure gets a fresh link, and the
    // version that broke is skipped; only the first ask says so.
    let retry = this.failed ? { retry: true, failedFileId: this.failed } : {};
    this.failed = undefined;
    this.noteAuto(null);
    let busy = 0, away = 0;
    for (;;) {
      if (this.closed) return;
      try {
        res = await api(`/api/items/${this.itemId}/play`, { method: 'POST', body: { caps, maxWidth, fileId: this.fileId, audioIndex: this.audioIndex, ...retry } });
      } catch (e) {
        // Only a request that failed: ApiError is an answer, TypeError no answer.
        if ((e instanceof ApiError || e instanceof TypeError) && unreachable(e) && away++ < 6 && await this.serverBack()) continue;
        // Busy: a place may free up in a moment.
        if ([429, 503].includes(e.status) && busy++ < 5) {
          this.setWait(e.message);
          await new Promise((ok) => setTimeout(ok, 5000));
          continue;
        }
        if (!this.closed) this.fail(e.message);
        return;
      }
      retry = {};
      away = 0;
      if (res.status === 'ready') break;
      this.setWait(res.message || 'Preparing stream…');
      await new Promise((ok) => setTimeout(ok, 4000));
    }
    if (this.closed) return api(`/api/sessions/${res.sessionId}`, { method: 'DELETE' }).catch(() => {});
    this.res = res;
    this.sid = res.sessionId;
    this.fileId = res.fileId;
    this.duration = res.duration;
    this.chapters = res.chapters || res.info?.chapters || [];
    this.markers = res.markers || {};
    if (startAt === undefined) startAt = this.opts.resume ? res.resumePosition || 0 : 0;
    this.pickTracks();
    this.attach(abs(res.url), startAt);
    this.drawMarks();
    this.buttons();
    this.watchVersions();
    this.startSubs();
  }

  // A streamed title's lookup goes on after play starts: pick up versions it
  // finds while it's still looking.
  watchVersions() {
    clearTimeout(this.versionTimer);
    let tries = 0;
    const tick = async () => {
      const looking = await this.refreshVersions();
      if (looking && ++tries < 15 && !this.closed) this.versionTimer = setTimeout(tick, 20000);
    };
    this.versionTimer = setTimeout(tick, 5000);
  }

  async refreshVersions() {
    try {
      const d = await api(`/api/items/${this.itemId}/versions`);
      if (this.closed || !this.res) return false;
      const had = new Set((this.res.versions || []).map((v) => v.id));
      for (const v of d.versions || []) if (had.size && !had.has(v.id)) (this.fresh ||= new Set()).add(v.id);
      this.res.versions = d.versions || [];
      // Where the intro is can be known better than when it started.
      const m = d.markers?.[this.fileId];
      if (m) { this.markers = this.res.markers = m; this.drawMarks(); }
      return d.looking;
    } catch { return false; }
  }

  attach(url, startAt) {
    const v = this.video;
    this.hls?.destroy();
    this.hls = null;
    this.fileSpeed?.stop();
    this.fileSpeed = null;
    v.removeAttribute('src');
    const hlsUrl = url.endsWith('.m3u8');
    const nativeHls = v.canPlayType('application/vnd.apple.mpegurl') && /^((?!chrome|android).)*safari/i.test(navigator.userAgent);
    if (hlsUrl && !nativeHls && window.Hls?.isSupported()) {
      const hls = new window.Hls({ startPosition: startAt || -1, maxBufferLength: 60, backBufferLength: 90, enableWorker: true });
      this.hls = hls;
      hls.on(window.Hls.Events.ERROR, (_, data) => {
        if (!data.fatal) return;
        if (data.type === window.Hls.ErrorTypes.MEDIA_ERROR) hls.recoverMediaError();
        else if (data.response?.code === 410) this.gone(data.details || data.type);
        // No answer, or a proxy saying so: the version isn't to blame.
        // The session carries on once the server is back.
        else {
          const code = data.response?.code || 0;
          const carryOn = () => this.waitOut(() => {
            if (this.hls !== hls) return;
            if (hls.levels?.length) hls.startLoad(); else hls.loadSource(url);
            if (v.readyState >= 3) this.setWait(null);
            else v.addEventListener('canplay', () => this.setWait(null), { once: true });
          });
          const blame = () => {
            if (!this.recover()) this.fail('Playback failed: ' + (data.details || data.type));
          };
          if (unreachable({ status: code })) carryOn();
          // 503 is a server stopping, or one too busy for this segment.
          else if (code === 503) this.streamState(url).then((state) => { if (this.hls === hls && !this.closed) (state === 'there' ? blame : carryOn)(); });
          else blame();
        }
      });
      hls.loadSource(url);
      hls.attachMedia(v);
    } else {
      if (this.res?.decision?.method === 'direct') this.fileSpeed = new FileSpeed(v, () => this.res?.info?.bitrate);
      v.src = url;
      if (startAt) v.addEventListener('loadedmetadata', () => (v.currentTime = startAt), { once: true });
    }
    v.addEventListener('playing', () => { this.place = 0; this.setWait(null); }, { once: true });
    v.addEventListener('canplay', () => this.setWait(null), { once: true });
    v.play().catch(() => this.setWait(null));
    this.showSubs(this.subs);
    this.poke();
  }

  // ---------- controls

  dur() {
    const d = this.video.duration;
    return d && isFinite(d) ? d : this.duration || 0;
  }
  // Where it is, or is on the way to.
  now() { return this.asked ?? (this.video.currentTime || 0); }

  toggle() {
    const v = this.video;
    if (v.paused) v.play().catch(() => {}); else v.pause();
  }

  seek(t) {
    t = Math.max(0, Math.min(this.dur() - 0.5, t));
    this.asked = t;
    this.video.currentTime = t;
    this.update();
    if (this.subs) this.nearSubs();
  }

  chapterAt(t) {
    let c = null;
    for (const ch of this.chapters) if (ch.start <= t + 0.01) c = ch;
    return c;
  }

  // drawMarks cuts the line at each chapter and tints the recap, intro and credits.
  drawMarks() {
    const d = this.dur();
    if (!d) return;
    const pct = (t) => `${Math.min(100, Math.max(0, (t / d) * 100)).toFixed(3)}%`;
    $('.gaps', this.root).innerHTML = this.chapters.filter((c) => c.start > 0.5).map((c) => `<i class="gap" style="left:${pct(c.start)}"></i>`).join('');
    $('.zones', this.root).innerHTML = ['recap', 'intro', 'credits'].map((k) => this.markers[k]).filter(Boolean).map((m) => `<i class="zone" style="left:${pct(m.start)};width:${pct(m.end - m.start)}"></i>`).join('');
  }

  bindTimeline() {
    const tl = $('.tl', this.root), bub = $('.bub', tl);
    const at = (e) => { const r = tl.getBoundingClientRect(); return Math.min(1, Math.max(0, (e.clientX - r.left) / r.width)) * this.dur(); };
    const tell = (t) => {
      const ch = this.chapterAt(t), w = tl.clientWidth;
      bub.innerHTML = `${fmtDuration(t)}${ch?.title ? `<em>${esc(ch.title)}</em>` : ''}`;
      const half = bub.offsetWidth / 2;
      bub.style.left = `${Math.max(half, Math.min(w - half, (t / (this.dur() || 1)) * w))}px`;
    };
    tl.addEventListener('pointermove', (e) => { const t = at(e); tell(t); if (this.dragging) this.paint(t); });
    tl.addEventListener('pointerdown', (e) => {
      if (e.button) return;
      this.dragging = true;
      tl.classList.add('drag');
      tl.setPointerCapture(e.pointerId);
      tell(at(e));
      this.paint(at(e));
    });
    const drop = (e) => {
      if (!this.dragging) return;
      this.dragging = false;
      tl.classList.remove('drag');
      if (e.type === 'pointerup') this.seek(at(e)); else this.update();
      this.poke();
    };
    tl.addEventListener('pointerup', drop);
    tl.addEventListener('pointercancel', drop);
  }

  paint(t) {
    const d = this.dur() || 1, p = `${Math.min(100, (t / d) * 100)}%`;
    $('.done', this.root).style.width = p;
    $('.knob', this.root).style.left = p;
    $('[data-now]', this.root).textContent = fmtDuration(t);
    $('[data-left]', this.root).textContent = this.dur() ? `−${fmtDuration(Math.max(0, d - t))}` : '';
  }

  update() {
    const v = this.video, r = this.root, t = this.now(), d = this.dur();
    if (!this.dragging) this.paint(t);
    let buf = 0;
    for (let i = 0; i < v.buffered.length; i++) if (v.buffered.start(i) <= t + 1) buf = Math.max(buf, v.buffered.end(i));
    $('.buf', r).style.width = `${d ? Math.min(100, (buf / d) * 100) : 0}%`;
    const tl = $('.tl', r);
    tl.setAttribute('aria-valuemax', Math.round(d));
    tl.setAttribute('aria-valuenow', Math.round(t));
    tl.setAttribute('aria-valuetext', fmtDuration(t));
    const b = this.b('toggle');
    if (b.dataset.paused !== String(v.paused)) { b.dataset.paused = v.paused; b.innerHTML = v.paused ? ic.play : ic.pause; b.dataset.tip = v.paused ? 'Play (Space)' : 'Pause (Space)'; b.setAttribute('aria-label', v.paused ? 'Play' : 'Pause'); }
    this.updateSkip(t);
  }

  // What the title has decides which buttons there are.
  buttons() {
    this.b('chapters').hidden = !this.chapters.length;
    this.b('audio').hidden = !(this.res.info?.audio?.length > 1);
    this.b('subs').hidden = !(this.res.subtitles?.length || this.res.onlineSubtitles);
  }

  // Menus open over the bar, and the controls stay up under them.
  open(b, items, opts = {}) { return menu(b, items, { align: 'right', width: 264, onClose: () => this.poke(), ...opts }); }

  chaptersMenu(b) {
    const cur = this.chapterAt(this.now());
    this.open(b, this.chapters.map((c, i) => ({ label: c.title || `Chapter ${i + 1}`, on: c === cur, trail: fmtDuration(c.start), run: () => this.seek(c.start) })), { title: 'Chapters' });
  }

  audioMenu(b) {
    const on = this.res.decision?.audioIndex ?? this.res.info.audio[0]?.typeIndex;
    this.open(b, this.res.info.audio.map((s) => ({ label: languageName(s.language) || s.title || `Track ${s.typeIndex + 1}`, detail: trackDetail(s), on: s.typeIndex === on, run: () => { if (s.typeIndex === on) return; this.audioIndex = s.typeIndex; this.reload(); } })), { title: 'Audio' });
  }

  versionMenu(b) {
    const vs = this.res?.versions || [], q = qualities.find(([k]) => k === this.quality) || qualities[0];
    const pick = (id) => { this.fileId = id; this.pinnedFile = !!id; this.audioIndex = undefined; this.subsPicked = undefined; this.reload(); };
    this.open(b, [
      { label: 'Quality', icon: 'gauge', trail: q[1], sub: () => qualities.map(([k, l]) => ({ label: l, on: k === this.quality, run: () => {
        this.quality = k;
        lsSet('wrentv.quality', k);
        if (!this.pinnedFile) this.fileId = undefined;
        this.reload();
      } })) },
      ...(vs.length ? ['-', { head: 'Version' }] : []), ...vs.map((v) => ({ label: v.label || 'Version', on: v.id === this.res.fileId, badge: this.fresh?.has(v.id) ? 'New' : '', run: () => { if (v.id !== this.res.fileId) pick(v.id); } })),
      ...(this.canLook() ? ['-', { label: this.looking ? 'Looking for new versions…' : 'Look for new versions', detail: 'If none of these is right, or won’t play', icon: 'refresh', disabled: this.looking, run: () => this.lookForVersions() }] : []),
    ], { width: 290 });
  }
  canLook() { return !!(state.server?.streaming && state.limits?.canStream); }

  async lookForVersions(say = (t, ms) => this.note(t, ms)) {
    if (this.looking) return;
    this.looking = true;
    const before = new Set((this.res?.versions || []).map((v) => v.id));
    say('Looking for new versions…', 0);
    try {
      await api(`/api/items/${this.itemId}/find-versions`, { method: 'POST' });
      let found = [], misses = 0;
      while (!this.closed && misses < 6) {
        await new Promise((ok) => setTimeout(ok, 2000));
        const d = await api(`/api/items/${this.itemId}/versions`).catch(() => null);
        if (!d) { misses++; continue; }
        misses = 0;
        found = (d.versions || []).filter((v) => !before.has(v.id));
        if (this.res) this.res.versions = d.versions || [];
        this.fresh = new Set(found.map((v) => v.id));
        if (!d.looking) break;
      }
      say(found.length ? `Found ${found.length} new version${found.length === 1 ? '' : 's'}.` : 'Nothing new was found. You have the best there is right now.', 8000);
    } catch (e) { say(e.status === 404 || e.status === 405 ? 'This server needs an update to look for new versions.' : e.message, 5000); }
    this.looking = false;
  }

  // note says something at the top of the picture for a while, 0 until the next.
  note(text, ms = 3000, busy = false) {
    clearTimeout(this.noteTimer);
    $('.p-note', this.root)?.remove();
    if (!text) return;
    this.root.append(el(`<div class="p-note" role="status">${busy ? '<span class="spinner tiny"></span>' : ''}${esc(text)}</div>`));
    if (ms) this.noteTimer = setTimeout(() => $('.p-note', this.root)?.remove(), ms);
  }

  // updateSkip shows "Skip recap" or "Skip intro" inside those, and at the
  // credits either the next-episode card or "Skip credits". An episode with
  // no credits marker gets the card over its last seconds instead.
  updateSkip(t) {
    const credits = this.markers.credits || this.closingStretch();
    const inCredits = credits && t >= credits.start && t < credits.end - 1 && !this.dismissed.has('credits');
    const btn = $('.skip', this.root);
    for (const [kind, label] of [['recap', 'Skip recap'], ['intro', 'Skip intro']]) {
      const m = this.markers[kind];
      if (m && t >= m.start && t < m.end - 1) {
        if (btn?.dataset.kind !== kind) {
          btn?.remove();
          const b = el(`<button type="button" class="btn primary skip" data-kind="${kind}" title="S">${label}</button>`);
          b.onclick = () => { this.seek(m.end); b.remove(); };
          this.root.append(b);
        }
        return;
      }
    }
    if (btn?.dataset.kind === 'recap' || btn?.dataset.kind === 'intro') btn.remove();
    if (!inCredits) {
      if (btn?.dataset.kind === 'credits') btn.remove();
      if (credits && t < credits.start) { // seeked back: offer again
        this.creditsShown = false;
        if (!this.ended_) $('.next-card', this.root)?.remove();
      }
      return;
    }
    if (this.creditsShown) return;
    this.creditsShown = true;
    if (this.item?.kind === 'episode') {
      this.nextEpisode().then((next) => {
        if (next) this.showUpNext(next, { atCredits: !credits.guessed });
        else if (!credits.guessed) this.showSkipCredits();
      });
    } else this.showSkipCredits();
  }

  // closingStretch stands in for unmarked credits on an episode: the last
  // stretch, when the next-episode card is offered.
  closingStretch() {
    const d = this.dur();
    if (this.item?.kind !== 'episode' || d < 300) return null;
    return { start: d - UPNEXT_LEAD, end: d + 1, guessed: true };
  }

  showSkipCredits() {
    if ($('.skip', this.root) || this.closed) return;
    const btn = el('<button type="button" class="btn primary skip" data-kind="credits" title="S">Skip credits</button>');
    btn.onclick = async () => {
      btn.remove();
      this.dismissed.add('credits');
      await this.finish(); // skipping the credits finishes the title
      this.close();
    };
    this.root.append(btn);
  }
  finish() {
    const d = this.dur();
    return api(`/api/items/${this.itemId}/progress`, { method: 'POST', body: { position: d, duration: d } }).catch(() => {});
  }

  // ---------- subtitles

  // pickTracks keeps the viewer's choice across reloads (a change of quality);
  // otherwise it's the track the server picked from their settings.
  pickTracks() {
    const subs = this.res.subtitles || [];
    const want = this.subsPicked !== undefined ? this.subsPicked : this.res.subtitleIndex ?? -1;
    this.subs = subs.find((s) => s.index === want && s.url) || null;
  }

  // startSubs has the server find or check what's to be on, once it's playing.
  startSubs() {
    if (this.subsPicked !== undefined || !this.res.onlineSubtitles) return;
    const own = (this.res.subtitles || []).find((s) => s.index === this.res.subtitleIndex);
    // A browser can't show subtitles that are pictures, so text ones are found.
    const lang = this.res.autoSubtitles || (own && !own.url && !own.forced ? own.language : '');
    if (lang) this.findSubs(lang, own?.url && !own.forced && own.index < ONLINE ? { track: own.index } : {});
  }

  noteAuto(text, { busy = true, ms = 0 } = {}) {
    if (text === this.autoNote) return;
    this.autoNote = text;
    if (text || $('.p-note', this.root)) this.note(text, ms, busy);
  }

  // findSubs has the server find subtitles that fit, and says what it's doing.
  // The video never waits for it.
  async findSubs(lang, { track, wrong = false } = {}) {
    const sid = this.sid, gen = (this.autoGen = (this.autoGen || 0) + 1);
    if (!sid) return;
    const stale = () => this.closed || gen !== this.autoGen || sid !== this.sid;
    const url = `/api/items/${this.itemId}/subtitles/auto`, name = languageName(lang);
    const say = (t, o) => this.noteAuto(t, o);
    this.autoLang = lang;
    this.finding = true;
    if (wrong) say('Finding a better match…');
    let tried = wrong, misses = 0, a = null;
    try { a = await api(url, { method: 'POST', body: { sessionId: sid, language: lang, track, wrong } }); } catch {
      // A server from before this: whatever shows stays.
      if (stale()) return;
      this.finding = false;
      return wrong ? say('Another match couldn’t be looked for.', { busy: false, ms: 4000 }) : say(null);
    }
    const show = (t) => {
      if (!t || (this.subs?.index === t.index && this.autoOn)) return;
      const list = (this.res.subtitles ||= []), i = list.findIndex((s) => s.index === t.index);
      if (i < 0) list.push(t); else list[i] = t;
      if (!t.url) return;
      this.autoOn = true;
      this.showSubs(t);
      this.buttons();
    };
    const drop = () => { if (this.subs && (this.autoOn || this.subs.index >= ONLINE)) this.showSubs(null); this.autoOn = false; };
    while (!stale()) {
      if (a.state === 'loading') say(`Loading ${name} subtitles…`);
      else if (a.state === 'searching') { if (!tried) say(track == null ? `Finding ${name} subtitles…` : 'Those didn’t load. Finding the best match online…'); }
      else if (a.state === 'retrying') { drop(); if (!wrong) say('Those don’t line up. Trying another…'); tried = true; }
      // They show while they're still being checked, which can take minutes, so that isn't mentioned.
      else if (a.state === 'checking' || a.state === 'on') { show(a.track); say(`${name} subtitles are on`, { busy: false, ms: 2200 }); }
      else if (a.state === 'none') { drop(); say(a.message || 'No subtitles were found.', { busy: false, ms: 5000 }); }
      else say(null);
      if (a.done) break;
      await new Promise((ok) => setTimeout(ok, 1000));
      if (stale()) return;
      const n = await api(`${url}?${new URLSearchParams({ sid, lang })}`).catch(() => null);
      misses = n ? 0 : misses + 1;
      if (misses > 10) { say(null); break; }
      a = n || a;
    }
    if (!stale()) this.finding = false;
  }

  // The viewer turned a track on, or subtitles off.
  chooseSubs(t) {
    this.autoGen = (this.autoGen || 0) + 1;
    this.finding = this.autoOn = false;
    this.autoLang = null;
    this.noteAuto(null);
    this.subsPicked = t ? t.index : -1;
    this.showSubs(t);
    if (t && t.index < ONLINE && t.language && !t.forced && this.res.onlineSubtitles) this.findSubs(t.language, { track: t.index });
  }

  wrongSubs() {
    const lang = this.autoLang || this.subs?.language || state.prefs?.subtitleLanguage || 'en';
    this.showSubs(null);
    this.autoOn = false;
    this.subsPicked = undefined;
    this.findSubs(lang, { wrong: true });
  }

  subsMenu(b) {
    const mine = state.prefs?.subtitleLanguage || navigator.language.split('-')[0] || 'en';
    const all = this.res.subtitles || [], isOn = (s) => this.subs?.index === s.index, online = (s) => s.index >= ONLINE;
    const own = all.filter((s) => !online(s) && !s.forced && s.url);
    // The file's own switch to one from online by themselves when they don't
    // work, so those are only listed for a language the file lacks, or while on.
    const listed = all.filter((s) => !online(s) || isOn(s) || !own.some((o) => sameLang(o.language, s.language)));
    const row = (s) => ({ label: `${languageName(s.language) || s.title || 'Subtitles'}${s.forced ? ' (forced)' : ''}`,
      detail: online(s) ? ['Found online', s.title].filter(Boolean).join(' · ') : s.url ? ['In this file', s.title].filter(Boolean).join(' · ') : 'In this file, as pictures, which browsers can’t show',
      on: isOn(s), disabled: !s.url, run: () => this.chooseSubs(s) });
    const first = listed.filter((s) => sameLang(s.language, mine)), rest = listed.filter((s) => !sameLang(s.language, mine));
    const usable = first.some((s) => s.url && !s.forced);
    this.open(b, [
      { head: `Subtitles · Default: ${languageName(mine)}` }, ...first.map(row),
      !usable && this.res.onlineSubtitles && { label: languageName(mine), detail: this.finding ? 'Finding the best match…' : 'Finds the best match online', on: false, run: () => { this.subsPicked = undefined; this.findSubs(mine); } },
      ...rest.filter(isOn).map(row), { label: 'Off', on: !this.subs, run: () => this.chooseSubs(null) }, '-',
      this.subs && this.res.onlineSubtitles && { label: 'Wrong subtitles? Try another', icon: 'switch', run: () => this.wrongSubs() },
      this.subs && { label: 'Subtitle timing', icon: 'clock', trail: this.caption.shift ? 'Moved' : ' ', sub: () => [{ html: '', bind: (n) => shiftRows(n, () => this.caption.shift, (s) => { this.caption.shift = s; this.caption.draw(true); }) }] },
      { label: 'Subtitle style', icon: 'subs', trail: ' ', sub: () => [{ html: '<div class="style-in"></div>', bind: (n) => this.styleMenu(n) }] },
      rest.length && { label: 'More languages', icon: 'tag', trail: String(rest.length), sub: () => rest.map(row) },
    ].filter(Boolean), { width: 290 });
  }

  styleMenu(n) {
    const draw = () => {
      n.innerHTML = `<div class="style-in">${styleRows(true)}${isUsual() ? '' : '<div class="ln"><span></span><button type="button" class="btn small" data-reset>Reset</button></div>'}</div>`;
      bindStyle(n);
      const reset = $('[data-reset]', n);
      if (reset) reset.onclick = (e) => { e.stopPropagation(); resetStyle(); draw(); };
    };
    draw();
    // A line to look at while there's nothing being said.
    this.caption.sample = 'This is how subtitles will look';
    this.caption.draw(true);
    const t = setInterval(() => { if (n.isConnected) return; clearInterval(t); this.caption.sample = ''; this.caption.draw(true); }, 200);
  }

  // showSubs puts a track's lines over the picture.
  showSubs(sub) {
    if (this.subs?.index !== sub?.index || this.subsFile !== this.fileId) this.caption.shift = 0;
    this.subsFile = this.fileId;
    this.subs = sub?.url ? sub : null;
    const gen = (this.subsGen = (this.subsGen || 0) + 1);
    clearTimeout(this.subsTimer);
    this.cues = new Map();
    this.caption.set([]);
    this.b('subs').classList.toggle('on', !!this.subs);
    if (!this.subs) return;
    const v = this.video, online = sub.index >= ONLINE;
    const load = async () => {
      let complete = true;
      try {
        const r = await fetch(abs(sub.url) + (sub.url.includes('?') ? '&' : '?') + 'partial=1&at=' + Math.floor(this.asked ?? (v.currentTime || this.place || 0)), { cache: 'no-store' });
        if (!r.ok) throw new Error(r.status);
        complete = r.headers.get('X-Subtitle-Complete') !== 'false';
        const cues = parseVTT(await r.text(), complete || online);
        if (gen !== this.subsGen) return;
        // One from a subtitle site comes whole each time, its timing closer to
        // the file's as the server reads further: it replaces what's shown.
        // Better timing where the viewer is takes the place of their own.
        if (online) { this.cues.clear(); if (!this.caption.agrees(cues.slice().sort((a, b) => a.start - b.start))) this.caption.shift = 0; }
        for (const c of cues) this.cues.set(c.start.toFixed(1) + c.text, c);
        this.caption.set([...this.cues.values()]);
      } catch { complete = false; }
      // Large files on network storage take minutes to convert: show what's
      // ready and keep fetching the rest.
      this.subsPartial = !complete;
      if (!complete && gen === this.subsGen) this.subsTimer = setTimeout(load, 5000);
    };
    this.loadSubs = load;
    load();
  }
  // After a jump, the lines there are asked for without waiting their turn.
  nearSubs() { if (this.subsPartial) { clearTimeout(this.subsTimer); this.subsTimer = setTimeout(this.loadSubs, 300); } }

  // gone: the server no longer has this session. Its owner stopped it (the
  // progress answer says why), or it restarted or has another version ready.
  async gone(why) {
    const reported = await this.report(true);
    if (reported === 'stopped') return;
    if (reported === 'away') return this.waitOut(() => this.reload());
    if (!this.recover()) this.fail('Playback failed: ' + why);
  }

  // broke handles an error on a stream the browser plays by itself (the file, or
  // Safari's own HLS). A server that stopped answering is waited for; anything
  // else is the stream's fault.
  async broke(err) {
    const { sid, res, video: v } = this;
    if (!sid || this.breaking === sid) return;
    this.breaking = sid;
    try {
      // The video may say 0 while it's being reloaded: keep the place it had.
      const at = v.currentTime || this.place || 0;
      this.place = at;
      const reported = await this.report(true);
      if (reported === 'stopped') return;
      const state = reported === 'away' ? 'away' : await this.streamState(abs(res.url));
      if (this.closed || this.sid !== sid) return;
      const why = err.message || 'the stream broke';
      if (state === 'away') await this.waitOut(() => this.attach(abs(res.url), at));
      // A network error partway through is the stream breaking, not the browser.
      else if (at > 0 && (state === 'gone' || err.code === MediaError.MEDIA_ERR_NETWORK)) {
        if (!this.recover()) this.fail('Playback failed: ' + why);
      } else {
        this.fail(`This browser can't play this stream (${err.message || 'error ' + err.code}). Try a lower quality.`);
      }
    } finally { if (this.breaking === sid) this.breaking = null; }
  }

  // streamState asks for a session's stream without reading it: 'there', 'gone',
  // or 'away' when the server doesn't answer or is stopping. The server brings
  // back a session saved before a restart here, which can take a while.
  async streamState(url) {
    try {
      const res = await fetch(url, { headers: { Range: 'bytes=0-0' }, cache: 'no-store', signal: AbortSignal.timeout(70000) });
      res.body?.cancel().catch(() => {});
      if (res.status === 404 || res.status === 410) return 'gone';
      return res.status === 503 ? 'away' : 'there';
    } catch { return 'away'; }
  }

  // waitOut waits for the server, then carries on in the same session with
  // resume(). Only a session the server no longer has is asked for again, and
  // neither blames the version.
  async waitOut(resume) {
    const { sid, res } = this;
    if (!sid || this.waitingOut === sid) return;
    this.waitingOut = sid;
    const stale = () => this.closed || this.sid !== sid;
    try {
      const back = await this.serverBack(abs(res.url));
      if (stale()) return;
      if (!back) return this.fail("Can't reach the server.");
      const state = await this.streamState(abs(res.url));
      if (stale()) return;
      if (state !== 'gone') return resume();
      // It may be gone because the server owner stopped it.
      if (await this.report(true) === 'stopped' || stale()) return;
      await this.reload();
    } finally { if (this.waitingOut === sid) this.waitingOut = null; }
  }

  // recover starts a stream that broke partway again from the same spot:
  // the server resolves a fresh link, or plays another version. The server
  // decides how often a title may switch; this only stops a loop.
  recover() {
    const now = Date.now();
    this.recovered = (this.recovered || []).filter((t) => now - t < 600000);
    if (!this.res?.fileId || this.recovered.length >= 6 || now - (this.recovered.at(-1) || 0) < 5000) return false;
    this.recovered.push(now);
    this.failed = this.res.fileId;
    if (!this.pinnedFile) this.fileId = undefined;
    this.reload();
    return true;
  }

  // serverBack waits for a server that stopped answering, such as while it
  // restarts. What's already loaded keeps playing meanwhile. With a stream's
  // url it also waits until that is answered for.
  serverBack(url) {
    return (this.waitingBack ||= (async () => {
      try {
        for (const until = Date.now() + 300000; Date.now() < until && !this.closed;) {
          if (this.video.readyState < 3 || this.video.error) this.setWait('Waiting for the server…');
          await new Promise((ok) => setTimeout(ok, 2000));
          const res = await fetch(abs('/api/server'), { signal: AbortSignal.timeout(8000) }).catch(() => null);
          if (res?.ok && (!url || await this.streamState(url) !== 'away')) return !this.closed;
        }
        return false;
      } finally { this.waitingBack = null; }
    })());
  }

  async reload() {
    // Until the picture is back the video says 0: keep the place it had.
    const at = this.now() || this.place || 0;
    this.place = at;
    this.asked = null;
    await this.stopSession();
    await this.play(at);
  }

  setWait(msg) {
    const w = $('.p-wait', this.root);
    $('.p-err', this.root)?.remove();
    w.hidden = !msg;
    if (msg) $('.msg', w).textContent = msg;
  }

  // fail says why it can't be played, and what might help.
  fail(why) {
    this.setWait(null);
    const r = this.root;
    r.classList.remove('idle', 'buffering');
    const box = el(`<div class="p-err">${ic.warn.replace('<svg', '<svg class="big"')}<h2>Can’t play this right now</h2><p>${esc(why)}</p><div class="actions"><button type="button" class="btn primary" data-x="again">${ic.refresh}Try again</button>
      ${(this.res?.versions?.length || 0) > 1 ? '<button type="button" class="btn" data-x="other">Try another version</button>' : ''}${this.canLook() ? '<button type="button" class="btn" data-x="look">Look for new versions</button>' : ''}</div><p class="small" role="status">&nbsp;</p></div>`);
    box.onclick = (e) => {
      const b = e.target.closest('[data-x]');
      if (!b) return;
      if (b.dataset.x === 'look') { b.disabled = true; this.lookForVersions((t) => { $('[role=status]', box).textContent = t; }).then(() => { b.disabled = false; }); return; }
      if (b.dataset.x === 'other') {
        const vs = this.res.versions, i = vs.findIndex((v) => v.id === this.res.fileId);
        this.fileId = vs[(i + 1) % vs.length].id;
        this.pinnedFile = true;
      } else if (this.res?.fileId) this.failed = this.res.fileId;
      this.reload();
    };
    $('.p-wait', r).after(box);
  }

  mediaError() {
    const err = this.video.error;
    if (!err || this.hls) return;
    this.broke(err);
  }

  report(force) {
    const v = this.video;
    if (!this.sid || !v.currentTime) return Promise.resolve('');
    const now = Date.now();
    if (!force && now - this.lastReport < 10000) return Promise.resolve('');
    this.lastReport = now;
    return api(`/api/items/${this.itemId}/progress`, { method: 'POST', body: { position: v.currentTime, duration: this.dur(), state: v.paused ? 'paused' : 'playing',
      sessionId: this.sid, firstFrameMs: this.firstFrameMs || undefined, stalls: this.stalls || undefined, stallMs: Math.round(this.stallMs) || undefined } })
      // 'stopped' by the server owner, 'away' when nothing answered, else ''.
      .then(() => '', (e) => {
        if (!(e instanceof ApiError && e.status === 410)) return unreachable(e) || e.status === 503 ? 'away' : '';
        this.stoppedByServer(e.message);
        return 'stopped';
      });
  }

  // stoppedByServer ends playback the server owner stopped, saying why.
  stoppedByServer(msg) {
    this.sid = null;
    this.hls?.destroy();
    this.hls = null;
    this.video.pause();
    this.video.removeAttribute('src');
    this.video.load();
    this.fail(msg || 'The server owner stopped this stream.');
  }

  // ---------- up next

  // nextEpisode is the episode after this one: the next in the season, else
  // the first of the next season.
  async nextEpisode() {
    if (this._next !== undefined) return this._next;
    const it = this.item;
    let next = null;
    try {
      const eps = await api(`/api/items/${it.parentId}/children`);
      next = eps.find((e) => e.episodeNumber > it.episodeNumber) || null;
      if (!next) {
        const seasons = await api(`/api/items/${it.showId}/children`);
        const s = seasons.filter((x) => x.seasonNumber > it.seasonNumber && x.seasonNumber > 0).sort((a, b) => a.seasonNumber - b.seasonNumber)[0];
        if (s) next = (await api(`/api/items/${s.id}/children`))[0] || null;
      }
    } catch {}
    this._next = next;
    return next;
  }

  async ended() {
    this.report(true);
    this.ended_ = true;
    if (this.item?.kind !== 'episode') return;
    // A credits card still up gives way to the end's countdown.
    $('.next-card', this.root)?.remove();
    const next = await this.nextEpisode();
    if (next && !this.closed) this.showUpNext(next, { atCredits: false });
  }

  // showUpNext offers the next episode. At the credits it waits for the
  // viewer (credit markers can land early); once the video is over it starts
  // the next one after a short countdown.
  showUpNext(next, { atCredits }) {
    if (this.closed || $('.next-card', this.root)) return;
    $('.skip', this.root)?.remove();
    const counting = !atCredits && this.ended_;
    const card = el(`<div class="next-card"><div class="still">${next.stillPath ? `<img src="${img(next.stillPath, 'w500')}" alt="">` : ''}</div>
      <div class="tx"><div class="up">Up next</div><b>${esc(next.title)}</b><small>S${next.seasonNumber} · E${next.episodeNumber}${next.runtimeMin ? ` · ${next.runtimeMin} min` : ''}</small>
      <div class="actions"><button type="button" class="btn primary small" data-go>${ic.play}<span>${counting ? 'Play in 10' : 'Play'}</span></button>
      <button type="button" class="btn small" data-x>${atCredits ? 'Watch credits' : 'Not now'}</button></div></div></div>`);
    this.root.append(card);
    let timer = 0;
    const go = () => {
      clearInterval(timer);
      this.finish(); // moving on counts as finishing this episode
      openPlayer(next.id, { ...this.opts, start: undefined, resume: true, fileId: undefined });
    };
    if (counting) {
      let n = 10;
      timer = setInterval(() => {
        // Closed, dismissed, or seeked back into the episode: stop.
        if (this.closed || !card.isConnected || !this.video.ended) {
          clearInterval(timer);
          if (!this.closed && card.isConnected) card.remove();
          this.ended_ = this.creditsShown = false;
          return;
        }
        if (--n <= 0) return go();
        $('[data-go] span', card).textContent = `Play in ${n}`;
      }, 1000);
    }
    $('[data-go]', card).onclick = go;
    $('[data-x]', card).onclick = () => { clearInterval(timer); card.remove(); this.dismissed.add('credits'); };
  }

  // ---------- stats

  // toggleStats shows what's playing and how, refreshed every second.
  toggleStats() {
    const open = $('.p-stats', this.root);
    clearInterval(this.statsTimer);
    this.b('stats').classList.toggle('on', !open);
    if (open) return open.remove();
    const box = el(`<div class="p-stats"><h3>Stats<button type="button" class="rb sm" aria-label="Close">${ic.close}</button></h3><dl></dl></div>`);
    $('button', box).onclick = () => this.toggleStats();
    this.root.append(box);
    const draw = () => { if (box.isConnected) $('dl', box).innerHTML = this.statsRows().map(([k, v]) => `<dt>${esc(k)}</dt><dd>${esc(v)}</dd>`).join(''); };
    draw();
    this.statsTimer = setInterval(draw, 1000);
  }

  statsRows() {
    const r = this.res;
    if (!r) return [['Status', 'Starting']];
    const d = r.decision || {};
    const info = r.info || {};
    const v = info.video?.[0];
    const a = (info.audio || []).find((x) => x.typeIndex === d.audioIndex) || info.audio?.[0];
    const vid = this.video;
    const mbps = (b) => (b ? `${(b / 1e6).toFixed(1)} Mbps` : '');
    let ahead = 0;
    for (let i = 0; i < vid.buffered.length; i++) {
      if (vid.buffered.start(i) <= vid.currentTime + 0.5) ahead = Math.max(ahead, vid.buffered.end(i) - vid.currentTime);
    }
    const q = vid.getVideoPlaybackQuality?.();
    const version = (r.versions || []).find((x) => x.id === r.fileId)?.label;
    const rows = [
      ['Playback', `${(d.method || '').toUpperCase()}${d.engine ? ' · ' + d.engine : ''}`],
      ['Version', version || ''],
      ['Container', info.container || ''],
      ['Video', v ? `${v.codec || '?'} ${v.width}×${v.height}${v.hdr ? ' ' + v.hdr : ''} → ${d.videoCopy ? 'original' : 'transcoded'}` : ''],
      ['Audio', a ? `${a.codec || '?'}${a.channels ? ' ' + a.channels + 'ch' : ''}${a.language ? ' · ' + a.language : ''} → ${d.audioCopy ? 'original' : (d.audioCodec || '').toUpperCase()}` : ''],
      ['Source bitrate', mbps(info.bitrate)],
      ['Showing', vid.videoWidth ? `${vid.videoWidth}×${vid.videoHeight}` : ''],
      ['Buffer ahead', `${ahead.toFixed(1)} s`],
      ['Dropped frames', q ? `${q.droppedVideoFrames} of ${q.totalVideoFrames}` : ''],
      ['Connection', mbps(this.hls ? this.hls.bandwidthEstimate : this.fileSpeed?.speed)],
      ['Subtitles', this.subs ? trackLabel(this.subs) : 'Off'],
      ['Skip markers', r.markers?.source || 'none'],
      ['Why', (d.reasons || []).join('; ')],
    ];
    return rows.filter(([, val]) => val);
  }

  // ---------- episodes

  // toggleEpisodes opens the season's episodes in a row under the controls,
  // with the show's other seasons above it, or closes it.
  async toggleEpisodes() {
    const it = this.item;
    if ($('.p-shelf', this.root)) return this.closeEpisodes();
    if (it?.kind !== 'episode') return;
    const { seasonStrip } = await import('./title.js');
    let seasons = this.seasons;
    try { seasons ||= this.seasons = (await api(`/api/items/${it.showId}/children`)).filter((s) => s.kind === 'season'); } catch { seasons = []; }
    if (this.closed || $('.p-shelf', this.root)) return;
    const strip = seasonStrip(seasons.length ? seasons : [{ id: it.parentId, seasonNumber: it.seasonNumber, title: '' }], { first: it.parentId, current: this.itemId, tag: 'Playing' });
    const box = el('<div class="p-shelf"></div>');
    box.append(strip);
    // Here a whole card plays, and nothing opens a page.
    box.addEventListener('click', (e) => {
      const c = e.target.closest('.card[data-id]');
      if (!c) return;
      e.preventDefault();
      e.stopImmediatePropagation();
      if (c.dataset.id === this.itemId) return this.closeEpisodes();
      openPlayer(c.dataset.id, { ...this.opts, start: undefined, resume: true, fileId: undefined });
    }, true);
    $('.p-bot', this.root).append(box);
    this.root.classList.add('shelf-up');
    this.b('episodes').classList.add('on');
    this.caption.draw(true);
  }

  closeEpisodes() {
    $('.p-shelf', this.root)?.remove();
    this.root.classList.remove('shelf-up');
    this.b('episodes').classList.remove('on');
    this.caption.draw(true);
    this.poke();
  }

  // The whole of #player-root goes full screen, so the next episode can take
  // this one's place in it.
  toggleFullscreen() {
    if (document.fullscreenElement) document.exitFullscreen();
    else if ($('#player-root').requestFullscreen) $('#player-root').requestFullscreen().catch(() => {});
    else this.video.webkitEnterFullscreen?.();
  }

  async stopSession() {
    clearTimeout(this.subsTimer);
    clearTimeout(this.versionTimer);
    this.subsGen = (this.subsGen || 0) + 1;
    this.autoGen = (this.autoGen || 0) + 1;
    this.finding = this.autoOn = false;
    this.hls?.destroy();
    this.hls = null;
    this.video.removeAttribute('src');
    this.video.load();
    if (this.sid) {
      const sid = this.sid;
      this.sid = null;
      await api(`/api/sessions/${sid}`, { method: 'DELETE' }).catch(() => {});
    }
  }

  // stay keeps full screen for whatever takes over.
  async close(notify = true, stay = false) {
    if (this.closed) return;
    const told = this.report(true);
    this.closed = true;
    clearInterval(this.statsTimer);
    clearTimeout(this.clicked);
    closeMenu();
    document.removeEventListener('keydown', this.onKey, true);
    document.removeEventListener('fullscreenchange', this.onFull);
    if (!stay && document.fullscreenElement) document.exitFullscreen().catch(() => {});
    this.pip?.stop();
    this.caption?.stop();
    this.root.remove();
    if (current === this) { current = null; document.body.classList.remove('locked'); }
    // The server hears where it stopped before the page asks.
    await told.catch(() => {});
    await this.stopSession();
    if (notify) this.opts.onClose?.();
  }
}

function trackDetail(s) {
  let c = (s.codec || '').toUpperCase();
  if (s.codec === 'eac3') c = s.profile?.includes('Atmos') ? 'Dolby Atmos' : 'Dolby Digital+';
  else if (s.codec === 'truehd') c = s.profile?.includes('Atmos') ? 'TrueHD Atmos' : 'TrueHD';
  else if (s.codec === 'ac3') c = 'Dolby Digital';
  else if (s.codec === 'dts') c = s.profile || 'DTS';
  const ch = s.channels ? (s.channels === 8 ? '7.1' : s.channels === 6 ? '5.1' : s.channels === 2 ? 'Stereo' : s.channels === 1 ? 'Mono' : `${s.channels} channels`) : '';
  return [s.title, [c, ch].filter(Boolean).join(' ')].filter(Boolean).join(' · ');
}
const trackLabel = (s) => [languageName(s.language) || s.title || 'Subtitles', s.index >= ONLINE ? 'found online' : '', s.forced ? 'forced' : ''].filter(Boolean).join(' · ');

window.addEventListener('beforeunload', () => current?.report(true));
// A closed tab can't wait for close(), so the server is told as it goes.
window.addEventListener('pagehide', () => {
  if (current?.sid) api(`/api/sessions/${current.sid}`, { method: 'DELETE', keepalive: true }).catch(() => {});
});
// Said while paused too, or the server takes a quiet player to be gone.
setInterval(() => { if (current?.video?.paused && !current.video.ended) current.report(false); }, 10000);
