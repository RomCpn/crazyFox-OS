// Réglages : navigation entre les sections (chargées à la demande, une par fichier).
import { html, render, icon, $, $$, navStrip } from '../../core/dom.js';
import { t } from '../../core/i18n.js';
import * as store from '../../core/store.js';
import { createScope } from '../../core/apps.js';

const SECTIONS = [
  { id: 'appearance', icon: 'palette' },
  { id: 'shortcuts', icon: 'external' },
  { id: 'wifi', icon: 'wifi' },
  { id: 'vpn', icon: 'lock' },
  { id: 'bluetooth', icon: 'bluetooth' },
  { id: 'sound', icon: 'volume' },
  { id: 'display', icon: 'monitor' },
  { id: 'power', icon: 'battery-icon' },
  { id: 'keyboard', icon: 'keyboard' },
  { id: 'printers', icon: 'printer' },
  { id: 'language', icon: 'language' },
  { id: 'users', icon: 'user' },
  { id: 'accessibility', icon: 'accessibility' },
  { id: 'defaults', icon: 'apps' },
  { id: 'storage', icon: 'hard-drive' },
  { id: 'backup', icon: 'upload' },
  { id: 'updates', icon: 'download' },
  { id: 'about', icon: 'info' },
];

export default {
  mount(root, scope) {
    const current = () => store.get('ui.settings.section') ?? 'appearance';
    render(root, html`
      <div class="settings">
        <a class="skip-link" href="#settings-main">${t('common.skip_to_content')}</a>
        <nav class="settings__nav" aria-label="${t('settings.sections')}">
          <h1 class="settings__title" id="settings-title">${t('settings.title')}</h1>
          <ul role="list">
            ${SECTIONS.map((s) => html`
              <li><button class="settings__tab" type="button" data-section="${s.id}">
                ${icon(s.icon)}<span>${t(`settings.${s.id}`)}</span>
              </button></li>`)}
          </ul>
        </nav>
        <main class="settings__main" id="settings-main" tabindex="-1" aria-labelledby="section-title"></main>
      </div>`);

    const main = $('#settings-main', root);
    const showTab = navStrip($('.settings__nav ul', root));
    let sectionScope = null;
    let token = 0;
    const show = async (id, focus = false) => {
      const mine = ++token;
      store.set('ui.settings.section', id);
      // L'ancre suit la section affichée : une demande d'une autre section (icône de la barre) la change toujours.
      if (location.hash !== `#${id}`) history.replaceState(null, '', `#${id}`);
      for (const tab of $$('.settings__tab', root)) {
        if (tab.dataset.section === id) tab.setAttribute('aria-current', 'page');
        else tab.removeAttribute('aria-current');
      }
      showTab();
      // Les abonnements d'une section sont libérés quand on en change.
      sectionScope?.dispose();
      sectionScope = createScope();
      const mod = (await import(`./sections/${id}.js`)).default;
      if (mine !== token) return; // une autre section a été demandée entre-temps
      // Conteneur neuf à chaque section : ses écouteurs disparaissent avec elle.
      const box = document.createElement('div');
      box.className = 'settings__section';
      main.replaceChildren(box);
      await mod.mount(box, sectionScope);
      if (focus) main.focus();
    };
    scope.cleanup(() => sectionScope?.dispose());

    root.querySelector('.settings__nav').addEventListener('click', (e) => {
      const tab = e.target.closest('[data-section]');
      if (tab) show(tab.dataset.section, true);
    });
    // Ouverture directe d'une section : #section dans l'adresse (« foxshell --open settings#updates », icône
    // des mises à jour de la barre) ; fenêtre déjà ouverte : foxshell change l'ancre.
    const fromHash = () => { const id = location.hash.slice(1); return SECTIONS.some((s) => s.id === id) ? id : null; };
    show(fromHash() ?? current());
    const onHash = () => { const id = fromHash(); if (id) show(id, true); };
    addEventListener('hashchange', onHash);
    scope.cleanup(() => removeEventListener('hashchange', onHash));
  },
};
