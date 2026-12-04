// Réglages utilisateur : lecture, application, enregistrement.
import * as api from './api.js';
import * as store from './store.js';
import { applyTheme } from './theme.js';
import { setLanguage } from './i18n.js';

export const DEFAULTS = { theme: 'dark', accent: 'fox', lang: 'fr', reduce_motion: false, text_scale: 1 };

let onLanguageChange = () => {};
export const setLanguageHandler = (fn) => { onLanguageChange = fn; };

export async function applySettings(s) {
  const prev = store.get('settings');
  store.set('settings', s);
  applyTheme(s);
  if (!prev || prev.lang !== s.lang) {
    await setLanguage(s.lang);
    if (prev) await onLanguageChange();
  }
}

/** Enregistre une modification partielle ; foxd renvoie les réglages complets. */
export async function saveSettings(patch) {
  await applySettings(await api.post('/settings', patch));
}
