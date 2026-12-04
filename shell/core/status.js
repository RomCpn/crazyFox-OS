// Zone de message des applications (role="status") : erreur, confirmation, ou vide.
import { html, raw } from './dom.js';
import { t } from './i18n.js';

export const statusBox = (id) => html`<p class="section-status" ${id ? raw(`id="${id}"`) : ''} role="status" aria-live="polite"></p>`;

/**
 * Commandes d'une zone de message : set(type, clé, paramètres) avec type « ok », « error » ou "" ;
 * error accepte une erreur de l'API (sa clé) ou directement une clé ; show(type, texte déjà traduit).
 */
export function statusOf(el) {
  const show = (kind, text) => {
    if (!el) return;
    el.className = kind ? `section-status section-status--${kind}` : 'section-status';
    el.textContent = text ?? '';
  };
  const set = (kind, key, params) => show(kind, key ? t(key, params) : '');
  return {
    show,
    set,
    ok: (key, params) => set('ok', key, params),
    error: (e, params) => set('error', typeof e === 'string' ? e : e?.key ?? 'errors.internal', params),
    clear: () => set('', ''),
  };
}
