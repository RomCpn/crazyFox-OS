// Réglages > Comptes : comptes de l'ordinateur, mots de passe, administrateurs, connexion automatique,
// connexion à distance (SSH, ../ssh.js).
import { html, raw, render, icon, markInvalid, $ } from '../../../core/dom.js';
import { userAvatar, cropAvatar } from '../../shared/avatar.js';
import { t } from '../../../core/i18n.js';
import { get, post } from '../../../core/api.js';
import { statusBox, status } from '../ui.js';
import { mountSSH } from '../ssh.js';

// Identifiant proposé à partir du nom complet : « Léa Martin » → « lea ».
const slug = (name) => name.normalize('NFD').replace(/\p{Diacritic}/gu, '').toLowerCase()
  .split(/\s+/)[0].replace(/[^a-z0-9_-]/g, '').slice(0, 31);

export default {
  async mount(main, scope) {
    render(main, html`
      <h2 id="section-title">${t('settings.users')}</h2>${statusBox()}
      <p class="row__hint users__warn" id="st-nopass" hidden></p>
      <ul class="users" role="list" id="st-users"></ul>
      <button class="btn btn--accent" type="button" id="st-add">${icon('plus')}<span>${t('users.add')}</span></button>
      <p class="row__hint settings__note">${t('settings.admin_hint')}</p><br>
      <section class="card" id="st-ssh-card" aria-labelledby="st-ssh-title"></section>
      <dialog class="confirm users-dialog" id="st-dialog" aria-labelledby="st-dialog-title"></dialog>`);
    const m = status(main);
    const list = $('#st-users', main), dialog = $('#st-dialog', main);
    let users = [];
    let stamp = Date.now(); // photos rechargées après un changement

    // Administrateur sans mot de passe sur un ordinateur à plusieurs comptes : les autres peuvent prendre ses droits.
    const warn = () => {
      const open = users.length > 1 ? users.find((u) => u.admin && u.no_password) : null;
      const p = $('#st-nopass', main);
      p.hidden = !open;
      if (open) render(p, html`${icon('alert')}<span>${t('users.no_password_warning', { name: open.full_name || open.name })}</span>`);
    };
    const draw = () => warn() || render(list, html`${users.map((u) => html`
      <li class="card user" data-user="${u.name}">
        <button class="user__photo" type="button" data-act="photo" aria-label="${t('avatar.change', { name: u.full_name || u.name })}"
          title="${t('avatar.change', { name: u.full_name || u.name })}">${userAvatar(u, `/api/users/${encodeURIComponent(u.name)}/avatar?v=${stamp}`)}<span class="user__photo-edit">${icon('pencil')}</span></button>
        <div class="user__info">
          <p class="user__name">${u.full_name || u.name}</p>
          <p class="row__hint">${u.name}
            ${u.current ? html` · <strong>${t('users.you')}</strong>` : ''}
            ${u.admin ? html` · ${t('users.admin')}` : ''}
            ${u.autologin ? html` · ${t('users.autologin_on')}` : ''}
            ${u.encrypted ? html` · ${icon('lock-small')} ${t('users.encrypted')}` : ''}</p>
        </div>
        <div class="user__actions">
          <button class="btn btn--ghost" type="button" data-act="password">${t('users.password')}</button>
          <button class="btn btn--ghost" type="button" data-act="more" aria-label="${t('users.more', { name: u.full_name || u.name })}">${icon('settings')}</button>
        </div>
      </li>`)}`);

    const ssh = mountSSH($('#st-ssh-card', main), scope, () => users.find((u) => u.current), m);
    const load = async () => {
      try { users = await get('/users'); draw(); ssh.redraw(); } catch (e) { m.error(e); }
    };
    const done = (key) => (res) => { users = res; draw(); dialog.close(); m.ok(key); };
    // Erreur : message dans la boîte, et champ concerné marqué en erreur (aria-invalid, aria-describedby).
    const FIELD_OF = { 'users.mismatch': 'confirm', 'errors.user_encrypt_needs_password': 'password', 'errors.wrong_password': 'current',
      'errors.user_exists': 'name', 'errors.wrong_recovery_key': 'key' };
    const fail = (e) => {
      const el = $('.dialog-error', dialog);
      if (!el) return;
      el.textContent = t(e.key);
      markInvalid($(`[name="${FIELD_OF[e.key]}"]`, dialog), el);
    };

    // Boîte de dialogue générique : contenu + validation.
    const ask = (title, body, submitLabel, onSubmit) => {
      render(dialog, html`
        <form method="dialog" class="users-form">
          <h2 id="st-dialog-title">${title}</h2>
          ${body}
          <p class="dialog-error" role="alert"></p>
          <div class="confirm__actions">
            <button class="btn" value="cancel" formnovalidate>${t('common.cancel')}</button>
            <button class="btn btn--accent" value="ok">${submitLabel}</button>
          </div>
        </form>`);
      const form = $('form', dialog);
      form.addEventListener('submit', (e) => {
        if (e.submitter?.value !== 'ok') return;
        e.preventDefault();
        if (!form.reportValidity()) return;
        onSubmit(new FormData(form));
      });
      dialog.showModal();
      $('input', dialog)?.focus();
    };

    const field = (name, label, attrs = '') => html`
      <div class="form-field"><label for="ud-${name}">${label}</label>
      <input class="field" id="ud-${name}" name="${name}" ${raw(attrs)}></div>`;

    $('#st-add', main).addEventListener('click', () => {
      ask(t('users.add'), html`
        ${field('full_name', t('users.full_name'), 'required maxlength="100" autocomplete="off"')}
        ${field('name', t('users.login'), 'required maxlength="31" pattern="[a-z][a-z0-9_\\-]*" autocomplete="off" spellcheck="false"')}
        <p class="row__hint">${t('users.login_hint')}</p>
        ${field('password', t('users.new_password'), 'type="password" maxlength="128" autocomplete="new-password"')}
        ${field('confirm', t('users.confirm_password'), 'type="password" maxlength="128" autocomplete="new-password"')}
        <p class="row__hint">${t('users.password_optional')}</p>
        <label class="wifi-check"><input type="checkbox" name="admin"> ${t('users.make_admin')}</label>
        <label class="wifi-check"><input type="checkbox" name="encrypt"> ${t('users.encrypt')}</label>
        <p class="row__hint">${t('users.encrypt_hint')}</p>`,
      t('users.create'), (fd) => {
        if (fd.get('password') !== fd.get('confirm')) return fail({ key: 'users.mismatch' });
        if (fd.has('encrypt') && !fd.get('password')) return fail({ key: 'errors.user_encrypt_needs_password' });
        post('/users', { name: fd.get('name'), full_name: fd.get('full_name'), password: fd.get('password'), admin: fd.has('admin'), encrypt: fd.has('encrypt') })
          .then((res) => {
            users = res.users;
            draw();
            if (res.recovery_key) showRecovery(fd.get('full_name') || fd.get('name'), res.recovery_key);
            else { dialog.close(); m.ok('users.created'); }
          }).catch(fail);
      });
      const full = $('#ud-full_name', dialog), login = $('#ud-name', dialog);
      full.addEventListener('input', () => { if (!login.dataset.edited) login.value = slug(full.value); });
      login.addEventListener('input', () => { login.dataset.edited = '1'; });
    });

    // Clé de récupération : affichée une seule fois, jamais conservée par CrazyFox.
    const showRecovery = (who, key) => {
      render(dialog, html`
        <form method="dialog" class="users-form">
          <h2 id="st-dialog-title">${t('users.recovery_title')}</h2>
          <p>${t('users.recovery_text', { name: who })}</p>
          <p class="recovery-key" id="st-key">${key}</p>
          <p class="wifi-warning" role="note">${icon('info')}${t('users.recovery_warning')}</p>
          <div class="confirm__actions">
            <button class="btn" type="button" id="st-copy">${t('users.copy')}</button>
            <button class="btn btn--accent" value="ok">${t('users.recovery_done')}</button>
          </div>
        </form>`);
      $('#st-copy', dialog).addEventListener('click', () => navigator.clipboard?.writeText(key).then(() => m.ok('users.copied')));
      dialog.onclose = () => { dialog.onclose = null; m.ok('users.created'); };
      if (!dialog.open) dialog.showModal();
    };

    list.addEventListener('click', (e) => {
      const btn = e.target.closest('[data-act]');
      if (!btn) return;
      const u = users.find((x) => x.name === btn.closest('[data-user]').dataset.user);
      const changePhoto = () => cropAvatar(dialog, u, async (png) => {
        users = await post(`/users/${u.name}/avatar`, { png });
        stamp = Date.now();
        draw();
        m.ok(png ? 'avatar.saved' : 'avatar.removed');
      });
      if (btn.dataset.act === 'photo') return changePhoto();
      if (btn.dataset.act === 'password' && u.encrypted && !u.current) {
        // Compte chiffré d'une autre personne : seule sa clé de récupération permet un nouveau mot de passe.
        ask(t('users.change_password', { name: u.full_name || u.name }), html`
          <p class="row__hint">${t('users.recover_hint')}</p>
          ${field('key', t('users.recovery_key'), 'required autocomplete="off" spellcheck="false"')}
          ${field('password', t('users.new_password'), 'type="password" required maxlength="128" autocomplete="new-password"')}
          ${field('confirm', t('users.confirm_password'), 'type="password" required maxlength="128" autocomplete="new-password"')}`,
        t('common.save'), (fd) => {
          if (fd.get('password') !== fd.get('confirm')) return fail({ key: 'users.mismatch' });
          post(`/users/${u.name}/recover`, { key: fd.get('key'), password: fd.get('password') })
            .then(done('users.password_changed')).catch(fail);
        });
        return;
      }
      if (btn.dataset.act === 'password') {
        ask(t('users.change_password', { name: u.full_name || u.name }), html`
          ${u.current ? field('current', t('users.current_password'), 'type="password" autocomplete="current-password"') : ''}
          ${field('password', t('users.new_password'), 'type="password" maxlength="128" autocomplete="new-password"')}
          ${field('confirm', t('users.confirm_password'), 'type="password" maxlength="128" autocomplete="new-password"')}
          <p class="row__hint">${t('users.password_optional')}</p>`,
        t('common.save'), (fd) => {
          if (fd.get('password') !== fd.get('confirm')) return fail({ key: 'users.mismatch' });
          post(`/users/${u.name}/password`, { current: fd.get('current') ?? '', password: fd.get('password') })
            .then(done('users.password_changed')).catch(fail);
        });
      } else {
        ask(u.full_name || u.name, html`
          <div class="users-form__photo">
            ${userAvatar(u, `/api/users/${encodeURIComponent(u.name)}/avatar?v=${stamp}`)}
            <button class="btn" type="button" data-photo>${icon('pencil')}<span>${t('avatar.edit')}</span></button>
          </div>
          ${field('full_name', t('users.full_name'), `required maxlength="100" value="${u.full_name}"`)}
          <label class="wifi-check"><input type="checkbox" name="admin" ${u.admin ? 'checked' : ''}> ${t('users.make_admin')}</label>
          <label class="wifi-check"><input type="checkbox" name="autologin" ${u.autologin ? 'checked' : ''} ${u.encrypted ? 'disabled' : ''}> ${t('users.autologin')}</label>
          ${u.encrypted ? html`<p class="row__hint">${t('users.autologin_encrypted')}</p>` : ''}
          ${!u.current ? html`
            <details class="wifi-advanced"><summary>${t('users.delete')}</summary>
              <label class="wifi-check"><input type="checkbox" name="delete"> ${t('users.delete_confirm', { name: u.name })}</label>
              <label class="wifi-check"><input type="checkbox" name="remove_home"> ${t('users.remove_home')}</label>
            </details>` : ''}`,
        t('common.save'), async (fd) => {
          try {
            if (fd.has('delete')) return done('users.deleted')(await post(`/users/${u.name}/delete`, { remove_home: fd.has('remove_home') }));
            let res = users;
            if (fd.get('full_name') !== u.full_name) res = await post(`/users/${u.name}/full-name`, { full_name: fd.get('full_name') });
            if (fd.has('admin') !== u.admin) res = await post(`/users/${u.name}/admin`, { admin: fd.has('admin') });
            if (fd.has('autologin') !== u.autologin) res = await post('/users/autologin', { name: fd.has('autologin') ? u.name : '' });
            done('settings.saved')(res);
          } catch (err) { fail(err); }
        });
        $('[data-photo]', dialog).addEventListener('click', () => { dialog.close(); changePhoto(); });
      }
    });

    scope.on('users.changed', (l) => { users = l; draw(); });
    load();
  },
};
