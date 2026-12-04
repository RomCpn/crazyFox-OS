// Réglages > Applications par défaut : quelle application ouvre les pages web, vidéos, musiques, images…
import { html, render, $ } from '../../../core/dom.js';
import { t } from '../../../core/i18n.js';
import { get, post } from '../../../core/api.js';
import * as shell from '../../../core/shell.js';
import { statusBox, status, row, selectCtl } from '../ui.js';

export default {
  async mount(main, scope) {
    render(main, html`<h2 id="section-title">${t('settings.defaults')}</h2>${statusBox()}<div id="df-body"><p class="settings__loading">${t('common.loading')}</p></div>`);
    const m = status(main);
    const body = $('#df-body', main);

    const draw = (list) => render(body, html`
      <div class="card">
        <p class="row__hint">${t('defaults.intro')}</p>
        ${list.map((d) => d.candidates.length
          ? row(`df-${d.role}`, t(`defaults.${d.role}`), t(`defaults.${d.role}_hint`), selectCtl(`df-${d.role}`, d.current,
            [...(d.current ? [] : [['', t('defaults.none')]]), ...d.candidates.map((c) => [c.id, c.name])], `data-role="${d.role}"`))
          : html`
            <div class="row">
              <span class="row__label"><span>${t(`defaults.${d.role}`)}</span><span class="row__hint">${t('defaults.no_app')}</span></span>
              <button class="btn" type="button" data-store>${t('defaults.find')}</button>
            </div>`)}
      </div>`);

    const load = async () => {
      try { draw(await get('/apps/defaults')); } catch (e) { m.error(e); render(body, ''); }
    };
    await load();
    scope.on('apps.changed', load);

    main.addEventListener('change', async (e) => {
      const role = e.target.dataset.role;
      if (!role || !e.target.value) return;
      try { draw(await post('/apps/defaults', { role, id: e.target.value })); m.ok('settings.saved'); $(`#df-${role}`, main)?.focus(); } catch (err) { m.error(err); }
    });
    main.addEventListener('click', (e) => { if (e.target.closest('[data-store]')) shell.open('store'); });
  },
};
