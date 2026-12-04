// Réglages > Comptes : connexion à distance (SSH). Désactivée par défaut ; la première activation installe
// le serveur (Internet nécessaire) ; administrateurs seulement, avec leur mot de passe (règles de foxd-helper).
import { html, render, $ } from '../../core/dom.js';
import { t } from '../../core/i18n.js';
import { get, post } from '../../core/api.js';
import { say } from '../../core/announce.js';
import { row, switchCtl } from './ui.js';

/** Carte SSH dans box ; me() : compte courant ({ name, admin }) ; m : zone de message de la section. */
export function mountSSH(box, scope, me, m) {
  // pending : « on » ou « off » pendant une demande ; l'interrupteur garde la position demandée, désactivé,
  // avec un indicateur et un texte, et la carte n'est redessinée qu'une fois la réponse arrivée (sinon elle
  // sautait à chaque étape et l'interrupteur paraissait revenir en arrière).
  let st = null, pending = null, progress = null;
  const draw = () => {
    if (!st) return;
    const busy = Boolean(pending) || st.running;
    const on = pending ? pending === 'on' : (st.enabled && st.active) || st.running;
    const user = me()?.name ?? t('ssh.account');
    const installing = busy && pending !== 'off' && progress && !st.installed;
    render(box, html`
      <h3 class="settings__label" id="st-ssh-title">${t('ssh.title')}</h3>
      ${row('st-ssh', t('ssh.allow'), st.available ? t('ssh.hint') : t('ssh.live'), html`
        <span class="ssh__control">
          ${busy ? html`<span class="spinner" aria-hidden="true"></span>
            <span class="row__hint">${t(pending === 'off' ? 'ssh.disabling' : 'ssh.enabling')}</span>` : ''}
          ${switchCtl('st-ssh', on, st.available && !busy ? '' : `disabled ${busy ? 'aria-busy="true"' : ''}`)}
        </span>`)}
      ${st.available && !st.installed && !busy ? html`<p class="row__hint">${t('ssh.first_time')}</p>` : ''}
      ${st.no_password ? html`<p class="row__hint ssh__warn">${t('ssh.no_password')}</p>` : ''}
      ${installing ? html`
        <div class="up-progress">
          <progress max="100" value="${Math.round(progress.percent ?? 0)}" aria-label="${t('ssh.installing')}"></progress>
          <span class="row__hint">${t('ssh.installing')}</span>
        </div>` : ''}
      ${st.enabled && st.active && !pending ? html`
        <dl class="settings__facts">
          <dt>${t('ssh.command')}</dt>
          <dd>${st.addresses?.length ? st.addresses.map((a) => html`<code>ssh ${user}@${a}</code> `) : t('ssh.no_network')}</dd>
          <dt>${t('ssh.fingerprint')}</dt><dd><code>${st.fingerprint || '-'}</code></dd>
        </dl>
        <p class="row__hint">${t('ssh.fingerprint_hint')}</p>` : ''}
      ${me() && !me().admin ? html`<p class="row__hint">${t('ssh.admins_only')}</p>` : ''}`);
  };
  const load = () => get('/ssh').then((s) => { st = s; draw(); }).catch((e) => m.error(e));
  const done = () => { pending = null; progress = null; draw(); $('#st-ssh', box)?.focus(); };

  box.addEventListener('change', (e) => {
    if (e.target.id !== 'st-ssh') return;
    const enabled = e.target.checked;
    m.clear();
    pending = enabled ? 'on' : 'off';
    draw();
    post('/ssh', { enabled }).then((s) => {
      st = s;
      if (enabled) return; // l'activation se termine par « ssh.finished »
      m.ok('ssh.disabled');
      say(t('ssh.disabled'));
      done();
    }).catch((err) => { m.error(err); done(); load(); });
  });
  scope.on('ssh.progress', (p) => {
    const first = !progress;
    progress = p;
    const bar = $('progress', box);
    if (bar) bar.value = Math.round(p.percent);
    else if (first && st && !st.installed) draw(); // barre affichée seulement pour une installation
  });
  scope.on('ssh.finished', (f) => {
    if (f.ok) { m.ok('ssh.enabled'); say(t('ssh.enabled')); } else m.error('errors.ssh_failed');
    get('/ssh').then((s) => { st = s; }).catch(() => {}).finally(done);
  });
  scope.on('ssh.changed', (s) => { st = s; if (!pending) draw(); });
  // Mot de passe défini ou retiré (même carte Comptes) : l'avertissement « sans mot de passe » suit.
  scope.on('users.changed', () => { if (!pending) load(); });
  load();
  return { redraw: () => { if (!pending) draw(); } };
}
