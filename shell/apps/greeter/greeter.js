// Écran de connexion : choix du compte, mot de passe (si le compte en a un), démarrage de la session.
// Protocole greetd relayé par foxshell (POST /greeter/ipc) : create_session → (mot de passe) → start_session.
import { html, render, icon, $, focusSoon } from '../../core/dom.js';
import { t, setLanguage, formatTime, formatDate } from '../../core/i18n.js';
import { everyMinute } from '../../core/apps.js';
import * as shell from '../../core/shell.js';
import { userAvatar } from '../shared/avatar.js';
import { say } from '../../core/announce.js';
import { applyTheme } from '../../core/theme.js';
import { DEFAULTS } from '../../core/settings.js';

const SESSION = ['crazyfox-session'];

async function greetd(msg) {
  const res = await fetch('/greeter/ipc', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(msg) });
  return res.json();
}

// Simulation dans un navigateur : compte « renard » (mot de passe renard123) et « lea » (sans mot de passe).
const DEMO = { lang: 'fr', users: [{ name: 'renard', full_name: 'Renard Roux' }, { name: 'lea', full_name: 'Léa' }] };
let demoUser = null;
async function demoIpc(msg) {
  if (msg.type === 'create_session') {
    demoUser = msg.username;
    return demoUser === 'lea' ? { type: 'success' } : { type: 'auth_message', auth_message_type: 'secret', auth_message: 'Password: ' };
  }
  if (msg.type === 'post_auth_message_response') {
    return msg.response === 'renard123' ? { type: 'success' } : { type: 'error', error_type: 'auth_error', description: 'auth' };
  }
  return { type: 'success' };
}

export default {
  async mount(root, scope) {
    const native = shell.isNative;
    const info = native ? await fetch('/greeter/users').then((r) => r.json()).catch(() => DEMO) : DEMO;
    const ipc = native ? greetd : demoIpc;
    // Thème, accent et taille du texte du dernier compte ouvert (sinon sombre et orange).
    if (native) applyTheme({ ...DEFAULTS, ...await fetch('/greeter/look').then((r) => r.json()).catch(() => ({})) });
    await setLanguage(info.lang || 'fr'); // langue du système ; sans fichier de traduction : anglais

    render(root, html`
      <main class="greeter">
        <div class="greeter__clock">
          <p class="greeter__time" id="g-time"></p>
          <p class="greeter__date" id="g-date"></p>
        </div>
        <section class="greeter__box" aria-labelledby="g-title">
          <img class="greeter__logo" src="assets/fox/logo.png" srcset="assets/fox/logo.png 1x, assets/fox/logo@2x.png 2x" width="164" height="120" alt="">
          <h1 class="greeter__title" id="g-title">${t('greeter.title')}</h1>
          <ul class="greeter__users" role="list" id="g-users">
            ${info.users.map((u) => html`
              <li><button class="greeter__user" type="button" data-user="${u.name}">
                ${userAvatar(u, `/greeter/avatar/${encodeURIComponent(u.name)}`)}
                <span>${u.full_name || u.name}</span>
              </button></li>`)}
          </ul>
          <button class="btn btn--accent greeter__login" type="button" id="g-login" hidden>${t('greeter.login')}</button>
          <form class="greeter__form" id="g-form" hidden>
            <p class="greeter__who" id="g-who"></p>
            <label class="visually-hidden" for="g-pass">${t('greeter.password')}</label>
            <div class="greeter__pass">
              <input class="field" id="g-pass" type="password" autocomplete="current-password" placeholder="${t('greeter.password')}">
              <button class="btn btn--accent btn--icon" type="submit" aria-label="${t('greeter.login')}">${icon('chevron-right')}</button>
            </div>
            <button class="btn btn--ghost" type="button" id="g-back">${icon('chevron-left')}<span>${t('greeter.other_user')}</span></button>
          </form>
          <!-- Hors du formulaire masqué : une zone d'annonce doit exister, visible, dès le chargement pour être lue. -->
          <p class="greeter__msg" id="g-msg" role="alert"></p>
        </section>
        <div class="greeter__power">
          <button class="btn btn--ghost" type="button" data-power="reboot">${icon('reboot')}<span>${t('power.reboot')}</span></button>
          <button class="btn btn--ghost" type="button" data-power="poweroff">${icon('power')}<span>${t('power.poweroff')}</span></button>
        </div>
      </main>`);

    everyMinute(scope, (now) => {
      $('#g-time', root).textContent = formatTime(now);
      $('#g-date', root).textContent = formatDate(now);
    });

    const form = $('#g-form', root), pass = $('#g-pass', root), msg = $('#g-msg', root), users = $('#g-users', root);
    const login = $('#g-login', root);
    let user = null;
    let ready = false; // compte sans mot de passe déjà accepté par greetd : il reste à démarrer la session

    const start = async () => {
      login.hidden = true;
      msg.textContent = t('greeter.opening');
      const r = await ipc({ type: 'start_session', cmd: SESSION, env: [] });
      if (r.type === 'success') {
        setTimeout(() => shell.quit(), 300);
      } else {
        msg.textContent = t('greeter.failed');
      }
    };

    const showUsers = async () => {
      if (user) await ipc({ type: 'cancel_session' }).catch(() => {});
      user = null;
      ready = false;
      msg.textContent = '';
      // Montrer, déplacer le focus, puis masquer : un élément focalisé qui disparaît fait perdre le fil à Orca.
      users.hidden = false;
      $('[data-user]', users)?.focus();
      form.hidden = true;
    };

    // Focus sur le mot de passe un peu après l'affichage du formulaire (voir focusSoon).
    const focusField = () => focusSoon(pass);

    // Réponse de greetd : mot de passe demandé, message d'information, succès ou échec.
    const handle = async (r) => {
      if (r.type === 'success') return start();
      if (r.type === 'auth_message') {
        if (r.auth_message_type === 'secret' || r.auth_message_type === 'visible') {
          form.hidden = false;
          pass.type = r.auth_message_type === 'secret' ? 'password' : 'text';
          pass.value = '';
          users.hidden = true;
          focusField();
          return;
        }
        msg.textContent = r.auth_message; // information ou erreur de PAM
        return handle(await ipc({ type: 'post_auth_message_response', response: null }));
      }
      // Échec (mauvais mot de passe…) : on repart d'une nouvelle session pour ce compte.
      msg.textContent = t(r.error_type === 'auth_error' ? 'greeter.wrong_password' : 'greeter.failed');
      await ipc({ type: 'cancel_session' }).catch(() => {});
      const again = await ipc({ type: 'create_session', username: user });
      if (again.type === 'auth_message') {
        pass.value = '';
        pass.focus(); // le message d'erreur est annoncé par sa zone (role="alert", voir core/announce.js)
      }
    };

    const choose = (name) => {
      user = name;
      const u = info.users.find((x) => x.name === name);
      $('#g-who', root).textContent = u.full_name || u.name;
      msg.textContent = '';
    };

    users.addEventListener('click', async (e) => {
      const btn = e.target.closest('[data-user]');
      if (!btn) return;
      if (ready && btn.dataset.user === user) return start();
      if (user) await ipc({ type: 'cancel_session' }).catch(() => {});
      ready = false;
      choose(btn.dataset.user);
      await handle(await ipc({ type: 'create_session', username: user }));
    });
    login.addEventListener('click', () => start());

    form.addEventListener('submit', async (e) => {
      e.preventDefault();
      msg.textContent = t('greeter.checking');
      await handle(await ipc({ type: 'post_auth_message_response', response: pass.value }));
    });
    $('#g-back', root).addEventListener('click', showUsers);

    root.querySelector('.greeter__power').addEventListener('click', (e) => {
      const btn = e.target.closest('[data-power]');
      if (!btn || !native) return;
      fetch('/greeter/power', { method: 'POST', body: JSON.stringify({ action: btn.dataset.power }) }).then((r) => {
        // Refusé : une installation est en cours (elle se poursuit après la fermeture de session).
        if (!r.ok) { msg.textContent = t('greeter.power_busy'); say(t('greeter.power_busy')); }
      }).catch(() => {});
    });

    // Un seul compte : il est sélectionné d'office. Sans mot de passe, la session n'est pas ouverte pour
    // autant (sinon « Fermer la session » reviendrait aussitôt au bureau) : « Se connecter » ou Entrée l'ouvre.
    if (info.users.length === 1) {
      choose(info.users[0].name);
      const r = await ipc({ type: 'create_session', username: user });
      if (r.type === 'success') {
        ready = true;
        login.hidden = false;
        login.focus();
      } else await handle(r);
    } else $('[data-user]', users)?.focus();
  },
};
