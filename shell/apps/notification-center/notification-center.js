// Centre de notifications : toutes les notifications, à droite, les unes sous les autres.
// Ouvert par la tuile « Notifications » du centre de contrôle ; chacune se ferme, ou tout s'efface d'un coup.
import { html, render, icon, $, $$ } from '../../core/dom.js';
import { t } from '../../core/i18n.js';
import { post } from '../../core/api.js';
import * as shell from '../../core/shell.js';
import * as store from '../../core/store.js';
import { say } from '../../core/announce.js';
import { notificationItem, bindNotifications } from '../shared/notifications.js';

export default {
  mount(root, scope) {
    render(root, html`
      <main class="nc" aria-labelledby="nc-title" tabindex="-1">
        <div class="nc__head">
          <h1 class="nc__title" id="nc-title" tabindex="-1">${t('notify.title')}</h1>
          <button class="btn btn--ghost" type="button" id="nc-clear">${icon('trash')}<span>${t('notify.clear')}</span></button>
          <button class="btn btn--icon btn--ghost" type="button" id="nc-close" aria-label="${t('notify.close_center')}">${icon('close')}</button>
        </div>
        <p class="nc__empty" id="nc-empty">${t('notify.empty')}</p>
        <div class="nc__list" id="nc-list"></div>
      </main>`);

    const list = $('#nc-list', root), clear = $('#nc-clear', root), title = $('#nc-title', root);
    const close = () => shell.close('notification-center');
    // Après une fermeture au clavier, le focus va à la notification qui prend la place (sinon au titre).
    let refocus = -1;

    scope.watch('notifications', (items = []) => {
      $('#nc-empty', root).hidden = items.length > 0;
      clear.hidden = !items.length;
      render(list, html`${items.map((n) => notificationItem(n))}`);
      if (refocus >= 0) {
        const closes = $$('.notif__close', list);
        (closes[Math.min(refocus, closes.length - 1)] ?? title).focus();
        refocus = -1;
      }
    });

    list.addEventListener('click', (e) => {
      const dismiss = e.target.closest('[data-dismiss]');
      if (dismiss) refocus = $$('.notif__close', list).indexOf(dismiss);
      // Une action (« Installer »…) ouvre une autre fenêtre : le panneau se ferme.
      if (e.target.closest('[data-action]')) close();
    });
    bindNotifications(list);
    // Tout effacé : le bouton disparaît, le focus revient au titre.
    clear.addEventListener('click', () => post('/notifications/clear').catch(() => {}).then(() => title.focus()));
    $('#nc-close', root).addEventListener('click', close);

    const onKey = (e) => { if (e.key === 'Escape') close(); };
    addEventListener('keydown', onKey);
    scope.cleanup(() => removeEventListener('keydown', onKey));
    // À chaque ouverture : focus sur le titre (lu par le lecteur d'écran), liste en haut. Délai : WebKitGTK
    // ne transmet pas à Orca un focus donné à une surface tout juste affichée.
    const opened = () => {
      list.scrollTop = 0;
      setTimeout(() => {
        title.focus();
        const count = (store.get('notifications') ?? []).length; // nombre lu après le titre
        say(count ? t('notify.count', { count }) : t('notify.empty'));
      }, 150);
    };
    const onSurface = (e) => { if (e.detail.surface === 'notification-center' && e.detail.open) opened(); };
    addEventListener('fx-surface', onSurface);
    scope.cleanup(() => removeEventListener('fx-surface', onSurface));
    opened();
  },
};
