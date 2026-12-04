// Choix du thème (auto, clair, sombre, contraste), utilisé par le centre de contrôle et les réglages.
import { html, icon } from '../../core/dom.js';
import { t } from '../../core/i18n.js';
import { saveSettings } from '../../core/settings.js';

const THEMES = [
  ['auto', 'auto'], ['light', 'sun'], ['dark', 'moon'], ['contrast', 'contrast'],
];

export const themePicker = (id, current) => html`
  <fieldset class="segmented" id="${id}">
    <legend class="visually-hidden">${t('appearance.theme')}</legend>
    ${THEMES.map(([value, ic]) => html`
      <label>
        <input type="radio" name="${id}" value="${value}" ${value === current ? 'checked' : ''}>
        ${icon(ic)}<span>${t(`appearance.theme_${value}`)}</span>
      </label>`)}
  </fieldset>`;

export function bindThemePicker(fieldset, scope) {
  fieldset.addEventListener('change', (e) => saveSettings({ theme: e.target.value }).catch(() => {}));
  scope.watch('settings', (s) => {
    const input = fieldset.querySelector(`input[value="${s.theme}"]`);
    if (input) input.checked = true;
  });
}
