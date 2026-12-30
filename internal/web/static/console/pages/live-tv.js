// Live TV: where the channels come from, which ones viewers see and in what
// order, and who's watching.
import { html, useState, useEffect, useMemo, useRef, useApi, useQuery, api, post, patch, act, ago, num, plural } from '../lib.js';
import { Page, Panel, Btn, Badge, Status, Toggle, Empty, Load, Note, Row, Cell, Table, Pager, Search, Select, Chips, Field, Input, Secret, Tiles, Tile, Drawer, Menu, Kpi, Kpis, SaveBar, Sortable, useForm, Logo, Icon, ask } from '../kit.js';
import { sessionsOf, stopPlaying } from './overview.js';

const KINDS = {
  m3u: { name: 'M3U playlist', note: 'A playlist link', url: 'Playlist link', hint: 'https://…/playlist.m3u' },
  xtream: { name: 'Xtream Codes', note: 'Server and login', url: 'Server', hint: 'http://provider.example:8080' },
  stremio: { name: 'Stremio addon', note: 'An addon with TV channels', url: 'Addon link', hint: 'https://…/manifest.json' },
};
const kindOf = (s) => (KINDS[s.kind] ? s.kind : 'm3u');
const save = (liveTv) => patch('/api/admin/settings', { liveTv });

// ---------- one source ----------

// The fields for a source, with a check that loads nothing into the server.
function SourceForm({ source, onSave, saveLabel, onRemove }) {
  const [src, setSrc] = useState(source);
  const [more, setMore] = useState(!!(source.epgUrl || source.userAgent));
  const [result, setResult] = useState(null);
  const [refused, setRefused] = useState(''); // why the server wants the password again
  const set = (k) => (v) => { setSrc((s) => ({ ...s, [k]: v })); setResult(null); setRefused(''); };
  // A saved password isn't sent to a new address: say so where it's typed.
  const failed = (message) => { if (saved && src.url !== source.url && /password/i.test(message)) setRefused(message); };
  const kind = kindOf(src), K = KINDS[kind];
  const saved = !!source.password;
  // A blank password box keeps the saved one, which the server sends masked.
  const body = () => ({ ...src, password: src.password || source.password || '' });
  const ready = (src.url || '').trim() && (kind !== 'xtream' || (src.username && (src.password || saved)));
  const submit = () => ready && onSave(body(), failed);
  const check = async () => {
    setResult(null);
    try { const c = await post('/api/admin/livetv/check', body()); setResult({ ok: true, text: `${plural(c.channels, 'channel')} found, ${c.guide ? 'with a guide' : 'no guide found'}` }); } catch (e) { setResult({ ok: false, text: e.message }); failed(e.message); }
  };
  return html`<form class="source-form" onSubmit=${(e) => { e.preventDefault(); submit(); }}>
    <div class="fields two">
      <${Field} label=${K.url}><${Input} value=${src.url} onInput=${set('url')} placeholder=${K.hint} autocomplete="off" /></${Field}>
      ${kind === 'xtream' && html`<${Field} label="Username"><${Input} value=${src.username} onInput=${set('username')} autocomplete="off" /></${Field}>
        <${Field} label="Password" error=${refused}><${Secret} saved=${saved} value=${src.password === source.password ? '' : src.password} onInput=${set('password')} /></${Field}>`}
      <${Field} label="Name"><${Input} value=${src.name} onInput=${set('name')} placeholder="My provider" /></${Field}>
      ${more && html`<${Field} label="Guide link" hint="Only if your provider gave you one"><${Input} value=${src.epgUrl} onInput=${set('epgUrl')} placeholder="Found automatically" autocomplete="off" /></${Field}>
        <${Field} label="Player name sent to the provider"><${Input} value=${src.userAgent} onInput=${set('userAgent')} placeholder="VLC" autocomplete="off" /></${Field}>`}
    </div>
    ${result && html`<${Note} tone=${result.ok ? '' : 'bad'} icon=${result.ok ? 'check' : null}>${result.text}</${Note}>`}
    <div class="toolbar">
      ${!more && html`<${Btn} small kind="ghost" onClick=${() => { setMore(true); }}>More options</${Btn}>`}
      ${onRemove && html`<${Btn} small kind="danger" onClick=${onRemove}>Remove source</${Btn}>`}
      <span class="push"></span><${Btn} disabled=${!ready} onClick=${check}>Check</${Btn}><${Btn} kind="primary" disabled=${!ready} onClick=${submit}>${saveLabel}</${Btn}>
    </div></form>`;
}

function AddSource({ onAdd, onCancel }) {
  const [kind, setKind] = useState(null);
  return html`<${Panel} title="Add a source" icon="plus" actions=${onCancel && html`<${Btn} small kind="ghost" icon="close" title="Close" onClick=${onCancel} />`}>
    <${Tiles}>${Object.entries(KINDS).map(([id, k]) => html`<${Tile} key=${id} id=${id} name=${k.name} note=${k.note} on=${kind === id} onClick=${() => setKind(id)} />`)}</${Tiles}>
    ${kind && html`<${SourceForm} key=${kind} source=${{ kind, name: '', url: '', username: '', password: '', epgUrl: '', userAgent: '', enabled: true }} saveLabel="Add source" onSave=${onAdd} />`}</${Panel}>`;
}

// ---------- connections ----------

// How many channels play at once, and how many of those are promised to whom.
// Both are saved together, so the server can check one against the other.
function Connections({ live, people, done }) {
  const saved = useMemo(() => ({ maxStreams: live.maxStreams || '', priority: Object.fromEntries(people.filter((p) => live.priority?.[p.id]).map((p) => [p.id, live.priority[p.id]])) }), [live.maxStreams, JSON.stringify(live.priority), JSON.stringify(people)]);
  const count = (v) => Math.max(0, Math.floor(Number(v) || 0));
  const form = useForm(saved, async (changed, all) => {
    await save({ maxStreams: count(all.maxStreams), priority: Object.fromEntries(people.map((p) => [p.id, count(all.priority[p.id])]).filter(([, n]) => n)) });
    done();
  });
  const max = count(form.value.maxStreams), given = form.value.priority;
  const total = people.reduce((n, p) => n + count(given[p.id]), 0);
  // Only those given priority are listed. One whose number is being retyped
  // stays, and is taken off when saved without one.
  const listed = Object.keys(given).map((id) => people.find((p) => p.id === id)).filter(Boolean);
  const others = people.filter((p) => !(p.id in given)).sort((a, b) => a.name.localeCompare(b.name));
  const give = (id, v) => form.set('priority', { ...given, [id]: v });
  const remove = (id) => form.set('priority', Object.fromEntries(Object.entries(given).filter(([k]) => k !== id)));
  const over = total > max;
  return html`<${Panel} title="Connections and priority" icon="viewers" sub=${max && total ? `${total} of ${plural(max, 'connection')} set aside for priority` : ''}>
    <${Field} row label="Channels playing at once" hint="Set this to what your provider allows. Leave blank for no limit."><${Input} type="number" min="0" ...${form.bind('maxStreams')} placeholder="No limit" /></${Field}>
    <p class="muted">Give someone priority streams and they can always watch that many channels at once. If every connection is in use, someone without priority is disconnected to make room. Anyone can use a priority connection while it’s free. A person’s profiles share their number.</p>
    ${!max && !total ? html`<${Note}>Set how many channels can play at once to give people priority.</${Note}>`
      : html`${listed.map((p) => html`<${Row} key=${p.id} title=${p.name}>
        <span class="prio-count"><${Input} type="number" min="1" max=${Math.max(1, max - total + count(given[p.id]))} aria-label=${`Priority streams for ${p.name}`} value=${given[p.id]} onInput=${(v) => give(p.id, v)} /></span>
        <${Btn} small kind="ghost" icon="close" title=${`Remove priority from ${p.name}`} onClick=${() => { remove(p.id); }} /></${Row}>`)}
      ${others.length > 0 && html`<${Field} row label="Add someone" hint=${total >= max ? 'Every connection is set aside. Lower or remove someone’s number first.' : 'They start with one priority stream.'}>
        <${Select} key=${listed.length} value="" disabled=${total >= max} onChange=${(id) => id && give(id, 1)} options=${[['', 'Choose a person'], ...others.map((p) => [p.id, p.name])]} /></${Field}>`}`}
    ${over && html`<${Note} tone="bad">${max ? `That’s ${total} priority streams, but only ${plural(max, 'channel')} can play at once. Lower someone’s number.` : 'Priority needs a limit. Set how many channels can play at once, or clear everyone’s priority.'}</${Note}>`}
    <${SaveBar} form=${form} blocked=${over} /></${Panel}>`;
}

// ---------- groups ----------

function Groups({ live, groups, done }) {
  const [q, setQ] = useState('');
  const saved = useMemo(() => ({ hidden: live.hiddenGroups || [] }), [JSON.stringify(live.hiddenGroups)]);
  const form = useForm(saved, async (changed, all) => {
    const body = {};
    if ('hidden' in changed) body.hiddenGroups = all.hidden;
    await save(body);
    done();
  });
  const names = groups.map((g) => g.name);
  const matching = names.filter((n) => n.toLowerCase().includes(q.trim().toLowerCase()));
  const hidden = form.value.hidden;
  // Chips are the shown groups; choosing changes only the ones listed now.
  const setShown = (list) => form.set('hidden', [...hidden.filter((h) => !matching.includes(h)), ...matching.filter((n) => !list.includes(n))]);
  return html`<${Panel} title="Groups" icon="folder" sub=${groups.length ? `${names.filter((n) => !hidden.includes(n)).length} of ${groups.length} groups shown` : ''}>
    ${groups.length ? html`<div class="toolbar"><${Search} value=${q} onInput=${setQ} placeholder="Filter groups" />
      <${Btn} small onClick=${() => { setShown(matching); }}>Show all</${Btn}><${Btn} small onClick=${() => { setShown([]); }}>Hide all</${Btn}></div>
      <div class="group-chips"><${Chips} value=${matching.filter((n) => !hidden.includes(n))} onChange=${setShown} options=${groups.filter((g) => matching.includes(g.name)).map((g) => [g.name, `${g.name} (${num(g.channels)})`])} /></div>
      <p class="muted">Highlighted groups are in the channel list. Choose one to hide or show it.</p>`
    : html`<p class="muted">Groups show here once a source has loaded.</p>`}
    <${SaveBar} form=${form} /></${Panel}>`;
}

// ---------- channels ----------

const Logotype = ({ c }) => html`<span class="ch-logo">${c.logo ? html`<img src=${c.logo} alt="" loading="lazy" referrerpolicy="no-referrer" />` : html`<${Icon} name="live" size=${16} />`}</span>`;

function GuideMatch({ channel, onPick, onClose }) {
  const [q, setQ] = useState(channel.name);
  const found = useApi('/api/admin/livetv/guide-channels?q=' + encodeURIComponent(q));
  return html`<${Drawer} title="Match the guide" sub=${channel.name} onClose=${onClose}
    footer=${channel.guideId && html`<${Btn} onClick=${() => onPick('')}>Match automatically again</${Btn}>`}>
    <${Search} value=${q} onInput=${setQ} placeholder="Search the guide" />
    <${Load} from=${found} rows=${4} h=${44}>${(d) => (d.channels.length ? html`<div>${d.channels.map((g) => html`<${Row} key=${g.id} title=${g.name} sub=${g.id}>${g.id === channel.guideId ? html`<${Badge} tone="ok">Chosen</${Badge}>` : html`<${Btn} small onClick=${() => onPick(g.id)}>Use this</${Btn}>`}</${Row}>`)}</div>`
      : html`<${Empty} icon="search" title="Nothing in the guide matches">Try a shorter name. If there's no guide at all, add a guide link to the source.</${Empty}>`)}</${Load}></${Drawer}>`;
}

const PER = 50;
function Channels({ live, sources, change }) {
  const from = useApi('/api/admin/livetv/channels', { every: 60000 });
  const [q, setQ] = useQuery('q'); const [group, setGroup] = useQuery('group'); const [source, setSource] = useQuery('source'); const [show, setShow] = useQuery('show'); const [page, setPage] = useQuery('page', '1');
  const [matching, setMatching] = useState(null);
  useEffect(() => { from.reload(); }, [live.enabled, live.status?.refreshing, live.status?.visible, live.status?.guideChannels, JSON.stringify([live.topChannels, live.hiddenChannels, live.guideMap])]);
  const all = from.data?.channels || [];
  const groups = useMemo(() => [...new Set(all.map((c) => c.group || 'Other'))].sort((a, b) => a.localeCompare(b)), [all]);
  const want = q.trim().toLowerCase();
  const gone = (c) => c.hidden || c.groupHidden;
  const is = { shown: (c) => !gone(c), hidden: gone, noguide: (c) => !c.now && !c.next };
  const rows = all.filter((c) => (!want || c.name.toLowerCase().includes(want) || c.number === want) && (!group || (c.group || 'Other') === group) && (!source || c.source === source) && (!is[show] || is[show](c)));
  const pages = Math.max(1, Math.ceil(rows.length / PER)), at = Math.min(pages, Math.max(1, Number(page) || 1));
  const reset = (set) => (v) => { set(v); if (at > 1) setTimeout(() => setPage('1')); };

  const top = live.topChannels || [];
  const topRows = top.map((id) => all.find((c) => c.id === id)).filter(Boolean);
  const setTop = (ids, said) => change({ topChannels: ids }, said);
  // Lists are built from what the server has when the change is sent.
  const edit = (key, make, said) => change((l) => ({ [key]: make(l[key] || []) }), said);
  const without = (key, v, said) => edit(key, (list) => list.filter((x) => x !== v), said);
  const adding = (key, v, said) => edit(key, (list) => [...list.filter((x) => x !== v), v], said);
  const items = (c) => [
    c.hidden ? { label: 'Show this channel', icon: 'check', onClick: () => without('hiddenChannels', c.id, `${c.name} is shown`) }
      : { label: 'Hide this channel', icon: 'ban', onClick: () => adding('hiddenChannels', c.id, `${c.name} is hidden`) },
    !gone(c) && (c.top ? { label: 'Take off the top', icon: 'down', onClick: () => without('topChannels', c.id, 'Moved back') }
      : { label: 'Put at the top', icon: 'up', onClick: () => adding('topChannels', c.id, `${c.name} is at the top`) }),
    { label: 'Match the guide', icon: 'calendar', onClick: () => setMatching(c) },
    c.groupHidden ? { label: `Show the group “${c.group || 'Other'}”`, icon: 'folder', onClick: () => without('hiddenGroups', c.group || 'Other', 'Group shown') }
      : { label: `Hide the group “${c.group || 'Other'}”`, icon: 'folder', onClick: () => adding('hiddenGroups', c.group || 'Other', 'Group hidden') },
  ];
  const phone = matchMedia('(max-width: 640px)').matches;
  const columns = [
    { key: 'number', label: 'No.', cell: (c) => c.number || '–' },
    { key: 'name', label: 'Channel', cell: (c) => html`<${Cell} lead=${html`<${Logotype} c=${c} />`} title=${c.name} sub=${[c.group || 'Other', phone && (gone(c) ? 'Hidden' : c.top ? 'At the top' : '')].filter(Boolean).join(' · ')} />` },
    { key: 'state', label: 'Shown', hide: 'phone', cell: (c) => (gone(c) ? html`<${Status} state="off" label=${c.hidden ? 'Hidden' : 'Group hidden'} />` : c.top ? html`<${Badge} tone="ok">At the top</${Badge}>` : html`<${Status} state="ok" label="Shown" />`) },
    { key: 'now', label: 'On now', hide: 'phone', cell: (c) => c.now?.title || (c.next ? html`<span class="muted">Next: ${c.next.title}</span>` : html`<${Btn} small kind="ghost" onClick=${() => { setMatching(c); }}>No guide. Match it</${Btn}>`) },
    { key: 'act', label: '', align: 'right', cell: (c) => html`<${Menu} title=${'Options for ' + c.name} items=${items(c)} />` },
  ];
  const pick = async (guide) => {
    const id = matching.id;
    if (await change((l) => ({ guideMap: { ...(l.guideMap || {}), [id]: guide } }), guide ? 'Guide matched. Updating.' : 'Matching automatically')) { setMatching(null); setTimeout(from.reload, 1500); }
  };
  return html`
    ${topRows.length > 1 && html`<${Panel} title="Top channels" icon="up" sub="Listed first, in this order" flush>
      <${Sortable} items=${topRows} onOrder=${(list) => setTop(list.map((c) => c.id), 'Order saved')}>${(c, handle) => html`<${Row} lead=${html`${handle}<${Logotype} c=${c} />`} title=${c.name} sub=${c.number ? 'Channel ' + c.number : 'Hidden'}>
        <${Btn} small kind="ghost" icon="close" title=${'Take ' + c.name + ' off the top'} onClick=${() => without('topChannels', c.id, 'Moved back')} /></${Row}>`}</${Sortable}></${Panel}>`}
    <${Panel} title="Channels" icon="live" flush sub=${from.data ? plural(rows.length, 'channel') : ''}>
      <${Load} from=${from} rows=${5} h=${52}>${() => (!all.length ? html`<${Empty} icon="live" title=${live.enabled ? 'No channels yet' : 'Live TV is off'}>${live.enabled ? 'They appear once a source has loaded.' : 'Turn it on above to load your channels.'}</${Empty}>` : html`
        <div class="toolbar inset"><${Search} value=${q} onInput=${reset(setQ)} placeholder="Search by name or number" />
          <${Select} aria-label="Group" value=${group} onChange=${reset(setGroup)} options=${[['', 'All groups'], ...groups]} />
          ${sources.length > 1 && html`<${Select} aria-label="Source" value=${source} onChange=${reset(setSource)} options=${[['', 'All sources'], ...sources.map((s) => [s.id, s.name])]} />`}
          <${Select} aria-label="Which channels" value=${show} onChange=${reset(setShow)} options=${[['', 'All channels'], ['shown', 'Shown'], ['hidden', 'Hidden'], ['noguide', 'Without a guide']]} /></div>
        <${Table} columns=${columns} rows=${rows.slice((at - 1) * PER, at * PER)} empty=${html`<${Empty} icon="search" title="No channels match" />`} />
        <${Pager} page=${at} pages=${pages} onPage=${(p) => setPage(String(p))} />`)}</${Load}></${Panel}>
    ${matching && html`<${GuideMatch} channel=${{ ...matching, guideId: live.guideMap?.[matching.id] }} onPick=${pick} onClose=${() => setMatching(null)} />`}`;
}

// ---------- the page ----------

export default function LiveTV() {
  const from = useApi('/api/admin/livetv', { every: 5000 });
  const activity = useApi('/api/admin/activity', { every: 5000 });
  const channels = useApi('/api/admin/livetv/channels', { every: 60000 });
  const [open, setOpen] = useState(null); // source id in the drawer
  const [adding, setAdding] = useState(false);
  const live = from.data?.liveTv, groups = from.data?.groups || [], people = from.data?.people || [];
  const sources = live?.sources || [], st = live?.status || {};
  useEffect(() => { channels.reload(); }, [st.refreshing, st.channels]);
  const done = () => from.reload();
  // Changes go one at a time, and one that edits a list is made from the
  // server's newest, so a quick second change doesn't undo the first.
  const queue = useRef(Promise.resolve());
  const change = (body, said, failed) => (queue.current = queue.current.then(async () => {
    const ok = await act(async () => {
      try {
        await save(typeof body === 'function' ? body((await api('/api/admin/livetv')).liveTv) : body);
      } catch (e) { failed?.(e.message); throw e; }
    }, said);
    await done();
    return ok;
  }));
  const withSources = (make) => (l) => ({ sources: make(l.sources || []) });
  const add = async (src, failed) => { if (await change((l) => ({ sources: [...(l.sources || []), src], ...(l.sources?.length ? {} : { enabled: true }) }), 'Source added. Loading channels.', failed)) setAdding(false); };
  const edit = async (src, failed) => { if (await change(withSources((list) => list.map((s) => (s.id === src.id ? src : s))), 'Source saved', failed)) setOpen(null); };
  const remove = async (src) => {
    if (!(await ask({ title: `Remove ${src.name}?`, text: 'Its channels leave the channel list.', ok: 'Remove source', danger: true }))) return;
    if (await change(withSources((list) => list.filter((s) => s.id !== src.id)), 'Source removed')) setOpen(null);
  };
  const refresh = () => act(() => post('/api/admin/livetv/refresh'), 'Refreshing channels and guide').then(() => setTimeout(done, 1000));
  const watching = sessionsOf(activity.data).filter((s) => s.live);
  const errorFor = (s) => (st.errors || []).filter((e) => e.startsWith(s.name + ': ')).map((e) => e.slice(s.name.length + 2)).join('. ');
  const count = (id) => (channels.data?.channels || []).filter((c) => c.source === id && !c.hidden && !c.groupHidden).length;
  const other = (st.errors || []).filter((e) => !sources.some((s) => e.startsWith(s.name + ': ')));
  const current = sources.find((s) => s.id === open);
  return html`<${Page} title="Live TV" stale=${from.stale}
    actions=${sources.length > 0 && html`<${Btn} icon="refresh" busy=${st.refreshing} onClick=${refresh}>Refresh now</${Btn}><${Btn} kind="primary" icon="plus" onClick=${() => { setAdding(true); }}>Add source</${Btn}>`}>
    <${Load} from=${from} rows=${3} h=${120}>${() => (!sources.length ? html`
      <p class="muted">Watch channels from an IPTV provider on every Wren TV app. Channels are numbered and matched to a guide for you, and your login never reaches the apps.</p>
      <${AddSource} onAdd=${add} />` : html`
      <${Panel} title="Live TV" icon="live" actions=${html`<span class="muted">${live.enabled ? 'On' : 'Off'}</span><${Toggle} label="Live TV" value=${live.enabled} onChange=${(v) => change({ enabled: v }, v ? 'Live TV is on' : 'Live TV is off')} />`}>
        <${Kpis}><${Kpi} label="Channels shown" value=${num(st.visible)} note=${`of ${num(st.channels)}`} /><${Kpi} label="With a guide" value=${num(st.guideChannels)} />
          <${Kpi} label="Watching now" value=${num(live.playing)} note=${live.maxStreams ? `of ${live.maxStreams} allowed` : 'no limit set'} tone=${live.maxStreams && live.playing >= live.maxStreams ? 'warn' : ''} />
          <${Kpi} label="Updated" value=${st.refreshing ? 'Loading…' : st.refreshed ? ago(Date.parse(st.refreshed) / 1000) : 'Never'} /></${Kpis}>
        ${other.map((e) => html`<${Note} tone="warn">${e}</${Note}>`)}</${Panel}>
      ${adding && html`<${AddSource} onAdd=${add} onCancel=${() => setAdding(false)} />`}
      <${Panel} title="Sources" icon="sources" flush>${sources.map((s) => { const err = errorFor(s), n = count(s.id);
        const [state, label] = !s.enabled ? ['off', 'Off'] : err ? ['down', 'Problem'] : st.refreshing ? ['unknown', 'Loading'] : !live.enabled ? ['off', 'Live TV is off'] : ['ok', 'Working'];
        return html`<${Row} key=${s.id} lead=${html`<${Logo} id=${kindOf(s)} name=${s.name} size=${34} />`} title=${s.name} sub=${err || [KINDS[kindOf(s)].name, n ? `${plural(n, 'channel')} shown` : ''].filter(Boolean).join(' · ')} onClick=${() => setOpen(s.id)}><${Status} state=${state} label=${label} /></${Row}>`; })}</${Panel}>
      ${watching.length > 0 && html`<${Panel} title="Watching now" icon="playback" href="/activity" flush>${watching.map((s) => html`<${Row} key=${s.id} title=${s.title} sub=${[s.user, s.client].filter(Boolean).join(' · ')}><${Btn} small kind="ghost" icon="stop" title=${'Stop ' + s.title} onClick=${() => stopPlaying(s).then(activity.reload)} /></${Row}>`)}</${Panel}>`}
      <${Connections} live=${live} people=${people} done=${done} />
      <${Channels} live=${live} sources=${sources} change=${change} />
      <${Groups} live=${live} groups=${groups} done=${done} />`)}</${Load}>
    ${current && html`<${Drawer} title=${current.name} sub=${KINDS[kindOf(current)].name} onClose=${() => setOpen(null)}>
      <${Field} row label="Use this source"><${Toggle} label="Use this source" value=${current.enabled} onChange=${(v) => change(withSources((list) => list.map((s) => (s.id === current.id ? { ...s, enabled: v } : s))), v ? 'Source turned on' : 'Source turned off')} /></${Field}>
      ${errorFor(current) && html`<${Note} tone="bad">${errorFor(current)}</${Note}>`}
      <${SourceForm} key=${current.id + current.enabled} source=${current} saveLabel="Save" onSave=${edit} onRemove=${() => remove(current)} /></${Drawer}>`}</${Page}>`;
}
