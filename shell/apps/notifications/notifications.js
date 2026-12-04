// Bulles de notification : une à la fois, en haut à droite, masquées après la durée choisie dans
// Réglages > Accessibilité (les critiques restent jusqu'à ce qu'on les ferme).
// « Ne pas déranger » masque les bulles (sauf urgence critique) ; tout reste dans le centre de notifications.
import { t } from '../../core/i18n.js';
import { render, $ } from '../../core/dom.js';
import * as store from '../../core/store.js';
import * as shell from '../../core/shell.js';
import { post } from '../../core/api.js';
import { notificationItem, bindNotifications } from '../shared/notifications.js';

// Durée d'affichage en millisecondes (0 : jusqu'à ce qu'on la ferme).
const duration = () => (store.get('settings')?.notify_seconds ?? 10) * 1000;

export default {
  mount(root, scope) {
    root.innerHTML = `<section aria-labelledby="nt-title"><h1 class="visually-hidden" id="nt-title">${t('notify.title')}</h1><div class="toasts" role="status" aria-live="polite" aria-atomic="false"></div></section>`;
    const box = $('.toasts', root);
    const queue = [];
    let current = null, timer = null;
    let centerOpen = false; // centre de notifications ouvert : elles y sont déjà, pas de bulle
    const arm = (ms) => {
      clearTimeout(timer);
      if (current && current.urgency !== 2 && ms > 0) timer = setTimeout(hide, ms);
    };

    const hide = () => {
      clearTimeout(timer);
      current = null;
      render(box, '');
      if (queue.length) setTimeout(next, 250);
      else shell.close('notifications');
    };

    // La surface a une hauteur fixe (foxshell) : le texte est affiché en entier s'il tient, sinon coupé à la
    // dernière ligne qui tient (il reste entier pour les lecteurs d'écran et dans le centre de notifications).
    const fit = (card) => {
      const body = $('.notif__body', card);
      if (!body) return;
      body.style.webkitLineClamp = 'none';
      const line = parseFloat(getComputedStyle(body).lineHeight) || 20;
      for (let n = Math.round(body.scrollHeight / line) - 1; n >= 1 && card.getBoundingClientRect().height > innerHeight; n--) {
        body.style.webkitLineClamp = String(n);
      }
    };
    let unfit = () => {};

    const next = () => {
      current = queue.shift();
      if (!current) return;
      render(box, notificationItem(current, { compact: true }));
      const card = box.querySelector('.notif');
      card.classList.add('notif--toast');
      fit(card);
      unfit();
      unfit = shell.fitSurface('notifications', card);
      shell.open('notifications');
      arm(duration());
    };

    const onNotify = (e) => {
      const n = e.detail;
      if ((store.get('settings')?.dnd || centerOpen) && n.urgency !== 2) return;
      queue.push(n);
      if (!current) next();
    };
    addEventListener('fx-notification', onNotify);
    scope.cleanup(() => { removeEventListener('fx-notification', onNotify); clearTimeout(timer); unfit(); });
    const onSurface = (e) => {
      if (e.detail.surface !== 'notification-center') return;
      centerOpen = e.detail.open;
      if (centerOpen && current) { queue.length = 0; hide(); }
    };
    addEventListener('fx-surface', onSurface);
    scope.cleanup(() => removeEventListener('fx-surface', onSurface));

    // La bulle disparaît si la notification est fermée ailleurs (historique, application).
    scope.watch('notifications', (list = []) => {
      if (current && !list.some((n) => n.id === current.id)) hide();
    });

    bindNotifications(box, hide);
    // Clic sur la bulle (hors boutons) : action par défaut si l'application en propose une.
    box.addEventListener('click', (e) => {
      if (!current || e.target.closest('button')) return;
      if (current.actions?.some((a) => a.key === 'default')) post(`/notifications/${current.id}/action`, { key: 'default' }).catch(() => {});
      hide();
    });
    // Survol : la bulle reste affichée.
    box.addEventListener('pointerenter', () => clearTimeout(timer));
    box.addEventListener('pointerleave', () => arm(duration() / 2));
  },
};
