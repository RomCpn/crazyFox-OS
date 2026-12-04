// Réglages > Mises à jour : Debian et CrazyFox (apt), canal, correctifs automatiques.
import { html, render, icon, $ } from '../../../core/dom.js';
import { t, formatAgo } from '../../../core/i18n.js';
import { get, post } from '../../../core/api.js';
import { statusBox, status, row, switchCtl, selectCtl } from '../ui.js';

const since = (ms) => (ms ? formatAgo(ms) : t('updates.never_checked'));

export default {
  async mount(main, scope) {
    render(main, html`
      <h2 id="section-title">${t('settings.updates')}</h2>${statusBox()}
      <div class="card" id="up-state"></div>
      <div class="card">
        ${row('up-channel', t('updates.channel'), t('updates.channel_hint'), selectCtl('up-channel', 'stable', [['stable', t('updates.stable')], ['beta', t('updates.beta')]]))}
        ${row('up-auto', t('updates.auto'), t('updates.auto_hint'), switchCtl('up-auto', false))}
        <p class="row__hint">${t('settings.admin_hint')}</p>
      </div>`);
    const m = status(main);
    let st = null;
    let progress = null;

    const draw = () => {
      const box = $('#up-state', main);
      if (!st) return;
      $('#up-channel', main).value = st.channel;
      $('#up-auto', main).checked = st.auto;
      const n = st.packages.length;
      const busy = st.running || progress;
      const open = $('.up-list', main)?.open; // la liste dépliée le reste
      render(box, html`
        <div class="up-head">
          <span class="device__icon">${icon(n ? 'download' : 'check')}</span>
          <div class="up-head__text">
            <p class="user__name">${busy ? t({ install: 'updates.installing', security: 'updates.installing_security' }[st.running || progress?.job] ?? 'updates.checking')
              : n ? t('updates.available', { count: n }) : t('updates.up_to_date')}</p>
            <p class="row__hint">${t('updates.last_check', { when: since(st.last_check) })}</p>
          </div>
          <div class="up-head__actions">
            <button class="btn" type="button" id="up-refresh" ${busy ? 'disabled' : ''}>${t('updates.check')}</button>
            ${n ? html`<button class="btn btn--accent" type="button" id="up-install" ${busy ? 'disabled' : ''}>${t('updates.install')}</button>` : ''}
          </div>
        </div>
        ${busy ? html`
          <div class="up-progress">
            <progress max="100" value="${Math.round(progress?.percent ?? 0)}" aria-label="${t('updates.progress')}"></progress>
            <span class="row__hint">${progress?.message ?? ''}</span>
          </div>` : ''}
        ${st.reboot_required ? html`<p class="up-reboot" role="status">${icon('reboot')}${t('updates.reboot_required')}</p>` : ''}
        ${n ? html`
          <details class="wifi-advanced up-list" ${open ? 'open' : ''}>
            <summary>${t('updates.details')}</summary>
            <ul role="list">${st.packages.map((p) => html`
              <li><span class="up-name">${p.name}</span>
                ${p.security ? html`<span class="badge badge--security">${t('updates.security')}</span>` : ''}
                ${p.crazyfox ? html`<span class="badge">CrazyFox</span>` : ''}
                <span class="row__hint">${p.from} → ${p.to}</span></li>`)}
            </ul>
          </details>` : ''}`);
    };

    const act = (path, body) => post(path, body).then((s) => { st = s; m.clear(); draw(); }).catch((e) => m.error(e));
    main.addEventListener('click', (e) => {
      if (e.target.closest('#up-refresh')) { progress = { job: 'refresh', percent: 0 }; act('/updates/refresh'); }
      if (e.target.closest('#up-install')) { progress = { job: 'install', percent: 0 }; act('/updates/install'); }
    });
    $('#up-channel', main).addEventListener('change', (e) => act('/updates/channel', { channel: e.target.value }));
    $('#up-auto', main).addEventListener('change', (e) => act('/updates/auto', { enabled: e.target.checked }));

    // Progression : barre et message mis à jour en place (une ligne d'apt par événement).
    scope.on('updates.progress', (p) => {
      const same = progress?.job === p.job;
      progress = p;
      const bar = $('.up-progress progress', main);
      if (!same || !bar) return draw();
      bar.value = Math.round(p.percent ?? 0);
      $('.up-progress .row__hint', main).textContent = p.message ?? '';
    });
    scope.on('updates.finished', (f) => {
      progress = null;
      if (f.ok) m.ok({ install: 'updates.installed', security: 'updates.security_installed' }[f.job] ?? 'updates.checked');
      // Phrase selon la cause trouvée par foxd (réseau, paquets cassés, apt occupé, disque plein).
      else m.error({ key: f.reason ? `updates.failed_${f.reason}` : 'updates.failed' });
    });
    scope.on('updates.changed', (s) => { st = s; draw(); });
    try { st = await get('/updates'); draw(); } catch (e) { m.error(e); }
  },
};
