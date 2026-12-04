// Annonces pour le lecteur d'écran. WebKitGTK ne transmet pas à Orca les changements des zones d'annonce
// (role="status", role="alert", aria-live) : vérifié avec le journal d'Orca, aucun événement n'arrive. Chaque
// changement de texte d'une zone est donc aussi confié à foxshell, qui l'annonce par GTK
// (gtk_accessible_announce). Les zones restent en place : elles servent telles quelles dans un navigateur.

import { t } from './i18n.js';
import { onMutations } from './observe.js';

const native = globalThis.webkit?.messageHandlers?.foxshell;
const LIVE = '[role="status"], [role="alert"], [aria-live]:not([aria-live="off"])';

const text = (el) => el.textContent.replace(/\s+/g, ' ').trim();
const atomic = (el) => el.getAttribute('aria-atomic') === 'true'
  || (el.getAttribute('aria-atomic') !== 'false' && ['status', 'alert'].includes(el.getAttribute('role')));
const assertive = (el) => el.getAttribute('role') === 'alert' || el.getAttribute('aria-live') === 'assertive';
// Zone masquée (hidden, display: none, aria-hidden) : rien à annoncer. Une zone « visually-hidden » est rendue.
const silent = (el) => el.closest('[hidden], [aria-hidden="true"]') || el.getClientRects().length === 0;

let speaker = null;

/**
 * Message court pour le lecteur d'écran (« 3 résultats ») : sert quand la zone qui change est trop grande pour
 * être lue en entier (liste, grille). Annonce polie, par la zone commune créée au démarrage de la surface.
 */
export function say(message) {
  if (!speaker || !message) return;
  // Même message deux fois de suite : un caractère invisible différent pour qu'il soit de nouveau annoncé.
  speaker.textContent = speaker.textContent.startsWith(message) && !speaker.textContent.endsWith('\u200b') ? `${message}\u200b` : message;
}

/**
 * Surveille les zones d'annonce de la surface. Comme pour ARIA, une zone n'est annoncée que si son texte change
 * après son apparition : le contenu présent quand elle est ajoutée à la page n'est pas lu.
 */
export function watchLiveRegions(surface, root = document.body) {
  speaker = document.createElement('p');
  speaker.className = 'visually-hidden';
  speaker.setAttribute('role', 'status');
  root.append(speaker);
  if (!native) return () => {};
  const seen = new WeakMap(); // zone → dernier texte connu
  // Même message dans la même seconde : une seule annonce. Un écran affiche souvent son message dans sa zone
  // role="status" et le dit aussi par say() : les deux zones changent ensemble, Orca le lisait deux fois.
  // Une répétition voulue passe : say() la distingue par un caractère invisible.
  let last = '', lastAt = 0;

  const register = (node) => {
    if (node.nodeType !== Node.ELEMENT_NODE) return;
    const found = node.matches(LIVE) ? [node] : [];
    found.push(...node.querySelectorAll(LIVE));
    for (const el of found) if (!seen.has(el)) seen.set(el, text(el));
  };
  register(root);

  return onMutations((all) => {
    const mutations = all.filter((m) => m.type !== 'attributes'); // aria-current : voir mirrorCurrent
    for (const m of mutations) m.addedNodes.forEach(register);
    // Par zone : texte ajouté (les retraits ne sont pas annoncés, comme aria-relevant par défaut).
    const added = new Map();
    for (const m of mutations) {
      const el = m.target.nodeType === Node.ELEMENT_NODE ? m.target : m.target.parentElement;
      const zone = el?.closest(LIVE);
      if (!zone || !seen.has(zone)) continue;
      const parts = added.get(zone) ?? [];
      if (m.type === 'characterData') parts.push(m.target.textContent);
      else m.addedNodes.forEach((n) => parts.push(n.textContent));
      added.set(zone, parts);
    }
    for (const [zone, parts] of added) {
      const now = text(zone), before = seen.get(zone);
      seen.set(zone, now);
      if (!now || now === before || silent(zone)) continue;
      // Zone atomique (role status ou alert, sauf aria-atomic="false") : tout son texte ; sinon, l'ajout seul.
      const message = atomic(zone) ? now : parts.join(' ').replace(/\s+/g, ' ').trim();
      if (!message || (message === last && performance.now() - lastAt < 1000)) continue;
      last = message;
      lastAt = performance.now();
      native.postMessage({ cmd: 'announce', surface, text: message, assertive: assertive(zone) });
    }
  });
}

// aria-current n'est pas annoncé par Orca dans WebKitGTK (l'attribut est pourtant transmis) : l'élément courant
// reçoit un court texte masqué visuellement (« page affichée »), retiré quand il ne l'est plus.
const CURRENT = { page: 'a11y.current_page', step: 'a11y.current_step' };

export function mirrorCurrent(root = document.body) {
  const sync = (el) => {
    const key = CURRENT[el.getAttribute('aria-current')];
    let tag = [...el.children].find((c) => c.hasAttribute('data-current-label'));
    if (!key) { tag?.remove(); return; }
    if (!tag) {
      tag = document.createElement('span');
      tag.className = 'visually-hidden';
      tag.setAttribute('data-current-label', '');
      el.append(tag);
    }
    const label = `, ${t(key)}`;
    if (tag.textContent !== label) tag.textContent = label;
  };
  root.querySelectorAll('[aria-current]').forEach(sync);
  return onMutations((mutations) => {
    for (const m of mutations) {
      if (m.type === 'attributes') sync(m.target);
      else m.addedNodes.forEach((n) => {
        if (n.nodeType !== Node.ELEMENT_NODE) return;
        if (n.hasAttribute('aria-current')) sync(n);
        n.querySelectorAll('[aria-current]').forEach(sync);
      });
    }
  });
}

// Tab après le dernier élément : retour au premier (Maj+Tab : l'inverse). Sans cela, le clavier quittait la page
// web pour un élément GTK invisible de la fenêtre, où les Tab suivants s'écrivaient comme du texte.
const FOCUSABLE = 'a[href], button, input:not([type="hidden"]), select, textarea, summary, [tabindex]';

function tabStops(root) {
  return [...root.querySelectorAll(FOCUSABLE)].filter((el) => {
    if (el.disabled || el.tabIndex < 0 || el.closest('[hidden], [inert]') || !el.getClientRects().length) return false;
    if (getComputedStyle(el).visibility === 'hidden') return false;
    if (el.type === 'radio' && el.name) { // un groupe radio = un seul arrêt : la case cochée, sinon la première
      const group = [...root.querySelectorAll(`input[type="radio"][name="${CSS.escape(el.name)}"]`)];
      const checked = group.find((r) => r.checked);
      return checked ? el === checked : el === group[0];
    }
    return true;
  });
}

export function wrapTab() {
  document.addEventListener('keydown', (e) => {
    if (e.key !== 'Tab' || e.defaultPrevented || e.altKey || e.ctrlKey || e.metaKey) return;
    const root = document.querySelector('dialog[open]') ?? document.body;
    const stops = tabStops(root);
    if (!stops.length) return;
    const first = stops[0], last = stops[stops.length - 1], active = document.activeElement;
    if (!e.shiftKey && active === last) { e.preventDefault(); first.focus(); }
    else if (e.shiftKey && active === first) { e.preventDefault(); last.focus(); }
  });
}

// Groupes (fieldset) : WebKitGTK ne donne pas la légende comme nom du groupe, Orca n'annonçait donc pas la
// question (« Dans quelle langue… »). Chaque fieldset reçoit un rôle explicite relié à sa légende.
let groupSeq = 0;

function labelGroup(fs) {
  if (fs.hasAttribute('aria-labelledby') || fs.hasAttribute('aria-label')) return;
  const legend = [...fs.children].find((c) => c.localName === 'legend');
  if (!legend) return;
  if (!legend.id) legend.id = `fx-legend-${++groupSeq}`;
  fs.setAttribute('aria-labelledby', legend.id);
  if (!fs.hasAttribute('role')) fs.setAttribute('role', fs.querySelector('input[type="radio"]') ? 'radiogroup' : 'group');
}

export function labelGroups(root = document.body) {
  root.querySelectorAll('fieldset').forEach(labelGroup);
  return onMutations((mutations) => {
    for (const m of mutations) m.addedNodes.forEach((n) => {
      if (n.nodeType !== Node.ELEMENT_NODE) return;
      if (n.localName === 'fieldset') labelGroup(n);
      n.querySelectorAll('fieldset').forEach(labelGroup);
    });
  });
}
