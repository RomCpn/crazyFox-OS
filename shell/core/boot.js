// Démarrage d'une surface : réglages → thème → langue → app.
import * as api from './api.js';
import * as store from './store.js';
import { DEFAULTS, applySettings, setLanguageHandler } from './settings.js';
import { t } from './i18n.js';
import { APPS, mountApp } from './apps.js';
import * as shell from './shell.js';
import { watchLiveRegions, mirrorCurrent, wrapTab, labelGroups } from './announce.js';
import { revealPasswords } from './reveal.js';

const surface = new URLSearchParams(location.search).get('surface') ?? 'session';
const params = new URLSearchParams(location.search);
document.documentElement.dataset.surface = surface;
// render=soft : mode léger (sans GPU), surfaces opaques — voir foxshell.
document.documentElement.dataset.render = params.get('render') === 'soft' ? 'soft' : 'gpu';
watchLiveRegions(surface); // zones d'annonce lues par Orca (voir announce.js)
mirrorCurrent(); // élément courant (aria-current) annoncé
wrapTab(); // Tab ne sort jamais de la page
labelGroups(); // groupes nommés par leur légende
revealPasswords(); // bouton « Afficher le mot de passe » sur chaque champ de mot de passe

let unmount = null;

async function remount() {
  unmount?.();
  unmount = await mountApp(APPS.includes(surface) ? surface : 'session', document.getElementById('app'));
  // Titre de la fenêtre (foxshell le reprend pour la barre de titre) : « Réglages »…
  // Titre de chaque surface : nom de la fenêtre (barre des tâches) et du document (lecteur d'écran, RGAA 8.6).
  const TITLES = { settings: 'settings.title', store: 'store.title', library: 'library.title', assistant: 'assistant.title', welcome: 'welcome.window_title', installer: 'installer.title',
    desktop: 'desktop.title', dock: 'dock.label', launcher: 'launcher.title', 'control-center': 'cc.title', notifications: 'notify.title', 'notification-center': 'notify.title',
    power: 'power.label', auth: 'auth.title', greeter: 'greeter.window_title', osd: 'osd.window_title', capture: 'capture.window_title',
    'copy-torrents': 'ct.title', tasks: 'tasks.title', calendar: 'agenda.panel_title', agenda: 'agenda.title' };
  // Petits outils : titre de l'outil affiché, posé par apps/tools/tools.js.
  if (surface === 'tools') return;
  document.title = TITLES[surface] ? t(TITLES[surface]) : 'CrazyFox';
}

// État du système partagé par toutes les surfaces : clé du store ← route de l'API.
const STATE = {
  battery: '/power/battery', audio: '/audio/state', net: '/net/state',
  brightness: '/display/brightness', profile: '/power/profile', notifications: '/notifications',
  bluetooth: '/bluetooth', capture: '/capture',
};

async function refreshState() {
  await Promise.all(Object.entries(STATE).map(([key, path]) =>
    api.get(path).then((v) => store.set(key, v)).catch(() => {})));
}

// Liens externes (articles de la bibliothèque, sources de l'assistant…) : ouverts par foxd dans le
// navigateur par défaut. foxshell ne s'appuie ainsi plus sur la gestion des nouvelles fenêtres de WebKit.
if (shell.isNative) {
  addEventListener('click', (e) => {
    const a = e.target.closest?.('a[href]');
    if (!a || !/^https?:\/\//.test(a.href) || a.origin === location.origin) return;
    e.preventDefault();
    api.post('/apps/open-url', { url: a.href }).catch(() => {});
  }, true);
}

// Glisser-déposer : un dépôt que la page ne gère pas est annulé (sinon WebKit ouvrirait l'image ou le
// lien déposé à la place de la page). Les zones de dépôt (bureau) appellent preventDefault avant.
addEventListener('dragover', (e) => {
  if (e.defaultPrevented) return;
  e.preventDefault();
  e.dataTransfer.dropEffect = 'none';
});
addEventListener('drop', (e) => e.preventDefault());

// Liens d'évitement (« Aller au contenu ») : le focus va à la zone visée, sans changer l'adresse.
addEventListener('click', (e) => {
  const a = e.target.closest?.('a.skip-link');
  if (!a) return;
  e.preventDefault();
  document.getElementById(a.getAttribute('href').slice(1))?.focus();
});

setLanguageHandler(remount);
await applySettings(await api.get('/settings').catch(() => DEFAULTS));

api.on('settings.changed', applySettings);
api.on('power.battery', (b) => store.set('battery', b));
api.on('audio.state', (a) => store.set('audio', a));
api.on('net.state', (n) => store.set('net', n));
api.on('display.brightness', (b) => store.set('brightness', b));
api.on('power.profile', (p) => store.set('profile', p));
api.on('bluetooth.state', (b) => store.set('bluetooth', b));
api.on('capture.state', (c) => store.set('capture', c));
api.on('notify.added', (n) => {
  store.set('notifications', [n, ...(store.get('notifications') ?? []).filter((x) => x.id !== n.id)]);
  dispatchEvent(new CustomEvent('fx-notification', { detail: n }));
});
api.on('notify.removed', ({ id }) => store.set('notifications', (store.get('notifications') ?? []).filter((x) => x.id !== id)));
api.on('connection', (ok) => { if (ok) refreshState(); });
api.startEvents();

// Fenêtres ouvertes : envoyées par foxshell (ou simulées dans un navigateur).
addEventListener('fx-toplevels', (e) => store.set('toplevels', e.detail));
shell.requestToplevels();

await remount();
