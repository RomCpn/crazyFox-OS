// Réglages > Stockage : place utilisée par catégorie et nettoyages sans risque (corbeille, miniatures,
// paquets de mise à jour) ; les Téléchargements s'ouvrent pour être triés, jamais vidés d'office. Puis les
// clés et disques branchés, avec leur formatage (drives.js).
import { html, render, $ } from '../../../core/dom.js';
import { t, formatNumber, formatSize } from '../../../core/i18n.js';
import { get, post } from '../../../core/api.js';
import { askConfirm } from '../../shared/confirm.js';
import { statusBox, status } from '../ui.js';
import { mountDrives } from './drives.js';

const CLEAN = {
  trash: { confirm: true },
  cache: {},
  apt_cache: {},
};

export default {
  async mount(main, scope) {
    render(main, html`<h2 id="section-title">${t('settings.storage')}</h2>${statusBox()}<div id="sto-body"><p class="settings__loading">${t('common.loading')}</p></div><div id="sto-drives"></div>`);
    const m = status(main);
    const body = $('#sto-body', main);
    let st = null;

    const draw = () => {
      if (!st) return;
      const size = (list, id) => list?.find((p) => p.id === id)?.bytes ?? 0;
      const used = st.total - st.free - size(st.parts, 'reserved'); // la réserve du disque n'est pas « utilisée »
      const pct = (b) => (st.total ? (b / st.total) * 100 : 0);
      render(body, html`
        <div class="card">
          <p class="storage__summary">${t('storage.summary', { free: formatSize(st.free), total: formatSize(st.total) })}</p>
          <div class="storage__bar" aria-hidden="true">
            ${st.ready ? st.parts.filter((p) => p.bytes > 0).map((p) => html`<span class="storage__seg storage__seg--${p.id}" style="inline-size:${pct(p.bytes).toFixed(2)}%"></span>`)
              : html`<span class="storage__seg storage__seg--system" style="inline-size:${pct(used).toFixed(2)}%"></span>`}
          </div>
          ${st.ready ? html`
            <dl class="storage__legend">
              ${st.parts.filter((p) => p.id !== 'reserved' || p.bytes > 0).map((p) => html`<div><dt><span class="storage__dot storage__dot--${p.id}" aria-hidden="true"></span>${t(`storage.${p.id}`)}</dt><dd>${formatSize(p.bytes)}</dd></div>`)}
              <div><dt><span class="storage__dot storage__dot--free" aria-hidden="true"></span>${t('storage.free')}</dt><dd>${formatSize(st.free)}</dd></div>
            </dl>` : html`<p class="row__hint">${t('storage.scanning')}</p>`}
          ${st.ready ? html`<p class="row__hint">${t('storage.app_data')} : ${t('storage.app_data_hint')}</p>` : ''}
          ${size(st.parts, 'reserved') > 0 ? html`<p class="row__hint">${t('storage.reserved')} : ${t('storage.reserved_hint')}</p>` : ''}
          <p class="row__hint">${t('storage.used_pct', { pct: formatNumber(used / (st.total || 1), { style: 'percent' }) })}</p>
        </div>
        ${st.ready ? html`
        <div class="card">
          <h3 class="settings__label">${t('storage.free_up')}</h3>
          ${Object.keys(CLEAN).map((id) => html`
            <div class="row">
              <span class="row__label"><span>${t(`storage.${id}`)} - ${formatSize(size(st.details, id))}</span><span class="row__hint">${t(`storage.${id}_hint`)}</span></span>
              <button class="btn" type="button" data-clean="${id}" ${size(st.details, id) > 0 ? '' : 'disabled'}>${t(`storage.${id}_action`)}</button>
            </div>`)}
          <div class="row">
            <span class="row__label"><span>${t('storage.downloads')} - ${formatSize(size(st.details, 'downloads'))}</span><span class="row__hint">${t('storage.downloads_hint')}</span></span>
            <button class="btn" type="button" data-open="downloads">${t('storage.open')}</button>
          </div>
        </div>` : ''}`);
    };

    const load = async (fresh) => {
      try { st = await get(fresh ? '/storage?fresh=1' : '/storage'); draw(); } catch (e) { m.error(e); }
    };
    await load(true);
    scope.on('storage.changed', () => load());
    await mountDrives($('#sto-drives', main), scope, m);

    main.addEventListener('click', async (e) => {
      const clean = e.target.closest('[data-clean]')?.dataset.clean;
      const open = e.target.closest('[data-open]')?.dataset.open;
      if (open) {
        try { await post('/storage/open', { target: open }); } catch (err) { m.error(err); }
        return;
      }
      if (!clean) return;
      if (CLEAN[clean].confirm && !(await askConfirm({ title: t(`storage.${clean}_confirm`), text: t(`storage.${clean}_confirm_text`), ok: t(`storage.${clean}_action`), danger: true }))) return;
      try { st = await post('/storage/clean', { target: clean }); draw(); m.ok(`storage.${clean}_done`); } catch (err) { m.error(err); }
    });
  },
};
