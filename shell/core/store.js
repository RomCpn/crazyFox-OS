// État partagé minimal : des clés, des valeurs, des abonnés.

const state = new Map();
const subs = new Map();

export const get = (key) => state.get(key);

export function set(key, value) {
  state.set(key, value);
  subs.get(key)?.forEach((fn) => fn(value));
}

/** Appelle fn tout de suite (si la clé existe) puis à chaque changement. */
export function watch(key, fn) {
  if (!subs.has(key)) subs.set(key, new Set());
  subs.get(key).add(fn);
  if (state.has(key)) fn(state.get(key));
  return () => subs.get(key).delete(fn);
}
