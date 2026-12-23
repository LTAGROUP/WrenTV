// Where the server sends word, about what, and what it has sent.
import { html, useState, useApi, useQuery, post, patch, del, act, toast, go, when, ago } from '../lib.js';
import { Page, Panel, Btn, Badge, Row, Load, Empty, Field, Input, Secret, Select, Toggle, Tiles, Tile, Table, Cell, Drawer, Note, Logo, ask } from '../kit.js';
import { tabsOf } from '../nav.js';

const GROUPS = [['Playback', /^(play|stream|release|encoder)\./], ['Sources', /^source\./], ['Server', /^(disk|backup|task|server)\./], ['Sign-ins', /^signin\./]];
// What a field is for, where the server's label alone doesn't say.
const HINTS = { discord: { url: 'In Discord: channel settings, Integrations, Webhooks, Copy webhook URL.' },
  telegram: { token: 'From @BotFather when you make the bot.', chatId: 'The person or group to message.' },
  ntfy: { topic: 'The topic your phone subscribes to.' } };
const SECURITY = [['', 'Automatic'], ['starttls', 'STARTTLS'], ['tls', 'TLS'], ['none', 'None']];

const test = async (id) => {
  const r = await act(() => post(`/api/admin/notifications/${id}/test`));
  if (r) toast(r.ok ? 'Test sent' : r.error, r.ok ? 'ok' : 'bad');
};

// The fields of one kind of channel, drawn from what the server says it takes.
function Fields({ info, value, set, saved, errors, all }) {
  const [more, setMore] = useState(false);
  const hidden = (f) => !all && !more && !f.required && !value[f.name];
  return html`<div class="fields two">${info.fields.filter((f) => !hidden(f)).map((f) => html`<${Field} key=${f.name} label=${f.required ? f.label : `${f.label} (optional)`} hint=${HINTS[info.kind]?.[f.name] || f.hint} error=${errors[f.name]}>
      ${f.secret ? html`<${Secret} saved=${saved?.[f.name]} value=${value[f.name] || ''} onInput=${(v) => set(f.name, v)} />`
        : f.name === 'security' ? html`<${Select} value=${value[f.name] || ''} options=${SECURITY} onChange=${(v) => set(f.name, v)} />`
          : html`<${Input} value=${value[f.name] || ''} inputmode=${f.name === 'port' ? 'numeric' : null} onInput=${(v) => set(f.name, v)} />`}
      ${f.secret && saved?.[f.name] && html`<small>Saved</small>`}</${Field}>`)}</div>
    ${!all && info.fields.some(hidden) && html`<div><${Btn} kind="ghost" small onClick=${() => setMore(true)}>More options</${Btn}></div>`}`;
}

function Events({ events, value, onChange }) {
  const grouped = GROUPS.map(([name, re]) => [name, events.filter((e) => re.test(e.kind))]);
  const rest = events.filter((e) => !GROUPS.some(([, re]) => re.test(e.kind)));
  return html`${[...grouped, ['Other', rest]].filter(([, l]) => l.length).map(([name, list]) => html`<section key=${name}><h3>${name}</h3>
    ${list.map((e) => html`<div class="switch-line" key=${e.kind}><span>${e.label}</span><${Toggle} label=${e.label} value=${value.includes(e.kind)} onChange=${(on) => onChange(on ? [...value, e.kind] : value.filter((k) => k !== e.kind))} /></div>`)}</section>`)}`;
}

// A refused save names its field: show it there.
const fieldsOf = (setErrors) => async (fn) => { setErrors({}); try { return await fn(); } catch (e) { if (e.field) setErrors({ [e.field]: e.message }); throw e; } };

function Add({ info, events, onDone }) {
  const [name, setName] = useState('');
  const [config, setConfig] = useState({});
  const [chosen, setChosen] = useState(() => events.filter((e) => e.suggested).map((e) => e.kind));
  const [errors, setErrors] = useState({});
  const [custom, setCustom] = useState(false);
  const submit = async (e) => {
    e?.preventDefault();
    const r = await act(() => fieldsOf(setErrors)(() => post('/api/admin/notifications', { kind: info.kind, name: name || info.label, config, events: chosen })), 'Channel added');
    if (r) onDone(r);
  };
  return html`<form class="stack" style="gap:16px" onSubmit=${submit}>
    <${Fields} info=${info} value=${config} set=${(k, v) => setConfig({ ...config, [k]: v })} errors=${errors} />
    ${custom ? html`<${Field} label="Name" hint="To tell two of the same kind apart."><${Input} value=${name} onInput=${setName} placeholder=${info.label} /></${Field}>
        <div class="event-groups"><${Events} events=${events} value=${chosen} onChange=${setChosen} /></div>`
      : html`<p class="muted">It tells you about the things that usually need you. <button type="button" class="textlink" onClick=${() => setCustom(true)}>Choose name and events</button></p>`}
    <div class="actions"><${Btn} kind="primary" onClick=${submit}>Add channel</${Btn}></div><button type="submit" hidden></button></form>`;
}

function Channel({ channel: c, info, events, onClose, onChange }) {
  const [name, setName] = useState(c.name);
  const [config, setConfig] = useState(c.config);
  const [chosen, setChosen] = useState(c.events || []);
  const [errors, setErrors] = useState({});
  const moved = ['url', 'host'].some((k) => config[k] && config[k] !== (c.config[k] || '') && (c.config[k] || c.secretsSet[k]));
  const save = async () => {
    const r = await act(() => fieldsOf(setErrors)(() => patch(`/api/admin/notifications/${c.id}`, { name, config, events: chosen })), 'Saved');
    if (r) { await onChange(); onClose(); }
  };
  const remove = async () => {
    if (!(await ask({ title: `Delete ${c.name}?`, text: 'Nothing more is sent to it.', ok: 'Delete channel', danger: true }))) return;
    if (await act(() => del(`/api/admin/notifications/${c.id}`), 'Channel deleted')) { await onChange(); onClose(); }
  };
  const enable = (on) => act(() => patch(`/api/admin/notifications/${c.id}`, { enabled: on }), on ? 'Turned on' : 'Turned off').then(onChange);
  return html`<${Drawer} title=${c.name} sub=${info?.label || c.kind} lead=${html`<${Logo} id=${c.kind} name=${c.name} size=${36} />`} onClose=${onClose}
    footer=${html`<${Btn} kind="danger" onClick=${remove}>Delete</${Btn}><span class="grow"></span><${Btn} onClick=${() => test(c.id).then(onChange)}>Send test</${Btn}><${Btn} kind="primary" onClick=${save}>Save</${Btn}>`}>
    <div class="switch-line"><span><b>Send to this channel</b></span><${Toggle} label="Send to this channel" value=${c.enabled} onChange=${enable} /></div>
    <${Field} label="Name"><${Input} value=${name} onInput=${setName} /></${Field}>
    ${info && html`<${Fields} all info=${info} value=${config} saved=${c.secretsSet} set=${(k, v) => setConfig({ ...config, [k]: v })} errors=${errors} />`}
    ${moved && html`<${Note} tone="warn">The address changed, so type the saved passwords and tokens again.</${Note}>`}
    <p class="muted">Send test uses what is saved.</p>
    <${Events} events=${events} value=${chosen} onChange=${setChosen} />
    <div><${Btn} small href=${`/notifications/log?channel=${c.id}`}>What was sent here</${Btn}></div></${Drawer}>`;
}

function Channels({ from, open }) {
  const [kind, setKind] = useState(null);
  return html`<${Load} from=${from} rows=${4}>${({ channels, kinds, events }) => {
    const info = (k) => kinds.find((x) => x.kind === k);
    const picked = info(kind);
    const current = channels.find((c) => c.id === open);
    return html`<${Panel} title="Channels" flush>${channels.length ? channels.map((c) => html`<${Row} key=${c.id} lead=${html`<${Logo} id=${c.kind} name=${c.name} size=${34} />`} title=${c.name}
          sub=${`${info(c.kind)?.label || c.kind} · ${(c.events || []).length} of ${events.length} events`} onClick=${() => go('/notifications/' + c.id)}><span class="status ${c.enabled ? 'ok' : 'off'}"><i></i>${c.enabled ? 'On' : 'Off'}</span></${Row}>`)
        : html`<${Empty} icon="notifications" title="Nobody is told anything yet">Choose a service below to hear when something needs you.</${Empty}>`}</${Panel}>
      <${Panel} title="Add a channel"><div class="stack" style="gap:18px"><${Tiles}>${kinds.map((k) => html`<${Tile} key=${k.kind} id=${k.kind} name=${k.label} on=${kind === k.kind} connected=${channels.some((c) => c.kind === k.kind)} onClick=${() => setKind(kind === k.kind ? null : k.kind)} />`)}</${Tiles}>
        ${picked && html`<${Add} key=${picked.kind} info=${picked} events=${events} onDone=${async (c) => { setKind(null); await from.reload(); go('/notifications/' + c.id); }} />`}</div></${Panel}>
      ${current && html`<${Channel} key=${current.id} channel=${current} info=${info(current.kind)} events=${events} onClose=${() => go('/notifications')} onChange=${from.reload} />`}`;
  }}</${Load}>`;
}

function Sent({ from }) {
  const [channel, setChannel] = useQuery('channel');
  const [limit, setLimit] = useState(100);
  const log = useApi(`/api/admin/notifications/log?limit=${limit}&channel=${encodeURIComponent(channel)}`, { every: 15000 });
  const names = from.data?.events || [];
  const columns = [
    { key: 'at', label: 'When', cell: (e) => html`<span title=${when(e.at)}>${ago(e.at)}</span>`, sort: (e) => e.at },
    { key: 'title', label: 'Message', cell: (e) => html`<${Cell} title=${e.title} sub=${[names.find((n) => n.kind === e.kind)?.label, e.error].filter(Boolean).join(' · ')} />` },
    { key: 'channel', label: 'Channel', cell: (e) => e.channel, sort: (e) => e.channel, hide: 'phone' },
    { key: 'ok', label: 'Result', cell: (e) => html`<${Badge} tone=${e.ok ? 'ok' : 'bad'}>${e.ok ? 'Sent' : 'Failed'}</${Badge}>` },
  ];
  return html`<div class="toolbar"><${Select} aria-label="Channel" value=${channel} onChange=${setChannel} options=${[['', 'All channels'], ...(from.data?.channels || []).map((c) => [c.id, c.name])]} /></div>
    <${Panel} flush><${Load} from=${log} rows=${6}>${({ entries }) => html`<${Table} columns=${columns} rows=${entries || []} empty=${html`<${Empty} icon="notifications" title="Nothing sent yet" action=${html`<${Btn} href="/notifications">See channels</${Btn}>`}>Messages and test messages are listed here.</${Empty}>`} />
      ${entries?.length >= limit && limit < 500 && html`<div class="pager"><${Btn} small onClick=${() => setLimit(500)}>Show older messages</${Btn}></div>`}`}</${Load}></${Panel}>`;
}

export default function Notifications({ tab, rest }) {
  const from = useApi('/api/admin/notifications', { every: 30000 });
  return html`<${Page} title="Notifications" tabs=${tabsOf('/notifications')} stale=${from.stale}>
    ${tab === 'log' ? html`<${Sent} from=${from} />` : html`<${Channels} from=${from} open=${rest[0]} />`}</${Page}>`;
}
