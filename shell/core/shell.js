// Ouverture des surfaces (panneaux, fenêtres).
// En natif, foxshell crée une vraie surface Wayland ; dans un navigateur, la session les simule dans la page.

const native = globalThis.webkit?.messageHandlers?.foxshell;
let host = null;
let pending = []; // commandes reçues avant que la session soit prête

export const isNative = Boolean(native);

/** Utilisé par la session de développement pour simuler les surfaces. */
export function setHost(h) {
  host = h;
  if (h) pending.splice(0).forEach(([cmd, surface]) => h[cmd]?.(surface));
}

function send(cmd, surface) {
  if (native) return native.postMessage({ cmd, surface });
  if (host) return host[cmd]?.(surface);
  pending.push([cmd, surface]);
}

export const open = (surface) => send('open', surface);
export const close = (surface) => send('close', surface);
export const toggle = (surface) => send('toggle', surface);

/**
 * Surface native de taille fixe : signale la hauteur occupée par le contenu (collé en bas),
 * pour que seule cette zone capte les clics.
 */
export function fitSurface(surface, el) {
  if (!native) return () => {};
  const ro = new ResizeObserver(() => {
    native.postMessage({ cmd: 'content-height', surface, height: Math.ceil(el.getBoundingClientRect().height) });
  });
  ro.observe(el);
  return () => ro.disconnect();
}

// --- Fenêtres ouvertes (protocole wlr-foreign-toplevel côté foxshell) ---
// Dans un navigateur, elles sont simulées pour pouvoir développer le dock.

let fake = [];
let fakeId = 0;
const emitFake = () => dispatchEvent(new CustomEvent('fx-toplevels', { detail: fake.map((t) => ({ ...t })) }));

/** Demande la liste des fenêtres (réponse : événement « fx-toplevels »). */
export function requestToplevels() {
  if (native) native.postMessage({ cmd: 'toplevels' });
  else emitFake();
}

/** action : activate, minimize, toggle, close */
export function toplevelAction(id, action) {
  if (native) return native.postMessage({ cmd: 'toplevel', id, action });
  const t = fake.find((x) => x.id === id);
  if (!t) return;
  if (action === 'toggle') action = t.activated && !t.minimized ? 'minimize' : 'activate';
  if (action === 'close') fake = fake.filter((x) => x !== t);
  if (action === 'minimize') Object.assign(t, { minimized: true, activated: false });
  if (action === 'activate') {
    fake.forEach((x) => { x.activated = false; });
    Object.assign(t, { minimized: false, activated: true });
  }
  emitFake();
}

/** Navigateur uniquement : simule l'ouverture d'une fenêtre après un lancement. */
export function simulateWindow(app) {
  if (native) return;
  fake.forEach((x) => { x.activated = false; });
  fake.push({ id: ++fakeId, app_id: app.id, title: app.name, activated: true, minimized: false });
  setTimeout(emitFake, 600);
}

/** Écran de connexion : la session est démarrée, foxshell (et labwc) se ferment. */
export function quit() {
  if (native) native.postMessage({ cmd: 'quit' });
}

/** Barre flottante (mode normal) : distance de son bord droit au bord de l'écran, pour y aligner le centre de contrôle. */
export function reportDockEdge(right) {
  if (native) native.postMessage({ cmd: 'dock-edge', right: Math.round(right) });
}
