// Outils communs aux sections des réglages.
import { html, raw } from '../../core/dom.js';
import { t } from '../../core/i18n.js';
import { statusOf } from '../../core/status.js';

export { statusBox } from '../../core/status.js';

/** Ligne libellé + aide + contrôle. */
export const row = (id, label, hint, control) => html`
  <div class="row">
    <label class="row__label" for="${id}">
      <span>${label}</span>${hint ? html`<span class="row__hint">${hint}</span>` : ''}
    </label>
    ${control}
  </div>`;

export const switchCtl = (id, checked, attrs = '') =>
  html`<input class="switch" id="${id}" type="checkbox" role="switch" ${checked ? 'checked' : ''} ${raw(attrs)}>`;

/** Liste déroulante : options = [[valeur, libellé], …]. */
export const selectCtl = (id, value, options, attrs = '') => html`
  <select class="field" id="${id}" ${raw(attrs)}>
    ${options.map(([v, l]) => html`<option value="${v}" ${String(v) === String(value) ? 'selected' : ''}>${l}</option>`)}
  </select>`;

/** Délais d'inactivité proposés (secondes, 0 = jamais). */
export const delayOptions = (values = [0, 60, 120, 300, 600, 900, 1800, 3600]) =>
  values.map((v) => [v, v === 0 ? t('time.never') : v < 3600 ? t('time.minutes', { m: v / 60 }) : t('time.hours', { count: v / 3600 })]);

/** Zone de message (erreur ou confirmation) en haut d'une section. */
export const status = (main) => statusOf(main.querySelector('.section-status'));
