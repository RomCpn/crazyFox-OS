// Bibliothèque : contenus hors ligne (ZIM de Kiwix) — sélections, catalogue, téléchargements, clé USB.
// Les contenus s'ouvrent dans le navigateur (kiwix-serve local) : jamais chargés dans le shell.
import { html, render, icon, $, useStyle, navStrip } from '../../core/dom.js';
import { t, formatSize, formatMiB, formatProgress } from '../../core/i18n.js';
import { statusOf, statusBox } from '../../core/status.js';
import { say } from '../../core/announce.js';
import { get, post } from '../../core/api.js';
import * as store from '../../core/store.js';
import * as shell from '../../core/shell.js';
import { askConfirm } from '../shared/confirm.js';
import { letterIcon, hueOf } from '../shared/applications.js';
import { fold, haystack, debounce } from '../../core/search.js';

const VIEWS = [['books', 'book'], ['selections', 'sparkle'], ['catalog', 'search'], ['courses', 'school'], ['downloads', 'download'], ['usb', 'usb']];
const PAGE = 40;

export default {
  async mount(root, scope) {
    useStyle('apps/settings/settings.css');
    useStyle('apps/store/store.css');
    // « library#courses » (menu : entrée Kolibri) : la Bibliothèque s'ouvre sur cet onglet.
    const viewOfHash = () => {
      const v = VIEWS.find(([id]) => `#${id}` === location.hash)?.[0];
      if (v) history.replaceState(null, '', location.pathname + location.search);
      return v;
    };
    let view = viewOfHash() ?? store.get('ui.library.view') ?? 'books';
    let st = null; // état local : livres, téléchargements
    let cat = null; // catalogue OPDS
    let usb = [];
    let results = null;
    let filter = { q: '', category: '', flavour: '', shown: PAGE };

    render(root, html`
      <div class="store library">
        <a class="skip-link" href="#lib-main">${t('common.skip_to_content')}</a>
        <nav class="settings__nav store__nav" aria-label="${t('library.sections')}">
          <h1 class="settings__title">${t('library.title')}</h1>
          <ul role="list" id="lib-nav"></ul>
        </nav>
        <main class="store__main" id="lib-main" tabindex="-1">
          ${statusBox('lib-status')}
          <div id="lib-body"><p class="settings__loading">${t('common.loading')}</p></div>
        </main>
      </div>`);
    const body = $('#lib-body', root), statusEl = $('#lib-status', root);
    const setStatus = statusOf(statusEl).set;
    const fail = (e) => setStatus('error', e?.key ?? 'errors.internal');

    const flavourLabel = (f) => (f ? t(`library.flavour.${f}`) : '');
    const readURL = (b) => `${st.server}/content/${encodeURIComponent(b.content)}/`;

    const showTab = navStrip($('#lib-nav', root));
    const drawNav = () => {
      const active = st?.downloads.filter((d) => d.state !== 'error' && d.state !== 'paused').length ?? 0;
      render($('#lib-nav', root), html`${VIEWS.map(([id, ic]) => html`
        <li><button class="settings__tab" type="button" data-view="${id}" aria-current="${view === id ? 'page' : 'false'}">
          ${icon(ic)}<span>${t(`library.view.${id}`)}</span>
          ${id === 'downloads' && active ? html`<span class="badge lib-count">${active}</span>` : ''}
        </button></li>`)}`);
      showTab();
    };

    const bookRow = (b) => html`
      <li class="store-app lib-book">
        ${letterIcon(b.title, b.name, 'lib-icon')}
        <div class="store-app__text">
          <h3 class="store-app__name">${b.title}</h3>
          <p class="store-app__summary">${b.summary}</p>
          <p class="store-app__meta">
            <span>${formatSize(b.size)}</span>
            ${b.flavour ? html`<span>${flavourLabel(b.flavour)}</span>` : ''}
            <span>${t('library.articles', { count: b.articles })}</span>
            <span>${b.date}</span>
            ${b.update ? html`<span class="badge">${t('library.update_available')}</span>` : ''}
          </p>
        </div>
        <div class="store-app__actions">
          ${st.server ? html`<a class="btn btn--accent" href="${readURL(b)}" target="_blank" rel="noopener"
            aria-label="${t('library.read_title', { title: b.title })}">${icon('external')}${t('library.read')}</a>` : ''}
          ${b.update && st.downloads.some((d) => d.id === b.update) ? html`<span class="badge">${t('library.queued')}</span>`
            : b.update ? html`<button class="btn" type="button" data-download="${b.update}"
            aria-label="${t('library.update_title', { title: b.title })}">${t('library.update', { size: formatSize(b.update_size) })}</button>` : ''}
          <button class="btn btn--ghost btn--danger" type="button" data-delete="${b.id}"
            aria-label="${t('library.delete_title', { title: b.title })}">${icon('trash')}${t('library.delete')}</button>
        </div>
      </li>`;

    const entryAction = (e) => {
      if (e.state === 'installed') return html`<span class="badge badge--ok">${icon('check')}${t('library.installed')}</span>`;
      if (e.state === 'queued') return html`<span class="badge">${t('library.queued')}</span>`;
      return html`<button class="btn ${e.state === 'update' ? '' : 'btn--accent'}" type="button" data-download="${e.id}"
        aria-label="${t('library.download_title', { title: e.title, size: formatSize(e.size) })}">
        ${icon('download')}${e.state === 'update' ? t('library.update', { size: formatSize(e.size) }) : formatSize(e.size)}</button>`;
    };

    const entryRow = (e) => html`
      <li class="store-app">
        <img class="app-icon lib-icon" src="/api/library/icon/${e.id}" alt="" loading="lazy" decoding="async" data-letter="${(e.title || '?')[0]}" data-hue="${hueOf(e.name)}">
        <div class="store-app__text">
          <h3 class="store-app__name">${e.title}</h3>
          <p class="store-app__summary">${e.summary}</p>
          <p class="store-app__meta">
            ${e.flavour ? html`<span>${flavourLabel(e.flavour)}</span>` : ''}
            <span>${t('library.articles', { count: e.articles })}</span><span>${e.date}</span>
          </p>
        </div>
        <div class="store-app__actions">${entryAction(e)}</div>
      </li>`;

    const drawBooks = () => html`
      <h2 class="store__h">${t('library.view.books')}</h2>
      ${!st.writable ? html`<p class="section-status section-status--error">${t('library.not_writable')}</p>` : ''}
      ${st.books.length ? html`
        <form class="store__top" id="lib-search" role="search">
          <label class="store__search">
            ${icon('search')}<span class="visually-hidden">${t('library.search')}</span>
            <input class="field" id="lib-q" type="search" placeholder="${t('library.search')}" autocomplete="off">
          </label>
          <button class="btn" type="submit">${t('library.search_button')}</button>
        </form>
        <div id="lib-results">${results ? drawResults() : ''}</div>
        <ul class="store-grid lib-list" role="list">${st.books.map(bookRow)}</ul>` : html`
        <div class="card lib-empty">
          <p>${t('library.empty')}</p>
          <button class="btn btn--accent" type="button" data-view="selections">${t('library.see_selections')}</button>
        </div>`}
      <p class="row__hint store__foot">${t('library.free_space', { size: formatMiB(st.free_mb) })}</p>`;

    const drawResults = () => (results.length ? html`
      <h3 class="store__h">${t('library.results', { count: results.length })}</h3>
      <ul class="lib-results" role="list">${results.map((r) => html`
        <li><a href="${r.url}" target="_blank" rel="noopener" class="lib-result">
          <span class="lib-result__title">${r.title}</span>
          <span class="row__hint">${r.book}</span>
          ${r.snippet ? html`<span class="lib-result__snippet">${r.snippet}</span>` : ''}
        </a></li>`)}</ul>` : html`<p class="store__empty">${t('library.no_result')}</p>`);

    const drawSelections = () => {
      if (!cat) return html`<p class="settings__loading">${t('common.loading')}</p>`;
      return html`
        <h2 class="store__h">${t('library.view.selections')}</h2>
        <p class="row__hint lib-intro">${t('library.selections_intro')}</p>
        ${cat.offline ? html`<p class="row__hint">${t('library.offline')}</p>` : ''}
        <ul class="store-packs lib-selections" role="list">${(cat.selections ?? []).map((s) => html`
          <li class="card store-pack">
            <h3 class="store-pack__name">${s.name}</h3>
            <p class="row__hint">${s.summary}</p>
            <ul class="lib-sel-books" role="list">${s.books.map((b) => html`<li>${b.title}${b.flavour ? html` <span class="row__hint">(${flavourLabel(b.flavour)})</span>` : ''}</li>`)}</ul>
            ${s.missing ? html`<button class="btn btn--accent" type="button" data-selection="${s.id}"
              aria-label="${t('library.download_title', { title: s.name, size: formatSize(s.size) })}">${icon('download')}${t('library.download_size', { size: formatSize(s.size) })}</button>`
              : s.queued ? html`<p class="badge">${t('library.queued')}</p>`
              : html`<p class="badge badge--ok">${icon('check')}${t('library.installed')}</p>`}
          </li>`)}</ul>`;
    };

    const drawCatalog = () => {
      if (!cat) return html`<p class="settings__loading">${t('common.loading')}</p>`;
      const cats = [...new Set(cat.entries.map((e) => e.category))].sort();
      const q = fold(filter.q);
      const list = cat.entries.filter((e) => (!q || haystack(e, ['title', 'summary', 'name']).includes(q))
        && (!filter.category || e.category === filter.category) && (!filter.flavour || e.flavour === filter.flavour));
      return html`
        <h2 class="store__h">${t('library.view.catalog')}</h2>
        ${cat.offline ? html`<p class="row__hint">${t('library.offline')}</p>` : ''}
        <div class="lib-filters">
          <label class="store__search">${icon('search')}<span class="visually-hidden">${t('library.filter')}</span>
            <input class="field" id="lib-filter-q" type="search" placeholder="${t('library.filter')}" value="${filter.q}" autocomplete="off"></label>
          <label class="lib-filter"><span>${t('library.category')}</span>
            <select class="field" id="lib-filter-cat"><option value="">${t('library.all')}</option>
              ${cats.map((c) => html`<option value="${c}" ${filter.category === c ? 'selected' : ''}>${t(`library.cat.${c}`) === `library.cat.${c}` ? c : t(`library.cat.${c}`)}</option>`)}
            </select></label>
          <label class="lib-filter"><span>${t('library.variant')}</span>
            <select class="field" id="lib-filter-fl"><option value="">${t('library.all')}</option>
              ${['mini', 'nopic', 'maxi'].map((f) => html`<option value="${f}" ${filter.flavour === f ? 'selected' : ''}>${flavourLabel(f)}</option>`)}
            </select></label>
        </div>
        <p class="row__hint" role="status">${t('library.count', { count: list.length })}</p>
        <ul class="store-grid" role="list">${list.slice(0, filter.shown).map(entryRow)}</ul>
        ${list.length > filter.shown ? html`<button class="btn lib-more" type="button" id="lib-more">${t('library.more')}</button>` : ''}`;
    };

    const eta = (d) => (d.speed > 0 ? Math.ceil((d.size - d.got) / d.speed / 60) : 0);
    const drawDownloads = () => html`
      <h2 class="store__h">${t('library.view.downloads')}</h2>
      ${st.downloads.length ? html`<ul class="lib-downloads" role="list">${st.downloads.map((d) => html`
        <li class="card lib-dl" data-dl="${d.id}">
          <div class="lib-dl__head">
            <p class="store-job__title">${d.title} ${d.flavour ? html`<span class="row__hint">(${flavourLabel(d.flavour)})</span>` : ''}</p>
            <div class="lib-dl__actions">
              ${d.state === 'paused' || d.state === 'error'
                ? html`<button class="btn btn--icon" type="button" data-resume="${d.id}" aria-label="${t('library.resume_title', { title: d.title })}">${icon('play')}</button>`
                : html`<button class="btn btn--icon" type="button" data-pause="${d.id}" aria-label="${t('library.pause_title', { title: d.title })}">${icon('pause')}</button>`}
              <button class="btn btn--icon btn--danger" type="button" data-cancel="${d.id}" aria-label="${t('library.cancel_title', { title: d.title })}">${icon('close')}</button>
            </div>
          </div>
          <progress max="${d.size || 1}" value="${d.got}" aria-label="${t('library.progress_title', { title: d.title })}"></progress>
          <p class="row__hint lib-dl__state">${d.state === 'error' ? html`<span class="lib-error">${t(`errors.${d.error}`)}</span>`
            : t(`library.state.${d.state}`)} · ${formatProgress(d.got, d.size)}
            ${d.state === 'downloading' && d.speed ? html` · ${formatSize(d.speed)}/s · ${t('library.eta', { min: eta(d) })}` : ''}</p>
        </li>`)}</ul>` : html`<p class="store__empty">${t('library.no_download')}</p>`}`;

    const drawUSB = () => html`
      <h2 class="store__h">${t('library.view.usb')}</h2>
      <p class="row__hint lib-intro">${t('library.usb_intro')}</p>
      <button class="btn" type="button" id="lib-usb-refresh">${icon('refresh')}${t('library.usb_refresh')}</button>
      ${usb.length ? html`<ul class="store-grid lib-usb" role="list">${usb.map((f) => html`
        <li class="store-app">
          <span class="app-icon app-icon--virtual lib-icon">${icon('usb')}</span>
          <div class="store-app__text"><h3 class="store-app__name">${f.name}</h3>
            <p class="store-app__meta"><span>${f.media}</span><span>${formatSize(f.size)}</span></p></div>
          <div class="store-app__actions"><button class="btn btn--accent" type="button" data-import="${f.path}"
            aria-label="${t('library.import_title', { name: f.name })}">${t('library.import')}</button></div>
        </li>`)}</ul>` : html`<p class="store__empty">${t('library.usb_none')}</p>`}`;

    // Cours (Kolibri) : installé depuis la logithèque, lancé à la demande, ouvert dans le navigateur.
    let courses = { installed: false, phase: 'stopped' };
    const drawCourses = () => html`
      <section class="card lib-courses" aria-labelledby="lib-courses-h">
        <h2 id="lib-courses-h">${icon('school')}${t('library.courses_title')}</h2>
        <p>${t('library.courses_intro')}</p>
        ${!courses.installed ? html`
          <p class="row__hint">${t('library.courses_install_hint')}</p>
          <div><button class="btn btn--accent" type="button" data-courses="install">${icon('store')}${t('library.courses_install')}</button></div>`
        : courses.phase === 'starting' ? html`<p class="lib-courses__state">${t('library.courses_starting')}</p>`
          : html`
          ${courses.phase === 'running' ? html`<p class="lib-courses__state">${t('library.courses_running')}</p>` : ''}
          <div class="lib-courses__actions">
            <button class="btn btn--accent" type="button" data-courses="open">${icon('external')}${t('library.courses_open')}</button>
            ${courses.phase === 'running' ? html`<button class="btn" type="button" data-courses="stop">${t('library.courses_stop')}</button>` : ''}
          </div>
          <h3 class="settings__label">${t('library.courses_first_title')}</h3>
          <ol class="lib-courses__steps">
            <li>${t('library.courses_step1')}</li>
            <li>${t('library.courses_step2')}</li>
            <li>${t('library.courses_step3')}</li>
          </ol>`}
      </section>`;
    const loadCourses = async () => {
      courses = await get('/courses').catch(() => courses);
      if (view === 'courses') draw();
    };
    scope.on('courses.state', (c) => {
      const was = courses.phase;
      courses = c;
      if (view === 'courses') draw();
      if (was === 'starting' && c.phase === 'running') say(t('library.courses_opened'));
    });

    const draw = () => {
      if (!st) return;
      drawNav();
      const views = { books: drawBooks, selections: drawSelections, catalog: drawCatalog, courses: drawCourses, downloads: drawDownloads, usb: drawUSB };
      const focused = document.activeElement?.id;
      render(body, views[view]());
      if (focused && focused.startsWith('lib-filter')) {
        const el = $(`#${focused}`, root);
        el?.focus();
        if (el?.setSelectionRange && el.type === 'search') el.setSelectionRange(el.value.length, el.value.length);
      }
    };

    // Progression : mise à jour en place (pas de re-rendu complet toutes les 500 ms).
    const patchDownload = (d) => {
      const i = st?.downloads.findIndex((x) => x.id === d.id);
      if (i == null || i < 0) return;
      st.downloads[i] = d;
      if (view !== 'downloads') return;
      const li = root.querySelector(`[data-dl="${CSS.escape(d.id)}"]`);
      if (!li) return draw();
      const p = $('progress', li);
      p.max = d.size || 1;
      p.value = d.got;
      $('.lib-dl__state', li).textContent = `${t(`library.state.${d.state}`)} · ${formatProgress(d.got, d.size)}`
        + (d.state === 'downloading' && d.speed ? ` · ${formatSize(d.speed)}/s · ${t('library.eta', { min: eta(d) })}` : '');
    };

    const loadCatalog = async (force = false) => {
      try {
        cat = await get(`/library/catalog${force ? '?refresh=1' : ''}`);
        if (cat.error) setStatus('error', `errors.${cat.error}`);
      } catch (e) { fail(e); cat = { entries: [], selections: [], offline: true }; }
      draw();
    };

    // États du catalogue recalculés depuis l'état local (livres, file) comme le fait foxd : pas de
    // rechargement du catalogue entier (plusieurs milliers d'entrées) à chaque événement.
    const restate = () => {
      if (!cat) return;
      const books = new Map(st.books.map((b) => [`${b.name}|${b.flavour}`, b.update ? 'update' : 'installed']));
      const queued = new Set(st.downloads.map((d) => d.id));
      const state = (e) => (queued.has(e.id) ? 'queued' : books.get(`${e.name}|${e.flavour}`) ?? '');
      for (const e of cat.entries) e.state = state(e);
      for (const s of cat.selections ?? []) {
        s.size = 0; s.missing = 0; s.queued = 0;
        for (const e of s.books) {
          e.state = state(e);
          if (e.state === '' || e.state === 'update') { s.size += e.size; s.missing++; }
          else if (e.state === 'queued') s.queued++;
        }
      }
    };

    const show = (v) => {
      view = v;
      store.set('ui.library.view', v);
      setStatus('', '');
      if ((v === 'selections' || v === 'catalog') && !cat) loadCatalog();
      if (v === 'courses') loadCourses();
      if (v === 'usb') get('/library/usb').then((u) => { usb = u; draw(); }).catch(fail);
      draw();
      $('#lib-main', root).focus();
    };

    root.addEventListener('click', async (e) => {
      const b = e.target.closest('button');
      if (!b) return;
      const d = b.dataset;
      if (d.courses) {
        if (d.courses === 'install') { shell.open('store#q-kolibri'); return; }
        b.disabled = true;
        try {
          courses = await post(`/courses/${d.courses}`, {});
          if (d.courses === 'open') say(t(courses.phase === 'running' ? 'library.courses_opened' : 'library.courses_starting'));
        } catch (err) { fail(err); }
        draw();
        return;
      }
      // Pas de double clic pendant la requête (le bouton est redessiné ensuite).
      if (d.download || d.selection || d.import) b.disabled = true;
      try {
        if (d.view) show(d.view);
        else if (d.download) { st = await post('/library/download', { id: d.download }); setStatus('ok', 'library.queued_ok'); }
        else if (d.selection) { st = await post('/library/download', { selection: d.selection }); setStatus('ok', 'library.queued_ok'); }
        else if (d.pause) st = await post('/library/pause', { id: d.pause });
        else if (d.resume) st = await post('/library/resume', { id: d.resume });
        else if (d.cancel) {
          const dl = st.downloads.find((x) => x.id === d.cancel);
          if (await askConfirm({ title: t('library.cancel_confirm', { title: dl.title }), text: t('library.cancel_text'), ok: t('library.cancel'), danger: true })) {
            st = await post('/library/cancel', { id: d.cancel });
          }
        } else if (d.delete) {
          const book = st.books.find((x) => x.id === d.delete);
          if (await askConfirm({ title: t('library.delete_confirm', { title: book.title }), text: t('library.delete_text', { size: formatSize(book.size) }), ok: t('library.delete'), danger: true })) {
            st = await post('/library/delete', { id: d.delete });
            setStatus('ok', 'library.deleted', { title: book.title });
          }
        } else if (d.import) { st = await post('/library/import', { path: d.import }); setStatus('ok', 'library.queued_ok'); }
        else if (b.id === 'lib-more') { filter.shown += PAGE; }
        else if (b.id === 'lib-usb-refresh') usb = await get('/library/usb');
        else return;
        restate();
        draw();
      } catch (err) { b.disabled = false; fail(err); }
    });
    // Vignette introuvable (hors ligne) : initiale à la place (pas d'attribut onerror : CSP).
    root.addEventListener('error', (e) => {
      const img = e.target;
      if (!(img instanceof HTMLImageElement) || !img.dataset.letter) return;
      const span = document.createElement('span');
      span.className = 'app-icon app-icon--letter lib-icon';
      span.setAttribute('aria-hidden', 'true');
      span.textContent = img.dataset.letter;
      span.style.setProperty('--hue', img.dataset.hue); // même couleur que le livre une fois téléchargé
      img.replaceWith(span);
    }, true);
    root.addEventListener('submit', async (e) => {
      if (e.target.id !== 'lib-search') return;
      e.preventDefault();
      const q = $('#lib-q', root).value.trim();
      if (q.length < 2) return;
      render($('#lib-results', root), html`<p class="settings__loading">${t('library.searching')}</p>`);
      try { results = await get(`/library/search?q=${encodeURIComponent(q)}`); } catch { results = []; }
      render($('#lib-results', root), drawResults());
      say(results.length ? t('library.results', { count: results.length }) : t('library.no_result'));
    });
    const search = debounce(draw); // filtre du catalogue (plusieurs milliers d'entrées) : pas à chaque touche
    root.addEventListener('input', (e) => {
      if (e.target.id === 'lib-filter-q') { filter.q = e.target.value; filter.shown = PAGE; search(); }
    });
    root.addEventListener('change', (e) => {
      if (e.target.id === 'lib-filter-cat') filter.category = e.target.value;
      else if (e.target.id === 'lib-filter-fl') filter.flavour = e.target.value;
      else return;
      filter.shown = PAGE;
      draw();
    });

    const onHash = () => { const v = viewOfHash(); if (v && st) show(v); };
    addEventListener('hashchange', onHash);
    scope.cleanup(() => removeEventListener('hashchange', onHash));
    scope.on('library.progress', patchDownload);
    // Kolibri installé ou retiré dans la logithèque pendant que la Bibliothèque est ouverte.
    scope.on('store.finished', (f) => { if (f.ids?.includes('kolibri')) loadCourses(); });
    scope.on('library.changed', (s) => { st = s; restate(); draw(); });
    scope.on('library.finished', (f) => setStatus(f.ok ? 'ok' : 'error', f.ok ? 'library.done' : `errors.${f.error}`, { title: f.title }));

    try {
      st = await get('/library');
      await loadCourses();
      show(view);
    } catch (e) {
      render(body, html`<p class="store__empty">${t(e?.key ?? 'errors.internal')}</p>`);
    }
  },
};
