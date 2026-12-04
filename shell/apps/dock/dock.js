// Dock : lanceur, applications épinglées et ouvertes, état du système, horloge.
import { html, render, icon, $ } from '../../core/dom.js';
import { t, formatTime, formatNumber, formatDateTime } from '../../core/i18n.js';
import { everyMinute } from '../../core/apps.js';
import { get, post } from '../../core/api.js';
import * as store from '../../core/store.js';
import * as shell from '../../core/shell.js';
import { audioIcon, batteryIcon, isLow, signalIcon } from '../shared/status.js';
import { ensureApps, appIcon, launchTracker, ownsWindow, setDragApp } from '../shared/applications.js';

const duration = (ms) => { const s = Math.max(0, Math.floor(ms / 1000)); return `${String(Math.floor(s / 60)).padStart(2, '0')}:${String(s % 60).padStart(2, '0')}`; };

export default {
  mount(root, scope) {
    render(root, html`
      <nav class="dock" aria-label="${t('dock.label')}">
        <h1 class="visually-hidden">${t('dock.label')}</h1>
        <button class="dock__btn dock__launcher" id="dock-launcher" type="button" aria-expanded="false"
          aria-label="${t('launcher.title')}" title="${t('launcher.title')}">${icon('apps')}</button>
        <ul class="dock__apps" id="dock-apps" role="list"></ul>
        <button class="dock__btn dock__rec" id="dock-rec" type="button" hidden>
          <span class="dock__rec-dot" aria-hidden="true"></span><span class="dock__rec-time" id="dock-rec-time" aria-hidden="true"></span>
        </button>
        <button class="dock__btn dock__update" id="dock-update" type="button" hidden>${icon('download')}</button>
        <button class="dock__status" id="dock-status" type="button" aria-expanded="false">
          <span class="dock__indicator" id="dock-dnd" hidden></span>
          <span class="dock__indicator" id="dock-net" hidden></span>
          <span class="dock__indicator" id="dock-bt" hidden></span>
          <span class="dock__indicator" id="dock-audio"></span>
          <span class="dock__indicator" id="dock-battery" hidden></span>
        </button>
        <button class="dock__status dock__clock" id="dock-clock" type="button" aria-expanded="false"></button>
      </nav>`);

    // --- Applications : épinglées (dans l'ordre) puis ouvertes non épinglées ---
    const list = $('#dock-apps', root);
    const launching = launchTracker(scope, (id) => list.querySelector(`[data-app="${CSS.escape(id)}"]`));

    const renderApps = () => {
      const apps = store.get('apps') ?? [];
      const wins = store.get('toplevels') ?? [];
      const pinned = store.get('settings')?.pinned ?? [];
      const byId = new Map(apps.map((a) => [a.id, a]));
      const shown = pinned.map((id) => byId.get(id)).filter(Boolean);
      for (const w of wins) {
        if (shown.some((a) => ownsWindow(a, w))) continue;
        const app = apps.find((a) => ownsWindow(a, w)) ?? { id: `win-${w.id}`, name: w.title || w.app_id, orphan: true,
          // Autre fenêtre du shell (accueil…) : icône de CrazyFox plutôt qu'une initiale.
          ...((w.app_id || '').toLowerCase() === 'org.crazyfox.shell' ? { virtual: true, icon: 'sparkle' } : {}) };
        if (!shown.includes(app)) shown.push(app);
      }
      render(list, html`${shown.map((app) => {
        const mine = app.orphan ? wins.filter((w) => `win-${w.id}` === app.id) : wins.filter((w) => ownsWindow(app, w));
        const active = mine.some((w) => w.activated && !w.minimized);
        const label = mine.length > 1 ? t('dock.app_windows', { name: app.name, count: mine.length })
          : mine.length ? t('dock.app_open', { name: app.name }) : app.name;
        return html`
          <li><button class="dock__app${active ? ' is-active' : ''}${launching.has(app.id) ? ' is-launching' : ''}"
            type="button" data-app="${app.id}" aria-busy="${launching.has(app.id)}" aria-label="${label}" title="${label}" draggable="${app.orphan ? 'false' : 'true'}">
            ${appIcon(app)}
            ${mine.length ? html`<span class="dock__dots" aria-hidden="true">${mine.slice(0, 3).map(() => html`<i></i>`)}</span>` : ''}
          </button></li>`;
      })}`);
    };

    // Glisser une application de la barre sur le bureau y crée un raccourci.
    list.addEventListener('dragstart', (e) => {
      const app = (store.get('apps') ?? []).find((a) => a.id === e.target.closest('[data-app]')?.dataset.app);
      if (app) setDragApp(e, app);
      else e.preventDefault();
    });

    list.addEventListener('click', (e) => {
      const btn = e.target.closest('[data-app]');
      if (!btn) return;
      const id = btn.dataset.app;
      const apps = store.get('apps') ?? [];
      const wins = store.get('toplevels') ?? [];
      const app = apps.find((a) => a.id === id);
      const mine = id.startsWith('win-') ? wins.filter((w) => `win-${w.id}` === id) : app ? wins.filter((w) => ownsWindow(app, w)) : [];
      if (mine.length) {
        // Plusieurs fenêtres : on passe à la suivante ; une seule : activer / réduire.
        const current = mine.findIndex((w) => w.activated && !w.minimized);
        const target = mine.length > 1 && current >= 0 ? mine[(current + 1) % mine.length] : mine[0];
        shell.toplevelAction(target.id, mine.length > 1 && current >= 0 ? 'activate' : 'toggle');
      } else if (app) {
        launching.start(app);
      }
    });

    // Enregistrement de l'écran en cours : point rouge et durée (discrets dans la vidéo) ; un clic l'arrête.
    const rec = $('#dock-rec', root);
    let recTimer = null;
    const drawRec = () => {
      const c = store.get('capture');
      rec.hidden = !c?.recording;
      clearInterval(recTimer);
      if (rec.hidden) return;
      const tick = () => {
        const time = duration(Date.now() - c.started);
        $('#dock-rec-time', root).textContent = time;
        rec.setAttribute('aria-label', t('capture.stop_named', { time }));
        rec.title = t('capture.stop_label');
      };
      tick();
      recTimer = setInterval(tick, 1000);
    };
    scope.watch('capture', drawRec);
    scope.cleanup(() => clearInterval(recTimer));
    rec.addEventListener('click', () => post('/capture/stop', {}).catch(() => {}));

    scope.watch('apps', renderApps);
    scope.watch('toplevels', renderApps);
    // Seul l'épinglage change la liste : une couleur d'accent ne doit pas tout redessiner (icônes rechargées).
    let pinnedKey = '';
    scope.watch('settings', (st) => {
      const key = (st?.pinned ?? []).join('|');
      if (key !== pinnedKey) { pinnedKey = key; renderApps(); }
    });
    ensureApps();

    // --- État du système ---
    const status = $('#dock-status', root);
    const updateLabel = () => {
      const a = store.get('audio'), b = store.get('battery'), n = store.get('net');
      const parts = [t('cc.title')];
      if (n) {
        parts.push(n.kind === 'wifi' ? t('net.label_wifi', { ssid: n.ssid }) : n.kind === 'ethernet' ? t('net.label_ethernet') : t('net.label_offline'));
        if (n.vpn) parts.push(t('net.label_vpn', { name: n.vpn }));
      }
      const bt = store.get('bluetooth');
      if (bt?.available && bt.powered) {
        const on = (bt.devices ?? []).filter((d) => d.connected).map((d) => d.name);
        parts.push(on.length ? t('bluetooth.label_connected', { names: on.join(', ') }) : t('bluetooth.label_on'));
      }
      if (store.get('settings')?.dnd) parts.push(t('notify.dnd_on'));
      if (a) parts.push(a.muted ? t('audio.muted') : t('audio.volume_value', { value: Math.round(a.volume * 100) }));
      if (b?.present) parts.push(t('battery.label', { value: b.percent }));
      status.setAttribute('aria-label', parts.join(', '));
    };
    scope.watch('audio', (a) => {
      render($('#dock-audio', root), audioIcon(a));
      updateLabel();
    });
    scope.watch('battery', (b) => {
      const el = $('#dock-battery', root);
      el.hidden = !b?.present;
      if (!b?.present) return;
      render(el, html`${batteryIcon(b)}<span>${formatNumber(b.percent / 100, { style: 'percent' })}</span>`);
      el.classList.toggle('is-low', isLow(b));
      updateLabel();
    });
    scope.watch('net', (n) => {
      const el = $('#dock-net', root);
      el.hidden = !n || (!n.wifi_available && n.kind === 'none');
      if (el.hidden) return;
      const net = n.kind === 'ethernet' ? icon('ethernet') : n.kind === 'wifi' ? signalIcon(n.signal) : icon('wifi-off');
      // VPN connecté : cadenas sur l'icône du réseau (connexion protégée).
      render(el, n.vpn ? html`<span class="dock__net-vpn">${net}${icon('lock', 'dock__vpn-lock')}</span>` : net);
      updateLabel();
    });
    // Bluetooth : visible quand il est allumé ; en couleur quand un appareil est connecté.
    scope.watch('bluetooth', (b) => {
      const el = $('#dock-bt', root);
      el.hidden = !b?.available || !b.powered;
      if (el.hidden) return updateLabel();
      render(el, icon('bluetooth'));
      el.classList.toggle('is-connected', (b.devices ?? []).some((d) => d.connected));
      updateLabel();
    });
    scope.watch('settings', (s) => {
      const el = $('#dock-dnd', root);
      el.hidden = !s?.dnd;
      render(el, icon('bell-off'));
      updateLabel();
    });
    // Heure : ouvre le panneau du calendrier (date complète dans le nom et l'infobulle).
    const clock = $('#dock-clock', root);
    everyMinute(scope, (now) => {
      clock.textContent = formatTime(now);
      const date = formatDateTime(now, { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' });
      clock.setAttribute('aria-label', t('dock.clock_label', { date, time: formatTime(now) }));
      clock.title = date;
    });
    clock.addEventListener('click', () => shell.toggle('calendar'));

    // --- Mises à jour disponibles (ou redémarrage demandé) : icône qui ouvre Réglages > Mises à jour ---
    const update = $('#dock-update', root);
    const showUpdates = (u) => {
      const count = u?.packages?.length ?? 0;
      update.hidden = !count && !u?.reboot_required;
      if (update.hidden) return;
      const label = count ? t('dock.updates', { count }) : t('dock.reboot_required');
      update.setAttribute('aria-label', label);
      update.title = label;
    };
    scope.on('updates.changed', showUpdates);
    // Première lecture un peu après l'ouverture de session : la liste d'apt se lit sur le disque, qui est
    // alors très occupé ; ensuite, seuls les événements de foxd (recherche, installation) la mettent à jour,
    // et la reconnexion à foxd (relancé par une mise à jour de CrazyFox).
    let ready = false;
    const readUpdates = () => get('/updates').then(showUpdates).catch(() => {});
    scope.on('connection', (ok) => { if (ok && ready) readUpdates(); });
    const first = setTimeout(() => { ready = true; readUpdates(); }, 30000);
    scope.cleanup(() => clearTimeout(first));
    update.addEventListener('click', () => shell.open('settings#updates'));

    $('#dock-launcher', root).addEventListener('click', () => shell.toggle('launcher'));
    status.addEventListener('click', () => shell.toggle('control-center'));

    // Molette sur la zone d'état : volume ± 5 %.
    status.addEventListener('wheel', (e) => {
      const a = store.get('audio');
      if (!a) return;
      e.preventDefault();
      const value = Math.min(1, Math.max(0, Math.round((a.volume + (e.deltaY < 0 ? 0.05 : -0.05)) * 100) / 100));
      post('/audio/volume', { value }).then((s) => store.set('audio', s)).catch(() => {});
    }, { passive: false });

    // Ouverture / fermeture des panneaux (signalée par foxshell ou la session).
    const onSurface = (e) => {
      const target = { 'control-center': status, calendar: $('#dock-clock', root), launcher: $('#dock-launcher', root) }[e.detail.surface];
      target?.setAttribute('aria-expanded', String(e.detail.open));
    };
    addEventListener('fx-surface', onSurface);
    scope.cleanup(() => removeEventListener('fx-surface', onSurface));

    // Mode normal : le centre de contrôle et le calendrier s'alignent sur le bord droit de la barre (qui change de largeur).
    if (shell.isNative && document.documentElement.dataset.render !== 'soft') {
      const bar = root.querySelector('.dock');
      const report = () => shell.reportDockEdge(innerWidth - bar.getBoundingClientRect().right);
      const ro = new ResizeObserver(report);
      ro.observe(bar);
      addEventListener('resize', report);
      scope.cleanup(() => { ro.disconnect(); removeEventListener('resize', report); });
    }
  },
};
