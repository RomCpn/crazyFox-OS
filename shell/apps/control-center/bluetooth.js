// Page Bluetooth du centre de contrôle : appareils déjà appairés, à connecter ou déconnecter d'un clic.
// L'appairage d'un nouvel appareil (recherche, code à vérifier) reste dans Réglages > Bluetooth.
import { html, render, icon, $ } from '../../core/dom.js';
import { t } from '../../core/i18n.js';
import { post } from '../../core/api.js';
import * as store from '../../core/store.js';
import * as shell from '../../core/shell.js';
import { say } from '../../core/announce.js';

const ICONS = { 'audio-headset': 'headphones', 'audio-headphones': 'headphones', 'audio-card': 'volume',
  'input-mouse': 'mouse', 'input-keyboard': 'keyboard', phone: 'phone', computer: 'monitor' };

export function mountBluetooth(root, scope, { onBack }) {
  render(root, html`
    <div class="cc-page">
      <div class="cc-page__head">
        <button class="btn btn--icon btn--ghost" type="button" id="bt-back" aria-label="${t('common.back')}">${icon('chevron-left')}</button>
        <h2 class="cc-page__title" id="bt-title" tabindex="-1">${t('settings.bluetooth')}</h2>
      </div>
      <p class="cc-page__error" id="bt-error" role="alert"></p>
      <div id="bt-body"></div>
      <div class="cc-page__actions">
        <button class="btn btn--ghost" type="button" id="bt-settings">${icon('settings')}<span>${t('cc.bt_settings')}</span></button>
      </div>
    </div>`);
  let busy = '';

  const draw = () => {
    const b = store.get('bluetooth');
    const paired = (b?.devices ?? []).filter((d) => d.paired);
    render($('#bt-body', root), !b?.powered ? html`<p class="wifi-empty">${t('cc.bt_off')}</p>`
      : paired.length ? html`<ul class="wifi-list" role="list">${paired.map((d) => html`
        <li class="wifi-net ${d.connected ? 'is-active' : ''}">
          <button class="wifi-net__main" type="button" data-addr="${d.address}" data-act="${d.connected ? 'disconnect' : 'connect'}"
            aria-label="${t(d.connected ? 'cc.bt_disconnect' : 'cc.bt_connect', { name: d.name })}" ${busy ? 'disabled' : ''}>
            ${icon(ICONS[d.icon] ?? 'bluetooth')}
            <span class="wifi-net__name">${d.name}</span>
            <span class="wifi-net__state">${busy === d.address ? t('bluetooth.working') : d.connected ? t('bluetooth.connected') : ''}</span>
          </button>
        </li>`)}</ul>`
      : html`<p class="wifi-empty">${t('bluetooth.none_paired')}</p>`);
  };
  scope.watch('bluetooth', draw);

  $('#bt-body', root).addEventListener('click', async (e) => {
    const btn = e.target.closest('[data-addr]');
    if (!btn || busy) return;
    const d = store.get('bluetooth')?.devices?.find((x) => x.address === btn.dataset.addr);
    busy = btn.dataset.addr;
    $('#bt-error', root).textContent = '';
    draw();
    try {
      const st = await post(`/bluetooth/device/${busy}/${btn.dataset.act}`);
      store.set('bluetooth', st);
      say(t(btn.dataset.act === 'connect' ? 'cc.bt_connected' : 'cc.bt_disconnected', { name: d?.name ?? '' }));
    } catch (err) {
      $('#bt-error', root).textContent = t(err?.key ?? 'errors.internal');
    }
    busy = '';
    draw();
  });
  $('#bt-back', root).addEventListener('click', onBack);
  $('#bt-settings', root).addEventListener('click', () => {
    shell.open('settings#bluetooth');
    shell.close('control-center');
  });
  setTimeout(() => $('#bt-title', root)?.focus(), 150);
}
