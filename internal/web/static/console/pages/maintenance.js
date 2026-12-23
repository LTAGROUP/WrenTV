// The server's upkeep: the jobs it runs and when, its backups, and restarting.
import { html, useState, useRef, useEffect, useMemo, useApi, api, post, patch, del, act, download, toast, ago, until, when, bytes } from '../lib.js';
import { Page, Panel, Btn, Badge, Load, Empty, Field, Input, Select, Toggle, Table, Cell, Menu, Note, SaveBar, useForm, ask } from '../kit.js';
import { tabsOf } from '../nav.js';

// ---------- restart ----------

async function restartNow() {
  if (!(await ask({ title: 'Restart the server now?', text: 'Anything playing stops. The server is back in a minute or so.', ok: 'Restart now', danger: true }))) return;
  return act(() => post('/api/admin/restart', { whenIdle: false }), 'Restarting');
}

function Restart() {
  const from = useApi('/api/admin/restart', { every: 5000 });
  const whenIdle = () => act(() => post('/api/admin/restart', { whenIdle: true }), (r) => (r.waiting ? 'The server restarts when nobody is watching' : 'Restarting')).then(from.reload);
  return html`<${Panel} title="Restart"><${Load} from=${from} rows=${1}>${({ canRestart, waiting }) => !canRestart
    ? html`<p class="muted">This server can't restart itself. Stop and start it where it runs.</p>`
    : waiting
      ? html`<${Note} action=${html`<${Btn} small onClick=${() => act(() => del('/api/admin/restart'), 'Restart cancelled').then(from.reload)}>Cancel restart</${Btn}>`}>Waiting for playback to finish, then restarting. After six hours it restarts anyway.</${Note}>`
      : html`<div class="actions"><${Btn} icon="clock" onClick=${whenIdle}>Restart when nobody is watching</${Btn}>
          <${Btn} kind="danger" icon="refresh" onClick=${() => restartNow().then(from.reload)}>Restart now</${Btn}></div>`}</${Load}></${Panel}>`;
}

// ---------- tasks ----------

const HOURS = Array.from({ length: 24 }, (_, h) => [h, new Date(2000, 0, 1, h).toLocaleTimeString([], { hour: 'numeric' })]);
const every = (s) => (!s ? '' : s === 86400 ? 'Daily' : s === 604800 ? 'Weekly' : s % 3600 === 0 ? `Every ${s / 3600} h` : `Every ${Math.round(s / 60)} min`);

function Task({ t, run }) {
  const failed = !!t.lastStarted && !t.running && !t.ok;
  const last = t.running ? 'Running now' : t.lastStarted ? `${failed ? 'Failed' : 'Ran'} ${ago(t.lastEnded || t.lastStarted).toLowerCase()}` : t.canRun ? 'Not run yet' : '';
  const due = t.nextDue ? (t.nextDue <= Date.now() / 1000 ? (t.heavy ? 'Due in the next quiet hours' : 'Due now') : `Next ${until(t.nextDue)}`) : every(t.everySec);
  return html`<div class="line"><i class=${'dot ' + (t.running ? 'live' : failed ? 'bad' : t.lastStarted ? 'ok' : 'off')}></i>
    <div class="grow"><b>${t.label}</b><small>${t.description}</small>
      <small class=${failed ? 'down' : ''}>${[last, !t.running && t.message, !t.running && t.canRun && due].filter(Boolean).join(' · ')}</small></div>
    ${t.canRun && html`<${Btn} small busy=${t.running} title=${`Run ${t.label} now`} onClick=${() => run(t)}>${t.running ? 'Running' : 'Run now'}</${Btn}>`}</div>`;
}

function Quiet({ hours, onSaved }) {
  // Polling brings a new object every time; only a change of value may reset the form.
  const saved = useMemo(() => ({ startHour: hours.startHour, endHour: hours.endHour, waitForIdle: hours.waitForIdle }), [hours.startHour, hours.endHour, hours.waitForIdle]);
  const form = useForm(saved, async (changed) => { await patch('/api/admin/maintenance', changed); await onSaved(); });
  const v = form.value;
  return html`<${Panel} title="Quiet hours" sub="When the heavy jobs run">
    <${Field} row label="From"><${Select} value=${v.startHour} options=${HOURS} onChange=${(h) => form.set('startHour', h)} /></${Field}>
    <${Field} row label="Until" hint=${v.startHour === v.endHour ? 'The same as the start: any time of day.' : 'The server’s own time zone.'}><${Select} value=${v.endHour} options=${HOURS} onChange=${(h) => form.set('endHour', h)} /></${Field}>
    <${Field} row label="Wait until nobody is watching" hint="Heavy jobs hold off while anything plays."><${Toggle} label="Wait until nobody is watching" value=${v.waitForIdle} onChange=${(x) => form.set('waitForIdle', x)} /></${Field}>
  </${Panel}><${SaveBar} form=${form} />`;
}

function Tasks() {
  const [fast, setFast] = useState(false);
  const from = useApi('/api/admin/maintenance', { every: fast ? 2000 : 15000 });
  useEffect(() => setFast(!!from.data?.tasks.some((t) => t.running)), [from.data]);
  const run = async (t) => { if (await act(() => post(`/api/admin/maintenance/${t.name}/run`), `${t.label} started`)) { setFast(true); await from.reload(); } };
  return html`<${Load} from=${from} rows=${6}>${(d) => html`
    ${d.busy && d.window.waitForIdle && html`<${Note}>Someone is watching, so the heavy jobs are waiting.</${Note}>`}
    <${Panel} title="Jobs" flush>${d.tasks.map((t) => html`<${Task} key=${t.name} t=${t} run=${run} />`)}</${Panel}>
    <${Quiet} hours=${d.window} onSaved=${from.reload} />`}</${Load}><${Restart} />`;
}

// ---------- backups ----------

const RESTORE = 'The database and settings go back to how they were then: accounts, watch history, libraries and settings changed since are lost. Your media files are not touched. It happens at the next restart, and what you have now is kept so you can undo it.';

function Schedule({ d, onSaved }) {
  // The folder as typed lives in the settings; the list only says where it ends up.
  const settings = useApi('/api/admin/settings');
  const dir = settings.data?.backup?.dir ?? '';
  const saved = useMemo(() => ({ enabled: d.enabled, keep: d.keep, dir }), [d.enabled, d.keep, dir]);
  const form = useForm(saved, async (changed) => {
    await patch('/api/admin/settings', { backup: changed });
    await Promise.all([onSaved(), settings.reload()]);
  });
  const [more, setMore] = useState(false);
  return html`<${Panel} title="Automatic backups">
    <${Field} row label="Back up every night"><${Toggle} label="Back up every night" value=${form.value.enabled} onChange=${(v) => form.set('enabled', v)} /></${Field}>
    <${Field} row label="How many to keep" hint="The oldest is removed first." error=${form.errors['backup.keep']}><${Input} type="number" min="1" max="365" suffix="copies" ...${form.bind('keep')} /></${Field}>
    ${more || dir ? html`<${Field} row label="Backup folder" hint=${`Now: ${d.dir}. Blank uses the server's own data folder.`} error=${form.errors['backup.dir']}><${Input} ...${form.bind('dir')} placeholder="Full path to a folder" disabled=${!settings.data} /></${Field}>`
      : html`<${Btn} kind="ghost" small onClick=${() => setMore(true)}>More options</${Btn}>`}
  </${Panel}><${SaveBar} form=${form} />`;
}

function Backups() {
  const from = useApi('/api/admin/backups', { every: 15000 });
  const file = useRef(null);
  const [uploading, setUploading] = useState(false);
  const make = () => act(() => post('/api/admin/backups'), 'Backup made').then(from.reload);
  const upload = async (e) => {
    const f = e.target.files[0];
    e.target.value = '';
    if (!f) return;
    const form = new FormData();
    form.append('file', f);
    setUploading(true);
    await act(() => api('/api/admin/backups/upload', { method: 'POST', form }), 'Backup uploaded. Choose Restore on it to use it.');
    setUploading(false);
    from.reload();
  };
  // After a restore is staged, only the restart is left to do.
  const staged = async (canRestart) => {
    await from.reload();
    if (!canRestart) return toast('Ready. Stop and start the server to finish.');
    if (await ask({ title: 'Restart to finish?', text: 'The restore happens when the server restarts. Anything playing stops.', ok: 'Restart now', cancel: 'Later', danger: true })) await act(() => post('/api/admin/restart', { whenIdle: false }), 'Restarting');
  };
  const restore = async (b) => {
    if (!(await ask({ title: `Restore the backup from ${when(b.at)}?`, text: RESTORE, ok: 'Restore', danger: true }))) return;
    const r = await act(() => post(`/api/admin/backups/${encodeURIComponent(b.name)}/restore`));
    if (r) await staged(r.canRestart);
  };
  const undo = async () => {
    if (!(await ask({ title: 'Undo the last restore?', text: 'The server goes back to how it was just before the restore. Changes made since then are lost. It happens at the next restart.', ok: 'Undo restore', danger: true }))) return;
    const r = await act(() => post('/api/admin/backups/undo'));
    if (r) await staged(r.canRestart);
  };
  const remove = async (b) => {
    if (!(await ask({ title: 'Delete this backup?', text: `${b.name} is deleted for good.`, ok: 'Delete backup', danger: true }))) return;
    await act(() => del(`/api/admin/backups/${encodeURIComponent(b.name)}`), 'Backup deleted');
    from.reload();
  };
  const save = (b) => act(() => download(`/api/admin/backups/${encodeURIComponent(b.name)}/download`, b.name), 'Backup downloaded');
  const columns = [
    { key: 'at', label: 'Made', cell: (b) => html`<${Cell} title=${when(b.at)} sub=${b.name} />`, sort: (b) => b.at },
    { key: 'size', label: 'Size', cell: (b) => bytes(b.size), sort: (b) => b.size, align: 'right', hide: 'phone' },
    { key: 'version', label: 'Version', cell: (b) => html`${b.version || '–'} ${b.uploaded && html`<${Badge}>Uploaded</${Badge}>`}`, hide: 'tablet' },
    { key: 'do', label: '', align: 'right', cell: (b) => html`<${Menu} title=${`Actions for the backup from ${when(b.at)}`} items=${[{ label: 'Download', icon: 'download', onClick: () => save(b) }, { label: 'Restore', icon: 'refresh', onClick: () => restore(b) }, { label: 'Delete', icon: 'trash', danger: true, onClick: () => remove(b) }]} />` },
  ];
  return html`<${Load} from=${from} rows=${4}>${(d) => html`
    ${d.restore.pending && html`<${Note} tone="warn" action=${html`<div class="actions"><${Btn} small kind="ghost" onClick=${() => act(() => del('/api/admin/backups/pending'), 'Restore cancelled').then(from.reload)}>Cancel restore</${Btn}>${d.canRestart && html`<${Btn} small onClick=${restartNow}>Restart now</${Btn}>`}</div>`}>A restore is waiting. It happens at the next restart.</${Note}>`}
    ${!d.restore.pending && d.restore.canUndo && html`<${Note} action=${html`<${Btn} small onClick=${undo}>Undo restore</${Btn}>`}>This server was restored from a backup. What it had before is still kept.</${Note}>`}
    <div class="toolbar"><${Btn} kind="primary" icon="backup" onClick=${make}>Back up now</${Btn}><${Btn} icon="upload" busy=${uploading} onClick=${() => file.current.click()}>Upload backup</${Btn}>
      <input ref=${file} type="file" accept=".zip,application/zip" hidden onChange=${upload} /></div>
    <${Panel} title="Backups" sub="The database and settings, not your media" flush><${Table} columns=${columns} rows=${[...d.backups].sort((a, b) => b.at - a.at)} keyOf=${(b) => b.name}
      empty=${html`<${Empty} icon="backup" title="No backups yet">Make one now, and keep a copy somewhere else.</${Empty}>`} /></${Panel}>
    <${Schedule} d=${d} onSaved=${from.reload} />`}</${Load}>`;
}

export default function Maintenance({ tab }) {
  return html`<${Page} title="Maintenance" tabs=${tabsOf('/maintenance')}>${tab === 'backups' ? html`<${Backups} />` : html`<${Tasks} />`}</${Page}>`;
}
