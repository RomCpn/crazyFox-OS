// Réglages > À propos : version, matériel, compatibilité de l'assistant, bilan de l'ordinateur
// (checkup.js), rapport de diagnostic.
import { html, render, $ } from '../../../core/dom.js';
import { t, formatNumber } from '../../../core/i18n.js';
import { get, post } from '../../../core/api.js';
import { statusBox, status } from '../ui.js';
import { mountCheckup } from './checkup.js';

export default {
  async mount(main, scope) {
    render(main, html`<h2 id="section-title">${t('settings.about')}</h2><p class="settings__loading">${t('common.loading')}</p>`);
    const info = await get('/system/info').catch(() => null);
    const ai = !info ? 'about.ai_unknown'
      : info.mem_mb >= 7500 && info.avx2 ? 'about.ai_full'
        : info.mem_mb >= 3800 ? 'about.ai_small'
          : info.mem_mb >= 2800 ? 'about.ai_tiny' : 'about.ai_none';
    render(main, html`
      <h2 id="section-title">${t('settings.about')}</h2>${statusBox()}
      <div class="card settings__facts settings__hero">
        <div class="hero">
          <img class="fox" src="assets/fox/logo.png" srcset="assets/fox/logo@2x.png 2x" alt="" width="164" height="120" decoding="async">
        </div>
        <div>
          <p class="settings__brand">CrazyFox</p>
          <p class="row__hint">${t('about.version', { version: info?.crazyfox_version ?? '-' })}</p>
          ${info?.installed_version ? html`<p class="row__hint">${t('about.restart_to_finish', { version: info.installed_version })}</p>` : ''}
          <p>${t('about.tagline')}</p>
        </div>
      </div>
      ${info ? html`
      <div class="card">
        <dl class="settings__facts">
          <dt>${t('about.system')}</dt><dd>${info.os || '-'}</dd>
          <dt>${t('about.kernel')}</dt><dd>${info.kernel || '-'}</dd>
          <dt>${t('about.cpu')}</dt><dd>${info.cpu || '-'} (${t('about.cores', { count: info.cores })})</dd>
          <dt>${t('about.memory')}</dt><dd>${t('about.memory_value', { value: formatNumber(info.mem_mb / 1024, { maximumFractionDigits: 1 }) })}</dd>
          <dt>${t('about.render')}</dt><dd>${t(info.render === 'soft' ? 'about.render_soft' : 'about.render_gpu')}</dd>
          <dt>${t('about.assistant')}</dt><dd>${t(ai)}</dd>
        </dl>
      </div>` : ''}
      <div id="ab-checkup"></div>
      <div class="card">
        <h3 class="settings__label">${t('about.help')}</h3>
        <div class="row">
          <span class="row__label"><span>${t('about.report')}</span><span class="row__hint">${t('about.report_hint')}</span></span>
          <button class="btn" type="button" id="ab-report">${t('about.report_action')}</button>
        </div>
        <div class="row" id="ab-report-done" hidden>
          <span class="row__label"><span id="ab-report-name"></span><span class="row__hint">${t('about.report_where')}</span></span>
          <button class="btn" type="button" id="ab-open">${t('storage.open')}</button>
        </div>
      </div>`);
    const m = status(main);
    await mountCheckup($('#ab-checkup', main), scope);
    $('#ab-report', main).addEventListener('click', async (e) => {
      const btn = e.currentTarget;
      btn.disabled = true;
      btn.textContent = t('about.report_running');
      try {
        const r = await post('/system/report', {});
        $('#ab-report-name', main).textContent = r.name;
        $('#ab-report-done', main).hidden = false;
        m.ok('about.report_done');
      } catch (err) { m.error(err); }
      btn.disabled = false;
      btn.textContent = t('about.report_action');
    });
    $('#ab-open', main).addEventListener('click', () => post('/storage/open', { target: 'downloads' }).catch((err) => m.error(err)));
  },
};
