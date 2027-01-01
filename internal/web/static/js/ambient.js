// A little artwork behind the pages that have none of their own: it follows
// the card under the pointer, or in focus, and fades into the background.
import { img } from './api.js';
import { entryFor } from './cards.js';

const pages = [/^\/library\/[^/]+(\/(all|genres|collections))?$/, /^\/(movies|shows)\/all$/, /^\/collections$/, /^\/genre$/, /^\/search$/, /^\/studio\/\d+$/, /^\/person\/\d+$/, /^\/watchlist(\/(movies|shows))?$/];
let layers = [], front = 0, current = '', timer = 0, on = false;

// mount puts the layers in the page's frame, once.
export function mount(frame) {
  const root = document.createElement('div');
  root.id = 'ambient';
  root.setAttribute('aria-hidden', 'true');
  root.innerHTML = '<div class="amb"></div><div class="amb"></div>';
  frame.prepend(root);
  layers = [...root.children];
  front = 0;
  current = '';
}
// A card that takes focus (remote, keyboard) or the pointer.
const pick = (e) => {
  const card = on && e.target.closest?.('#page .card');
  if (!card || document.querySelector('#page .hero')) return;
  const e2 = entryFor(card), path = e2?.backdropPath || e2?.backdrop;
  if (path && path !== current) {
    clearTimeout(timer);
    // Skimming along a row shouldn't flash every poster's art.
    timer = setTimeout(() => show(path), 260);
  }
};
document.addEventListener('focusin', pick);
document.addEventListener('mouseover', pick);

// route turns it on for browsing pages, and clears it.
export function route(path) {
  on = pages.some((re) => re.test(path));
  clearTimeout(timer);
  show('');
}

// base is a page's own artwork, shown until a card takes over.
export function base(path) {
  if (!on || !path) return;
  clearTimeout(timer);
  show(path);
}

function show(path) {
  current = path;
  if (!path) { for (const l of layers) l.classList.remove('on'); return; }
  const url = img(path, 'w1280'), pic = new Image();
  pic.onload = () => {
    if (current !== path) return;
    const back = layers[1 - front];
    back.style.backgroundImage = `url("${url}")`;
    back.classList.add('on');
    layers[front].classList.remove('on');
    front = 1 - front;
  };
  pic.src = url;
}
