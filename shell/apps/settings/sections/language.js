// Réglages > Langue et région : langue de l'interface, langues à ajouter (logithèque), langue du système,
// fuseau horaire.
import { html, render, $ } from '../../../core/dom.js';
import { t, formatSize } from '../../../core/i18n.js';
import { get, post } from '../../../core/api.js';
import * as store from '../../../core/store.js';
import { saveSettings } from '../../../core/settings.js';
import { statusBox, status, row, selectCtl } from '../ui.js';

// Langues du système proposées (applications, formats de date et de nombre).
const LOCALES = [
  ['fr_FR.UTF-8', 'Français (France)'], ['fr_BE.UTF-8', 'Français (Belgique)'], ['fr_CA.UTF-8', 'Français (Canada)'],
  ['fr_CH.UTF-8', 'Français (Suisse)'], ['en_US.UTF-8', 'English (United States)'], ['en_GB.UTF-8', 'English (United Kingdom)'],
  ['de_DE.UTF-8', 'Deutsch'], ['es_ES.UTF-8', 'Español'], ['it_IT.UTF-8', 'Italiano'], ['pt_PT.UTF-8', 'Português'],
  ['nl_NL.UTF-8', 'Nederlands'], ['ar_MA.UTF-8', 'العربية (المغرب)'],
];

export default {
  async mount(main, scope) {
    const current = store.get('settings').lang;
    const [langs, sys, zones, shop0] = await Promise.all([
      get('/i18n/languages').catch(() => []), get('/sysconf').catch(() => null), get('/sysconf/timezones').catch(() => []),
      get('/store').catch(() => null),
    ]);
    // Langues à ajouter : un pack de la logithèque (locale du système, traductions des applications) et sa voix.
    let shop = shop0;
    const app = (id) => shop?.apps?.find((a) => a.id === id);
    const pending = (id) => [shop?.job, ...(shop?.queue ?? [])].some((j) => j?.action === 'install' && j.ids.includes(id));
    const added = (l) => l.installed || app(l.pack)?.state || l.code === current;
    render(main, html`
      <h2 id="section-title">${t('settings.language')}</h2>${statusBox()}
      <div class="card">
        <fieldset class="settings__langs" id="st-lang">
          <legend class="settings__label">${t('language.interface')}</legend>
        </fieldset>
      </div>
      <div class="card" id="st-add" aria-labelledby="st-add-title">
        <h3 class="settings__label" id="st-add-title">${t('language.add_title')}</h3>
        <p class="row__hint">${t('language.add_hint')}</p>
        <div id="st-add-list"></div>
      </div>
      ${sys ? html`
        <div class="card">
          ${row('st-locale', t('language.system'), t('language.system_hint'),
            selectCtl('st-locale', sys.locale, [...(LOCALES.some(([v]) => v === sys.locale) ? [] : [[sys.locale, sys.locale]]), ...LOCALES]))}
          <div class="row">
            <label class="row__label" for="st-tz">
              <span>${t('language.timezone')}</span><span class="row__hint">${t('language.timezone_hint')}</span>
            </label>
            <input class="field" id="st-tz" list="st-tz-list" value="${sys.timezone}" autocomplete="off" spellcheck="false">
            <datalist id="st-tz-list">${zones.map((z) => html`<option value="${z}"></option>`)}</datalist>
          </div>
          <div class="row">
            <span class="row__label"><span class="row__hint">${t('language.timezone_detect_hint')}</span></span>
            <button class="btn" type="button" id="st-tz-detect">${t('language.timezone_detect')}</button>
          </div>
          <p class="row__hint">${t('settings.admin_hint')}</p>
        </div>` : ''}`);
    const draw = () => {
      const cur = store.get('settings').lang;
      render($('#st-lang', main), html`
        <legend class="settings__label">${t('language.interface')}</legend>
        ${langs.filter(added).map((l) => html`
          <label class="settings__lang" lang="${l.code}">
            <input type="radio" name="lang" value="${l.code}" ${l.code === cur ? 'checked' : ''}>
            <span class="row__label"><span>${l.name}</span>
            ${l.english_name && l.english_name !== l.name ? html`<span class="row__hint" lang="en">${l.english_name}</span>` : ''}</span>
          </label>`)}`);
      const todo = langs.filter((l) => !added(l) && app(l.pack));
      render($('#st-add-list', main), todo.length ? html`${todo.map((l) => {
        const voice = app(l.voice);
        const busy = pending(l.pack);
        return html`
          <div class="row lang-add" data-code="${l.code}">
            <span class="row__label"><span lang="${l.code}">${l.name}</span>
              <span class="row__hint">${l.english_name} · ${formatSize(app(l.pack).size_mb * 1e6)}</span></span>
            ${voice && !voice.state ? html`
              <label class="lang-add__voice"><input type="checkbox" data-voice="${l.code}" ${busy ? 'disabled' : ''}>
                <span>${t('language.with_voice', { size: formatSize(voice.size_mb * 1e6) })}</span></label>` : ''}
            <button class="btn" type="button" data-add="${l.code}" ${busy ? 'disabled' : ''}>
              ${t(busy ? 'language.adding' : 'language.add', { name: l.name })}</button>
          </div>`;
      })}` : html`<p class="row__hint">${t(shop ? 'language.add_none' : 'language.add_offline')}</p>`);
    };
    draw();
    scope.on('store.changed', (s) => { shop = s; draw(); });
    const m = status(main);
    $('#st-lang', main).addEventListener('change', (e) => saveSettings({ lang: e.target.value }).catch((err) => m.error(err)));
    $('#st-add', main).addEventListener('click', async (e) => {
      const l = langs.find((x) => x.code === e.target.closest('[data-add]')?.dataset.add);
      if (!l) return;
      const ids = [l.pack, ...($(`[data-voice="${l.code}"]`, main)?.checked ? [l.voice] : [])];
      try {
        shop = await post('/store/install', { ids });
        draw();
        m.ok('language.add_started', { name: l.name });
      } catch (err) { m.error(err); }
    });
    $('#st-locale', main)?.addEventListener('change', (e) => {
      m.ok('language.generating');
      post('/sysconf/locale', { locale: e.target.value }).then(() => m.ok('language.system_applied')).catch((err) => m.error(err));
    });
    const tz = $('#st-tz', main);
    tz?.addEventListener('change', () => {
      if (!zones.includes(tz.value)) return m.error({ key: 'language.timezone_invalid' });
      post('/sysconf/timezone', { timezone: tz.value }).then(() => m.ok('settings.saved')).catch((err) => m.error(err));
    });
    $('#st-tz-detect', main)?.addEventListener('click', async (e) => {
      e.target.disabled = true;
      m.ok('language.timezone_detecting');
      try {
        const st = await post('/sysconf/timezone/detect');
        tz.value = st.timezone;
        m.ok('language.timezone_detected');
      } catch (err) { m.error(err); }
      e.target.disabled = false;
    });
  },
};
