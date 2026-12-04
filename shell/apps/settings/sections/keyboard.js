// Réglages > Clavier et souris : dispositions du clavier (plusieurs, Super+Espace), pavé tactile et souris.
import { html, render, $ } from '../../../core/dom.js';
import { t } from '../../../core/i18n.js';
import { get, post } from '../../../core/api.js';
import * as store from '../../../core/store.js';
import { saveSettings } from '../../../core/settings.js';
import { statusBox, status, row, switchCtl, selectCtl } from '../ui.js';
import { keyboardPreview } from '../../shared/keymaps.js';

// Dispositions proposées : [disposition xkb, variante, clé de traduction, 1re rangée] (aperçu complet : shared/keymaps.js).
export const LAYOUTS = [
  ['fr', '', 'fr', 'AZERTYUIOP'],
  ['fr', 'mac', 'fr_mac', 'AZERTYUIOP'],
  ['fr', 'bepo', 'fr_bepo', 'BÉPOÈ^VDLJZ'],
  ['fr', 'oss', 'fr_oss', 'AZERTYUIOP'],
  ['be', '', 'be', 'AZERTYUIOP'],
  ['ch', 'fr', 'ch_fr', 'QWERTZUIOP'],
  ['ca', 'fr', 'ca_fr', 'QWERTYUIOP'],
  ['us', '', 'us', 'QWERTYUIOP'],
  ['us', 'mac', 'us_mac', 'QWERTYUIOP'],
  ['us', 'intl', 'us_intl', 'QWERTYUIOP'],
  ['gb', '', 'gb', 'QWERTYUIOP'],
  ['de', '', 'de', 'QWERTZUIOP'],
  ['es', '', 'es', 'QWERTYUIOP'],
  ['it', '', 'it', 'QWERTYUIOP'],
  ['pt', '', 'pt', 'QWERTYUIOP'],
];

const SPEEDS = [-1, -0.75, -0.5, -0.25, 0, 0.25, 0.5, 0.75, 1];

export default {
  async mount(main) {
    const sys = await get('/sysconf').catch(() => ({ layout: 'fr', variant: '' }));
    const input = store.get('settings').input;
    // Dispositions du système : listes xkb (« fr,us » / « ,intl ») ; la première est la principale.
    const variants = (sys.variant || '').split(',');
    let chosen = (sys.layout || 'fr').split(',').map((l, i) => `${l}:${variants[i] || ''}`);
    const cur = chosen[0];
    const label = (key) => {
      const l = LAYOUTS.find(([a, b]) => `${a}:${b}` === key);
      return l ? t(`keyboard.l_${l[2]}`) : key.replace(/:$/, '');
    };

    render(main, html`
      <h2 id="section-title">${t('settings.keyboard')}</h2>${statusBox()}
      <div class="card">
        ${row('st-layout', t('keyboard.layout'), t('keyboard.layout_hint'),
          selectCtl('st-layout', cur, LAYOUTS.map(([l, v, key]) => [`${l}:${v}`, t(`keyboard.l_${key}`)])))}
        <div id="st-preview">${keyboardPreview(cur)}</div>
        <div class="kbd-extra">
          <h3 class="settings__label" id="st-extra-title">${t('keyboard.extra')}</h3>
          <p class="row__hint">${t('keyboard.extra_hint')}</p>
          <ul class="device-list" role="list" id="st-extra" aria-labelledby="st-extra-title"></ul>
          <div class="row" id="st-add-row">
            <label class="row__label" for="st-add">${t('keyboard.add')}</label>
            <select class="field" id="st-add"></select>
            <button class="btn" type="button" id="st-add-btn">${t('keyboard.add_button')}</button>
          </div>
        </div>
        <div class="row">
          <label class="row__label" for="st-try">${t('keyboard.try')}</label>
          <input class="field" id="st-try" type="text" autocomplete="off" spellcheck="false">
        </div>
      </div>
      <div class="card" id="st-input">
        <h3 class="settings__label">${t('keyboard.pointer')}</h3>
        ${row('st-tap', t('keyboard.tap'), t('keyboard.tap_hint'), switchCtl('st-tap', input.tap, 'data-input="tap"'))}
        ${row('st-natural', t('keyboard.natural'), t('keyboard.natural_hint'), switchCtl('st-natural', input.natural_scroll, 'data-input="natural_scroll"'))}
        <div class="row">
          <label class="row__label" for="st-speed">${t('keyboard.speed')}</label>
          <input class="range settings__range" id="st-speed" type="range" min="0" max="${SPEEDS.length - 1}" step="1"
            value="${SPEEDS.indexOf(input.speed)}" data-input="speed" aria-valuetext="${t('keyboard.speed_value', { value: SPEEDS.indexOf(input.speed) + 1 })}">
        </div>
        ${row('st-left', t('keyboard.left_handed'), '', switchCtl('st-left', input.left_handed, 'data-input="left_handed"'))}
      </div>`);
    const m = status(main);

    const save = () => {
      const pairs = chosen.map((k) => k.split(':'));
      return post('/sysconf/keyboard', { layout: pairs.map((p) => p[0]).join(','), variant: pairs.map((p) => p[1]).join(',').replace(/^,+$/, '') })
        .then(() => m.ok(chosen.length > 1 ? 'keyboard.applied_multi' : 'keyboard.applied')).catch((err) => m.error(err));
    };
    const drawExtra = () => {
      render($('#st-extra', main), chosen.length > 1 ? html`${chosen.slice(1).map((k) => html`
        <li class="device"><span class="device__name">${label(k)}</span>
          <span class="device__actions"><button class="btn btn--ghost" type="button" data-remove="${k}" aria-label="${t('keyboard.remove_name', { name: label(k) })}">${t('keyboard.remove')}</button></span></li>`)}`
        : html`<li class="row__hint">${t('keyboard.extra_none')}</li>`);
      const free = LAYOUTS.filter(([l, v]) => !chosen.includes(`${l}:${v}`));
      render($('#st-add', main), html`${free.map(([l, v, key]) => html`<option value="${l}:${v}">${t(`keyboard.l_${key}`)}</option>`)}`);
      $('#st-add-row', main).hidden = chosen.length >= 4 || !free.length;
    };
    drawExtra();
    $('#st-layout', main).addEventListener('change', (e) => {
      render($('#st-preview', main), keyboardPreview(e.target.value));
      chosen = [e.target.value, ...chosen.slice(1).filter((k) => k !== e.target.value)];
      drawExtra();
      save();
    });
    $('#st-add-btn', main).addEventListener('click', () => {
      chosen = [...chosen, $('#st-add', main).value];
      drawExtra();
      save();
    });
    $('#st-extra', main).addEventListener('click', (e) => {
      const k = e.target.closest('[data-remove]')?.dataset.remove;
      if (!k) return;
      chosen = chosen.filter((x) => x !== k);
      drawExtra();
      save();
      $('#st-add', main).focus();
    });

    const speed = $('#st-speed', main);
    const fill = () => speed.style.setProperty('--fill', `${(speed.value / (SPEEDS.length - 1)) * 100}%`);
    fill();
    speed.addEventListener('input', () => {
      fill();
      speed.setAttribute('aria-valuetext', t('keyboard.speed_value', { value: +speed.value + 1 }));
    });
    $('#st-input', main).addEventListener('change', (e) => {
      const key = e.target.dataset.input;
      if (!key) return;
      const value = key === 'speed' ? SPEEDS[+e.target.value] : e.target.checked;
      saveSettings({ input: { ...store.get('settings').input, [key]: value } }).catch((err) => m.error(err));
    });
  },
};
