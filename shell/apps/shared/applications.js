// Applications : liste (foxd), icônes, lancement, correspondance avec les fenêtres ouvertes.
import { get, post, on, isLive } from '../../core/api.js';
import * as store from '../../core/store.js';
import * as shell from '../../core/shell.js';
import { html, icon, esc } from '../../core/dom.js';
import { t, currentLanguage } from '../../core/i18n.js';
import { saveSettings } from '../../core/settings.js';
import { openLink } from './links.js';

const SETTINGS_ID = 'crazyfox-settings';

// Applications du shell lui-même (fenêtres foxshell), présentées comme les autres.
const VIRTUAL = [
  { id: SETTINGS_ID, surface: 'settings', icon: 'settings', name: 'settings.title', generic: 'launcher.settings_generic',
    categories: ['Settings'], keywords: ['réglages', 'settings', 'paramètres', 'préférences'] },
  { id: 'crazyfox-store', surface: 'store', icon: 'store', name: 'store.title', generic: 'store.generic',
    categories: ['System'], keywords: ['logithèque', 'logiciels', 'applications', 'installer', 'store', 'software', 'install'] },
  { id: 'crazyfox-library', surface: 'library', icon: 'book', name: 'library.title', generic: 'library.generic',
    categories: ['Education'], keywords: ['bibliothèque', 'wikipédia', 'kiwix', 'zim', 'hors ligne', 'encyclopédie', 'library', 'offline', 'wikipedia'] },
  { id: 'crazyfox-assistant', surface: 'assistant', icon: 'sparkle', name: 'assistant.title', generic: 'assistant.generic',
    categories: ['Utility'], keywords: ['assistant', 'ia', 'intelligence artificielle', 'question', 'chat', 'ai', 'llm'] },
  { id: 'crazyfox-tasks', surface: 'tasks', icon: 'activity', name: 'tasks.title', generic: 'tasks.generic',
    categories: ['System'], keywords: ['tâches', 'gestionnaire', 'processus', 'mémoire', 'processeur', 'bloqué', 'figé', 'ne répond pas', 'forcer', 'quitter', 'task', 'manager', 'process', 'memory', 'frozen', 'kill'] },
  { id: 'crazyfox-agenda', surface: 'agenda', icon: 'calendar', name: 'agenda.title', generic: 'agenda.generic',
    categories: ['Office'], keywords: ['agenda', 'calendrier', 'rendez-vous', 'rappel', 'anniversaire', 'événement', 'jours fériés', 'calendar', 'event', 'appointment', 'reminder', 'birthday'] },
  // Petits outils (repris de lastOS) : une seule fenêtre « tools », une entrée chacun.
  ...[
    ['calculator', 'calculator', 'Utility', ['calculatrice', 'calcul', 'conversion', 'unités', 'calculator', 'units']],
    ['stopwatch', 'stopwatch', 'Utility', ['chronomètre', 'chrono', 'temps', 'tours', 'stopwatch', 'lap']],
    ['timer', 'timer', 'Utility', ['minuteur', 'compte à rebours', 'alarme', 'cuisine', 'timer', 'countdown']],
    ['encryption', 'lock', 'Utility', ['chiffrement', 'chiffrer', 'secret', 'mot de passe', 'encrypt', 'decrypt']],
    ['morse', 'morse', 'Education', ['morse', 'code', 'signal', 'sos']],
    ['password', 'key', 'Utility', ['mot de passe', 'générateur', 'sécurité', 'password', 'generator']],
    ['notes', 'notes', 'Office', ['notes', 'note', 'bloc-notes', 'mémo', 'pense-bête', 'texte', 'écrire', 'notepad', 'memo', 'text', 'write']],
    ['qrcode', 'qrcode', 'Utility', ['qr code', 'qrcode', 'code', 'wi-fi', 'contact']],
  ].map(([id, icon, category, keywords]) => ({ id: `crazyfox-tool-${id}`, surface: `tools#${id}`, icon, name: `tools.${id}.name`,
    generic: `tools.${id}.generic`, categories: [category], keywords })),
  // Seulement avec Kolibri installé : ouvre l'onglet Cours de la Bibliothèque.
  { id: 'crazyfox-courses', surface: 'library#courses', icon: 'school', name: 'library.courses_app', generic: 'library.courses_generic',
    courses: true, catalog: 'kolibri', categories: ['Education'], keywords: ['kolibri', 'cours', 'école', 'exercices', 'khan academy', 'apprendre', 'courses', 'school', 'learn'] },
  // Seulement avec un client torrent installé (logithèque : applications « torrent »).
  { id: 'crazyfox-copy-torrents', surface: 'copy-torrents', icon: 'upload', name: 'ct.title', generic: 'ct.generic', torrent: true,
    categories: ['Network'], keywords: ['torrent', 'copier', 'copie', 'transfert', 'jellyfin', 'plex', 'nas', 'rsync', 'copy', 'transfer'] },
];

// Catégories du lanceur ← catégories XDG principales.
export const CATEGORIES = [
  ['internet', ['Network', 'WebBrowser', 'Email']],
  ['office', ['Office']],
  ['media', ['AudioVideo', 'Audio', 'Video']],
  ['graphics', ['Graphics']],
  ['education', ['Education', 'Science']],
  ['games', ['Game']],
  ['system', ['System', 'Settings', 'TerminalEmulator', 'FileManager']],
  ['utilities', ['Utility', 'Accessories', 'Security']],
];

export const categoryOf = (app) =>
  CATEGORIES.find(([, xdg]) => app.categories?.some((c) => xdg.includes(c)))?.[0] ?? 'utilities';

let loadedLang = null;

// Application installée ou retirée : la liste est rechargée (lanceur, dock, recherche).
on('apps.changed', () => { if (store.get('apps')) ensureApps(true); });
// Kolibri n'a pas d'entrée d'application : son installation ne change pas les dossiers surveillés.
on('store.finished', (f) => { if (f?.ids?.includes('kolibri') && store.get('apps')) ensureApps(true); });

// Raccourcis personnels (réglage « links », Réglages > Raccourcis) : dans la liste comme des applications
// (menu, recherche, barre, bureau), refaits quand ils changent.
const linkApps = () => (store.get('settings')?.links ?? []).map((l) => ({
  id: l.id, name: l.name, generic_name: l.target, link: l, keywords: [l.target],
  categories: /^(https?|ftp|smb|sftp):/i.test(l.target) ? ['Network'] : ['FileManager'],
}));
let linksKey = '';
store.watch('settings', (s) => {
  const key = JSON.stringify(s?.links ?? []);
  if (key === linksKey) return;
  linksKey = key;
  const apps = store.get('apps');
  if (apps) store.set('apps', [...linkApps(), ...apps.filter((a) => !a.link)]);
});

/** Charge la liste (une fois par langue : les noms sont traduits par foxd). */
export async function ensureApps(force = false) {
  if (!force && loadedLang === currentLanguage() && store.get('apps')) return store.get('apps');
  loadedLang = currentLanguage();
  const [list, live, ct, courses] = await Promise.all([get('/apps').catch(() => []), isLive(),
    get('/copy-torrents/available').catch(() => null), get('/courses').catch(() => null)]);
  const apps = [...linkApps(), ...VIRTUAL.filter((v) => (!v.torrent || ct?.available) && (!v.courses || courses?.installed)).map((v) => ({
    id: v.id, name: t(v.name), generic_name: t(v.generic), categories: v.categories, keywords: v.keywords,
    virtual: true, surface: v.surface, icon: v.icon, catalog: v.catalog,
  })), ...list];
  // Session live : « Installer CrazyFox » dans le menu et la recherche.
  if (live) {
    apps.unshift({ id: 'crazyfox-install', name: t('power.install'), generic_name: t('desktop.install_hint'), categories: ['System'],
      keywords: ['installer', 'installation', 'install', 'disque'], virtual: true, action: 'install', icon: 'download' });
  }
  store.set('apps', apps);
  return apps;
}

export function appIcon(app, cls = '') {
  if (app.link) return linkIcon(app.link, cls);
  if (app.virtual) return html`<span class="app-icon app-icon--virtual ${cls}">${icon(app.icon ?? 'settings')}</span>`;
  if (app.has_icon) {
    return html`<img class="app-icon ${cls}" src="/api/apps/icon/${encodeURIComponent(app.id)}" alt="" decoding="async">`;
  }
  return letterIcon(app.name, app.id, cls);
}

/** Icône d'un raccourci personnel (shared/links.js) : logo du site ou image (gardés par foxd), pictogramme, initiale. */
export function linkIcon(link, cls = '') {
  const [kind, value] = (link.icon ?? '').split(':');
  if (kind === 'site' || kind === 'image') {
    return html`<img class="app-icon ${cls}" src="/api/links/icon/${link.id}?v=${value}" alt="" decoding="async">`;
  }
  if (kind === 'icon') return html`<span class="app-icon app-icon--virtual ${cls}">${icon(value)}</span>`;
  return letterIcon(link.name, link.id, cls);
}

/** Teinte stable tirée d'un identifiant : la même chose a toujours la même couleur. */
export function hueOf(key) {
  let hue = 0;
  for (const c of key) hue = (hue * 31 + c.charCodeAt(0)) % 360;
  return hue;
}

/**
 * Pas d'icône : initiale de name sur une couleur stable dérivée de key. La lettre est une image (SVG en fond),
 * pas du texte : un texte dessiné mais masqué au lecteur d'écran (aria-hidden) est le déclencheur connu du
 * plantage de WebKitGTK 2.54 sous Orca (bug WebKit 270354, point décoratif de la Logithèque en 0.2.12).
 */
export const letterIcon = (name, key, cls = '') => {
  const svg = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><text x="16" y="16" text-anchor="middle" '
    + `dominant-baseline="central" fill="#fff" font-family="sans-serif" font-weight="700" font-size="17">${esc([...(name || '?')][0])}</text></svg>`;
  return html`<span class="app-icon app-icon--letter ${cls}" aria-hidden="true"
    style="--hue:${hueOf(key)};background-image:url('data:image/svg+xml,${encodeURIComponent(svg)}')"></span>`;
};

/** Session live : l'écran d'extinction fait confirmer l'installation (redémarrage sur l'installeur). */
// Session live : l'installeur de CrazyFox (l'installeur Debian reste proposé depuis sa première étape).
export function askInstall() {
  shell.open('installer');
}

export async function launch(app) {
  if (app.action === 'install') return askInstall();
  if (app.link) return openLink(app.link);
  if (app.virtual) {
    shell.open(app.surface);
    return;
  }
  await post('/apps/launch', { id: app.id });
  shell.simulateWindow(app);
}

/** Délai au-delà duquel une application lancée sans nouvelle fenêtre n'est plus montrée « en cours ». */
const LAUNCH_TIMEOUT = 8000;

/**
 * Lancements en cours (barre des tâches, bureau) : l'icône rebondit (classe is-launching, aria-busy) jusqu'à
 * l'arrivée d'une nouvelle fenêtre de l'application, au plus LAUNCH_TIMEOUT ; un second clic entre-temps
 * (attente, double-clic) ne relance pas l'application. buttonOf(id) : bouton de l'application, s'il est
 * affiché. Les applications CrazyFox (fenêtres du shell) s'ouvrent aussitôt : rien à montrer.
 */
export function launchTracker(scope, buttonOf) {
  const pending = new Map(); // id → { timer, windows : fenêtres déjà ouvertes au clic }
  const windowsOf = (app) => (store.get('toplevels') ?? []).filter((w) => ownsWindow(app, w)).length;
  const mark = (id, on) => {
    const btn = buttonOf(id);
    btn?.classList.toggle('is-launching', on);
    btn?.setAttribute('aria-busy', String(on));
  };
  const stop = (id) => {
    if (!pending.has(id)) return;
    clearTimeout(pending.get(id).timer);
    pending.delete(id);
    mark(id, false);
  };
  scope.watch('toplevels', () => {
    for (const [id, l] of pending) {
      const app = (store.get('apps') ?? []).find((a) => a.id === id);
      if (!app || windowsOf(app) > l.windows) stop(id);
    }
  });
  scope.cleanup(() => pending.forEach((l) => clearTimeout(l.timer)));
  return {
    /** Lancement en cours (au rendu des boutons : classe is-launching et aria-busy). */
    has: (id) => pending.has(id),
    start(app) {
      if (app.virtual || app.link || app.action === 'install') return launch(app).catch(() => {});
      if (pending.has(app.id)) return;
      pending.set(app.id, { timer: setTimeout(() => stop(app.id), LAUNCH_TIMEOUT), windows: windowsOf(app) });
      mark(app.id, true);
      launch(app).catch(() => stop(app.id));
    },
  };
}

/** Une fenêtre appartient-elle à cette application ? (app_id Wayland ↔ identifiant .desktop) */
export function ownsWindow(app, win) {
  const id = (win.app_id || '').toLowerCase();
  if (!id || app.link) return false;
  // Les fenêtres du shell partagent l'app_id de foxshell : on les distingue par leur titre.
  if (app.virtual) return id === 'org.crazyfox.shell' && win.title === app.name;
  const appId = app.id.toLowerCase();
  return id === appId || id === (app.wm_class || '').toLowerCase()
    || appId.endsWith(`.${id}`) || appId === id.split('.').pop();
}

export const isPinned = (id) => (store.get('settings')?.pinned ?? []).includes(id);

export function togglePin(id) {
  const pinned = store.get('settings')?.pinned ?? [];
  return saveSettings({ pinned: pinned.includes(id) ? pinned.filter((x) => x !== id) : [...pinned, id] });
}


const isOnDesktop = (id) => (store.get('settings')?.desktop ?? []).includes(id);

function toggleDesktop(id) {
  const items = store.get('settings')?.desktop ?? [];
  if (!items.includes(id)) return saveSettings({ desktop: [...items, id] });
  const pos = { ...(store.get('settings')?.desktop_pos ?? {}) };
  delete pos[id]; // place oubliée avec le raccourci
  return saveSettings({ desktop: items.filter((x) => x !== id), desktop_pos: pos });
}

// Glisser-déposer d'une application (lanceur → bureau, entre deux vues WebKit) : texte simple préfixé.
const DRAG_PREFIX = 'crazyfox-app:';
export const setDragApp = (e, app) => {
  e.dataTransfer.effectAllowed = 'copy';
  e.dataTransfer.setData('text/plain', DRAG_PREFIX + app.id);
};
export const dragApp = (e) => {
  const v = e.dataTransfer?.getData('text/plain') ?? '';
  return v.startsWith(DRAG_PREFIX) ? v.slice(DRAG_PREFIX.length) : null;
};

/**
 * Ordre du menu : d'abord les applications rangées par l'utilisateur (réglage app_order, glisser-déposer),
 * puis les autres dans leur ordre d'origine (applications de CrazyFox, puis alphabétique).
 */
export function orderApps(apps) {
  const rank = new Map((store.get('settings')?.app_order ?? []).map((id, i) => [id, i]));
  return apps.map((a, i) => [a, rank.has(a.id) ? rank.get(a.id) : rank.size + i])
    .sort((x, y) => x[1] - y[1]).map(([a]) => a);
}

/** Enregistre l'ordre du menu (liste complète des identifiants), ou le remet à zéro (liste vide). */
export const saveOrder = (ids) => saveSettings({ app_order: ids });

/** Actions communes du menu contextuel d'une application. */
export function appMenuItems(app, { open } = {}) {
  return [
    ...(open ? [{ label: t('menu.open'), icon: 'external', action: open }] : []),
    ...(app.link ? [{ label: t('links.edit'), icon: 'pencil', action: () => shell.open('settings#shortcuts') }] : []),
    { label: t(isPinned(app.id) ? 'menu.unpin' : 'menu.pin'), icon: 'pin', action: () => togglePin(app.id).catch(() => {}) },
    { label: t(isOnDesktop(app.id) ? 'menu.desktop_remove' : 'menu.desktop_add'), icon: 'monitor',
      action: () => toggleDesktop(app.id).catch(() => {}) },
  ];
}
