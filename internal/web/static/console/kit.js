// The console's components. Pages compose these and add as little CSS of
// their own as they can, so every page reads as one product.
import { html, useState, useEffect, useRef, useMemo, useRoute, useLayoutEffect, go, setGuard, toasts, act, cls, store, render, state } from './lib.js';
import { Icon, Logo } from './icons.js';
export { Icon, Logo };

// ---------- page frame ----------

// tabs: [{path, label, count}] each a real address; the active one is matched exactly.
export function Page({ title, sub, actions, tabs, children, wide, stale }) {
  const { path } = useRoute();
  useEffect(() => { document.title = `${title} · ${state.server?.name || 'Wren TV'}`; }, [title]);
  return html`<div class=${cls('page', wide && 'wide')}>
    <header class="page-head"><div><h1>${title}</h1>${sub && html`<p>${sub}</p>`}</div>
      <div class="actions">${stale && html`<${Badge} tone="warn">Can't refresh. Showing the last update.</${Badge}>`}${actions}</div></header>
    ${tabs && html`<nav class="tabs" aria-label=${title}>${tabs.map((t) => html`<a href=${t.path} class=${path === t.path ? 'on' : ''} aria-current=${path === t.path ? 'page' : null}>${t.label}${t.count ? html`<span class="count">${t.count}</span>` : ''}</a>`)}</nav>`}
    <div class="page-body">${children}</div></div>`;
}

export const Panel = ({ title, sub, icon, actions, children, flush, class: c, href }) => html`<section class=${cls('panel', flush && 'flush', c)}>
  ${(title || actions) && html`<header><div class="ttl">${icon && html`<${Icon} name=${icon} size=${16} />`}<h2>${href ? html`<a href=${href}>${title}<${Icon} name="right" size=${14} /></a>` : title}</h2>${sub && html`<span class="sub">${sub}</span>`}</div>
    ${actions && html`<div class="actions">${actions}</div>`}</header>`}<div class="panel-body">${children}</div></section>`;

export const Grid = ({ cols = 2, children, class: c }) => html`<div class=${cls('grid', 'c' + cols, c)}>${children}</div>`;
export const Stack = ({ gap = 16, children, class: c }) => html`<div class=${cls('stack', c)} style=${{ gap: gap + 'px' }}>${children}</div>`;

export const Kpi = ({ label, value, note, tone, delta }) => html`<div class="kpi"><span class="label">${label}</span><span class=${cls('value', tone)}>${value}</span>
  ${(note || delta != null) && html`<span class="note">${delta != null && html`<b class=${delta >= 0 ? 'up' : 'down'}>${delta >= 0 ? '+' : ''}${Math.round(delta)}%</b> `}${note}</span>`}</div>`;
export const Kpis = ({ children }) => html`<div class="kpis">${children}</div>`;

// ---------- status ----------

const STATES = { ok: ['ok', 'Working'], degraded: ['warn', 'Needs a look'], down: ['bad', 'Down'], off: ['off', 'Off'], unknown: ['off', 'Not checked'], unchecked: ['off', 'Not checked'], live: ['live', 'Live'] };
export const Status = ({ state: s = 'unknown', label }) => { const [tone, text] = STATES[s] || ['off', s]; return html`<span class=${'status ' + tone}><i></i>${label ?? text}</span>`; };
export const Badge = ({ tone = '', children, title }) => html`<span class=${cls('badge', tone)} title=${title}>${children}</span>`;
export const Dot = ({ state: s = 'unknown' }) => html`<i class=${'dot ' + (STATES[s] || ['off'])[0]}></i>`;
export const Progress = ({ value = 0, buffered, tone, label }) => html`<div class=${cls('progress', tone)} role="progressbar" aria-label=${label || 'Progress'} aria-valuenow=${Math.round(value)} aria-valuemin="0" aria-valuemax="100">
  ${buffered != null && html`<i class="buf" style=${{ width: Math.min(100, buffered) + '%' }}></i>`}<i style=${{ width: Math.min(100, Math.max(0, value)) + '%' }}></i></div>`;
export const Avatar = ({ name = '?', size = 32 }) => { let n = 0; for (const c of name) n = (n * 31 + c.charCodeAt(0)) % 360; return html`<span class="avatar" title=${name} style=${{ width: size + 'px', height: size + 'px', fontSize: size * 0.42 + 'px', background: `hsl(${n} 28% 32%)` }}>${(name[0] || '?').toUpperCase()}</span>`; };
export const Poster = ({ path, title = '', w = 46, size = 'w185', class: c }) => { const [bad, setBad] = useState(false); useEffect(() => setBad(false), [path]); return html`<span class=${cls('poster', c)} style=${{ width: w + 'px' }}>${path && !bad ? html`<img src=${`/api/images/${size}/${path.replace(/^\//, '')}`} alt="" loading="lazy" onError=${() => setBad(true)} />` : html`<b>${title.slice(0, 1)}</b>`}</span>`; };

// ---------- loading, empty and failed ----------

export const Skeleton = ({ rows = 4, h = 52 }) => html`<div class="skel" aria-busy="true" aria-label="Loading">${Array.from({ length: rows }, () => html`<i style=${{ height: h + 'px' }}></i>`)}</div>`;
export const Empty = ({ icon = 'info', title, children, action }) => html`<div class="empty"><span><${Icon} name=${icon} size=${22} /></span><b>${title}</b>${children && html`<p>${children}</p>`}${action}</div>`;
export const Failed = ({ error, retry }) => html`<div class="empty bad"><span><${Icon} name="problems" size=${22} /></span><b>${error?.status ? 'This couldn\'t be loaded' : 'Can\'t reach the server'}</b><p>${error?.message}</p>${retry && html`<${Btn} onClick=${retry}>Try again</${Btn}>`}</div>`;
// Load wraps a useApi result: skeleton, failure or the content.
export const Load = ({ from, rows, h, children }) => from.data !== undefined && from.data !== null ? children(from.data) : from.error ? html`<${Failed} error=${from.error} retry=${from.reload} />` : html`<${Skeleton} rows=${rows} h=${h} />`;
export const Note = ({ tone = '', icon, children, action }) => html`<div class=${cls('note-box', tone)}><${Icon} name=${icon || (tone === 'bad' || tone === 'warn' ? 'problems' : 'info')} size=${18} /><div>${children}</div>${action}</div>`;

// ---------- buttons and fields ----------

export function Btn({ kind = '', icon, children, onClick, href, small, disabled, title, type = 'button', class: c, busy: b }) {
  const [busy, setBusy] = useState(false);
  const live = useRef(true);
  useEffect(() => () => { live.current = false; }, []);
  const inner = html`${busy || b ? html`<span class="spin"></span>` : icon && html`<${Icon} name=${icon} size=${small ? 15 : 17} />`}${children && html`<span>${children}</span>`}`;
  const k = cls('btn', kind, small && 'small', !children && 'square', c);
  if (href) return html`<a class=${k} href=${href} title=${title} aria-label=${!children ? title : null}>${inner}</a>`;
  return html`<button type=${type} class=${k} disabled=${disabled || busy || b} title=${title} aria-label=${!children ? title : null}
    onClick=${onClick && (async (e) => { const r = onClick(e); if (r?.then) { setBusy(true); try { await r; } finally { live.current && setBusy(false); } } })}>${inner}</button>`;
}
let ids = 0;
export function Field({ label, hint, error, children, row }) {
  const id = useMemo(() => 'f' + ++ids, []);
  const child = Array.isArray(children) ? children.find((c) => c?.type) : children;
  if (child?.props && !child.props.id) child.props.id = id;
  return html`<div class=${cls('field', row && 'row', error && 'bad')}><div class="lab"><label for=${id}>${label}</label>${hint && html`<small>${hint}</small>`}</div><div class="ctl">${children}${error && html`<small class="err">${error}</small>`}</div></div>`;
}
export const Input = ({ value, onInput, type = 'text', suffix, ...rest }) => html`<span class=${cls('input', suffix && 'has-suffix')}><input type=${type} value=${value ?? ''} onInput=${(e) => onInput?.(type === 'number' ? (e.target.value === '' ? '' : Number(e.target.value)) : e.target.value)} ...${rest} />${suffix && html`<em>${suffix}</em>`}</span>`;
// A secret the server never sends back: blank keeps the saved one.
export const Secret = ({ saved, value, onInput, ...rest }) => html`<${Input} type="password" autocomplete="new-password" value=${value} onInput=${onInput} placeholder=${saved ? 'Saved. Type to replace it.' : ''} ...${rest} />`;
// options: [value, label] pairs or plain strings
export const Select = ({ value, onChange, options, ...rest }) => html`<span class="select"><select value=${value} onChange=${(e) => onChange(options.map((o) => (Array.isArray(o) ? o[0] : o)).find((v) => String(v) === e.target.value))} ...${rest}>${options.map((o) => { const [v, l] = Array.isArray(o) ? o : [o, o]; return html`<option value=${v} selected=${String(v) === String(value)}>${l}</option>`; })}</select><${Icon} name="down" size=${14} /></span>`;
export const Toggle = ({ value, onChange, label, disabled, id }) => html`<button type="button" id=${id} role="switch" class=${cls('toggle', value && 'on')} aria-checked=${!!value} aria-label=${label} disabled=${disabled} onClick=${() => onChange(!value)}><i></i></button>`;
export const Segmented = ({ value, onChange, options, label }) => html`<div class="segmented" role="group" aria-label=${label}>${options.map((o) => { const [v, l] = Array.isArray(o) ? o : [o, o]; return html`<button type="button" aria-pressed=${String(v) === String(value)} class=${String(v) === String(value) ? 'on' : ''} onClick=${() => onChange(v)}>${l}</button>`; })}</div>`;
export const Chips = ({ value = [], onChange, options }) => html`<div class="chips">${options.map((o) => { const [v, l] = Array.isArray(o) ? o : [o, o]; const on = value.includes(v); return html`<button type="button" aria-pressed=${on} class=${cls('chip', on && 'on')} onClick=${() => onChange(on ? value.filter((x) => x !== v) : [...value, v])}>${l}</button>`; })}</div>`;
export function Words({ value = [], onChange, placeholder = 'Type and press Enter', id }) {
  const [t, setT] = useState('');
  const add = () => { const n = t.split(',').map((s) => s.trim()).filter((s) => s && !value.includes(s)); if (n.length) onChange([...value, ...n]); setT(''); };
  return html`<div class="words">${value.map((w) => html`<span class="chip on">${w}<button type="button" aria-label=${'Remove ' + w} onClick=${() => onChange(value.filter((x) => x !== w))}><${Icon} name="close" size=${12} /></button></span>`)}
    <input id=${id} value=${t} placeholder=${value.length ? '' : placeholder} onInput=${(e) => setT(e.target.value)} onBlur=${add} onKeyDown=${(e) => { if (e.key === 'Enter') { e.preventDefault(); add(); } if (e.key === 'Backspace' && !t && value.length) onChange(value.slice(0, -1)); }} /></div>`;
}
export function Search({ value, onInput, placeholder = 'Search' }) {
  const [t, setT] = useState(value || '');
  useEffect(() => setT(value || ''), [value]);
  useEffect(() => { if (t === (value || '')) return; const h = setTimeout(() => onInput(t), 250); return () => clearTimeout(h); }, [t]);
  return html`<span class="input search"><${Icon} name="search" size=${16} /><input type="search" aria-label=${placeholder} placeholder=${placeholder} value=${t} onInput=${(e) => setT(e.target.value)} /></span>`;
}

// ---------- choosing a service ----------

// A tile per choice with its logo; what's needed next opens underneath.
export const Tiles = ({ children }) => html`<div class="tiles">${children}</div>`;
export const Tile = ({ id, name, note, on, onClick, connected }) => html`<button type="button" class=${cls('tile', on && 'on')} aria-pressed=${!!on} onClick=${onClick}><${Logo} id=${id} name=${name} size=${46} /><b>${name}</b>${note && html`<small>${note}</small>`}${connected && html`<span class="tick" title="Connected"><${Icon} name="check" size=${12} /></span>`}</button>`;

// ---------- lists ----------

// columns: [{key, label, cell(row), align, sort(row), hide: 'phone'|'tablet'}]
export function Table({ columns, rows, onRow, empty, keyOf = (r) => r.id, sortBy }) {
  const [sort, setSort] = useState(sortBy || null); // [key, dir]
  const shown = useMemo(() => {
    const c = sort && columns.find((x) => x.key === sort[0]);
    if (!c?.sort) return rows;
    return [...rows].sort((a, b) => { const x = c.sort(a), y = c.sort(b); return (x > y ? 1 : x < y ? -1 : 0) * sort[1]; });
  }, [rows, sort]);
  if (!rows.length) return empty || html`<${Empty} title="Nothing here yet" />`;
  return html`<div class="table-wrap"><table class=${cls('table', onRow && 'click')}><thead><tr>${columns.map((c) => html`<th class=${cls(c.align, c.hide && 'hide-' + c.hide)} aria-sort=${sort?.[0] === c.key ? (sort[1] > 0 ? 'ascending' : 'descending') : null}>${c.sort
    ? html`<button type="button" onClick=${() => setSort(sort?.[0] === c.key ? [c.key, -sort[1]] : [c.key, -1])}>${c.label}${sort?.[0] === c.key && html`<${Icon} name=${sort[1] > 0 ? 'up' : 'down'} size=${12} />`}</button>` : c.label}</th>`)}</tr></thead>
    <tbody>${shown.map((r) => html`<tr key=${keyOf(r)} tabindex=${onRow ? 0 : null} onClick=${onRow && ((e) => !e.target.closest('button,a,input,select') && onRow(r))} onKeyDown=${onRow && ((e) => e.key === 'Enter' && e.target === e.currentTarget && onRow(r))}>${columns.map((c) => html`<td class=${cls(c.align, c.hide && 'hide-' + c.hide)}>${c.cell ? c.cell(r) : r[c.key]}</td>`)}</tr>`)}</tbody></table></div>`;
}
export const Pager = ({ page, pages, onPage }) => pages > 1 ? html`<div class="pager"><${Btn} small icon="left" title="Previous page" disabled=${page <= 1} onClick=${() => onPage(page - 1)} /><span>Page ${page} of ${pages}</span><${Btn} small icon="right" title="Next page" disabled=${page >= pages} onClick=${() => onPage(page + 1)} /></div>` : null;
// Title block for a row: art or logo, a name and a quiet second line.
export const Cell = ({ lead, title, sub, mono }) => html`<div class="cell">${lead}<div><b class=${mono ? 'mono' : ''}>${title}</b>${sub && html`<small>${sub}</small>`}</div></div>`;
// A line in a settings-like list.
export const Row = ({ lead, title, sub, children, href, onClick, state: s }) => { const inner = html`${lead}${s && html`<${Dot} state=${s} />`}<div class="grow"><b>${title}</b>${sub && html`<small>${sub}</small>`}</div>${children}${(href || onClick) && html`<${Icon} name="right" size=${16} class="chev" />`}`; return href ? html`<a class="line" href=${href}>${inner}</a>` : onClick ? html`<button type="button" class="line" onClick=${onClick}>${inner}</button>` : html`<div class="line">${inner}</div>`; };
export const Facts = ({ items }) => html`<dl class="facts">${items.filter((i) => i && i[1] != null && i[1] !== '' && i[1] !== false).map(([k, v]) => html`<div><dt>${k}</dt><dd>${v}</dd></div>`)}</dl>`;
// Drag (or arrow keys on the handle) to reorder. render(item, handle)
export function Sortable({ items, keyOf = (i) => i.id, onOrder, children: draw }) {
  const [list, setList] = useState(items); const drag = useRef(null);
  useEffect(() => { if (!drag.current) setList(items); }, [items]);
  const move = (from, to) => { if (to < 0 || to >= list.length || from === to) return list; const n = [...list]; n.splice(to, 0, n.splice(from, 1)[0]); setList(n); return n; };
  return html`<div class="sortable">${list.map((it, i) => html`<div key=${keyOf(it)} class="sort-item" onDragOver=${(e) => { if (drag.current == null) return; e.preventDefault(); if (drag.current !== i) { move(drag.current, i); drag.current = i; } }}>
    ${draw(it, html`<button type="button" class="handle" draggable="true" aria-label="Drag, or use the arrow keys, to reorder" onDragStart=${(e) => { drag.current = i; e.dataTransfer.effectAllowed = 'move'; }} onDragEnd=${() => { drag.current = null; onOrder(list); }}
      onKeyDown=${(e) => { const d = e.key === 'ArrowUp' ? -1 : e.key === 'ArrowDown' ? 1 : 0; if (d) { e.preventDefault(); onOrder(move(i, i + d)); } }}><${Icon} name="drag" size=${16} /></button>`, i)}</div>`)}</div>`;
}

// ---------- layers ----------

function useLayer(onClose) {
  const box = useRef(null);
  useLayoutEffect(() => {
    const before = document.activeElement;
    const el = box.current;
    (el.querySelector('[autofocus], .layer-body input, .layer-body select, .layer-body textarea') || el).focus({ preventScroll: true });
    const key = (e) => {
      if (document.querySelector('.layer:last-of-type') !== el.closest('.layer') && [...document.querySelectorAll('.layer')].pop() !== el.closest('.layer')) return;
      if (e.key === 'Escape') { e.stopPropagation(); onClose(); }
      if (e.key !== 'Tab') return;
      const f = [...el.querySelectorAll('button:not([disabled]),a[href],input:not([disabled]),select,textarea,[tabindex="0"]')].filter((x) => x.offsetParent);
      if (!f.length) return;
      if (e.shiftKey && (document.activeElement === f[0] || document.activeElement === el)) { e.preventDefault(); f.at(-1).focus(); } else if (!e.shiftKey && document.activeElement === f.at(-1)) { e.preventDefault(); f[0].focus(); }
    };
    document.addEventListener('keydown', key);
    return () => { document.removeEventListener('keydown', key); before?.focus?.({ preventScroll: true }); };
  }, []);
  return box;
}
// Details open beside the list, which keeps its place.
export function Drawer({ title, sub, lead, onClose, children, footer, wide }) {
  const box = useLayer(onClose);
  return html`<div class="layer"><div class="scrim" onMouseDown=${onClose}></div><aside class=${cls('drawer', wide && 'wide')} ref=${box} tabindex="-1" role="dialog" aria-modal="true" aria-label=${title}>
    <header>${lead}<div class="grow"><h2>${title}</h2>${sub && html`<p>${sub}</p>`}</div><${Btn} kind="ghost" icon="close" title="Close" onClick=${() => onClose()} /></header>
    <div class="layer-body">${children}</div>${footer && html`<footer>${footer}</footer>`}</aside></div>`;
}
export function Dialog({ title, onClose, children, footer }) {
  const box = useLayer(onClose);
  return html`<div class="layer center"><div class="scrim" onMouseDown=${onClose}></div><div class="dialog" ref=${box} tabindex="-1" role="dialog" aria-modal="true" aria-label=${title}><h2>${title}</h2><div class="layer-body">${children}</div>${footer && html`<footer>${footer}</footer>`}</div></div>`;
}
const asks = store(null);
// const ok = await ask({title, text, ok: 'Remove', danger: true}); with input: resolves to the text.
export const ask = (o) => new Promise((resolve) => asks.set({ ...o, resolve }));
export function Asks() {
  const a = asks.use();
  const [t, setT] = useState('');
  useEffect(() => setT(a?.value || ''), [a]);
  if (!a) return null;
  const end = (v) => { asks.set(null); a.resolve(v); };
  return html`<${Dialog} title=${a.title} onClose=${() => end(null)} footer=${html`<${Btn} kind="ghost" onClick=${() => end(null)}>${a.cancel || 'Cancel'}</${Btn}><${Btn} kind=${a.danger ? 'danger' : 'primary'} onClick=${() => end(a.input ? t : true)}>${a.ok || 'OK'}</${Btn}>`}>
    ${a.text && html`<p class="muted">${a.text}</p>`}${a.input && html`<${Input} value=${t} onInput=${setT} placeholder=${a.input} autofocus onKeyDown=${(e) => e.key === 'Enter' && end(t)} />`}</${Dialog}>`;
}
// The list opens in the browser's top layer: a table or panel that scrolls
// would cut it off.
function placeMenu(box, list) {
  const b = box.getBoundingClientRect(), h = list.offsetHeight, w = list.offsetWidth, gap = 4, edge = 8;
  const below = b.bottom + gap + h <= innerHeight - edge || b.top - gap - h < edge;
  list.style.top = Math.max(edge, below ? Math.min(b.bottom + gap, innerHeight - h - edge) : b.top - gap - h) + 'px';
  list.style.left = Math.max(edge, Math.min(b.right - w, innerWidth - w - edge)) + 'px';
}
export function Menu({ items, title = 'More' }) {
  const [open, setOpen] = useState(false); const box = useRef(null), list = useRef(null);
  useLayoutEffect(() => {
    if (!open) return;
    list.current.showPopover?.(); placeMenu(box.current, list.current);
    // It would stay behind when what it belongs to moves.
    const off = (e) => { if (!list.current?.contains(e.target)) setOpen(false); };
    addEventListener('scroll', off, true); addEventListener('resize', off);
    return () => { removeEventListener('scroll', off, true); removeEventListener('resize', off); };
  }, [open]);
  useEffect(() => { if (!open) return; const off = (e) => { if (e.type === 'keydown' ? e.key === 'Escape' : !box.current?.contains(e.target)) { e.type === 'keydown' && e.stopPropagation(); setOpen(false); } }; document.addEventListener('mousedown', off); document.addEventListener('keydown', off, true); return () => { document.removeEventListener('mousedown', off); document.removeEventListener('keydown', off, true); }; }, [open]);
  return html`<span class="menu" ref=${box}><${Btn} kind="ghost" small icon="more" title=${title} onClick=${() => { setOpen(!open); }} />${open && html`<div class="menu-list" role="menu" popover="manual" ref=${list}>${items.filter(Boolean).map((i) => html`<button type="button" role="menuitem" class=${i.danger ? 'danger' : ''} onClick=${() => { setOpen(false); i.onClick(); }}>${i.icon && html`<${Icon} name=${i.icon} size=${15} />`}${i.label}</button>`)}</div>`}</span>`;
}
export const Toasts = () => html`<div class="toasts" role="status">${toasts.use().map((t) => html`<div key=${t.id} class=${'toast ' + t.kind}><${Icon} name=${t.kind === 'bad' ? 'problems' : 'check'} size=${16} />${t.text}</div>`)}</div>`;

// ---------- settings forms ----------

// useForm keeps edits apart from what's saved. save(changed, all) sends only
// what changed; the bar appears once something has, and leaving asks first.
export function useForm(saved, save) {
  const [edits, setEdits] = useState({}); const [errors, setErrors] = useState({}); const [busy, setBusy] = useState(false);
  const value = useMemo(() => ({ ...saved, ...edits }), [saved, edits]);
  const same = (a, b) => JSON.stringify(a) === JSON.stringify(b);
  const changed = useMemo(() => Object.fromEntries(Object.entries(edits).filter(([k, v]) => !same(v, saved?.[k]))), [edits, saved]);
  const dirty = Object.keys(changed).length > 0;
  useEffect(() => { setGuard(dirty ? () => ask({ title: 'Leave without saving?', text: 'Your changes on this page will be lost.', ok: 'Leave', cancel: 'Stay' }) : null); return () => setGuard(null); }, [dirty]);
  return {
    value, dirty, errors, changed, busy,
    set: (k, v) => { setEdits((e) => ({ ...e, [k]: v })); setErrors((e) => ({ ...e, [k]: undefined })); },
    bind: (k) => ({ value: value[k], onInput: (v) => { setEdits((e) => ({ ...e, [k]: v })); setErrors((e) => ({ ...e, [k]: undefined })); } }),
    pick: (k) => ({ value: value[k], onChange: (v) => setEdits((e) => ({ ...e, [k]: v })) }),
    discard: () => { setEdits({}); setErrors({}); },
    async submit() {
      setBusy(true);
      const sent = edits;
      const r = await act(async () => { try { return await save(changed, value) ?? true; } catch (e) { if (e.field) setErrors({ [e.field]: e.message }); throw e; } }, (x) => (x?.restartRequired ? 'Saved. Restart the server to finish.' : 'Saved'));
      // What was typed while saving stays.
      if (r) setEdits((e) => Object.fromEntries(Object.entries(e).filter(([k, v]) => !same(v, sent[k]))));
      setBusy(false);
    },
  };
}
export const SaveBar = ({ form, blocked }) => form.dirty ? html`<div class="savebar"><span>You have unsaved changes</span><${Btn} kind="ghost" onClick=${form.discard}>Discard</${Btn}><${Btn} kind="primary" busy=${form.busy} disabled=${blocked} onClick=${form.submit}>Save</${Btn}></div>` : null;
