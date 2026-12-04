// Accueil du premier démarrage : langue, clavier, compte (après l'installation), Wi-Fi, apparence,
// applications, puis « tout est prêt ».
import { html, render, icon, $, useStyle, markInvalid } from '../../core/dom.js';
import { t, formatSize } from '../../core/i18n.js';
import { statusOf, statusBox } from '../../core/status.js';
import { get, post } from '../../core/api.js';
import * as store from '../../core/store.js';
import * as shell from '../../core/shell.js';
import { createScope } from '../../core/apps.js';
import { saveSettings } from '../../core/settings.js';
import { themePicker, bindThemePicker } from '../shared/theme-picker.js';
import { mountWifi } from '../control-center/wifi.js';
import { LAYOUTS } from '../settings/sections/keyboard.js';
import { keyboardPreview } from '../shared/keymaps.js';

const STEPS = ['language', 'keyboard', 'account', 'wifi', 'appearance', 'apps', 'done'];

export default {
  async mount(root, scope) {
    useStyle('apps/settings/settings.css'); // listes de choix, champs, messages
    let step = 0;
    let stepScope = null;
    const [net, first] = await Promise.all([get('/net/state').catch(() => null), get('/users/first-account').catch(() => null)]);
    // Compte : seulement juste après l'installation (compte provisoire, sans mot de passe).
    let accountPending = Boolean(first?.pending);
    const steps = STEPS.filter((s) => (s !== 'wifi' || net?.wifi_available) && (s !== 'account' || accountPending));

    render(root, html`
      <main class="welcome">
        <aside class="welcome__fox"><img class="fox" src="assets/fox/fox.webp" alt="" width="521" height="512" decoding="async"></aside>
        <section class="welcome__card" aria-labelledby="w-title">
          <ol class="welcome__steps" id="w-steps" aria-label="${t('welcome.steps')}"></ol>
          <div class="welcome__body" id="w-body"></div>
          ${statusBox('w-status')}
          <div class="welcome__nav">
            <button class="btn btn--ghost" type="button" id="w-skip">${t('welcome.skip')}</button>
            <span class="welcome__spacer"></span>
            <button class="btn" type="button" id="w-prev">${icon('chevron-left')}<span>${t('welcome.prev')}</span></button>
            <button class="btn btn--accent" type="button" id="w-next"></button>
          </div>
        </section>
      </main>`);

    const body = $('#w-body', root), status = $('#w-status', root);
    const msg = statusOf(status), say = msg.ok, sayError = msg.error;

    const finish = async () => {
      await saveSettings({ welcome_done: true }).catch(() => {});
      shell.close('welcome');
    };

    let showing = 0;
    const show = async () => {
      // Une étape lente (réseau, clé USB) ne doit jamais s'afficher par-dessus une étape plus récente.
      const mine = ++showing;
      const current = () => mine === showing;
      stepScope?.dispose();
      stepScope = createScope();
      msg.clear();
      const id = steps[step];
      render($('#w-steps', root), html`${steps.map((s, i) => html`
        <li aria-current="${i === step ? 'step' : 'false'}" class="${i < step ? 'is-done' : ''}">${t(`welcome.step_${s}`)}</li>`)}`);
      $('#w-prev', root).hidden = step === 0;
      $('#w-skip', root).hidden = id === 'done';
      $('#w-next', root).innerHTML = '';
      render($('#w-next', root), html`<span>${t(id === 'done' ? 'welcome.start' : 'welcome.next')}</span>${icon('chevron-right')}`);

      if (id === 'language') {
        const langs = await get('/i18n/languages').catch(() => []);
        if (!current()) return;
        const cur = store.get('settings').lang;
        render(body, html`
          <h1 id="w-title">${t('welcome.hello')}</h1>
          <p class="welcome__lead">${t('welcome.hello_text')}</p>
          <fieldset class="choice-list" id="w-lang" role="radiogroup" aria-labelledby="w-lang-legend">
            <legend class="settings__label" id="w-lang-legend">${t('welcome.language')}</legend>
            ${langs.map((l) => html`
              <label class="choice" lang="${l.code}"><input type="radio" name="lang" value="${l.code}" ${l.code === cur ? 'checked' : ''}><span>${l.name}</span></label>`)}
          </fieldset>`);
        $('#w-lang', body).addEventListener('change', async (e) => {
          const l = langs.find((x) => x.code === e.target.value);
          await saveSettings({ lang: l.code }).catch(() => {});
          // Administrateur : la langue du système suit (applications, dates).
          post('/sysconf/locale', { locale: l.system_locale ?? 'en_US.UTF-8' }).catch(() => {});
          // Toutes les langues sont proposées ici (l'interface est déjà traduite) ; une langue à ajouter fait
          // installer son pack (traductions des applications) par la logithèque, dès qu'Internet est là.
          if (l.pack) {
            get('/store').then((st) => st.apps.some((a) => a.id === l.pack && !a.state) && post('/store/install', { ids: [l.pack] }))
              .catch(() => {});
          }
        });
      } else if (id === 'keyboard') {
        const sys = await get('/sysconf').catch(() => ({ layout: 'fr', variant: '' }));
        if (!current()) return;
        const cur = `${sys.layout}:${sys.variant || ''}`;
        render(body, html`
          <h1 id="w-title">${t('welcome.keyboard_title')}</h1>
          <p class="welcome__lead">${t('welcome.keyboard_text')}</p>
          <div class="form-field">
            <label for="w-layout">${t('keyboard.layout')}</label>
            <select class="field" id="w-layout">${LAYOUTS.map(([l, v, key]) => html`
              <option value="${l}:${v}" ${`${l}:${v}` === cur ? 'selected' : ''}>${t(`keyboard.l_${key}`)}</option>`)}</select>
          </div>
          <div id="w-kbd">${keyboardPreview(cur)}</div>
          <div class="form-field">
            <label for="w-try">${t('keyboard.try')}</label>
            <input class="field" id="w-try" type="text" autocomplete="off" spellcheck="false" placeholder="azerty / qwerty">
          </div>`);
        $('#w-layout', body).addEventListener('change', (e) => {
          const [layout, variant] = e.target.value.split(':');
          render($('#w-kbd', body), keyboardPreview(e.target.value));
          post('/sysconf/keyboard', { layout, variant }).then(() => say('keyboard.applied')).catch(() => say('welcome.keyboard_later'));
          $('#w-try', body).focus();
        });
      } else if (id === 'account') {
        render(body, html`
          <h1 id="w-title">${t('welcome.account_title')}</h1>
          <p class="welcome__lead">${t('welcome.account_text')}</p>
          <div class="form-field">
            <label for="w-name">${t('welcome.account_name')}</label>
            <input class="field" id="w-name" type="text" autocomplete="name" maxlength="100" required>
          </div>
          <div class="form-field">
            <label for="w-pass">${t('welcome.account_password')}</label>
            <input class="field" id="w-pass" type="password" autocomplete="new-password" maxlength="128" required aria-describedby="w-pass-hint">
            <p class="row__hint" id="w-pass-hint">${t('welcome.account_password_hint')}</p>
          </div>
          <div class="form-field">
            <label for="w-pass2">${t('welcome.account_password2')}</label>
            <input class="field" id="w-pass2" type="password" autocomplete="new-password" maxlength="128" required>
          </div>
          <label class="choice"><input type="checkbox" id="w-show"><span>${t('welcome.account_show')}</span></label>`);
        $('#w-show', body).addEventListener('change', (e) => {
          for (const f of ['#w-pass', '#w-pass2']) $(f, body).type = e.target.checked ? 'text' : 'password';
        });
        $('#w-name', body).focus();
      } else if (id === 'wifi') {
        render(body, html`<h1 id="w-title">${t('welcome.wifi_title')}</h1><p class="welcome__lead">${t('welcome.wifi_text')}</p><div id="w-wifi"></div>`);
        mountWifi($('#w-wifi', body), stepScope);
      } else if (id === 'appearance') {
        const s = store.get('settings');
        render(body, html`
          <h1 id="w-title">${t('welcome.appearance_title')}</h1>
          <p class="welcome__lead">${t('welcome.appearance_text')}</p>
          ${themePicker('w-theme', s.theme)}
          <div class="row">
            <label class="row__label" for="w-text">${t('appearance.text_size')}</label>
            <input class="range settings__text-range" id="w-text" type="range" min="100" max="200" step="25" value="${Math.round(s.text_scale * 100)}">
          </div>`);
        bindThemePicker($('#w-theme', body), stepScope);
        const text = $('#w-text', body);
        const fill = () => text.style.setProperty('--fill', `${text.value - 100}%`);
        fill();
        text.addEventListener('input', fill);
        text.addEventListener('change', () => saveSettings({ text_scale: text.value / 100 }).catch(() => {}));
      } else if (id === 'apps') {
        // Logithèque d'abord (locale, immédiate) ; la sélection de contenus hors ligne arrive ensuite :
        // son catalogue est en ligne et peut être lent (clé USB, petite connexion).
        render(body, html`<h1 id="w-title">${t('welcome.apps_title')}</h1><p class="settings__loading">${t('common.loading')}</p>`);
        const [net2, st] = await Promise.all([get('/net/state').catch(() => null), get('/store').catch(() => null)]);
        if (!current()) return;
        const online = net2 && net2.kind !== 'none';
        const packs = (st?.packs ?? []).filter((p) => p.size_mb > 0);
        render(body, html`
          <h1 id="w-title">${t('welcome.apps_title')}</h1>
          <p class="welcome__lead">${t(online ? 'welcome.apps_text' : 'welcome.apps_offline')}</p>
          ${online ? html`
            <fieldset class="choice-list welcome__apps" id="w-apps">
              <legend class="visually-hidden">${t('welcome.apps_title')}</legend>
              ${packs.map((p) => html`
                <label class="choice"><input type="checkbox" name="pack" value="${p.id}" ${p.id === 'essential' ? 'checked' : ''}>
                  <span><strong>${p.name}</strong> - ${p.summary} <span class="row__hint">(${formatSize(p.size_mb * 1e6)})</span></span></label>`)}
              <span id="w-sel"></span>
            </fieldset>
            <p class="row__hint">${t('welcome.apps_hint')}</p>` : ''}`);
        if (online) {
          const timeout = new Promise((resolve) => setTimeout(() => resolve(null), 8000));
          Promise.race([get('/library/catalog').catch(() => null), timeout]).then((cat) => {
            const sel = (cat?.selections ?? []).find((x) => x.missing > 0);
            const slot = $('#w-sel', body);
            if (!sel || !slot || !current()) return;
            slot.outerHTML = String(html`
              <label class="choice"><input type="checkbox" name="selection" value="${sel.id}">
                <span><strong>${t('library.title')} : ${sel.name}</strong> - ${sel.summary} <span class="row__hint">(${formatSize(sel.size)})</span></span></label>`);
          });
        }
      } else {
        render(body, html`
          <h1 id="w-title">${t('welcome.done_title')}</h1>
          <p class="welcome__lead">${t('welcome.done_text')}</p>
          <ul class="welcome__tips" role="list">
            <li><kbd>Super</kbd> ${t('welcome.tip_launcher')}</li>
            <li><kbd>Super</kbd> + <kbd>A</kbd> ${t('welcome.tip_cc')}</li>
            <li><kbd>Super</kbd> + <kbd>Alt</kbd> + <kbd>S</kbd> ${t('welcome.tip_reader')}</li>
          </ul>`);
      }
      $('#w-title', body)?.setAttribute('tabindex', '-1');
      $('#w-title', body)?.focus();
    };

    // Étape « applications » : les installations partent en arrière-plan (mot de passe admin si besoin).
    const startSuggested = async () => {
      const box = $('#w-apps', root);
      if (!box) return;
      const packs = [...box.querySelectorAll('input[name="pack"]:checked')].map((i) => i.value);
      const sel = box.querySelector('input[name="selection"]:checked')?.value;
      if (packs.length) {
        const st = await get('/store').catch(() => null);
        const ids = [...new Set(packs.flatMap((p) => st?.packs.find((x) => x.id === p)?.apps ?? []))]
          .filter((id) => !st.apps.find((a) => a.id === id)?.state);
        if (ids.length) await post('/store/install', { ids }).catch(() => {});
      }
      if (sel) await post('/library/download', { selection: sel }).catch(() => {});
    };
    // Compte : vérifié puis enregistré avant de passer à la suite (rien n'avance en cas d'erreur).
    const saveAccount = async () => {
      const name = $('#w-name', body).value.trim(), pass = $('#w-pass', body).value, pass2 = $('#w-pass2', body).value;
      const wrong = (field, key) => { sayError(key); markInvalid($(field, body), status); return false; };
      if (!name) return wrong('#w-name', 'welcome.account_need_name');
      if (/[:,]/.test(name)) return wrong('#w-name', 'welcome.account_bad_name');
      if (pass.length < 4) return wrong('#w-pass', 'welcome.account_short');
      if (pass !== pass2) return wrong('#w-pass2', 'welcome.account_mismatch');
      try {
        await post('/users/first-account', { full_name: name, password: pass });
      } catch {
        return wrong('#w-pass', 'welcome.account_failed');
      }
      accountPending = false;
      return true;
    };
    $('#w-next', root).addEventListener('click', async () => {
      if (steps[step] === 'account' && accountPending && !(await saveAccount())) return;
      if (steps[step] === 'apps') startSuggested(); // en arrière-plan : l'accueil avance tout de suite
      if (step === steps.length - 1) finish();
      else { step++; show(); }
    });
    $('#w-prev', root).addEventListener('click', () => { if (step > 0) { step--; show(); } });
    // Passer l'accueil : jamais sans avoir choisi le mot de passe du compte.
    $('#w-skip', root).addEventListener('click', () => {
      if (!accountPending) return void finish();
      step = steps.indexOf('account');
      show().then(() => sayError('welcome.account_required'));
    });
    scope.cleanup(() => stepScope?.dispose());
    // La langue change : l'app est remontée par boot.js et repart de l'étape « langue ».
    await show();
  },
};
