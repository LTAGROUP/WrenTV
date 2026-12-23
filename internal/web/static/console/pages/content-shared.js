// What the Collections and Home screens pages share: who something is for,
// when it shows, a live preview request and a strip of posters.
import { html, useState, useEffect, useRef, useApi, post, img } from '../lib.js';
import { Field, Select, Chips, Input, Poster } from '../kit.js';

export function useViewers() {
  const r = useApi('/api/admin/viewers');
  return (r.data || []).map((v) => ({ id: v.userId, name: v.name, admin: v.admin }));
}

export function Audience({ value, onChange, viewers }) {
  const mode = value?.mode || 'everyone';
  return html`<div class="fields">
    <${Field} label="Who sees it"><${Select} value=${mode} onChange=${(m) => onChange(m === 'everyone' ? null : { mode: m, userIds: value?.userIds || [] })} options=${[['everyone', 'Everyone'], ['only', 'Only these viewers'], ['except', 'Everyone except']]} /></${Field}>
    ${mode !== 'everyone' && (viewers.length ? html`<${Chips} value=${value.userIds || []} onChange=${(userIds) => onChange({ mode, userIds })} options=${viewers.map((v) => [v.id, v.name])} />` : html`<small>No viewers yet.</small>`)}</div>`;
}

const WINDOWS = [['|', 'All year'], ['10-01|10-31', 'October (Halloween)'], ['11-01|11-30', 'November (Thanksgiving)'], ['12-01|12-31', 'December (holidays)'], ['02-01|02-14', 'Valentine\'s'], ['06-01|08-31', 'Summer'], ['custom', 'Custom dates']];
const okDate = (d) => /^(0[1-9]|1[0-2])-(0[1-9]|[12]\d|3[01])$/.test(d);
export const datesProblem = (from, until) => (!from && !until ? '' : okDate(from) && okDate(until) ? '' : 'Give both dates as month-day, like 10-01');

export function DateWindow({ from = '', until = '', onChange, label = 'When it shows' }) {
  const key = `${from}|${until}`;
  const [custom, setCustom] = useState(false);
  const preset = WINDOWS.some(([k]) => k === key);
  const value = custom || !preset ? 'custom' : key;
  return html`<div class="fields">
    <${Field} label=${label}><${Select} value=${value} onChange=${(v) => { setCustom(v === 'custom'); if (v !== 'custom') onChange(...v.split('|')); }} options=${WINDOWS} /></${Field}>
    ${value === 'custom' && html`<div class="fields two"><${Field} label="From" hint="Month and day, like 10-01"><${Input} value=${from} maxlength="5" placeholder="10-01" onInput=${(v) => onChange(v, until)} /></${Field}>
      <${Field} label="Until" hint="Can run into January" error=${datesProblem(from, until)}><${Input} value=${until} maxlength="5" placeholder="10-31" onInput=${(v) => onChange(from, v)} /></${Field}></div>`}</div>`;
}

// usePreview posts body whenever it settles on something new, keeping the
// last answer on screen meanwhile. A null body means there's nothing to ask.
export function usePreview(path, body, wait = 500) {
  const [s, set] = useState({ data: null, error: null, busy: !!body });
  const seq = useRef(0);
  const key = body ? path + JSON.stringify(body) : '';
  const [again, setAgain] = useState(0);
  useEffect(() => {
    const n = ++seq.current;
    if (!key) { set({ data: null, error: null, busy: false }); return; }
    set((o) => ({ ...o, busy: true }));
    const t = setTimeout(() => post(path, body).then(
      (data) => n === seq.current && set({ data, error: null, busy: false }),
      (error) => n === seq.current && set({ data: null, error, busy: false })), s.data || s.error ? wait : 0);
    return () => clearTimeout(t);
  }, [key, again]);
  return { ...s, retry: () => setAgain((x) => x + 1) };
}

export const Strip = ({ list }) => html`<div class="strip">${list.map((v) => html`<span class=${'strip-item' + (v.missing ? ' missing' : '')} title=${v.title + (v.missing ? ' (not in your library)' : '')}><${Poster} path=${v.posterPath} title=${v.title} w=${74} /><span class="sr-only">${v.title}</span></span>`)}</div>`;
export const art = (path, size = 'w780') => img(path, size);
