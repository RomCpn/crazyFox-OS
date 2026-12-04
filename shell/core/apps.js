// Chargement des apps du shell. Chaque app : apps/<nom>/<nom>.js et apps/<nom>/<nom>.css.
import { useStyle } from './dom.js';
import { watch } from './store.js';
import { on } from './api.js';

export const APPS = ['session', 'desktop', 'dock', 'launcher', 'control-center', 'notifications', 'notification-center', 'osd', 'settings', 'store', 'library', 'assistant', 'power', 'auth', 'greeter', 'welcome', 'installer', 'capture', 'copy-torrents', 'tasks', 'tools', 'calendar', 'agenda'];

async function loadApp(name) {
  if (!APPS.includes(name)) throw new Error(`app inconnue : ${name}`);
  useStyle(`apps/${name}/${name}.css`);
  return (await import(`../apps/${name}/${name}.js`)).default;
}

/**
 * Contexte de montage : les abonnements et minuteries enregistrés ici
 * sont libérés quand l'app est démontée (changement de langue, fermeture).
 */
export function createScope() {
  const cleanups = [];
  let disposed = false;
  // Après le démontage (une section quittée pendant un chargement), ce qui s'enregistre encore est
  // libéré tout de suite : ni minuterie ni abonnement orphelins.
  const add = (fn) => { if (disposed) fn(); else cleanups.push(fn); };
  return {
    watch: (key, fn) => add(watch(key, fn)),
    on: (type, fn) => add(on(type, fn)),
    cleanup: add,
    get disposed() { return disposed; },
    dispose: () => { disposed = true; cleanups.splice(0).forEach((fn) => fn()); },
  };
}

/**
 * Monte une app dans root ; renvoie la fonction de démontage. Au démontage, root est remplacé par une
 * copie vide : les écouteurs que l'app y avait posés disparaissent avec lui (sinon, après un changement
 * de langue, chaque clic était traité deux fois).
 */
export async function mountApp(name, root) {
  const app = await loadApp(name);
  const scope = createScope();
  await app.mount(root, scope);
  return () => { scope.dispose(); root.replaceWith(root.cloneNode(false)); };
}

/** Rappelle fn à chaque changement de minute (une seule minuterie, alignée sur l'horloge). */
export function everyMinute(scope, fn) {
  let timer;
  const tick = () => {
    fn(new Date());
    timer = setTimeout(tick, 60000 - (Date.now() % 60000) + 50);
  };
  tick();
  scope.cleanup(() => clearTimeout(timer));
}
