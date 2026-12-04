// Rendu et actions des notifications (bulles et historique du centre de contrôle).
import { html, icon } from '../../core/dom.js';
import { t, formatAgo } from '../../core/i18n.js';
import { post } from '../../core/api.js';
import * as shell from '../../core/shell.js';

export const notificationItem = (n, { compact = false } = {}) => html`
  <article class="notif${n.urgency === 2 ? ' notif--critical' : ''}" data-id="${n.id}" aria-labelledby="notif-${n.id}-title">
    <div class="notif__head">
      <span class="notif__app">${icon('bell')}${n.app || t('notify.system')}</span>
      <time class="notif__time" datetime="${new Date(n.time).toISOString()}">${formatAgo(n.time)}</time>
      <button class="notif__close" type="button" data-dismiss="${n.id}" aria-label="${t('notify.dismiss', { title: n.summary })}">${icon('close')}</button>
    </div>
    <p class="notif__title" id="notif-${n.id}-title">${n.summary}</p>
    ${n.body ? html`<p class="notif__body${compact ? ' notif__body--clamp' : ''}">${n.body}</p>` : ''}
    ${n.actions?.filter((a) => a.key !== 'default').length ? html`
      <div class="notif__actions">${n.actions.filter((a) => a.key !== 'default').slice(0, 3).map((a) => html`
        <button class="btn notif__action" type="button" data-action="${a.key}" data-for="${n.id}">${a.label}</button>`)}
      </div>` : ''}
  </article>`;

/** Gère les clics (fermer, action) dans un conteneur de notifications. */
export function bindNotifications(container, onDone = () => {}) {
  container.addEventListener('click', (e) => {
    const dismiss = e.target.closest('[data-dismiss]');
    const action = e.target.closest('[data-action]');
    if (dismiss) post(`/notifications/${dismiss.dataset.dismiss}/dismiss`).catch(() => {}).then(onDone);
    else if (action) {
      // Notifications de CrazyFox : « open:<surface>[#section] » ouvre une fenêtre du shell (ex. la logithèque).
      const surface = action.dataset.action.match(/^open:([a-z-]+(?:#[a-z-]+)?)$/)?.[1];
      if (surface) shell.open(surface);
      post(`/notifications/${action.dataset.for}/action`, { key: action.dataset.action }).catch(() => {}).then(onDone);
    }
  });
}
