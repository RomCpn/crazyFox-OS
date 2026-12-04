// Page Wi-Fi du centre de contrôle : liste des réseaux, connexion (WPA, WPA3, entreprise 802.1X),
// réseaux masqués, oubli.
import { html, raw, render, icon, useStyle, $ } from '../../core/dom.js';
import { t } from '../../core/i18n.js';
import { get, post } from '../../core/api.js';
import { signalIcon } from '../shared/status.js';


const SECURITIES = ['wpa', 'wpa3', 'enterprise', ''];

// Valeurs par défaut d'un formulaire de connexion.
const blankForm = (ssid, security, hidden) => ({
  ssid, security, hidden,
  password: '', identity: '', anonymous: '', method: 'peap', phase2: 'mschapv2', ca: 'system', domain: '', show: false,
});

/** Champs du formulaire selon le type de sécurité. */
function formFields(f) {
  const field = (id, label, value, attrs = '') => html`
    <div class="form-field">
      <label for="wf-${id}">${label}</label>
      <input id="wf-${id}" data-field="${id}" value="${value}" autocomplete="off" spellcheck="false" ${raw(attrs)}>
    </div>`;
  const select = (id, label, value, options) => html`
    <div class="form-field">
      <label for="wf-${id}">${label}</label>
      <select id="wf-${id}" data-field="${id}">
        ${options.map(([v, l]) => html`<option value="${v}" ${v === value ? 'selected' : ''}>${l}</option>`)}
      </select>
    </div>`;
  // data-reveal="off" : ce formulaire a sa propre case « Afficher le mot de passe ».
  const pass = f.show ? 'type="text"' : 'type="password" data-reveal="off"';
  const psk = f.security === 'wpa' || f.security === 'wpa3';

  return html`
    ${f.hidden ? html`
      ${field('ssid', t('wifi.ssid'), f.ssid, 'type="text" required maxlength="32"')}
      ${select('security', t('wifi.security'), f.security, SECURITIES.map((s) => [s, t(`wifi.security_${s || 'open'}`)]))}` : ''}
    ${f.security === 'enterprise' ? html`
      ${select('method', t('wifi.eap_method'), f.method, [['peap', 'PEAP'], ['ttls', 'TTLS']])}
      ${field('identity', t('wifi.identity'), f.identity, 'type="text" required maxlength="128" autocomplete="username"')}` : ''}
    ${psk || f.security === 'enterprise' ? html`
      ${field('password', f.hidden || f.security === 'enterprise' ? t('wifi.password_label') : t('wifi.password', { ssid: f.ssid }), f.password,
        `${pass} required maxlength="${f.security === 'enterprise' ? 128 : 63}" ${psk ? 'minlength="8"' : ''}`)}
      <label class="wifi-check"><input type="checkbox" data-field="show" ${f.show ? 'checked' : ''}> ${t('wifi.show_password')}</label>` : ''}
    ${f.security === 'enterprise' ? html`
      <details class="wifi-advanced" ${f.ca === 'none' || f.anonymous || f.domain ? 'open' : ''}>
        <summary>${t('wifi.advanced')}</summary>
        ${select('phase2', t('wifi.phase2'), f.phase2, [['mschapv2', 'MSCHAPv2'], ['pap', 'PAP']])}
        ${field('anonymous', t('wifi.anonymous'), f.anonymous, 'type="text" maxlength="128"')}
        ${select('ca', t('wifi.ca'), f.ca, [['system', t('wifi.ca_system')], ['none', t('wifi.ca_none')]])}
        ${f.ca === 'system' ? field('domain', t('wifi.domain'), f.domain, 'type="text" maxlength="253" placeholder="exemple.fr"')
          : html`<p class="wifi-warning" role="note">${icon('info')}${t('wifi.ca_none_warning')}</p>`}
      </details>` : ''}`;
}

// Adresse de test en HTTP : le portail captif l'intercepte et renvoie vers sa page de connexion.
const PORTAL_URL = 'http://connectivity-check.debian.net/';

// titleId : identifiant du titre (Réglages : « section-title », qui nomme la zone principale).
export function mountWifi(root, scope, { onBack = null, titleId = 'wifi-title' } = {}) {
  // Utilisée aussi hors du centre de contrôle (réglages, accueil) : ses styles sont chargés ici.
  useStyle('apps/control-center/control-center.css');
  let networks = null;
  let form = null;   // formulaire ouvert : { ssid, security, hidden, … }
  let error = '';
  let busy = '';
  let focusFirst = false; // placer le focus dans le formulaire qui vient de s'ouvrir

  render(root, html`
    <div class="cc-page">
      <div class="cc-page__head">
        ${onBack ? html`<button class="btn btn--icon btn--ghost" type="button" id="wifi-back" aria-label="${t('common.back')}">${icon('chevron-left')}</button>` : ''}
        <h2 class="cc-page__title" id="${titleId}">${t('wifi.title')}</h2>
        <label class="visually-hidden" for="wifi-toggle">${t('wifi.enable')}</label>
        <input class="switch" id="wifi-toggle" type="checkbox" role="switch">
      </div>
      <p class="cc-page__error" id="wifi-error" role="alert"></p>
      <div class="wifi-portal" id="wifi-portal" hidden>
        <p>${t('wifi.portal')}</p>
        <button class="btn btn--accent" type="button" id="wifi-portal-open">${t('wifi.portal_open')}</button>
      </div>
      <div id="wifi-hidden-form"></div>
      <ul class="wifi-list" id="wifi-list" role="list" aria-labelledby="${titleId}" aria-busy="true"></ul>
      <div class="cc-page__actions">
        <button class="btn btn--ghost" type="button" id="wifi-hidden">${t('wifi.hidden')}</button>
        <button class="btn btn--ghost" type="button" id="wifi-rescan">${t('wifi.rescan')}</button>
      </div>
    </div>`);

  const list = $('#wifi-list', root), toggle = $('#wifi-toggle', root), hiddenBox = $('#wifi-hidden-form', root);

  const formHtml = () => html`
    <form class="wifi-form" id="wifi-form" novalidate>
      ${form.hidden ? html`<h3 class="wifi-form__title">${t('wifi.hidden_title')}</h3>` : ''}
      ${formFields(form)}
      <div class="wifi-form__actions">
        ${form.hidden ? html`<button class="btn" type="button" data-cancel>${t('common.cancel')}</button>` : ''}
        <button class="btn btn--accent" type="submit">${busy ? t('wifi.connecting') : t('wifi.connect')}</button>
      </div>
    </form>`;

  const draw = () => {
    // Le rendu remplace les éléments : on retient le champ qui avait le focus pour le lui rendre.
    const focused = document.activeElement?.dataset?.field;
    $('#wifi-error', root).textContent = error;
    list.setAttribute('aria-busy', String(networks === null));
    render(hiddenBox, form?.hidden ? formHtml() : '');
    $('#wifi-hidden', root).hidden = Boolean(form?.hidden) || !toggle.checked;

    if (!toggle.checked) render(list, html`<li class="wifi-empty">${t('wifi.disabled')}</li>`);
    else if (networks === null) render(list, html`<li class="wifi-empty">${t('wifi.searching')}</li>`);
    else if (!networks.length) render(list, html`<li class="wifi-empty">${t('wifi.none')}</li>`);
    else {
      render(list, html`${networks.map((n) => html`
        <li class="wifi-net${n.active ? ' is-active' : ''}">
          <button class="wifi-net__main" type="button" data-ssid="${n.ssid}" aria-current="${n.active ? 'true' : 'false'}"
            aria-expanded="${String(form?.ssid === n.ssid && !form.hidden)}"
            aria-label="${[n.ssid, n.active ? t('wifi.connected') : '', t(`wifi.security_${n.security || 'open'}`), t('wifi.signal', { value: n.signal })].filter(Boolean).join(', ')}">
            ${signalIcon(n.signal)}
            <span class="wifi-net__name">${n.ssid}</span>
            ${busy === n.ssid ? html`<span class="wifi-net__state">${t('wifi.connecting')}</span>`
              : n.active ? html`<span class="wifi-net__state">${t('wifi.connected')}</span>` : ''}
            ${n.security === 'enterprise' ? html`<span class="wifi-net__badge">802.1X</span>` : ''}
            ${n.security ? icon('lock-small', 'wifi-net__lock') : ''}
            <span class="wifi-net__signal" aria-hidden="true">${t('audio.percent', { value: n.signal })}</span>
          </button>
          ${n.active || n.known ? html`
            <div class="wifi-net__extra">
              ${n.active ? html`<button class="btn btn--ghost" type="button" data-disconnect>${t('wifi.disconnect')}</button>` : ''}
              ${n.known ? html`<button class="btn btn--ghost" type="button" data-forget="${n.ssid}">${t('wifi.forget')}</button>` : ''}
            </div>` : ''}
          ${form && !form.hidden && form.ssid === n.ssid ? formHtml() : ''}
        </li>`)}`);
    }

    if (focused && $(`[data-field="${focused}"]`, root)) $(`[data-field="${focused}"]`, root).focus();
    else if (focusFirst) $('#wifi-form input:not([type="checkbox"]), #wifi-form select', root)?.focus();
    focusFirst = false;
  };

  // Les saisies sont conservées dans « form » : un rafraîchissement de la liste ne les efface pas.
  root.addEventListener('input', (e) => {
    const key = e.target.dataset?.field;
    if (!key || !form) return;
    form[key] = e.target.type === 'checkbox' ? e.target.checked : e.target.value;
    // Méthode interne la plus courante : MSCHAPv2 avec PEAP, PAP avec TTLS.
    if (key === 'method') form.phase2 = form.method === 'ttls' ? 'pap' : 'mschapv2';
    // Changer la sécurité, le certificat ou l'affichage du mot de passe modifie les champs proposés.
    if (['security', 'ca', 'show', 'method'].includes(key)) draw();
  });

  const load = async (rescan = false) => {
    try {
      networks = await get(`/net/wifi${rescan ? '?rescan=1' : ''}`);
    } catch (e) {
      networks = [];
      error = t(e.key);
    }
    draw();
  };

  const connect = async (req) => {
    busy = req.ssid;
    error = '';
    draw();
    try {
      await post('/net/wifi/connect', req);
      form = null;
    } catch (e) {
      error = t(e.key === 'errors.bad_request' ? 'wifi.invalid' : 'errors.wifi_failed');
    }
    busy = '';
    await load();
    if (error) $('[data-field="password"]', root)?.select();
  };

  const submit = () => {
    const f = form;
    const formEl = $('#wifi-form', root);
    if (!formEl.checkValidity()) {
      formEl.reportValidity();
      return;
    }
    const req = { ssid: f.ssid.trim(), password: f.password, security: f.security, hidden: f.hidden };
    if (f.security === 'enterprise') {
      req.eap = { method: f.method, identity: f.identity.trim(), anonymous_identity: f.anonymous.trim(),
        phase2: f.phase2, ca: f.ca, domain: f.ca === 'system' ? f.domain.trim() : '' };
    }
    connect(req);
  };

  root.addEventListener('submit', (e) => {
    e.preventDefault();
    if (!busy) submit();
  });

  list.addEventListener('click', (e) => {
    if (e.target.closest('[data-disconnect]')) return void post('/net/wifi/disconnect').then(() => load()).catch(() => {});
    const forget = e.target.closest('[data-forget]');
    if (forget) return void post('/net/wifi/forget', { ssid: forget.dataset.forget }).then(() => load()).catch(() => {});
    const net = e.target.closest('[data-ssid]');
    if (!net) return;
    const n = networks.find((x) => x.ssid === net.dataset.ssid);
    if (!n || n.active) return;
    if (n.security && !n.known) {
      form = form?.ssid === n.ssid && !form.hidden ? null : blankForm(n.ssid, n.security, false);
      focusFirst = Boolean(form);
      error = '';
      draw();
    } else {
      connect({ ssid: n.ssid, password: '', security: n.security, hidden: false });
    }
  });

  root.addEventListener('click', (e) => {
    if (e.target.closest('[data-cancel]')) {
      form = null;
      error = '';
      draw();
      $('#wifi-hidden', root).focus();
    }
  });

  $('#wifi-hidden', root).addEventListener('click', () => {
    form = blankForm('', 'wpa', true);
    focusFirst = true;
    error = '';
    draw();
  });

  toggle.addEventListener('change', () => {
    post('/net/wifi/enabled', { enabled: toggle.checked }).catch(() => {});
    networks = null;
    draw();
    if (toggle.checked) setTimeout(() => load(true), 1500);
  });
  $('#wifi-rescan', root).addEventListener('click', () => { networks = null; error = ''; draw(); load(true); });
  $('#wifi-back', root)?.addEventListener('click', onBack);

  $('#wifi-portal-open', root).addEventListener('click', () => post('/apps/open-url', { url: PORTAL_URL }).catch(() => {}));
  scope.watch('net', (n) => {
    $('#wifi-portal', root).hidden = !n?.portal;
    const was = toggle.checked;
    toggle.checked = Boolean(n?.wifi_enabled);
    if (was !== toggle.checked) draw();
  });
  draw();
  // Liste connue tout de suite, puis nouveau scan (quelques secondes) en arrière-plan.
  load().then(() => load(true));
  $('#wifi-back', root)?.focus();
}
