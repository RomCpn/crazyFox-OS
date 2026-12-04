// Réglages > Apparence : thème, couleur d'accent, mascotte, mode léger.
import { html, render, icon, $ } from '../../../core/dom.js';
import { get, post } from '../../../core/api.js';
import { t } from '../../../core/i18n.js';
import * as store from '../../../core/store.js';
import { saveSettings } from '../../../core/settings.js';
import { themePicker, bindThemePicker } from '../../shared/theme-picker.js';
import { row } from '../ui.js';

// Fonds unis proposés : clairs pour le thème clair, foncés pour le sombre, tous en automatique.
const WALL_LIGHT = { sand: '#efe7da', sky: '#dce8f1', sage: '#dfe9dd', lavender: '#e7e2f1', blush: '#f3e3e0' };
const WALL_DARK = { slate: '#3b434d', night: '#1e2433', forest: '#23342b', black: '#111111' };
const wallColors = (theme) => (theme === 'light' ? WALL_LIGHT : theme === 'auto' ? { ...WALL_LIGHT, ...WALL_DARK } : WALL_DARK);

// Couleurs d'aperçu des pastilles (valeurs du thème clair).
const ACCENTS = { fox: '#db6f00', forest: '#2a7d4f', ocean: '#1a72ad', berry: '#c2417a', slate: '#56677a', violet: '#7a4cc2' };

export default {
  mount(main, scope) {
    const s = store.get('settings');
    render(main, html`
      <h2 id="section-title">${t('settings.appearance')}</h2>
      <div class="card">
        <h3 class="settings__label">${t('appearance.theme')}</h3>
        ${themePicker('st-theme', s.theme)}
      </div>
      <div class="card">
        <fieldset class="swatches" id="st-accent">
          <legend class="settings__label">${t('appearance.accent')}</legend>
          ${Object.entries(ACCENTS).map(([name, color]) => html`
            <label class="swatch" style="--swatch:${color}" title="${t(`accent.${name}`)}">
              <input type="radio" name="accent" value="${name}" aria-label="${t(`accent.${name}`)}" ${s.accent === name ? 'checked' : ''}>
              ${icon('check')}
            </label>`)}
        </fieldset>
      </div>
      <div class="card">
        <fieldset class="swatches wallpapers" id="st-wall"></fieldset>
        <div class="wall-images">
          <button class="btn" type="button" id="st-wall-pick" aria-expanded="false">${t('appearance.wall_image')}</button>
          ${s.wallpaper?.startsWith('image:') ? html`<span class="row__hint">${t('appearance.wall_image_on')}</span>` : ''}
          <div id="st-wall-list" hidden></div>
        </div>
      </div>
      <div class="card">
        <div class="row row--stack">
          <span class="row__label" id="st-density-label">
            <span>${t('appearance.density')}</span>
            <span class="row__hint">${t('appearance.density_hint')}</span>
          </span>
          <fieldset class="segmented" id="st-density" aria-labelledby="st-density-label">
            ${['compact', 'normal', 'large'].map((v) => html`
              <label><input type="radio" name="density" value="${v}" ${(s.density ?? 'normal') === v ? 'checked' : ''}><span>${t(`appearance.density_${v}`)}</span></label>`)}
          </fieldset>
        </div>
      </div>
      <div class="card">
        <div class="row row--stack">
          <span class="row__label" id="st-render-label">
            <span>${t('appearance.render')}</span>
            <span class="row__hint">${t('appearance.render_hint')}</span>
          </span>
          <fieldset class="segmented settings__render" id="st-render" aria-labelledby="st-render-label">
            ${['auto', 'soft', 'gpu'].map((v) => html`
              <label><input type="radio" name="render" value="${v}" ${(s.render ?? 'auto') === v ? 'checked' : ''}><span>${t(`appearance.render_${v}`)}</span></label>`)}
          </fieldset>
        </div>
      </div>`);

    const save = (patch) => saveSettings(patch).catch(() => {});
    // Pastilles du fond : redessinées quand le thème change (couleurs adaptées).
    const drawWall = (cur) => render($('#st-wall', main), html`
      <legend class="settings__label">${t('appearance.wallpaper')}</legend>
      <label class="swatch swatch--default" title="${t('appearance.wall_default')}">
        <input type="radio" name="wall" value="default" aria-label="${t('appearance.wall_default')}" ${!cur.wallpaper || cur.wallpaper === 'default' ? 'checked' : ''}>
        ${icon('check')}
      </label>
      ${Object.entries(wallColors(cur.theme)).map(([name, color]) => html`
        <label class="swatch" style="--swatch:${color}" title="${t(`appearance.wall_${name}`)}">
          <input type="radio" name="wall" value="color:${color}" aria-label="${t(`appearance.wall_${name}`)}" ${cur.wallpaper === `color:${color}` ? 'checked' : ''}>
          ${icon('check')}
        </label>`)}`);
    drawWall(s);
    let wallTheme = s.theme;
    scope.watch('settings', (cur) => { if (cur.theme !== wallTheme) { wallTheme = cur.theme; drawWall(cur); } });
    bindThemePicker($('#st-theme', main), scope);
    $('#st-accent', main).addEventListener('change', (e) => save({ accent: e.target.value }));
    $('#st-density', main).addEventListener('change', (e) => save({ density: e.target.value }));
    $('#st-wall', main).addEventListener('change', (e) => save({ wallpaper: e.target.value }));
    // Image : choisie parmi les images du dossier Images (et Téléchargements) de l'utilisateur.
    const pick = $('#st-wall-pick', main), list = $('#st-wall-list', main);
    pick.addEventListener('click', async () => {
      const open = list.hidden;
      list.hidden = !open;
      pick.setAttribute('aria-expanded', String(open));
      if (!open) return;
      const images = await get('/wallpaper/images').catch(() => []);
      render(list, images.length ? html`
        <ul class="wall-grid" role="list">${images.map((im) => html`
          <li><button class="wall-thumb" type="button" data-path="${im.path}" aria-label="${t('appearance.wall_use', { name: im.name })}">
            <img src="/api/wallpaper/image?path=${encodeURIComponent(im.path)}" alt="" loading="lazy" decoding="async">
          </button></li>`)}</ul>` : html`<p class="row__hint">${t('appearance.wall_none')}</p>`);
    });
    list.addEventListener('click', async (e) => {
      const b = e.target.closest('[data-path]');
      if (!b) return;
      await post('/wallpaper/use', { path: b.dataset.path }).catch(() => {});
      for (const r of main.querySelectorAll('input[name="wall"]')) r.checked = false;
    });
    $('#st-render', main).addEventListener('change', (e) => save({ render: e.target.value }));
  },
};
