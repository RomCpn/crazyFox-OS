// Un seul observateur des changements de la page, partagé (annonces, élément courant, groupes de champs,
// champs de mot de passe) : avant, chacune de ces fonctions avait le sien sur toute la page, et chaque
// changement (gestionnaire de tâches redessiné, réponse de l'assistant mot à mot) les réveillait tous.

const handlers = new Set();
let mo = null;

/** fn(mutations) à chaque lot de changements de la page ; renvoie la fonction de désinscription. */
export function onMutations(fn) {
  handlers.add(fn);
  if (!mo) {
    mo = new MutationObserver((list) => { for (const h of handlers) h(list); });
    mo.observe(document.body, { subtree: true, childList: true, characterData: true, attributes: true, attributeFilter: ['aria-current'] });
  }
  return () => handlers.delete(fn);
}
