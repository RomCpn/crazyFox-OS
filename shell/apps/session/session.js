// Session de développement : bureau + dock + panneaux simulés dans une seule page.
// Sur CrazyFox, foxshell affiche chacune de ces surfaces séparément.
import { html, render, icon, $ } from '../../core/dom.js';
import { t } from '../../core/i18n.js';
import { mountApp } from '../../core/apps.js';
import * as shell from '../../core/shell.js';

const notify = (surface, open) => dispatchEvent(new CustomEvent('fx-surface', { detail: { surface, open } }));

export default {
  async mount(root, scope) {
    render(root, html`
      <div class="session">
        <div id="s-desktop"></div>
        <div class="session__dock" id="s-dock"></div>
        <div class="session__panel session__panel--start" id="s-launcher" popover></div>
        <div class="session__panel session__panel--end" id="s-control-center" popover></div>
        <div class="session__panel session__panel--end" id="s-calendar" popover></div>
        <div class="session__panel session__panel--side" id="s-notification-center" popover></div>
        <div class="session__toasts" id="s-notifications" hidden></div>
        <div class="session__osd" id="s-osd" hidden></div>
        <div class="session__capture" id="s-capture" hidden></div>
        <dialog class="session__window" id="s-settings" aria-labelledby="settings-title">
          <button class="btn btn--icon btn--ghost session__close" type="button" id="s-settings-close" aria-label="${t('common.close')}">
            ${icon('close')}
          </button>
          <div class="session__window-body" id="s-settings-body"></div>
        </dialog>
      </div>`);

    const toasts = $('#s-notifications', root);
    const osd = $('#s-osd', root);
    const unmounts = await Promise.all([
      mountApp('desktop', $('#s-desktop', root)),
      mountApp('dock', $('#s-dock', root)),
      mountApp('notifications', toasts),
      mountApp('osd', osd),
    ]);
    // Navigateur : Alt+↑/↓ (volume), Alt+Maj+↑/↓ (luminosité), Alt+M (muet) simulent les touches multimédia ;
    // Alt+C et Alt+Maj+C, l'enregistrement de l'écran (Super+C, Super+Maj+C).
    const onKey = (e) => {
      if (!e.altKey) return;
      if (e.key.toLowerCase() === 'c') { e.preventDefault(); shell.open(e.shiftKey ? 'capture#zone' : 'capture#full'); return; } // Super+C, Super+Maj+C
      const key = { ArrowUp: e.shiftKey ? 'brightness-up' : 'volume-up', ArrowDown: e.shiftKey ? 'brightness-down' : 'volume-down', m: 'mute' }[e.key];
      if (key) { e.preventDefault(); window.foxKey?.(key); }
    };
    addEventListener('keydown', onKey);
    scope.cleanup(() => removeEventListener('keydown', onKey));
    const mounted = {};
    scope.cleanup(() => [...unmounts, ...Object.values(mounted)].forEach((u) => u()));

    // Panneaux : popovers (fermeture au clic extérieur et avec Échap).
    const panel = (name) => {
      const el = $(`#s-${name}`, root);
      let closedAt = -Infinity; // jamais fermé : pas de garde au démarrage
      el.addEventListener('toggle', (e) => {
        const open = e.newState === 'open';
        if (!open) closedAt = performance.now();
        notify(name, open);
        if (open && name !== 'launcher') el.querySelector('input, button')?.focus();
      });
      return {
        isOpen: () => el.matches(':popover-open'),
        async open() {
          mounted[name] ??= await mountApp(name, el);
          el.showPopover();
        },
        close: () => el.hidePopover(),
        // Le clic qui vient de fermer le popover (clic extérieur) ne doit pas le rouvrir.
        justClosed: () => performance.now() - closedAt < 250,
      };
    };

    // Fenêtre des réglages : dialogue modal.
    const win = $('#s-settings', root);
    $('#s-settings-close', root).addEventListener('click', () => win.close());

    const surfaces = {
      launcher: panel('launcher'),
      'control-center': panel('control-center'),
      calendar: panel('calendar'),
      'notification-center': panel('notification-center'),
      osd: {
        isOpen: () => !osd.hidden,
        open: () => { osd.hidden = false; },
        close: () => { osd.hidden = true; },
        justClosed: () => false,
      },
      capture: {
        isOpen: () => !$('#s-capture', root).hidden,
        async open(req) {
          const el = $('#s-capture', root);
          mounted.capture ??= await mountApp('capture', el);
          el.hidden = false;
          if (req) window.foxCapture?.(req);
        },
        close: () => { $('#s-capture', root).hidden = true; },
        justClosed: () => false,
      },
      notifications: {
        isOpen: () => !toasts.hidden,
        open: () => { toasts.hidden = false; },
        close: () => { toasts.hidden = true; },
        justClosed: () => false,
      },
      settings: {
        isOpen: () => win.open,
        async open(section) {
          if (section) location.hash = section; // section demandée (« settings#updates »)
          mounted.settings ??= await mountApp('settings', $('#s-settings-body', root));
          if (!win.open) win.showModal();
        },
        close: () => win.close(),
        justClosed: () => false,
      },
    };

    shell.setHost({
      open: (s) => {
        const [name, section] = s.split('#');
        // Autre fenêtre (Agenda…) : un nouvel onglet sur sa surface.
        if (!surfaces[name]) return void open(`?surface=${name}${section ? `#${section}` : ''}`, `fx-${name}`);
        return surfaces[name].open(section);
      },
      close: (s) => surfaces[s]?.isOpen() && surfaces[s].close(),
      toggle(s) {
        const surface = surfaces[s];
        if (!surface || surface.justClosed()) return;
        return surface.isOpen() ? surface.close() : surface.open();
      },
    });
    scope.cleanup(() => shell.setHost(null));
  },
};
