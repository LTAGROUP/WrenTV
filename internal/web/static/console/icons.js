// Line icons, 24px grid, 1.75 stroke, drawn to sit together.
import { html } from './lib.js';

const P = {
  overview: 'M4 4h7v9H4zM13 4h7v5h-7zM13 11h7v9h-7zM4 15h7v5H4z',
  activity: 'M3 12h4l3 7 4-14 3 7h4',
  viewers: 'M9 11.5a3.5 3.5 0 100-7 3.5 3.5 0 000 7zM2.5 20a6.5 6.5 0 0113 0M16 4.8a3.5 3.5 0 010 6.4M18 14.2a6.4 6.4 0 013.5 5.8',
  libraries: 'M4 5v14M8 5v14M12 5l1 14M16 5l4 13.6',
  collections: 'M8 8h12v12H8zM4 16V5a1 1 0 011-1h11',
  home: 'M4 11l8-7 8 7v8a1 1 0 01-1 1h-4v-6H9v6H5a1 1 0 01-1-1z',
  live: 'M3 8h18v12H3zM8 3l4 5 4-5',
  calendar: 'M4 6h16v14H4zM4 10.5h16M8 3.5v4M16 3.5v4',
  sources: 'M12 3l8 4.2-8 4.2-8-4.2zM4 12l8 4.2 8-4.2M4 16.6l8 4.2 8-4.2',
  releases: 'M4 12V5a1 1 0 011-1h7l8 8-8 8zM8.2 8.2h.01',
  playback: 'M12 21a9 9 0 100-18 9 9 0 000 18zM10 8.5v7l5.5-3.5z',
  cache: 'M12 4c4.4 0 8 1.3 8 3s-3.6 3-8 3-8-1.3-8-3 3.6-3 8-3zM4 7v5c0 1.7 3.6 3 8 3s8-1.3 8-3V7M4 12v5c0 1.7 3.6 3 8 3s8-1.3 8-3v-5',
  integrations: 'M9 3v5M15 3v5M6 8h12v3a6 6 0 01-12 0zM12 17v4',
  notifications: 'M6 16V11a6 6 0 0112 0v5l1.5 2h-15zM10 21h4',
  problems: 'M12 4l9 16H3zM12 10v4M12 17h.01',
  maintenance: 'M14.5 6.5a4 4 0 00-5.3 5L4 16.7 7.3 20l5.2-5.2a4 4 0 005-5.3L15 12l-3-3z',
  settings: 'M4 7h9M17 7h3M4 17h3M11 17h9M15 4.8v4.4M9 14.8v4.4',
  search: 'M11 18a7 7 0 100-14 7 7 0 000 14zM20 20l-4-4', plus: 'M12 5v14M5 12h14', close: 'M6 6l12 12M18 6L6 18', check: 'M5 12.5l4.5 4.5L19 7.5',
  left: 'M15 5l-7 7 7 7', right: 'M9 5l7 7-7 7', down: 'M6 9l6 6 6-6', up: 'M6 15l6-6 6 6', more: 'M6 12h.01M12 12h.01M18 12h.01', menu: 'M4 7h16M4 12h16M4 17h16',
  play: 'M8 5v14l11-7z', pause: 'M8 5v14M16 5v14', stop: 'M6 6h12v12H6z', refresh: 'M20 11a8 8 0 00-14-4.5L4 9M4 4v5h5M4 13a8 8 0 0014 4.5L20 15M20 20v-5h-5',
  external: 'M14 4h6v6M20 4l-9 9M18 14v5a1 1 0 01-1 1H5a1 1 0 01-1-1V7a1 1 0 011-1h5', trash: 'M5 7h14M10 4h4M7 7l1 13h8l1-13', edit: 'M4 20l1-4L16 5l3 3L8 19z',
  download: 'M12 4v11M7 11l5 5 5-5M5 20h14', upload: 'M12 16V5M7 9l5-5 5 5M5 20h14', folder: 'M3 7a1 1 0 011-1h5l2 2h8a1 1 0 011 1v9a1 1 0 01-1 1H4a1 1 0 01-1-1z',
  bolt: 'M13 3L5 14h6l-1 7 8-11h-6z', pin: 'M9 4h6l-1 6 3 3H7l3-3zM12 13v7', ban: 'M12 21a9 9 0 100-18 9 9 0 000 18zM5.7 5.7l12.6 12.6', eye: 'M2.5 12S6 5.5 12 5.5 21.5 12 21.5 12 18 18.5 12 18.5 2.5 12 2.5 12zM12 15a3 3 0 100-6 3 3 0 000 6z',
  lock: 'M6 11h12v9H6zM8.5 11V8a3.5 3.5 0 017 0v3', key: 'M8 16a4 4 0 100-8 4 4 0 000 8zM12 12h9v3M17 12v3', device: 'M7 3h10v18H7zM11 18h2', tv: 'M3 5h18v12H3zM8 21h8', clock: 'M12 21a9 9 0 100-18 9 9 0 000 18zM12 7v5l3 2',
  globe: 'M12 21a9 9 0 100-18 9 9 0 000 18zM3 12h18M12 3c5 5.5 5 12.500 0 18M12 3c-5 5.500-5 12.500 0 18', mail: 'M3 6h18v12H3zM3 7l9 6 9-6', drag: 'M9 6h.01M15 6h.01M9 12h.01M15 12h.01M9 18h.01M15 18h.01', signout: 'M10 4H5v16h5M15 8l4 4-4 4M19 12H9',
  movie: 'M4 5h16v14H4zM8 5v14M16 5v14M4 10h4M4 14h4M16 10h4M16 14h4', usenet: 'M12 4l8 4-8 4-8-4zM4 12l8 4 8-4M4 16l8 4 8-4', backup: 'M4 5h16v4H4zM5 9v11h14V9M10 13h4', info: 'M12 21a9 9 0 100-18 9 9 0 000 18zM12 11v5M12 8h.01', chart: 'M5 20V11M12 20V5M19 20v-6', command: 'M9 9h6v6H9zM9 9H6.500A2.500 2.500 0 119 6.500zM15 9V6.500A2.500 2.500 0 1117.500 9zM15 15h2.500a2.500 2.500 0 11-2.500 2.500zM9 15v2.500A2.500 2.500 0 116.500 15z',
  addon: 'M9 4h6v4h4v6h-4v6H9v-6H5V8h4z',
};
export const Icon = ({ name, size = 18, class: c = '' }) => html`<svg class=${'icon ' + c} width=${size} height=${size} viewBox="0 0 24 24" fill="none"
  stroke="currentColor" stroke-width=${name === 'more' || name === 'drag' ? 3 : 1.75} stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d=${P[name] || P.info} /></svg>`;

// Services' own marks where bundled, else a lettered tile.
const LOGOS = { realdebrid: 'real-debrid.svg', torbox: 'torbox.webp', discord: 'discord.svg', ntfy: 'ntfy.svg', telegram: 'telegram.svg', sonarr: 'sonarr.svg',
  radarr: 'radarr.svg', overseerr: 'overseerr.svg', jellyseerr: 'jellyseerr.svg', seerr: 'seerr.svg', prowlarr: 'prowlarr.svg', simkl: 'simkl.svg', trakt: 'trakt.svg', stremio: 'stremio.svg', tmdb: 'tmdb.svg' };
const GLYPHS = { usenet: 'usenet', indexer: 'search', addon: 'addon', livetv: 'live', m3u: 'live', xtream: 'tv', webhook: 'globe', email: 'mail', folder: 'folder', manual: 'edit', smart: 'bolt' };
export function Logo({ id, name, size = 40 }) {
  const k = String(id || '').toLowerCase().replace(/[^a-z0-9]/g, '');
  const st = { width: size + 'px', height: size + 'px' };
  if (LOGOS[k]) return html`<span class=${k === 'simkl' ? 'logo ink' : 'logo'} style=${st}><img src=${'/console/icons/' + LOGOS[k]} alt="" /></span>`;
  if (GLYPHS[k]) return html`<span class="logo glyph" style=${st}><${Icon} name=${GLYPHS[k]} size=${Math.round(size * 0.5)} /></span>`;
  return html`<span class="logo glyph" style=${st}><b style=${{ fontSize: size * 0.42 + 'px' }}>${(name || id || '?').slice(0, 1).toUpperCase()}</b></span>`;
}
