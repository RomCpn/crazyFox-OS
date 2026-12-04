// Réglages > Écran : luminosité, définition et mise à l'échelle (avec confirmation).
import { html, render, $ } from '../../../core/dom.js';
import { t } from '../../../core/i18n.js';
import { get, post } from '../../../core/api.js';
import * as store from '../../../core/store.js';
import { statusBox, status, selectCtl } from '../ui.js';

const SCALES = [1, 1.25, 1.5, 1.75, 2];
const KEEP_SECONDS = 15;

export default {
  async mount(main, scope) {
    render(main, html`<h2 id="section-title">${t('settings.display')}</h2>${statusBox()}<p class="settings__loading">${t('common.loading')}</p>`);
    let outputs;
    try { outputs = await get('/display/outputs'); } catch (e) { return status(main).error(e); }
    const b = store.get('brightness');
    // Plusieurs écrans : disposition (dupliquer, étendre, un seul écran).
    const layout = outputs.length > 1 ? (await get('/display/layout').catch(() => ({ layout: 'extend' }))).layout : null;

    render(main, html`
      <h2 id="section-title">${t('settings.display')}</h2>${statusBox()}
      ${b?.available ? html`
        <div class="card">
          <div class="row">
            <label class="row__label" for="st-bright">${t('display.brightness')}</label>
            <input class="range settings__range" id="st-bright" type="range" min="5" max="100" value="${b.percent}">
            <output class="settings__value" id="st-bright-value" for="st-bright"></output>
          </div>
        </div>` : ''}
      ${layout ? html`
        <div class="card">
          <div class="row row--stack">
            <span class="row__label" id="st-layout-label">
              <span>${t('display.layout')}</span><span class="row__hint">${t('display.layout_hint')}</span>
            </span>
            <fieldset class="segmented" id="st-layout" aria-labelledby="st-layout-label">
              ${['mirror', 'extend', 'external', 'internal'].map((v) => html`
                <label><input type="radio" name="layout" value="${v}" ${layout === v ? 'checked' : ''}><span>${t(`display.layout_${v}`)}</span></label>`)}
            </fieldset>
          </div>
        </div>` : ''}
      ${outputs.map((o, i) => html`
        <div class="card" data-output="${o.name}">
          <h3 class="settings__label">${o.description || o.name}</h3>
          <div class="row">
            <label class="row__label" for="st-mode-${i}">${t('display.resolution')}</label>
            ${selectCtl(`st-mode-${i}`, o.mode, o.modes.map((m) => [m, m.replace('x', ' × ')]), 'data-field="mode"')}
          </div>
          <div class="row">
            <label class="row__label" for="st-scale-${i}">
              <span>${t('display.scale')}</span><span class="row__hint">${t('display.scale_hint')}</span>
            </label>
            ${selectCtl(`st-scale-${i}`, o.scale, SCALES.map((s) => [s, `${Math.round(s * 100)} %`]), 'data-field="scale"')}
          </div>
        </div>`)}
      <dialog class="confirm" id="st-keep" aria-labelledby="st-keep-title">
        <form method="dialog">
          <h2 id="st-keep-title">${t('display.keep_title')}</h2>
          <p id="st-keep-text"></p>
          <div class="confirm__actions">
            <button class="btn" value="revert">${t('display.revert')}</button>
            <button class="btn btn--accent" value="keep">${t('display.keep')}</button>
          </div>
        </form>
      </dialog>`);
    const m = status(main);

    const bright = $('#st-bright', main);
    if (bright) {
      const show = () => {
        bright.style.setProperty('--fill', `${((bright.value - 5) / 95) * 100}%`);
        $('#st-bright-value', main).textContent = t('audio.percent', { value: +bright.value });
      };
      show();
      bright.addEventListener('input', () => {
        show();
        post('/display/brightness', { percent: +bright.value }).then((v) => store.set('brightness', v)).catch((e) => m.error(e));
      });
    }

    // Changement provisoire : sans confirmation sous 15 s, l'ancien réglage revient.
    const dialog = $('#st-keep', main);
    const askKeep = (onKeep, onRevert) => {
      let left = KEEP_SECONDS;
      const text = $('#st-keep-text', main);
      const tick = () => { text.textContent = t('display.keep_text', { count: left }); };
      tick();
      const timer = setInterval(() => { left -= 1; tick(); if (left <= 0) dialog.close('revert'); }, 1000);
      dialog.returnValue = '';
      dialog.onclose = async () => {
        clearInterval(timer);
        if (dialog.returnValue === 'keep') { await onKeep().catch((err) => m.error(err)); m.ok('display.kept'); }
        else { await onRevert().catch(() => {}); m.ok('display.reverted'); }
      };
      dialog.showModal();
    };
    let currentLayout = layout;
    $('#st-layout', main)?.addEventListener('change', async (e) => {
      const before = currentLayout, next = e.target.value;
      try { outputs = await post('/display/layout', { layout: next }); } catch (err) { return m.error(err); }
      askKeep(async () => { await post('/display/layout', { layout: next, keep: true }); currentLayout = next; },
        async () => {
          await post('/display/layout', { layout: before });
          $(`#st-layout input[value="${before}"]`, main).checked = true;
        });
    });
    main.addEventListener('change', async (e) => {
      const card = e.target.closest('[data-output]');
      if (!card) return;
      const name = card.dataset.output;
      const before = outputs.find((o) => o.name === name);
      const mode = card.querySelector('[data-field="mode"]').value;
      const scale = +card.querySelector('[data-field="scale"]').value;
      try {
        outputs = await post('/display/output', { name, mode, scale });
      } catch (err) {
        return m.error(err);
      }
      askKeep(() => post('/display/output/keep', { name }), async () => {
        outputs = await post('/display/output', { name, mode: before.mode, scale: before.scale }).catch(() => outputs);
        card.querySelector('[data-field="mode"]').value = before.mode;
        card.querySelector('[data-field="scale"]').value = before.scale;
      });
    });
    scope.cleanup(() => dialog.open && dialog.close('revert'));
  },
};
