// Écran d'extinction (plein écran) : confirmation de l'action choisie dans le centre de contrôle,
// avec les autres actions à portée de main. Échap ou « Annuler » referme.
import { html, render, icon, $ } from '../../core/dom.js';
import { t } from '../../core/i18n.js';
import { get, post, isLive } from '../../core/api.js';
import * as shell from '../../core/shell.js';
import { say } from '../../core/announce.js';

const ACTIONS = [
  { action: 'poweroff', icon: 'power' },
  { action: 'reboot', icon: 'reboot' },
  { action: 'logout', icon: 'logout' },
  { action: 'suspend', icon: 'moon' },
  { action: 'lock', icon: 'lock' },
];

// Session live : installer CrazyFox (confirmé ici, exécuté par /api/system/install).
const INSTALL = { action: 'install', icon: 'download' };

export default {
  async mount(root, scope) {
    const close = () => shell.close('power');
    // Session live : ni verrouillage ni déconnexion (l'écran de connexion demanderait le mot de passe
    // du compte live, que personne ne connaît).
    const live = await isLive();
    const actions = live ? ACTIONS.filter((x) => x.action !== 'lock' && x.action !== 'logout') : ACTIONS;
    let busy = { job: '', pending: '' };
    // Installation en cours et extinction ou redémarrage demandé : prévenir, proposer de le faire à la fin.
    const drawBusy = (action) => {
      const what = t(`power.job_${busy.job}`) === `power.job_${busy.job}` ? t('power.job_other') : t(`power.job_${busy.job}`);
      render(root, html`
        <main class="power">
          <section class="power__card" role="dialog" aria-modal="true" aria-labelledby="pw-title" aria-describedby="pw-text">
            <span class="power__icon" aria-hidden="true">${icon('download')}</span>
            <h1 id="pw-title">${t('power.busy_title')}</h1>
            <p id="pw-text">${t('power.busy_text', { what })}</p>
            <div class="power__main">
              <button class="btn" type="button" id="pw-cancel">${t('common.cancel')}</button>
              <button class="btn btn--accent" type="button" id="pw-after" data-after="${action}">${icon(action === 'reboot' ? 'reboot' : 'power')}${t(`power.${action}_after`)}</button>
            </div>
          </section>
        </main>`);
      $('#pw-after', root).focus();
      say(`${t('power.busy_title')}. ${t('power.busy_text', { what })}`);
    };
    const draw = (asked) => {
      const a = asked === 'install' && live ? INSTALL : actions.find((x) => x.action === asked) ?? actions[0];
      render(root, html`
        <main class="power">
          <section class="power__card" role="dialog" aria-modal="true" aria-labelledby="pw-title" aria-describedby="pw-text">
            ${busy.pending ? html`
              <p class="power__pending">${t(`power.pending_${busy.pending}`)}
                <button class="btn" type="button" id="pw-unschedule">${t('power.unschedule')}</button></p>` : ''}
            <span class="power__icon" aria-hidden="true">${icon(a.icon)}</span>
            <h1 id="pw-title">${t(`power.${a.action}_confirm_title`) === `power.${a.action}_confirm_title` ? t(`power.${a.action}`) : t(`power.${a.action}_confirm_title`)}</h1>
            <p id="pw-text">${t(`power.${a.action}_confirm_text`) === `power.${a.action}_confirm_text` ? '' : t(`power.${a.action}_confirm_text`)}</p>
            <div class="power__main">
              <button class="btn" type="button" id="pw-cancel">${t('common.cancel')}</button>
              <button class="btn btn--accent" type="button" id="pw-ok" data-action="${a.action}">${icon(a.icon)}${t(`power.${a.action}`)}</button>
            </div>
            <ul class="power__others" role="list" aria-label="${t('power.others')}">
              ${actions.filter((x) => x.action !== a.action).map((x) => html`
                <li><button class="btn btn--ghost" type="button" data-action="${x.action}">${icon(x.icon)}${t(`power.${x.action}`)}</button></li>`)}
            </ul>
          </section>
        </main>`);
      $('#pw-ok', root).focus();
    };
    const refresh = async () => {
      busy = await get('/power/busy').catch(() => busy);
      draw((await get('/power/ask').catch(() => ({}))).action);
    };

    root.addEventListener('click', async (e) => {
      if (e.target.closest('#pw-cancel') || e.target === root.querySelector('.power')) return close();
      if (e.target.closest('#pw-unschedule')) {
        busy = await post('/power/after', { action: '' }).catch(() => busy);
        say(t('power.unscheduled'));
        return refresh();
      }
      const after = e.target.closest('[data-after]')?.dataset.after;
      if (after) {
        close();
        post('/power/after', { action: after }).catch(() => {});
        return;
      }
      const b = e.target.closest('[data-action]');
      if (!b) return;
      const action = b.dataset.action;
      // Extinction ou redémarrage pendant une installation : l'écran le dit au lieu de tout couper.
      if (action === 'poweroff' || action === 'reboot') {
        busy = await get('/power/busy').catch(() => busy);
        if (busy.job) return drawBusy(action);
      }
      close();
      post(action === 'install' ? '/system/install' : `/power/${action}`).catch(async (err) => {
        if (err?.code === 'power_busy') { busy = await get('/power/busy').catch(() => busy); shell.open('power'); drawBusy(action); }
      });
    });
    const onKey = (e) => { if (e.key === 'Escape') close(); };
    addEventListener('keydown', onKey);
    scope.cleanup(() => removeEventListener('keydown', onKey));
    // Surface réutilisée : l'action demandée est relue à chaque ouverture.
    const onSurface = (e) => { if (e.detail.surface === 'power' && e.detail.open) refresh(); };
    addEventListener('fx-surface', onSurface);
    scope.cleanup(() => removeEventListener('fx-surface', onSurface));
    scope.on('power.ask', (p) => draw(p.action));
    await refresh();
  },
};
