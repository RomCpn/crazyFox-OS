// Boîte de confirmation accessible (dialog natif) : renvoie une promesse booléenne.
import { html, render } from '../../core/dom.js';
import { t } from '../../core/i18n.js';

let seq = 0;

// focusCancel : le focus va sur « Annuler » (par défaut pour une action dangereuse) ; scope : la boîte se
// ferme (réponse non) si la vue se ferme avant la réponse.
export function askConfirm({ title, text, ok, danger = false, focusCancel = danger, scope }) {
  const id = `confirm-${++seq}`;
  const dialog = document.createElement('dialog');
  dialog.className = 'confirm';
  dialog.setAttribute('aria-labelledby', `${id}-title`);
  dialog.setAttribute('aria-describedby', `${id}-text`);
  render(dialog, html`
    <form method="dialog">
      <h2 id="${id}-title">${title}</h2>
      <p id="${id}-text">${text}</p>
      <div class="confirm__actions">
        <button class="btn" value="no">${t('common.cancel')}</button>
        <button class="btn ${danger ? 'btn--danger' : 'btn--accent'}" value="yes">${ok}</button>
      </div>
    </form>`);
  document.body.append(dialog);
  return new Promise((resolve) => {
    dialog.addEventListener('close', () => { resolve(dialog.returnValue === 'yes'); dialog.remove(); }, { once: true });
    scope?.cleanup(() => dialog.isConnected && dialog.close());
    dialog.showModal();
    dialog.querySelector(focusCancel ? 'button[value="no"]' : 'button[value="yes"]').focus();
  });
}
