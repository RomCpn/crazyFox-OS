// Centre de contrôle : son, luminosité, Wi-Fi, Bluetooth, ne pas déranger, énergie, accès aux notifications,
// batterie, alimentation. Les notifications s'affichent dans leur propre panneau (notification-center).
import { html, render, icon, $ } from '../../core/dom.js';
import { t } from '../../core/i18n.js';
import { get, post, isLive } from '../../core/api.js';
import * as store from '../../core/store.js';
import * as shell from '../../core/shell.js';
import { createScope } from '../../core/apps.js';
import { saveSettings } from '../../core/settings.js';
import { audioIcon, batteryIcon, batteryText, isLow } from '../shared/status.js';
import { mountWifi } from './wifi.js';
import { mountBluetooth } from './bluetooth.js';
import { askConfirm } from '../shared/confirm.js';

const POWER = [
  { action: 'lock', icon: 'lock' },
  { action: 'suspend', icon: 'moon' },
  { action: 'logout', icon: 'logout', confirm: true },
  { action: 'reboot', icon: 'reboot', confirm: true },
  { action: 'poweroff', icon: 'power', confirm: true },
];
const PROFILE_ICONS = { 'power-saver': 'leaf', balanced: 'gauge', performance: 'rocket' };

/** Curseur qui envoie au plus une requête à la fois (la dernière valeur gagne). */
function bindSlider(slider, output, format, send) {
  let dragging = false, pending = null, sending = false;
  const show = (v) => {
    slider.value = v;
    slider.style.setProperty('--fill', `${((v - slider.min) / (slider.max - slider.min)) * 100}%`);
    output.textContent = format(v);
  };
  const flush = async () => {
    if (sending || pending === null) return;
    sending = true;
    const v = pending;
    pending = null;
    await send(v).catch(() => {});
    sending = false;
    flush();
  };
  slider.addEventListener('input', () => { show(+slider.value); pending = +slider.value; flush(); });
  slider.addEventListener('pointerdown', () => { dragging = true; });
  slider.addEventListener('pointerup', () => { dragging = false; });
  slider.addEventListener('blur', () => { dragging = false; });
  return (v) => { if (!dragging) show(v); };
}

export default {
  mount(root, scope) {
    let page = null; // sous-page (Wi-Fi)

    const main = () => {
      page?.dispose();
      page = createScope();
      render(root, html`
        <main class="cc" aria-labelledby="cc-title" tabindex="-1">
          <h1 id="cc-title" class="visually-hidden">${t('cc.title')}</h1>

          <p class="cc__battery" id="cc-battery" hidden></p>
          <div class="cc__card">
            <div class="cc__slider">
              <button class="btn btn--icon btn--ghost" id="cc-mute" type="button" aria-pressed="false" aria-label="${t('audio.mute')}"></button>
              <label class="visually-hidden" for="cc-volume">${t('audio.volume')}</label>
              <input class="range" id="cc-volume" type="range" min="0" max="100" step="1" value="50">
              <output class="cc__value" id="cc-volume-value" for="cc-volume"></output>
            </div>
            <div class="cc__slider" id="cc-brightness-row" hidden>
              <span class="cc__slider-icon">${icon('brightness')}</span>
              <label class="visually-hidden" for="cc-brightness">${t('display.brightness')}</label>
              <input class="range" id="cc-brightness" type="range" min="5" max="100" step="1" value="70">
              <output class="cc__value" id="cc-brightness-value" for="cc-brightness"></output>
            </div>
          </div>

          <div class="cc__tiles">
            <div class="tile" id="cc-wifi-tile">
              <button class="tile__main" type="button" id="cc-wifi" aria-pressed="false">
                <span class="tile__icon" id="cc-wifi-icon"></span>
                <span class="tile__text"><span class="tile__title">${t('wifi.title')}</span><span class="tile__sub" id="cc-wifi-sub"></span></span>
              </button>
              <button class="tile__more" type="button" id="cc-wifi-more" aria-label="${t('wifi.choose')}">${icon('chevron-right')}</button>
            </div>
            <div class="tile" id="cc-bt-tile" hidden>
              <button class="tile__main" type="button" id="cc-bt" aria-pressed="false">
                <span class="tile__icon">${icon('bluetooth')}</span>
                <span class="tile__text"><span class="tile__title">${t('settings.bluetooth')}</span><span class="tile__sub" id="cc-bt-sub"></span></span>
              </button>
              <button class="tile__more" type="button" id="cc-bt-more" aria-label="${t('cc.bt_devices')}">${icon('chevron-right')}</button>
            </div>
            <button class="tile tile__main" type="button" id="cc-vpn" aria-pressed="false" hidden>
              <span class="tile__icon">${icon('lock')}</span>
              <span class="tile__text"><span class="tile__title">${t('settings.vpn')}</span><span class="tile__sub" id="cc-vpn-sub"></span></span>
            </button>
            <button class="tile tile__main" type="button" id="cc-plane" aria-pressed="false" hidden>
              <span class="tile__icon">${icon('plane')}</span>
              <span class="tile__text"><span class="tile__title">${t('net.airplane')}</span><span class="tile__sub" id="cc-plane-sub"></span></span>
            </button>
            <button class="tile tile__main" type="button" id="cc-dnd" aria-pressed="false">
              <span class="tile__icon" id="cc-dnd-icon"></span>
              <span class="tile__text"><span class="tile__title">${t('notify.dnd')}</span><span class="tile__sub" id="cc-dnd-sub"></span></span>
            </button>
            <button class="tile tile__main" type="button" id="cc-osk" aria-pressed="false">
              <span class="tile__icon">${icon('keyboard')}</span>
              <span class="tile__text"><span class="tile__title">${t('a11y.osk')}</span><span class="tile__sub" id="cc-osk-sub"></span></span>
            </button>
            <button class="tile tile__main" type="button" id="cc-profile" hidden>
              <span class="tile__icon" id="cc-profile-icon"></span>
              <span class="tile__text"><span class="tile__title">${t('power.profile')}</span><span class="tile__sub" id="cc-profile-sub"></span></span>
            </button>
            <button class="tile tile__main" type="button" id="cc-notifs">
              <span class="tile__icon">${icon('bell')}</span>
              <span class="tile__text"><span class="tile__title">${t('notify.title')}</span><span class="tile__sub" id="cc-notifs-sub"></span></span>
            </button>
          </div>

          <div class="cc__power" role="group" aria-label="${t('power.label')}">
            ${POWER.map((p) => html`
              <button class="cc__power-btn" type="button" data-action="${p.action}">
                ${icon(p.icon)}<span>${t(`power.${p.action}`)}</span>
              </button>`)}
          </div>

        </main>`);

      // --- Son et luminosité ---
      const mute = $('#cc-mute', root);
      const showVolume = bindSlider($('#cc-volume', root), $('#cc-volume-value', root),
        (v) => t('audio.percent', { value: v }),
        (v) => post('/audio/volume', { value: v / 100 }).then((s) => store.set('audio', s)));
      mute.addEventListener('click', () => {
        const a = store.get('audio');
        if (a) post('/audio/mute', { muted: !a.muted }).then((s) => store.set('audio', s)).catch(() => {});
      });
      page.watch('audio', (a) => {
        render(mute, audioIcon(a));
        mute.setAttribute('aria-pressed', String(a.muted));
        showVolume(Math.round(a.volume * 100));
      });
      const showBrightness = bindSlider($('#cc-brightness', root), $('#cc-brightness-value', root),
        (v) => t('audio.percent', { value: v }),
        (v) => post('/display/brightness', { percent: v }).then((b) => store.set('brightness', b)));
      page.watch('brightness', (b) => {
        $('#cc-brightness-row', root).hidden = !b?.available;
        if (b?.available) showBrightness(b.percent);
      });

      // --- Wi-Fi ---
      const wifiBtn = $('#cc-wifi', root);
      page.watch('net', (n) => {
        const tile = $('#cc-wifi-tile', root);
        tile.hidden = !n || (!n.wifi_available && n.kind !== 'ethernet');
        if (!n) return;
        const on = n.kind === 'ethernet' || n.wifi_enabled;
        wifiBtn.setAttribute('aria-pressed', String(on));
        tile.classList.toggle('is-on', on);
        render($('#cc-wifi-icon', root), icon(n.kind === 'ethernet' ? 'ethernet' : n.wifi_enabled ? 'wifi' : 'wifi-off'));
        $('#cc-wifi-sub', root).textContent = n.kind === 'ethernet' ? t('net.ethernet')
          : !n.wifi_enabled ? t('wifi.off') : n.connecting ? t('wifi.connecting')
            : n.portal ? t('wifi.portal_short') : n.ssid ? `${t('audio.percent', { value: n.signal })} · ${n.ssid}` : t('wifi.not_connected');
        $('#cc-wifi-more', root).hidden = !n.wifi_available;
        wifiBtn.disabled = !n.wifi_available;
      });
      wifiBtn.addEventListener('click', () => {
        const n = store.get('net');
        if (n?.wifi_available) post('/net/wifi/enabled', { enabled: !n.wifi_enabled }).catch(() => {});
      });
      $('#cc-wifi-more', root).addEventListener('click', wifi);

      // --- Bluetooth : la tuile l'allume ou l'éteint, la flèche ouvre les appareils appairés ---
      const btBtn = $('#cc-bt', root);
      page.watch('bluetooth', (b) => {
        $('#cc-bt-tile', root).hidden = !b?.available;
        if (!b?.available) return;
        const on = (b.devices ?? []).filter((d) => d.connected).map((d) => d.name);
        btBtn.setAttribute('aria-pressed', String(Boolean(b.powered)));
        $('#cc-bt-tile', root).classList.toggle('is-on', Boolean(b.powered));
        $('#cc-bt-sub', root).textContent = !b.powered ? t('common.off') : on.length ? on.join(', ') : t('common.on');
      });
      btBtn.addEventListener('click', () => {
        const b = store.get('bluetooth');
        if (b?.available) post('/bluetooth/power', { on: !b.powered }).then((s) => store.set('bluetooth', s)).catch(() => {});
      });
      $('#cc-bt-more', root).addEventListener('click', bluetooth);

      // --- VPN : un clic coupe le VPN actif, ou connecte le premier enregistré ---
      const vpnTile = $('#cc-vpn', root);
      page.watch('net', (n) => {
        vpnTile.hidden = !n?.has_vpn;
        if (!n) return;
        vpnTile.setAttribute('aria-pressed', String(Boolean(n.vpn)));
        vpnTile.classList.toggle('is-on', Boolean(n.vpn));
        $('#cc-vpn-sub', root).textContent = n.vpn || t('common.off');
      });
      vpnTile.addEventListener('click', async () => {
        try {
          const list = await get('/net/vpn');
          const active = list.find((v) => v.active), target = active ?? list[0];
          if (target) await post(`/net/vpn/${target.uuid}/${active ? 'down' : 'up'}`, {});
        } catch { /* erreur visible dans Réglages > VPN */ }
      });

      // --- Mode avion : toutes les radios (Wi-Fi, Bluetooth) ---
      const plane = $('#cc-plane', root);
      page.watch('net', (n) => {
        plane.hidden = !n?.radios;
        if (!n) return;
        plane.setAttribute('aria-pressed', String(Boolean(n.airplane)));
        plane.classList.toggle('is-on', Boolean(n.airplane));
        $('#cc-plane-sub', root).textContent = t(n.airplane ? 'common.on' : 'common.off');
      });
      plane.addEventListener('click', () => post('/net/airplane', { enabled: !store.get('net')?.airplane }).catch(() => {}));

      // --- Ne pas déranger ---
      const dnd = $('#cc-dnd', root);
      page.watch('settings', (s) => {
        dnd.setAttribute('aria-pressed', String(Boolean(s.dnd)));
        dnd.classList.toggle('is-on', Boolean(s.dnd));
        render($('#cc-dnd-icon', root), icon(s.dnd ? 'bell-off' : 'bell'));
        $('#cc-dnd-sub', root).textContent = t(s.dnd ? 'common.on' : 'common.off');
      });
      dnd.addEventListener('click', () => saveSettings({ dnd: !store.get('settings')?.dnd }).catch(() => {}));

      // --- Clavier visuel (écrans tactiles) ---
      const osk = $('#cc-osk', root);
      page.watch('settings', (s) => {
        osk.setAttribute('aria-pressed', String(Boolean(s.osk)));
        osk.classList.toggle('is-on', Boolean(s.osk));
        $('#cc-osk-sub', root).textContent = t(s.osk ? 'common.on' : 'common.off');
      });
      osk.addEventListener('click', () => saveSettings({ osk: !store.get('settings')?.osk }).catch(() => {}));

      // --- Profil d'énergie : un clic passe au suivant ---
      const prof = $('#cc-profile', root);
      page.watch('profile', (p) => {
        prof.hidden = !p?.available;
        if (!p?.available) return;
        render($('#cc-profile-icon', root), icon(PROFILE_ICONS[p.active] ?? 'gauge'));
        $('#cc-profile-sub', root).textContent = t(`power.profile_${p.active}`);
        prof.setAttribute('aria-label', t('power.profile_label', { profile: t(`power.profile_${p.active}`) }));
        prof.classList.toggle('is-on', p.active !== 'balanced');
      });
      prof.addEventListener('click', () => {
        const p = store.get('profile');
        if (!p?.choices?.length) return;
        const next = p.choices[(p.choices.indexOf(p.active) + 1) % p.choices.length];
        post('/power/profile', { profile: next }).then((v) => store.set('profile', v)).catch(() => {});
      });


      // --- Notifications : la tuile ouvre le panneau des notifications, à droite ---
      const notifs = $('#cc-notifs', root);
      page.watch('notifications', (list = []) => {
        $('#cc-notifs-sub', root).textContent = list.length ? t('notify.count', { count: list.length }) : t('notify.none');
        notifs.classList.toggle('is-on', list.length > 0);
      });
      notifs.addEventListener('click', () => {
        shell.close('control-center');
        shell.open('notification-center');
      });

      // --- Batterie ---
      page.watch('battery', (b) => {
        const el = $('#cc-battery', root);
        el.hidden = !b?.present;
        if (!b?.present) return;
        render(el, html`${batteryIcon(b)}<span>${batteryText(b)}</span>`);
        el.classList.toggle('is-low', isLow(b));
      });

      // --- Alimentation ---
      const run = (action) => {
        post(`/power/${action}`).catch(() => {});
        shell.close('control-center');
      };
      // Session live : ni verrouillage ni déconnexion (mot de passe du compte live inconnu).
      isLive().then((live) => {
        if (live) root.querySelectorAll('.cc__power :is([data-action="lock"], [data-action="logout"])').forEach((b) => b.remove());
      }).catch(() => {});
      root.querySelector('.cc__power').addEventListener('click', (e) => {
        const btn = e.target.closest('[data-action]');
        if (!btn) return;
        const p = POWER.find((x) => x.action === btn.dataset.action);
        if (!p.confirm) return run(p.action);
        // CrazyFox : la confirmation occupe tout l'écran (surface « power »).
        if (shell.isNative) {
          post('/power/ask', { action: p.action }).then(() => shell.open('power')).catch(() => {});
          shell.close('control-center');
          return;
        }
        askConfirm({ title: t(`power.${p.action}_confirm_title`), text: t(`power.${p.action}_confirm_text`),
          ok: t(`power.${p.action}`), focusCancel: true, scope: page }).then((yes) => yes && run(p.action));
      });

      if (shell.isNative) {
        page.cleanup(shell.fitSurface('control-center', root.querySelector('.cc')));
        root.querySelector('.cc').focus();
      }
    };

    const wifi = () => {
      page?.dispose();
      page = createScope();
      mountWifi(root, page, { onBack: () => { main(); $('#cc-wifi-more', root)?.focus(); } });
      if (shell.isNative) page.cleanup(shell.fitSurface('control-center', root.querySelector('.cc-page')));
    };

    const bluetooth = () => {
      page?.dispose();
      page = createScope();
      mountBluetooth(root, page, { onBack: () => { main(); $('#cc-bt-more', root)?.focus(); } });
      if (shell.isNative) page.cleanup(shell.fitSurface('control-center', root.querySelector('.cc-page')));
    };

    main();
    scope.cleanup(() => page?.dispose());

    // Chaque ouverture repart de la page principale ; Échap revient en arrière puis ferme.
    const onSurface = (e) => {
      if (e.detail.surface !== 'control-center' || !e.detail.open) return;
      if (!$('.cc', root)) main();
      if (shell.isNative && location.search.includes('debug')) {
        const t0 = performance.now();
        requestAnimationFrame(() => requestAnimationFrame(() => console.log(`[cc] événement reçu à ${Date.now() % 100000} ms, première image ${Math.round(performance.now() - t0)} ms plus tard`)));
      }
    };
    addEventListener('fx-surface', onSurface);
    scope.cleanup(() => removeEventListener('fx-surface', onSurface));
    if (shell.isNative) {
      const onKey = (e) => {
        if (e.key !== 'Escape' || $('dialog.confirm[open]')) return;
        if ($('.cc-page', root)) main();
        else shell.close('control-center');
      };
      addEventListener('keydown', onKey);
      scope.cleanup(() => removeEventListener('keydown', onKey));
    }
  },
};
