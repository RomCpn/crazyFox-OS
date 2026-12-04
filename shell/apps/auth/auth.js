// Écran d'autorisation (plein écran) : une action demande le mot de passe d'un administrateur
// (compte standard qui installe un logiciel, fait une mise à jour…). foxd est l'agent polkit de la
// session : il ouvre cet écran, puis vérifie le mot de passe. Échap ou « Annuler » refuse.
import { html, render, icon, $, useStyle, markInvalid } from '../../core/dom.js';
import { t } from '../../core/i18n.js';
import { statusOf, statusBox } from '../../core/status.js';
import { get, post } from '../../core/api.js';
import * as shell from '../../core/shell.js';

export default {
  async mount(root, scope) {
    useStyle('apps/power/power.css'); // carte plein écran partagée avec l'écran d'extinction
    let req = null;
    let busy = false;

    const draw = () => {
      if (!req) { render(root, ''); return; }
      const several = req.admins.length > 1;
      render(root, html`
        <main class="power auth">
          <div class="power__card auth__card" role="dialog" aria-modal="true" aria-labelledby="au-title" aria-describedby="au-text">
          <form class="auth__form" id="au-form" novalidate>
            <span class="power__icon" aria-hidden="true">${icon('lock')}</span>
            <h1 id="au-title">${t('auth.title')}</h1>
            <p id="au-text">${req.message}</p>
            ${several ? html`
              <fieldset class="choice-list auth__admins">
                <legend class="settings__label">${t('auth.admin')}</legend>
                ${req.admins.map((a, i) => html`
                  <label class="choice"><input type="radio" name="admin" value="${a.name}" ${i === 0 ? 'checked' : ''}><span>${a.full_name}</span></label>`)}
              </fieldset>` : html`<p class="auth__who">${t('auth.password_of', { name: req.admins[0].full_name })}</p>`}
            <div class="form-field auth__field">
              <label for="au-pass">${t('auth.password')}</label>
              <input class="field" id="au-pass" type="password" autocomplete="current-password" required>
            </div>
            ${statusBox('au-status')}
            <div class="power__main">
              <button class="btn" type="button" id="au-cancel">${t('common.cancel')}</button>
              <button class="btn btn--accent" type="submit" id="au-ok">${icon('check')}${t('auth.allow')}</button>
            </div>
          </form>
          </div>
        </main>`);
      $('#au-pass', root).focus();
    };

    const status = (key, error) => statusOf($('#au-status', root)).set(key ? (error ? 'error' : 'ok') : '', key);

    const close = () => { req = null; draw(); shell.close('auth'); };
    const cancel = () => {
      if (req) post('/auth/respond', { id: req.id, cancel: true }).catch(() => {});
      close();
    };

    root.addEventListener('submit', async (e) => {
      e.preventDefault();
      if (!req || busy) return;
      const pass = $('#au-pass', root).value;
      if (!pass) { status('auth.need_password', true); markInvalid($('#au-pass', root), $('#au-status', root)); return; }
      const user = root.querySelector('input[name="admin"]:checked')?.value ?? req.admins[0].name;
      busy = true;
      $('#au-ok', root).disabled = true;
      status('auth.checking');
      try {
        await post('/auth/respond', { id: req.id, user, password: pass });
        close();
      } catch {
        status('auth.wrong', true);
        $('#au-pass', root).value = '';
        markInvalid($('#au-pass', root), $('#au-status', root));
      } finally {
        busy = false;
        const ok = $('#au-ok', root);
        if (ok) ok.disabled = false;
      }
    });
    root.addEventListener('click', (e) => { if (e.target.closest('#au-cancel')) cancel(); });
    const onKey = (e) => { if (e.key === 'Escape') cancel(); };
    addEventListener('keydown', onKey);
    scope.cleanup(() => removeEventListener('keydown', onKey));

    const refresh = async () => { req = await get('/auth').catch(() => null); draw(); };
    const onSurface = (e) => { if (e.detail.surface === 'auth' && e.detail.open) refresh(); };
    addEventListener('fx-surface', onSurface);
    scope.cleanup(() => removeEventListener('fx-surface', onSurface));
    scope.on('auth.request', (r) => { req = r; draw(); });
    // Demande terminée ailleurs (polkit a annulé, trop d'essais, délai dépassé) : l'écran se ferme.
    scope.on('auth.done', (d) => { if (req && d.id === req.id) close(); });
    await refresh();
  },
};
