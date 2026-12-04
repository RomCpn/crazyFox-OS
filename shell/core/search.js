// Recherche commune aux applications : sans accents ni majuscules, texte préparé une fois par élément,
// et saisie regroupée (un seul filtrage quand la frappe marque une pause).

/** « Électricité » → « electricite ». */
export const fold = (s) => String(s ?? '').toLowerCase().normalize('NFD').replace(/\p{M}/gu, '');

const prepared = new WeakMap();

/** Texte de recherche d'un élément (champs concaténés, « plié »), calculé à la première recherche. */
export function haystack(item, fields) {
  let h = prepared.get(item);
  if (h === undefined) {
    h = fold(fields.map((f) => item[f]).join(' '));
    prepared.set(item, h);
  }
  return h;
}

/** fn appelée ms après le dernier appel (frappe dans un champ de recherche). */
export function debounce(fn, ms = 150) {
  let timer;
  return (...args) => {
    clearTimeout(timer);
    timer = setTimeout(() => fn(...args), ms);
  };
}
