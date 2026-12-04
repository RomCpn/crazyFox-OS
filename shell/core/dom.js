// Petits outils DOM : gabarits HTML échappés par défaut, icônes, sélecteurs.

const ESC = { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' };
export const esc = (s) => String(s).replace(/[&<>"']/g, (c) => ESC[c]);

class Raw { constructor(s) { this.s = s; } toString() { return this.s; } }
export const raw = (s) => new Raw(s);

const fmt = (v) =>
  v instanceof Raw ? v.s : Array.isArray(v) ? v.map(fmt).join('') : v == null || v === false ? '' : esc(v);

/** Gabarit : toutes les valeurs sont échappées, sauf celles passées par raw() ou html``. */
export const html = (strings, ...vals) =>
  raw(strings.reduce((out, s, i) => out + s + (i < vals.length ? fmt(vals[i]) : ''), ''));

/**
 * Remplace le contenu de el. Si le focus était dedans, il est rendu à l'élément équivalent du nouveau contenu
 * (même id, ou mêmes attributs data-*, name, value), avec la position du curseur dans un champ : sinon chaque
 * mise à jour renvoyait le clavier, et le lecteur d'écran, au début de la page.
 */
export const render = (el, tpl) => {
  const active = document.activeElement;
  const key = active && active !== el && el.contains(active) ? focusKey(active, el) : null;
  const sel = key && 'selectionStart' in active ? [active.selectionStart, active.selectionEnd] : null;
  el.innerHTML = String(tpl);
  unlist(el);
  if (!key) return;
  const next = key.sel ? el.querySelector(key.sel) : [...el.querySelectorAll(key.tag)][key.index];
  if (!next || next === document.activeElement) return;
  next.focus({ preventScroll: true });
  if (sel && next.value === active.value) try { next.setSelectionRange(...sel); } catch { /* type sans curseur */ }
};

/**
 * WebKitGTK 2.54 s'arrête quand Orca lit les attributs de texte d'un élément de liste qui contient un bouton ou
 * un lien (bug WebKit 270354, sonde AT-SPI sur le PC de test : barre des tâches, Réglages, VPN, comptes). Ces
 * éléments sortent de l'arbre d'accessibilité (role="none"), et leur liste aussi s'il ne lui reste aucun élément
 * annoncé : les boutons et liens restent annoncés, seul « liste de N éléments » se perd.
 */
function unlist(root) {
  for (const li of root.querySelectorAll('li:not([role])')) {
    if (li.querySelector('button, a[href], input, select, textarea')) li.setAttribute('role', 'none');
  }
  for (const list of new Set([root, ...root.querySelectorAll('ul, ol')])) {
    if (!/^(UL|OL)$/.test(list.tagName) || list.matches('[role="menu"]')) continue;
    if (list.getAttribute('role') === 'none' && !('role' in list.dataset)) continue; // role="none" du gabarit
    const items = [...list.children].filter((c) => c.localName === 'li');
    if (items.length && items.every((li) => li.getAttribute('role') === 'none')) {
      if (!('role' in list.dataset)) list.dataset.role = list.getAttribute('role') ?? '';
      list.setAttribute('role', 'none');
    } else if ('role' in list.dataset) { // liste rendue de nouveau avec un élément simple (« Aucun appareil »)
      if (list.dataset.role) list.setAttribute('role', list.dataset.role); else list.removeAttribute('role');
      delete list.dataset.role;
    }
  }
}

const KEY_ATTRS = ['name', 'value', 'type', 'href', 'aria-label'];

function focusKey(node, root) {
  if (node.id) return { sel: `#${CSS.escape(node.id)}` };
  const attrs = [...node.attributes].filter((a) => a.name.startsWith('data-') || KEY_ATTRS.includes(a.name));
  if (attrs.length) return { sel: node.localName + attrs.map((a) => `[${a.name}="${CSS.escape(a.value)}"]`).join('') };
  // Sans attribut distinctif : même rang parmi les éléments de même balise.
  return { tag: node.localName, index: [...root.querySelectorAll(node.localName)].indexOf(node) };
}

export const icon = (name, cls = '') =>
  raw(`<svg class="icon ${cls}" aria-hidden="true" focusable="false"><use href="icons/sprite.svg#${esc(name)}"/></svg>`);

export const $ = (sel, root = document) => root.querySelector(sel);
export const $$ = (sel, root = document) => [...root.querySelectorAll(sel)];

/**
 * Focus un peu après un affichage (150 ms) : focalisé dans la foulée de sa création, Orca recevait le
 * déplacement du curseur avant le focus et ne l'annonçait pas. el : élément, ou fonction qui le renvoie
 * au moment du focus (null : rien). Rien non plus si la vue est fermée entre-temps (scope.disposed) ou
 * l'élément retiré de la page.
 */
export function focusSoon(el, scope) {
  setTimeout(() => {
    const target = typeof el === 'function' ? el() : el;
    if (!scope?.disposed && target?.isConnected) target.focus();
  }, 150);
}

/** Charge une feuille de style une seule fois. */
export function useStyle(href) {
  if (document.querySelector(`link[data-href="${href}"]`)) return;
  const link = Object.assign(document.createElement('link'), { rel: 'stylesheet', href });
  link.dataset.href = href;
  document.head.append(link);
}

let invalidSeq = 0;
/**
 * Champ en erreur (RGAA 11.10, 11.11) : aria-invalid et lien vers le message (aria-describedby),
 * retirés dès que la saisie change. Le champ reçoit le focus.
 */
export function markInvalid(field, message) {
  if (!field || !message) return;
  if (!message.id) message.id = `fx-err-${++invalidSeq}`;
  const ids = new Set((field.getAttribute('aria-describedby') ?? '').split(/\s+/).filter(Boolean));
  ids.add(message.id);
  field.setAttribute('aria-describedby', [...ids].join(' '));
  field.setAttribute('aria-invalid', 'true');
  field.addEventListener('input', () => field.removeAttribute('aria-invalid'), { once: true });
  field.focus();
}

/**
 * Bandeau d'onglets (menu des Réglages, de la Logithèque, de la Bibliothèque en fenêtre étroite) : la
 * molette le fait défiler sur le côté quand il déborde (sans pavé tactile, il resterait bloqué) ; renvoie
 * de quoi ramener l'onglet ouvert (aria-current="page") dans la partie visible.
 */
export function navStrip(list) {
  list.addEventListener('wheel', (e) => {
    if (list.scrollWidth <= list.clientWidth || Math.abs(e.deltaX) > Math.abs(e.deltaY)) return;
    e.preventDefault();
    list.scrollLeft += e.deltaY * (document.dir === 'rtl' ? -1 : 1);
  }, { passive: false });
  return () => {
    if (list.scrollWidth <= list.clientWidth) return;
    list.querySelector('[aria-current="page"]')?.scrollIntoView({ block: 'nearest', inline: 'nearest' });
  };
}
