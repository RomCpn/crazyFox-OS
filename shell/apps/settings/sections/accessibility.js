// Réglages > Accessibilité : taille du texte, animations, contraste élevé, lecteur d'écran et sa voix, aides au clavier,
// clavier visuel, loupe, durée des notifications.
import { html, render, $ } from '../../../core/dom.js';
import { t, formatNumber } from '../../../core/i18n.js';
import * as store from '../../../core/store.js';
import { saveSettings } from '../../../core/settings.js';
import { statusBox, status, row, switchCtl, selectCtl } from '../ui.js';

export default {
  mount(main, scope) {
    const s = store.get('settings');
    const delays = [[0, t('a11y.off')], ...[300, 500, 1000].map((ms) => [ms, t('a11y.seconds', { n: formatNumber(ms / 1000) })])];
    const notifyDurations = [...[5, 10, 20, 30].map((n) => [n, t('a11y.seconds', { n: formatNumber(n) })]), [0, t('a11y.notify_until_closed')]];
    render(main, html`
      <h2 id="section-title">${t('settings.accessibility')}</h2>${statusBox()}
      <div class="card">
        <div class="row">
          <label class="row__label" for="st-text">
            <span>${t('appearance.text_size')}</span><span class="row__hint">${t('appearance.text_size_hint')}</span>
          </label>
          <input class="range settings__text-range" id="st-text" type="range" min="100" max="200" step="25" value="${Math.round(s.text_scale * 100)}">
          <output class="settings__value" id="st-text-value" for="st-text"></output>
        </div>
        ${row('st-contrast', t('a11y.contrast'), t('a11y.contrast_hint'), switchCtl('st-contrast', s.theme === 'contrast'))}
        ${row('st-motion', t('appearance.reduce_motion'), t('appearance.reduce_motion_hint'), switchCtl('st-motion', s.reduce_motion))}
        ${row('st-cursor', t('a11y.large_cursor'), t('a11y.large_cursor_hint'), switchCtl('st-cursor', s.large_cursor))}
        ${row('st-notify-time', t('a11y.notify_duration'), t('a11y.notify_duration_hint'), selectCtl('st-notify-time', s.notify_seconds ?? 10, notifyDurations))}
      </div>
      <div class="card">
        ${row('st-reader', t('a11y.screen_reader'), t('a11y.screen_reader_hint'), switchCtl('st-reader', s.screen_reader))}
        ${row('st-voice', t('a11y.reader_voice'), t('a11y.reader_voice_hint'), selectCtl('st-voice', s.reader_voice || 'jessica',
          [['jessica', t('a11y.voice_jessica')], ['pierre', t('a11y.voice_pierre')]]))}
      </div>
      <div class="card">
        <h3 class="settings__label">${t('a11y.keyboard')}</h3>
        ${row('st-sticky', t('a11y.sticky'), t('a11y.sticky_hint'), switchCtl('st-sticky', s.keys?.sticky))}
        ${row('st-slow', t('a11y.slow'), t('a11y.slow_hint'), selectCtl('st-slow', s.keys?.slow_ms ?? 0, delays))}
        ${row('st-bounce', t('a11y.bounce'), t('a11y.bounce_hint'), selectCtl('st-bounce', s.keys?.bounce_ms ?? 0, delays))}
        ${row('st-osk', t('a11y.osk'), t('a11y.osk_hint'), switchCtl('st-osk', s.osk))}
      </div>
      <div class="card">
        <h3 class="settings__label">${t('a11y.magnifier')}</h3>
        <p class="row__hint">${t('a11y.magnifier_hint')}</p>
        ${row('st-mag-mode', t('a11y.magnifier_mode'), '', selectCtl('st-mag-mode', s.magnifier?.fullscreen === false ? 'lens' : 'full',
          [['full', t('a11y.magnifier_full')], ['lens', t('a11y.magnifier_lens')]]))}
        ${row('st-mag-scale', t('a11y.magnifier_scale'), '', selectCtl('st-mag-scale', s.magnifier?.scale ?? 2,
          [1.5, 2, 3, 4].map((v) => [v, t('a11y.magnifier_times', { n: formatNumber(v) })])))}
        <dl class="settings__facts">
          <dt><kbd>Super</kbd> + <kbd>Alt</kbd> + <kbd>8</kbd></dt><dd>${t('a11y.magnifier_toggle')}</dd>
          <dt><kbd>Super</kbd> + <kbd>Alt</kbd> + <kbd>=</kbd> / <kbd>-</kbd></dt><dd>${t('a11y.magnifier_zoom')}</dd>
          <dt><kbd>Super</kbd> + ${t('a11y.wheel')}</dt><dd>${t('a11y.magnifier_zoom')}</dd>
        </dl>
      </div>
      <div class="card">
        <h3 class="settings__label">${t('a11y.shortcuts')}</h3>
        <dl class="settings__facts">
          <dt><kbd>Super</kbd></dt><dd>${t('launcher.title')}</dd>
          <dt><kbd>Super</kbd> + <kbd>A</kbd></dt><dd>${t('cc.title')}</dd>
          <dt><kbd>Super</kbd> + <kbd>,</kbd></dt><dd>${t('settings.title')}</dd>
          <dt><kbd>Super</kbd> + <kbd>L</kbd></dt><dd>${t('power.lock')}</dd>
          <dt><kbd>Super</kbd> + <kbd>Alt</kbd> + <kbd>S</kbd></dt><dd>${t('a11y.screen_reader')}</dd>
          <dt><kbd>Super</kbd> + <kbd>Alt</kbd> + <kbd>8</kbd></dt><dd>${t('a11y.magnifier')}</dd>
          <dt><kbd>Super</kbd> + <kbd>Entrée</kbd></dt><dd>${t('a11y.terminal')}</dd>
          <dt><kbd>Alt</kbd> + <kbd>Tab</kbd></dt><dd>${t('a11y.next_window')}</dd>
          <dt><kbd>Ctrl</kbd> + <kbd>${t('tasks.key_shift')}</kbd> + <kbd>${t('tasks.key_esc')}</kbd></dt><dd>${t('tasks.title')}</dd>
        </dl>
      </div>`);
    const m = status(main);
    const save = (patch) => saveSettings(patch).catch((err) => m.error(err));
    const text = $('#st-text', main), textValue = $('#st-text-value', main);
    const showText = () => {
      text.style.setProperty('--fill', `${(text.value - 100)}%`);
      textValue.textContent = formatNumber(text.value / 100, { style: 'percent' });
    };
    showText();
    text.addEventListener('input', showText);
    text.addEventListener('change', () => save({ text_scale: text.value / 100 }));
    $('#st-contrast', main).addEventListener('change', (e) => save({ theme: e.target.checked ? 'contrast' : (store.get('settings')?.theme_before || 'auto') }));
    $('#st-motion', main).addEventListener('change', (e) => save({ reduce_motion: e.target.checked }));
    $('#st-cursor', main).addEventListener('change', (e) => save({ large_cursor: e.target.checked }));
    $('#st-notify-time', main).addEventListener('change', (e) => save({ notify_seconds: Number(e.target.value) }));
    $('#st-reader', main).addEventListener('change', (e) => save({ screen_reader: e.target.checked }));
    $('#st-voice', main).addEventListener('change', (e) => save({ reader_voice: e.target.value }));
    const saveKeys = () => save({ keys: { sticky: $('#st-sticky', main).checked, slow_ms: Number($('#st-slow', main).value), bounce_ms: Number($('#st-bounce', main).value) } });
    for (const id of ['#st-sticky', '#st-slow', '#st-bounce']) $(id, main).addEventListener('change', saveKeys);
    $('#st-osk', main).addEventListener('change', (e) => save({ osk: e.target.checked }));
    const saveMag = () => save({ magnifier: { fullscreen: $('#st-mag-mode', main).value === 'full', scale: Number($('#st-mag-scale', main).value) } });
    $('#st-mag-mode', main).addEventListener('change', saveMag);
    $('#st-mag-scale', main).addEventListener('change', saveMag);
    scope.watch('settings', (v) => {
      $('#st-reader', main).checked = v.screen_reader;
      $('#st-contrast', main).checked = v.theme === 'contrast';
      $('#st-osk', main).checked = Boolean(v.osk);
    });
  },
};
