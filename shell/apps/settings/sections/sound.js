// Réglages > Son : sortie (haut-parleurs, casque…), volume, entrée (micro), son niveau et vu-mètre, son des
// notifications.
import { html, render, $ } from '../../../core/dom.js';
import { t } from '../../../core/i18n.js';
import { get, post } from '../../../core/api.js';
import * as store from '../../../core/store.js';
import { saveSettings } from '../../../core/settings.js';
import { statusBox, status, switchCtl, row } from '../ui.js';

const radioList = (name, devices) => html`
  <fieldset class="choice-list" id="st-${name}">
    <legend class="settings__label">${t(`sound.${name}`)}</legend>
    ${devices.length ? devices.map((d) => html`
      <label class="choice"><input type="radio" name="${name}" value="${d.id}" ${d.default ? 'checked' : ''}><span>${d.name}</span></label>`)
      : html`<p class="row__hint">${t('sound.none')}</p>`}
  </fieldset>`;

export default {
  async mount(main, scope) {
    render(main, html`<h2 id="section-title">${t('settings.sound')}</h2>${statusBox()}<p class="settings__loading">${t('common.loading')}</p>`);
    const msg = status(main);
    let dev;
    try { dev = await get('/audio/devices'); } catch (e) { return msg.error(e); }
    const a = store.get('audio') ?? { volume: 0.5, muted: false };
    render(main, html`
      <h2 id="section-title">${t('settings.sound')}</h2>${statusBox()}
      <div class="card">
        ${radioList('outputs', dev.outputs)}
        <div class="row">
          <label class="row__label" for="st-volume">${t('audio.volume')}</label>
          <input class="range settings__range" id="st-volume" type="range" min="0" max="100" value="${Math.round(a.volume * 100)}">
          <output class="settings__value" id="st-volume-value" for="st-volume"></output>
        </div>
      </div>
      <div class="card">
        ${radioList('inputs', dev.inputs)}
        <div class="row">
          <label class="row__label" for="st-input">${t('sound.input_level')}</label>
          <input class="range settings__range" id="st-input" type="range" min="0" max="100" value="${Math.round(dev.input_volume * 100)}">
          <output class="settings__value" id="st-input-value" for="st-input"></output>
        </div>
        <div class="row">
          <label class="row__label" for="st-input-mute">${t('sound.input_mute')}</label>
          ${switchCtl('st-input-mute', dev.input_muted)}
        </div>
        <div class="row">
          <span class="row__label" id="st-meter-label"><span>${t('sound.meter')}</span><span class="row__hint" id="st-meter-hint">${t(dev.input_muted ? 'sound.meter_muted' : 'sound.meter_hint')}</span></span>
          <meter class="sound-meter" id="st-meter" min="0" max="1" low="0.6" high="0.9" optimum="0.4" value="0" aria-labelledby="st-meter-label"></meter>
        </div>
      </div>
      <div class="card">
        ${row('st-notify-sound', t('sound.notify'), t('sound.notify_hint'), switchCtl('st-notify-sound', store.get('settings')?.notify_sound ?? false))}
      </div>`);
    // Vu-mètre : capture demandée tant que la page est ouverte (renouvelée toutes les 5 s, arrêtée par foxd sinon).
    const meter = $('#st-meter', main);
    const keep = () => post('/audio/meter', { on: true }).catch(() => {});
    keep();
    const timer = setInterval(keep, 5000);
    scope.cleanup(() => { clearInterval(timer); post('/audio/meter', { on: false }).catch(() => {}); });
    // Micro coupé : la barre reste à zéro (selon le pilote, l'enregistrement reçoit encore un signal).
    let inputMuted = Boolean(dev.input_muted);
    scope.on('audio.level', (l) => { meter.value = inputMuted ? 0 : l.level; });
    $('#st-notify-sound', main).addEventListener('change', (e) => saveSettings({ notify_sound: e.target.checked }).catch((err) => status(main).error(err)));
    const m = status(main);
    const fill = (el, out) => {
      el.style.setProperty('--fill', `${el.value}%`);
      out.textContent = t('audio.percent', { value: +el.value });
    };
    const vol = $('#st-volume', main), volOut = $('#st-volume-value', main);
    const inp = $('#st-input', main), inpOut = $('#st-input-value', main);
    fill(vol, volOut);
    fill(inp, inpOut);
    vol.addEventListener('input', () => {
      fill(vol, volOut);
      post('/audio/volume', { value: vol.value / 100 }).then((s) => store.set('audio', s)).catch((e) => m.error(e));
    });
    inp.addEventListener('input', () => fill(inp, inpOut));
    inp.addEventListener('change', () => post('/audio/input', { volume: inp.value / 100 }).catch((e) => m.error(e)));
    $('#st-input-mute', main).addEventListener('change', (e) => {
      inputMuted = e.target.checked;
      if (inputMuted) meter.value = 0;
      $('#st-meter-hint', main).textContent = t(inputMuted ? 'sound.meter_muted' : 'sound.meter_hint');
      post('/audio/input', { muted: e.target.checked }).catch((err) => m.error(err));
    });
    main.addEventListener('change', (e) => {
      if (e.target.name === 'outputs' || e.target.name === 'inputs') {
        post('/audio/default', { id: +e.target.value }).then((s) => store.set('audio', s)).catch((err) => m.error(err));
      }
    });
    scope.watch('audio', (s) => {
      if (document.activeElement !== vol) { vol.value = Math.round(s.volume * 100); fill(vol, volOut); }
    });
  },
};
