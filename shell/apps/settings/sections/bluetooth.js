// Réglages > Bluetooth : activation, recherche, appairage (avec confirmation du code), connexion.
import { html, render, icon, $ } from '../../../core/dom.js';
import { t } from '../../../core/i18n.js';
import { say } from '../../../core/announce.js';
import { get, post } from '../../../core/api.js';
import { statusBox, status, row, switchCtl } from '../ui.js';

const ICONS = { 'audio-headset': 'headphones', 'audio-headphones': 'headphones', 'audio-card': 'volume',
  'input-mouse': 'mouse', 'input-keyboard': 'keyboard', phone: 'phone', computer: 'monitor' };

export default {
  async mount(main, scope) {
    render(main, html`
      <h2 id="section-title">${t('settings.bluetooth')}</h2>${statusBox()}
      <div class="card" id="bt-head"></div>
      <section class="card" aria-labelledby="bt-paired-title">
        <h3 class="settings__label" id="bt-paired-title">${t('bluetooth.paired')}</h3>
        <ul class="device-list" role="list" id="bt-paired"></ul>
      </section>
      <section class="card" aria-labelledby="bt-near-title">
        <div class="card__head">
          <h3 class="settings__label" id="bt-near-title">${t('bluetooth.nearby')}</h3>
          <button class="btn btn--ghost" type="button" id="bt-scan"></button>
        </div>
        <ul class="device-list" role="list" id="bt-near"></ul>
      </section>
      <dialog class="confirm" id="bt-confirm" aria-labelledby="bt-confirm-title">
        <form method="dialog">
          <h2 id="bt-confirm-title">${t('bluetooth.confirm_title')}</h2>
          <p id="bt-confirm-text"></p>
          <p class="bt-passkey" id="bt-passkey"></p>
          <div class="confirm__actions">
            <button class="btn" value="no">${t('bluetooth.refuse')}</button>
            <button class="btn btn--accent" value="yes">${t('bluetooth.accept')}</button>
          </div>
        </form>
      </dialog>`);
    const m = status(main);
    let st = null;
    let busy = '';

    const deviceItem = (d) => html`
      <li class="device" data-addr="${d.address}">
        <span class="device__icon">${icon(ICONS[d.icon] ?? 'bluetooth')}</span>
        <span class="device__name">${d.name}
          <span class="row__hint">${busy === d.address ? t('bluetooth.working') : d.connected ? t('bluetooth.connected') : d.paired ? t('bluetooth.not_connected') : ''}</span>
        </span>
        <span class="device__actions">
          ${d.paired ? html`
            <button class="btn btn--ghost" type="button" data-act="${d.connected ? 'disconnect' : 'connect'}">${t(d.connected ? 'bluetooth.disconnect' : 'bluetooth.connect')}</button>
            <button class="btn btn--ghost" type="button" data-act="remove" aria-label="${t('bluetooth.forget', { name: d.name })}">${t('bluetooth.forget_short')}</button>`
            : html`<button class="btn" type="button" data-act="pair">${t('bluetooth.pair')}</button>`}
        </span>
      </li>`;

    let lastNear = -1; // appareils trouvés déjà annoncés pendant la recherche
    const draw = () => {
      render($('#bt-head', main), st?.available
        ? row('bt-power', t('bluetooth.enable'), '', switchCtl('bt-power', st.powered))
        : html`<p>${t('bluetooth.unavailable')}</p>`);
      const paired = (st?.devices ?? []).filter((d) => d.paired);
      const near = (st?.devices ?? []).filter((d) => !d.paired);
      if (st?.discovering && near.length && near.length !== lastNear) say(t('bluetooth.found', { count: near.length }));
      lastNear = st?.discovering ? near.length : -1;
      render($('#bt-paired', main), paired.length ? html`${paired.map(deviceItem)}` : html`<li class="row__hint">${t('bluetooth.none_paired')}</li>`);
      render($('#bt-near', main), near.length ? html`${near.map(deviceItem)}`
        : html`<li class="row__hint">${st?.discovering ? t('bluetooth.searching') : t('bluetooth.none_near')}</li>`);
      const scan = $('#bt-scan', main);
      scan.textContent = t(st?.discovering ? 'bluetooth.stop' : 'bluetooth.search');
      scan.disabled = !st?.powered;
      main.querySelectorAll('section.card').forEach((s) => { s.hidden = !st?.available || !st.powered; });
    };

    const act = async (path, body) => {
      try { st = await post(path, body); m.clear(); } catch (e) { m.error(e); }
      draw();
    };

    main.addEventListener('change', (e) => { if (e.target.id === 'bt-power') act('/bluetooth/power', { on: e.target.checked }); });
    $('#bt-scan', main).addEventListener('click', () => act('/bluetooth/scan', { on: !st?.discovering }));
    main.addEventListener('click', async (e) => {
      const btn = e.target.closest('[data-act]');
      if (!btn) return;
      const addr = btn.closest('[data-addr]').dataset.addr;
      busy = addr;
      draw();
      await act(`/bluetooth/device/${addr}/${btn.dataset.act}`);
      busy = '';
      draw();
    });

    // Confirmation du code d'appairage demandée par l'appareil.
    const dialog = $('#bt-confirm', main);
    scope.on('bluetooth.confirm', (c) => {
      $('#bt-confirm-text', main).textContent = c.passkey ? t('bluetooth.confirm_text', { name: c.name }) : t('bluetooth.authorize_text', { name: c.name });
      $('#bt-passkey', main).textContent = c.passkey ?? '';
      dialog.returnValue = '';
      dialog.onclose = () => post('/bluetooth/confirm', { address: c.address, accept: dialog.returnValue === 'yes' }).catch(() => {});
      if (!dialog.open) dialog.showModal();
    });
    scope.on('bluetooth.state', (s) => { st = s; draw(); });
    try { st = await get('/bluetooth'); } catch (e) { m.error(e); }
    draw();
  },
};
