// The console's map: the sidebar, the search and the router all read it.
const page = (path, label, icon, load, extra = {}) => ({ path, label, icon, load, ...extra });
const P = (name) => () => import(`./pages/${name}.js`);

// tabs are [slug, label, words people might search for]; the first has no slug.
export const NAV = [
  { items: [
    page('/', 'Overview', 'overview', P('overview')),
    page('/activity', 'Activity', 'activity', P('activity'), { tabs: [['', 'Now playing', 'streams sessions stop'], ['history', 'History', 'plays failed'], ['viewing', 'Viewing', 'top titles hours'], ['delivery', 'Delivery', 'direct transcode bandwidth'], ['experience', 'Experience', 'start time stalls buffering']] }),
    page('/viewers', 'Viewers', 'viewers', P('viewers'), { tabs: [['', 'People', 'users invite sharing'], ['devices', 'Devices', 'tv phone sign out'], ['defaults', 'Limits', 'max streams downloads']] }),
  ] },
  { title: 'Content', items: [
    page('/libraries', 'Libraries', 'libraries', P('libraries'), { tabs: [['', 'Libraries', 'folders scan'], ['downloads', 'Downloads', 'queue saved']] }),
    page('/collections', 'Collections', 'collections', P('collections')),
    page('/home-screens', 'Home screens', 'home', P('home-screens'), { words: 'rows layout hubs' }),
    page('/live-tv', 'Live TV', 'live', P('live-tv'), { words: 'iptv channels m3u xtream' }),
    page('/calendar', 'Calendar', 'calendar', P('calendar'), { words: 'upcoming releases episodes', tabs: [['', 'Month'], ['week', 'Week'], ['agenda', 'Agenda']], hideTabs: true }),
  ] },
  { title: 'Streaming', items: [
    page('/sources', 'Sources', 'sources', P('sources'), { tabs: [['', 'Overview', 'debrid torbox real-debrid alldebrid play first prefer usenet backup order'], ['usenet', 'Usenet', 'news servers'], ['indexers', 'Indexers', 'newznab addons stremio'], ['statistics', 'Statistics', 'usage data success']] }),
    page('/releases', 'Releases', 'releases', P('releases'), { tabs: [['', 'Quality', '4k 1080p size words'], ['profiles', 'Profiles', 'who gets what'], ['blocked', 'Blocked', 'bad releases'], ['pinned', 'Pinned'], ['history', 'Why this release', 'lookup simulate']] }),
    page('/playback', 'Playback', 'playback', P('playback'), { tabs: [['', 'Transcoding', 'hardware gpu ffmpeg encoder'], ['languages', 'Audio and subtitles', 'opensubtitles subdl'], ['markers', 'Skip buttons', 'intro credits']] }),
    page('/cache', 'Cache', 'cache', P('cache'), { words: 'storage disk space clear memory' }),
  ] },
  { title: 'Server', items: [
    page('/integrations', 'Integrations', 'integrations', P('integrations'), { tabs: [['', 'Services', 'sonarr radarr seerr trakt simkl mdblist bingecat'], ['keys', 'API keys', 'token'], ['webhooks', 'Webhooks']] }),
    page('/notifications', 'Notifications', 'notifications', P('notifications'), { tabs: [['', 'Channels', 'discord email ntfy telegram'], ['log', 'Sent']] }),
    page('/problems', 'Problems', 'problems', P('problems'), { tabs: [['', 'Problems'], ['logs', 'Logs'], ['audit', 'Changes', 'audit who']] }),
    page('/maintenance', 'Maintenance', 'maintenance', P('maintenance'), { tabs: [['', 'Tasks', 'schedule'], ['backups', 'Backups', 'restore download']] }),
    page('/settings', 'Settings', 'settings', P('settings'), { tabs: [['', 'General', 'name tmdb omdb'], ['remote', 'Remote access', 'https port address'], ['about', 'About', 'version restart']] }),
  ] },
];
export const PAGES = NAV.flatMap((g) => g.items);
// Full addresses for a page's tab bar.
export const tabsOf = (path, counts = {}) => PAGES.find((p) => p.path === path).tabs.map(([slug, label]) => ({ path: slug ? `${path}/${slug}` : path, label, count: counts[slug] }));
// The page an address is on, the rest of the address, and its tab.
export function match(path) {
  const p = PAGES.filter((x) => x.path === '/' ? path === '/' : path === x.path || path.startsWith(x.path + '/')).sort((a, b) => b.path.length - a.path.length)[0];
  if (!p) return null;
  const rest = path.slice(p.path === '/' ? 1 : p.path.length + 1).split('/').filter(Boolean).map(decodeURIComponent);
  return { page: p, rest, tab: p.tabs?.some(([s]) => s === rest[0]) ? rest[0] : '' };
}
