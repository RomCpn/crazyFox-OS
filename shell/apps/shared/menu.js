// Menu contextuel (clic droit, touche Menu ou Maj+F10) : liste d'actions au clavier et à la souris.
// items : [{ label, icon, action }] ; le focus revient à l'élément d'origine à la fermeture.
import { html, render, icon } from '../../core/dom.js';

let current = null;

function closeMenu() {
  if (!current) return;
  const { el, origin, off } = current;
  current = null;
  off();
  el.remove();
  origin?.focus?.();
}

/** Ouvre le menu près de (x, y) ; label : nom accessible du menu. */
export function openMenu({ x, y, label, items, origin }) {
  closeMenu();
  const el = document.createElement('div');
  el.className = 'ctx-menu';
  render(el, html`<ul role="menu" aria-label="${label}">${items.map((it, i) => html`
    <li role="none"><button type="button" role="menuitem" tabindex="${i === 0 ? 0 : -1}" data-i="${i}">
      ${it.icon ? icon(it.icon) : ''}<span>${it.label}</span></button></li>`)}</ul>`);
  document.body.append(el);
  // Reste dans la fenêtre : ouvert vers le haut ou la gauche si besoin.
  const r = el.getBoundingClientRect();
  el.style.left = `${Math.max(4, Math.min(x, innerWidth - r.width - 4))}px`;
  el.style.top = `${Math.max(4, Math.min(y, innerHeight - r.height - 4))}px`;

  const buttons = [...el.querySelectorAll('[role="menuitem"]')];
  const run = (i) => { closeMenu(); items[i].action(); };
  el.addEventListener('click', (e) => {
    const b = e.target.closest('[data-i]');
    if (b) run(+b.dataset.i);
  });
  el.addEventListener('keydown', (e) => {
    const i = buttons.indexOf(document.activeElement);
    const moves = { ArrowDown: 1, ArrowUp: -1 };
    if (e.key in moves) {
      e.preventDefault();
      buttons[(i + moves[e.key] + buttons.length) % buttons.length].focus();
    } else if (e.key === 'Home' || e.key === 'End') {
      e.preventDefault();
      buttons[e.key === 'Home' ? 0 : buttons.length - 1].focus();
    } else if (e.key === 'Escape' || e.key === 'Tab') {
      e.preventDefault();
      e.stopPropagation();
      closeMenu();
    }
  });
  const outside = (e) => { if (!el.contains(e.target)) closeMenu(); };
  const blur = () => closeMenu();
  setTimeout(() => addEventListener('pointerdown', outside, true));
  addEventListener('blur', blur);
  current = { el, origin, off: () => { removeEventListener('pointerdown', outside, true); removeEventListener('blur', blur); } };
  buttons[0]?.focus();
}

/** Branche un menu contextuel sur les éléments [selector] de container ; build(el) renvoie {label, items}. */
export function bindContextMenu(container, selector, build) {
  const open = (target, x, y) => {
    const m = build(target);
    if (m) openMenu({ x, y, origin: target, ...m });
  };
  container.addEventListener('contextmenu', (e) => {
    const target = e.target.closest(selector);
    if (!target) return;
    e.preventDefault();
    open(target, e.clientX, e.clientY);
  });
  container.addEventListener('keydown', (e) => {
    if (e.key !== 'ContextMenu' && !(e.key === 'F10' && e.shiftKey)) return;
    const target = e.target.closest(selector);
    if (!target) return;
    e.preventDefault();
    const r = target.getBoundingClientRect();
    open(target, r.left + r.width / 2, r.top + r.height / 2);
  });
}
