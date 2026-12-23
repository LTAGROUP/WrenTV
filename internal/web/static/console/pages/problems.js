// What's wrong and what to do about it, the server's log, and who changed
// what. A support file for bug reports is made from any of the three.
import { html, useState, useApi, useQuery, patch, put, act, download, go, ago, when, num, plural, cls } from '../lib.js';
import { Page, Panel, Btn, Badge, Row, Load, Empty, Segmented, Select, Search, Toggle, Field, Table, Cell, Drawer, Dialog, Facts, Note, Icon } from '../kit.js';
import { tabsOf } from '../nav.js';

const LEVEL = { error: ['bad', 'Error', 'down'], warn: ['warn', 'Warning', 'degraded'], info: ['', 'Info', 'unknown'], debug: ['', 'Detail', 'off'] };
const word = (s) => (s ? s[0].toUpperCase() + s.slice(1).replace(/[._-]/g, ' ') : '');
// Detail keys are written for programs: "interruptedPlays" reads as "Interrupted plays".
const label = (k) => word(k.replace(/([a-z])([A-Z])/g, '$1 $2').toLowerCase());
const value = (v) => (typeof v === 'object' && v !== null ? JSON.stringify(v) : String(v));

// ---------- support file ----------

const INCLUDE = [['titles', 'Include titles', 'Names of films, shows, releases, libraries and folders.'],
  ['users', 'Include people', 'Account names.'],
  ['addresses', 'Include addresses', 'Web addresses, IP addresses, host names and email addresses.']];

function Support({ onClose }) {
  const [on, setOn] = useState({});
  const save = async () => {
    const q = INCLUDE.map(([k]) => k).filter((k) => on[k]).join(',');
    if (await act(() => download('/api/admin/support' + (q ? '?include=' + q : ''), 'wrentv-support.zip'), 'Support file saved')) onClose();
  };
  return html`<${Dialog} title="Support file" onClose=${onClose} footer=${html`<${Btn} kind="ghost" onClick=${onClose}>Cancel</${Btn}><${Btn} kind="primary" icon="download" onClick=${save}>Download</${Btn}>`}>
    <p class="muted">A zip to attach to a bug report: health, problems, the log and how the server is set up. Passwords and keys are removed. Read it before you share it.</p>
    <div>${INCLUDE.map(([k, name, hint]) => html`<${Field} row label=${name} hint=${hint}><${Toggle} label=${name} value=${!!on[k]} onChange=${(v) => setOn({ ...on, [k]: v })} /></${Field}>`)}</div></${Dialog}>`;
}

// ---------- problems ----------

const SAID = { resolved: 'Marked resolved', muted: 'Muted', open: 'Reopened' };
const setStatus = (p, status) => act(() => patch(`/api/admin/problems/${p.id}`, { status }), SAID[status]);

function Problem({ id, onClose, onChange }) {
  const from = useApi(`/api/admin/problems/${encodeURIComponent(id)}`, { every: 15000 });
  const p = from.data?.problem;
  const change = (status) => setStatus(p, status).then((r) => { if (r) { from.reload(); onChange(); } });
  const footer = p && html`${p.status !== 'muted' && html`<${Btn} kind="ghost" onClick=${() => change('muted')}>Mute</${Btn}>`}
    ${p.status !== 'open' && html`<${Btn} onClick=${() => change('open')}>${p.status === 'muted' ? 'Unmute' : 'Reopen'}</${Btn}>`}
    ${p.status !== 'resolved' && html`<${Btn} kind="primary" onClick=${() => change('resolved')}>Mark resolved</${Btn}>`}`;
  return html`<${Drawer} title=${p ? p.message : 'Problem'} sub=${p && `${LEVEL[p.level]?.[1] || word(p.level)} · ${word(p.status)}`} onClose=${onClose} footer=${footer} wide>
    <${Load} from=${from} rows=${3}>${({ problem, events }) => html`
      ${(problem.fix || problem.link) && html`<section><h3>What to do</h3><${Note} tone=${problem.level === 'error' ? 'bad' : 'warn'} action=${problem.link && html`<${Btn} small href=${problem.link}>Go there</${Btn}>`}>${problem.fix || 'Open the page where this can be fixed.'}</${Note}></section>`}
      ${!problem.fix && !problem.link && html`<p class="muted">There's no set fix for this one. The history below and the Logs tab say more about what happened.</p>`}
      ${problem.status === 'muted' && html`<p class="muted">Muted: it stays out of the open list even if it happens again.</p>`}
      <${Facts} items=${[['First seen', when(problem.firstSeen)], ['Last seen', when(problem.lastSeen)], ['Times', num(problem.count)],
        ['People affected', problem.users > 0 && num(problem.users)], ['Area', word(problem.area)], ['Code', problem.kind], ['About', problem.key],
        ...Object.entries(problem.detail || {}).map(([k, v]) => [label(k), value(v)])]} />
      <section><h3>History</h3>${events.length ? html`<ol class="history">${events.map((e) => html`<li key=${e.id}><i class=${'dot ' + (e.level === 'error' ? 'bad' : e.level === 'warn' ? 'warn' : 'ok')}></i>
        <div><span>${e.message}</span><small>${when(e.at)} · ${LEVEL[e.level]?.[1] || e.level}</small>
        ${Object.keys(e.detail || {}).length > 0 && html`<small class="mono">${Object.entries(e.detail).map(([k, v]) => `${k}: ${value(v)}`).join(' · ')}</small>`}</div></li>`)}</ol>` : html`<p class="muted">The history of this one is older than the server keeps.</p>`}</section>`}</${Load}></${Drawer}>`;
}

const NONE = { open: ['check', 'Nothing is wrong', 'When something needs you, it shows up here with what to do about it.'],
  muted: ['ban', 'Nothing is muted', 'Mute a problem you know about and don’t want to hear of again.'],
  resolved: ['clock', 'Nothing resolved yet', 'Problems that were fixed stay here for a while.'] };

function Problems({ from, id }) {
  const [status, setStatusFilter] = useQuery('status', 'open');
  const close = () => go('/problems' + location.search);
  return html`<${Load} from=${from} rows=${5}>${({ problems }) => {
    const of = (s) => problems.filter((p) => p.status === s);
    const shown = of(status);
    const [icon, title, text] = NONE[status] || NONE.open;
    return html`<div class="toolbar"><${Segmented} label="Which problems" value=${status} onChange=${setStatusFilter} options=${[['open', 'Open'], ['muted', 'Muted'], ['resolved', 'Resolved']].map(([v, l]) => [v, of(v).length > 0 ? `${l} ${of(v).length}` : l])} /></div>
      <${Panel} flush>${shown.length ? shown.map((p) => html`<${Row} key=${p.id} state=${status === 'resolved' ? 'ok' : LEVEL[p.level]?.[2]} title=${p.message}
          sub=${[p.fix, `Last seen ${ago(p.lastSeen).toLowerCase()}`, p.count > 1 && `${num(p.count)} times`, p.users > 0 && `${plural(p.users, 'person', 'people')} affected`].filter(Boolean).join(' · ')}
          onClick=${() => go(`/problems/${p.id}${location.search}`)}><${Badge} tone=${status === 'resolved' ? '' : LEVEL[p.level]?.[0]}>${LEVEL[p.level]?.[1] || p.level}</${Badge}></${Row}>`)
        : html`<${Empty} icon=${icon} title=${title} action=${status === 'open' ? html`<${Btn} href="/problems/logs">Look at the logs</${Btn}>` : null}>${text}</${Empty}>`}</${Panel}>`;
  }}</${Load}>${id && html`<${Problem} id=${id} onClose=${close} onChange=${from.reload} />`}`;
}

// ---------- logs ----------

const clockTime = (ms) => new Date(ms).toLocaleString([], { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit', second: '2-digit' });

function Line({ e, open, toggle }) {
  const attrs = Object.entries(e.attrs || {});
  const [tone, name] = LEVEL[e.level] || ['', e.level];
  return html`<div class=${cls('log', open && 'open')}><button type="button" aria-expanded=${open} onClick=${toggle}>
      <time>${clockTime(e.time)}</time><span><${Badge} tone=${tone}>${name}</${Badge}></span><span class="msg">${e.message}</span><${Icon} name=${open ? 'up' : 'down'} size=${14} /></button>
    ${open && html`<div class="log-more">${attrs.length ? html`<${Facts} items=${attrs} />` : html`<p class="muted">Nothing more was recorded.</p>`}</div>`}</div>`;
}

function Logs() {
  const [level, setLevel] = useQuery('level');
  const [search, setSearch] = useQuery('q');
  const [live, setLive] = useState(true);
  const [limit, setLimit] = useState(200);
  const [open, setOpen] = useState(null);
  const q = new URLSearchParams({ limit });
  if (level) q.set('level', level);
  if (search) q.set('q', search);
  // Reading an entry holds the list still, so it doesn't move away.
  const from = useApi('/api/admin/logs?' + q, { every: live && open == null ? 3000 : 0 });
  const debug = from.data?.debug;
  const file = () => { const f = new URLSearchParams(q); f.delete('limit'); return act(() => download('/api/admin/logs/download?' + f, 'wrentv-log.txt'), 'Log saved'); };
  return html`<div class="toolbar"><${Search} value=${search} onInput=${setSearch} placeholder="Search the log" />
      <${Select} aria-label="Level" value=${level} onChange=${setLevel} options=${[['', 'Everything'], ['info', 'Info and worse'], ['warn', 'Warnings and errors'], ['error', 'Errors only']]} />
      <span class="switch"><${Toggle} label="Follow new entries" value=${live && open == null} onChange=${(v) => { setLive(v); setOpen(null); }} />Live</span>
      <div class="push actions"><span class="switch" title="Records far more, to track a fault down. Turns off when the server restarts."><${Toggle} label="Detailed logging" value=${!!debug} disabled=${!from.data} onChange=${(v) => act(() => put('/api/admin/logs/level', { debug: v }), v ? 'Detailed logging on' : 'Detailed logging off').then(from.reload)} />Detailed logging</span>
      <${Btn} small icon="download" onClick=${file}>Download log</${Btn}></div></div>
    ${debug && html`<${Note}>Detailed logging is on. Make the fault happen, then turn it off again: it fills the log quickly.</${Note}>`}
    <${Panel} flush><${Load} from=${from} rows=${8} h=${30}>${({ entries }) => entries.length ? html`<div class="logs">${entries.map((e) => html`<${Line} key=${e.id} e=${e} open=${open === e.id} toggle=${() => setOpen(open === e.id ? null : e.id)} />`)}</div>
        ${entries.length >= limit && limit < 2000 && html`<div class="pager"><${Btn} small onClick=${() => setLimit(limit === 200 ? 1000 : 2000)}>Show older entries</${Btn}></div>`}`
      : html`<${Empty} icon="search" title=${search || level ? 'No entries match' : 'The log is empty'} action=${search || level ? html`<${Btn} onClick=${() => go('/problems/logs', { replace: true })}>Clear filters</${Btn}>` : null}>Entries appear here as the server works.</${Empty}>`}</${Load}></${Panel}>`;
}

// ---------- changes ----------

function Changes() {
  const [search, setSearch] = useQuery('q');
  const [limit, setLimit] = useState(100);
  const from = useApi(`/api/admin/audit?limit=${limit}&q=${encodeURIComponent(search)}`, { every: 30000 });
  const fields = (e) => (e.detail?.fields || []).join(', ');
  const columns = [
    { key: 'at', label: 'When', cell: (e) => when(e.at), sort: (e) => e.at, hide: 'phone' },
    { key: 'userName', label: 'Who', cell: (e) => e.userName || 'Unknown', sort: (e) => e.userName },
    { key: 'action', label: 'What changed', cell: (e) => html`<${Cell} title=${e.action} sub=${[fields(e) && `Set ${fields(e)}`, e.target].filter(Boolean).join(' · ')} />` },
    { key: 'ip', label: 'From', cell: (e) => html`<span class="mono">${e.ip}</span>`, hide: 'tablet' },
  ];
  return html`<div class="toolbar"><${Search} value=${search} onInput=${setSearch} placeholder="Search changes" /></div>
    <${Panel} flush><${Load} from=${from} rows=${6}>${({ entries }) => html`<${Table} columns=${columns} rows=${entries} empty=${html`<${Empty} icon="edit" title=${search ? 'No changes match' : 'No changes yet'}>Every change an admin makes is listed here.</${Empty}>`} />
      ${entries.length >= limit && limit < 500 && html`<div class="pager"><${Btn} small onClick=${() => setLimit(500)}>Show older changes</${Btn}></div>`}`}</${Load}></${Panel}>`;
}

export default function ProblemsPage({ tab, rest }) {
  const [support, setSupport] = useState(false);
  const from = useApi('/api/admin/problems', { every: 15000 });
  return html`<${Page} title="Problems" tabs=${tabsOf('/problems', { '': from.data?.open })} stale=${!tab && from.stale}
    actions=${html`<${Btn} icon="download" onClick=${() => setSupport(true)}>Support file</${Btn}>`}>
    ${tab === 'logs' ? html`<${Logs} />` : tab === 'audit' ? html`<${Changes} />` : html`<${Problems} from=${from} id=${rest[0]} />`}
    ${support && html`<${Support} onClose=${() => setSupport(false)} />`}</${Page}>`;
}
