// Réglages > Énergie : profil, inactivité (écran, verrouillage, veille), capot, bouton d'alimentation.
import { html, render, $ } from '../../../core/dom.js';
import { t } from '../../../core/i18n.js';
import { get, post } from '../../../core/api.js';
import * as store from '../../../core/store.js';
import { saveSettings } from '../../../core/settings.js';
import { statusBox, status, row, switchCtl, selectCtl, delayOptions } from '../ui.js';

const LID = ['suspend', 'lock', 'ignore', 'poweroff'];

export default {
  async mount(main, scope) {
    const s = store.get('settings');
    const idle = s.idle;
    const prof = store.get('profile');
    const sys = await get('/sysconf').catch(() => null);
    const hasBattery = store.get('battery')?.present;
    const lidOpts = LID.map((v) => [v, t(`power.lid_${v}`)]);

    render(main, html`
      <h2 id="section-title">${t('settings.power')}</h2>${statusBox()}
      ${prof?.available ? html`
        <div class="card">
          <h3 class="settings__label" id="st-profile-title">${t('power.profile_title')}</h3>
          <fieldset class="segmented" id="st-profile" aria-labelledby="st-profile-title">
            ${prof.choices.map((c) => html`
              <label><input type="radio" name="profile" value="${c}" ${c === prof.active ? 'checked' : ''}><span>${t(`power.profile_${c}`)}</span></label>`)}
          </fieldset>
        </div>` : ''}
      <div class="card" id="st-idle">
        <h3 class="settings__label">${t('power.idle')}</h3>
        ${row('st-screen-ac', t('power.screen_off'), hasBattery ? t('power.on_ac') : '', selectCtl('st-screen-ac', idle.screen_ac, delayOptions(), 'data-idle="screen_ac"'))}
        ${hasBattery ? row('st-screen-bat', t('power.screen_off'), t('power.on_battery'), selectCtl('st-screen-bat', idle.screen_battery, delayOptions(), 'data-idle="screen_battery"')) : ''}
        ${row('st-suspend-ac', t('power.suspend_after'), hasBattery ? t('power.on_ac') : '', selectCtl('st-suspend-ac', idle.suspend_ac, delayOptions(), 'data-idle="suspend_ac"'))}
        ${hasBattery ? row('st-suspend-bat', t('power.suspend_after'), t('power.on_battery'), selectCtl('st-suspend-bat', idle.suspend_battery, delayOptions(), 'data-idle="suspend_battery"')) : ''}
        ${row('st-lock', t('power.lock_screen'), t('power.lock_screen_hint'), switchCtl('st-lock', idle.lock, 'data-idle="lock"'))}
      </div>
      ${sys ? html`
        <div class="card" id="st-keys">
          <h3 class="settings__label">${t('power.buttons')}</h3>
          ${hasBattery ? html`
            ${row('st-lid-bat', t('power.lid'), t('power.on_battery'), selectCtl('st-lid-bat', sys.lid_battery, lidOpts, 'data-key="lid_battery"'))}
            ${row('st-lid-ac', t('power.lid'), t('power.on_ac'), selectCtl('st-lid-ac', sys.lid_ac, lidOpts, 'data-key="lid_ac"'))}` : ''}
          ${row('st-power-key', t('power.power_key'), '', selectCtl('st-power-key', sys.power_key,
            ['ask', 'poweroff', 'suspend', 'ignore'].map((v) => [v, t(v === 'ask' ? 'power.key_ask' : `power.lid_${v}`)]), 'data-key="power_key"'))}
          <p class="row__hint">${t('settings.admin_hint')}</p>
        </div>` : ''}`);
    const m = status(main);

    $('#st-profile', main)?.addEventListener('change', (e) =>
      post('/power/profile', { profile: e.target.value }).then((p) => store.set('profile', p)).catch((err) => m.error(err)));

    $('#st-idle', main).addEventListener('change', (e) => {
      const key = e.target.dataset.idle;
      if (!key) return;
      const next = { ...store.get('settings').idle, [key]: e.target.type === 'checkbox' ? e.target.checked : +e.target.value };
      saveSettings({ idle: next }).then(() => m.ok('settings.saved')).catch((err) => m.error(err));
    });

    $('#st-keys', main)?.addEventListener('change', async (e) => {
      if (!e.target.dataset.key) return;
      const cur = await get('/sysconf');
      const body = { lid_battery: cur.lid_battery, lid_ac: cur.lid_ac, power_key: cur.power_key, [e.target.dataset.key]: e.target.value };
      post('/sysconf/power', body).then(() => m.ok('settings.saved')).catch((err) => {
        m.error(err);
        e.target.value = cur[e.target.dataset.key];
      });
    });
  },
};
