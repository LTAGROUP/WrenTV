// What Sources, Releases and Cache share: the streaming settings, which each
// of them changes a part of.
import { html, useState, useApi, patch } from '../lib.js';
import { Btn, Input } from '../kit.js';

export function useSettings() {
  const from = useApi('/api/admin/settings');
  const save = async (body) => { const next = await patch('/api/admin/settings', body); from.set(next); return next; };
  return { from, settings: from.data, save };
}

// A list of words or /patterns/ added one at a time. Commas stay part of the
// word, since patterns use them.
export function Adder({ onAdd, placeholder, id, label }) {
  const [t, setT] = useState('');
  const add = () => { if (t.trim()) onAdd(t.trim()); setT(''); };
  return html`<div class="adder"><${Input} id=${id} aria-label=${label} value=${t} onInput=${setT} placeholder=${placeholder} onKeyDown=${(e) => { if (e.key === 'Enter') { e.preventDefault(); add(); } }} /><${Btn} disabled=${!t.trim()} onClick=${add}>Add</${Btn}></div>`;
}

export const DEBRID = { realdebrid: 'Real-Debrid', torbox: 'TorBox', alldebrid: 'AllDebrid' };
