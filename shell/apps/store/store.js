// Logithèque : catalogue signé, packs, installation et désinstallation par foxd-helper
// (une tâche à la fois, les suivantes attendent dans une file).
import { html, render, icon, $, useStyle, navStrip } from '../../core/dom.js';
import { t, formatSize, formatMiB } from '../../core/i18n.js';
import { statusOf, statusBox } from '../../core/status.js';
import { get, post } from '../../core/api.js';
import * as store from '../../core/store.js';
import { ensureApps, appIcon, launch } from '../shared/applications.js';
import { askConfirm } from '../shared/confirm.js';
import { fold, haystack, debounce } from '../../core/search.js';

const CATEGORIES = ['internet', 'office', 'media', 'graphics', 'security', 'maps', 'education', 'games', 'languages', 'drivers'];
// Catégories du menu : celles connues dans l'ordre ci-dessus, puis celles qu'un catalogue plus récent
// ajouterait (le catalogue se met à jour sans la logithèque), nommées par leur identifiant à défaut de
// traduction.
const categories = (apps = []) => {
  const used = new Set(apps.map((a) => a.category));
  return [...CATEGORIES.filter((c) => used.has(c)), ...[...used].filter((c) => c && !CATEGORIES.includes(c))];
};
const categoryName = (c) => {
  const name = t(`store.cat.${c}`);
  return name === `store.cat.${c}` ? c.charAt(0).toUpperCase() + c.slice(1) : name;
};
const mb = (n) => formatSize(n * 1e6); // tailles du catalogue (Mo)

export default {
  async mount(root, scope) {
    useStyle('apps/settings/settings.css'); // navigation, champs et messages communs
    let st = null;
    let view = store.get('ui.store.view') ?? 'home'; // home, installed, <catégorie>
    let query = '';
    let installedApps = [];

    render(root, html`
      <div class="store">
        <a class="skip-link" href="#store-main">${t('common.skip_to_content')}</a>
        <nav class="settings__nav store__nav" aria-label="${t('store.categories')}">
          <h1 class="settings__title">${t('store.title')}</h1>
          <ul role="list" id="store-nav"></ul>
        </nav>
        <main class="store__main" id="store-main" tabindex="-1">
          <div class="store__top">
            <label class="store__search">
              ${icon('search')}
              <span class="visually-hidden">${t('store.search')}</span>
              <input class="field" id="store-q" type="search" placeholder="${t('store.search')}" autocomplete="off">
            </label>
          </div>
          ${statusBox('store-status')}
          <section id="store-job"></section>
          <div id="store-body"><p class="settings__loading">${t('common.loading')}</p></div>
        </main>
      </div>`);
    const body = $('#store-body', root), statusEl = $('#store-status', root), jobEl = $('#store-job', root);

    const setStatus = statusOf(statusEl).set;

    const showTab = navStrip($('#store-nav', root));
    const drawNav = () => {
      const items = [['home', 'store.home', 'sparkle'], ['installed', 'store.installed', 'check'],
        ...categories(st?.apps).map((c) => [c, null, null])];
      render($('#store-nav', root), html`${items.map(([id, key, ic]) => html`
        <li><button class="settings__tab" type="button" data-view="${id}" aria-current="${view === id && !query ? 'page' : 'false'}">
          ${icon(ic ?? 'dot', ic ? '' : 'store__dot')}<span>${key ? t(key) : categoryName(id)}</span>
        </button></li>`)}`);
      showTab();
    };

    const appById = (id) => st.apps.find((a) => a.id === id);
    // Application à ouvrir depuis sa fiche : son entrée de menu (.desktop), ou une entrée de CrazyFox qui la
    // remplace (Kolibri, sans entrée à lui : onglet Cours de la Bibliothèque).
    const launchable = (a) => a && installedApps.find((x) => (a.desktop && x.id === a.desktop) || (x.virtual && x.catalog === a.id));
    // Tâche en cours ou en attente qui concerne cette application.
    const queuedFor = (id) => (st.queue ?? []).find((j) => j.ids.includes(id));
    const pending = (id) => Boolean(st.job?.ids.includes(id) || queuedFor(id));

    const actions = (a) => {
      const name = a.name;
      if (st.job?.ids.includes(a.id)) return html`<span class="store__working">${icon('download')}${t(st.job.action === 'install' ? 'store.installing' : 'store.removing')}</span>`;
      const q = queuedFor(a.id);
      if (q) {
        return html`<span class="store__working store__working--queued">${t(q.action === 'install' ? 'store.queued_install' : 'store.queued_remove')}</span>
          <button class="btn btn--ghost" type="button" data-dequeue="${a.id}" aria-label="${t('store.dequeue_app', { name })}">${t('store.dequeue')}</button>`;
      }
      if (!a.state) {
        return html`<button class="btn btn--accent" type="button" data-install="${a.id}"
          aria-label="${t('store.install_app', { name })}">${t('store.install')}</button>`;
      }
      return html`
        ${launchable(a)
          ? html`<button class="btn" type="button" data-open="${a.id}" aria-label="${t('store.open_app', { name })}">${t('store.open')}</button>` : ''}
        ${a.preinstalled ? '' : html`<button class="btn btn--ghost btn--danger" type="button" data-remove="${a.id}"
          aria-label="${t('store.remove_app', { name })}">${t('store.remove')}</button>`}`;
    };

    const tile = (a) => {
      const inst = installedApps.find((x) => x.id === a.desktop);
      return html`
      <li class="store-app">
        ${inst?.has_icon ? appIcon(inst, 'store-app__icon') : appIcon({ id: a.id, name: a.name }, 'store-app__icon')}
        <div class="store-app__text">
          <h3 class="store-app__name">${a.name}</h3>
          <p class="store-app__summary">${a.summary}</p>
          <p class="store-app__meta">
            <span>${mb(a.size_mb)}</span>
            ${a.state === 'installed' ? html`<span class="badge badge--ok">${icon('check')}${t('store.is_installed')}</span>` : ''}
            ${a.state === 'update' ? html`<span class="badge" title="${t('store.update_hint')}">${t('store.update_available')}</span>` : ''}
            ${a.method === 'flatpak' ? html`<span class="badge">Flatpak</span>` : ''}
            ${a.low_ram && !a.state ? html`<span class="badge badge--warn">${t('store.low_ram', { ram: formatMiB(a.min_ram_mb) })}</span>` : ''}
            ${a.detected ? html`<span class="badge ${a.needed ? 'badge--warn' : 'badge--ok'}">${t(a.needed ? 'store.hw_needed' : 'store.hw_ok')}</span>` : ''}
          </p>
          ${a.category === 'drivers' && a.method === 'deb-url' && !a.state ? html`<p class="row__hint">${t('store.driver_hint')}</p>` : ''}
          ${a.category === 'drivers' && st.secure_boot ? html`<p class="row__hint lib-error">${t('store.secure_boot')}</p>` : ''}
        </div>
        <div class="store-app__actions">${actions(a)}</div>
      </li>`;
    };

    const packCard = (p) => {
      const names = p.apps.map((id) => appById(id)?.name).filter(Boolean);
      const todo = p.apps.filter((id) => !appById(id)?.state);
      const waiting = todo.length && todo.every(pending);
      return html`
      <li class="card store-pack">
        <h3 class="store-pack__name">${p.name}</h3>
        <p class="row__hint">${p.summary}</p>
        <p class="store-pack__apps">${names.join(' · ')}</p>
        ${waiting ? html`<p class="store__working store__working--queued">${t('store.queued_install')}</p>` : todo.length
          ? html`<button class="btn btn--accent" type="button" data-pack="${p.id}"
              aria-label="${t('store.install_pack', { name: p.name })}">${t('store.install_pack_size', { size: mb(p.size_mb) })}</button>`
          : html`<p class="badge badge--ok">${icon('check')}${t('store.pack_installed')}</p>`}
      </li>`;
    };

    const drawJob = () => {
      if (!st?.job) {
        render(jobEl, st?.error ? html`
          <details class="card store-log">
            <summary>${t('store.log')}</summary>
            <pre>${st.log.join('\n')}</pre>
          </details>` : '');
        return;
      }
      const names = st.job.ids.map((id) => appById(id)?.name ?? id).join(', ');
      const next = (st.queue ?? []).flatMap((j) => j.ids).map((id) => appById(id)?.name ?? id);
      const open = $('.store-log', jobEl)?.open; // journal déplié : il le reste
      render(jobEl, html`
        <div class="card store-job">
          <p class="store-job__title">${t(st.job.action === 'install' ? 'store.job_install' : 'store.job_remove', { names })}</p>
          <progress max="100" value="${Math.round(st.job.percent)}" aria-label="${t('store.progress')}"></progress>
          <p class="row__hint store-job__msg">${st.job.message}</p>
          ${next.length ? html`<p class="row__hint">${t('store.queue_next', { names: next.join(', ') })}</p>` : ''}
          <details class="store-log" ${open ? 'open' : ''}><summary>${t('store.log')}</summary><pre>${st.log.join('\n')}</pre></details>
        </div>`);
    };

    const draw = () => {
      if (!st) return;
      drawNav();
      drawJob();
      const q = fold(query.trim());
      if (!st.apps.length) {
        render(body, html`<p class="store__empty">${t('store.no_catalog')}</p>`);
        return;
      }
      if (q) {
        const found = st.apps.filter((a) => haystack(a, ['name', 'summary', 'id']).includes(q));
        render(body, html`
          <h2 class="store__h">${t('store.results', { count: found.length })}</h2>
          ${found.length ? html`<ul class="store-grid" role="list">${found.map(tile)}</ul>` : html`<p class="store__empty">${t('store.no_result')}</p>`}`);
        return;
      }
      if (view === 'home') {
        render(body, html`
          <h2 class="store__h" id="store-packs">${t('store.packs')}</h2>
          <ul class="store-packs" role="list" aria-labelledby="store-packs">${st.packs.map(packCard)}</ul>
          <h2 class="store__h" id="store-all">${t('store.all')}</h2>
          <ul class="store-grid" role="list" aria-labelledby="store-all">${st.apps.map(tile)}</ul>
          <p class="row__hint store__foot">${t('store.catalog_info', { version: st.version, date: st.updated })}
            ${st.source === 'bundled' ? t('store.catalog_bundled') : ''}
            · ${t('store.free_space', { size: formatMiB(st.free_mb) })}</p>`);
        return;
      }
      const list = view === 'installed' ? st.apps.filter((a) => a.state) : st.apps.filter((a) => a.category === view);
      render(body, html`
        <h2 class="store__h">${view === 'installed' ? t('store.installed') : categoryName(view)}</h2>
        ${list.length ? html`<ul class="store-grid" role="list">${list.map(tile)}</ul>` : html`<p class="store__empty">${t('store.none_installed')}</p>`}`);
    };

    const load = async () => {
      [st, installedApps] = await Promise.all([get('/store'), ensureApps(true)]);
      // Matériel branché sans pilote : on ouvre directement sur les pilotes.
      if (st.apps.some((a) => a.needed)) view = 'drivers';
      // Catégorie demandée par une autre surface (ex. Réglages > Imprimantes → pilotes).
      try {
        const asked = localStorage.getItem('crazyfox.store.view');
        if (asked) { view = asked; localStorage.removeItem('crazyfox.store.view'); }
      } catch { /* stockage indisponible */ }
      fromHash();
      draw();
    };
    // « store#q-wf-recorder » (raccourci Super+C, outil manquant ; foxshell n'accepte que minuscules et tirets) : la logithèque s'ouvre sur cette recherche.
    const fromHash = () => {
      const m = /^#q-(.+)$/.exec(location.hash);
      if (!m) return false;
      query = decodeURIComponent(m[1]);
      $('#store-q', root).value = query;
      history.replaceState(null, '', location.pathname + location.search);
      return true;
    };
    const onHash = () => { if (fromHash()) draw(); };
    addEventListener('hashchange', onHash);
    scope.cleanup(() => removeEventListener('hashchange', onHash));
    const onSurface = (e) => { if (e.detail.surface === 'store' && e.detail.open) load().catch(() => {}); };
    addEventListener('fx-surface', onSurface);
    scope.cleanup(() => removeEventListener('fx-surface', onSurface));

    const run = async (action, ids, label) => {
      if (action === 'install') {
        const apps = ids.map(appById);
        const low = apps.filter((a) => a.low_ram && !a.state);
        if (low.length && !(await askConfirm({ title: t('store.low_ram_title'),
          text: t('store.low_ram_text', { names: low.map((a) => a.name).join(', '), ram: formatMiB(st.ram_mb) }), ok: t('store.install') }))) return;
      } else if (!(await askConfirm({ title: t('store.remove_title', { name: label }), text: t('store.remove_text'), ok: t('store.remove'), danger: true }))) {
        return;
      }
      setStatus('', '');
      try {
        st = await post(`/store/${action}`, { ids });
        draw();
        if (!st.job?.ids.some((id) => ids.includes(id))) setStatus('', 'store.queued_ok', { names: ids.map((id) => appById(id)?.name ?? id).join(', ') });
      } catch (e) {
        setStatus('error', e?.key ?? 'errors.internal');
      }
    };

    root.addEventListener('click', async (e) => {
      const b = e.target.closest('button');
      if (!b) return;
      if (b.dataset.view) {
        view = b.dataset.view;
        query = '';
        $('#store-q', root).value = '';
        store.set('ui.store.view', view);
        draw();
        $('#store-main', root).focus();
      } else if (b.dataset.install) run('install', [b.dataset.install]);
      else if (b.dataset.remove) run('remove', [b.dataset.remove], appById(b.dataset.remove).name);
      else if (b.dataset.pack) {
        const p = st.packs.find((x) => x.id === b.dataset.pack);
        run('install', p.apps.filter((id) => !appById(id).state && !pending(id)));
      } else if (b.dataset.dequeue) {
        try { st = await post('/store/dequeue', { ids: [b.dataset.dequeue] }); draw(); } catch (err) { setStatus('error', err?.key ?? 'errors.internal'); }
      } else if (b.dataset.open) {
        const app = launchable(appById(b.dataset.open));
        if (app) launch(app).catch(() => {});
      }
    });
    const search = debounce(draw);
    $('#store-q', root).addEventListener('input', (e) => { query = e.target.value; search(); });

    // Progression : une ligne d'apt par événement ; barre, message et journal mis à jour en place.
    scope.on('store.progress', (j) => {
      if (!st) return;
      const same = st.job && st.job.ids.join() === j.ids.join();
      st.job = j;
      if (j.message && st.log.at(-1) !== j.message) {
        st.log.push(j.message);
        if (st.log.length > 300) st.log.shift(); // comme foxd
      }
      const card = $('.store-job', jobEl);
      if (!same || !card) return drawJob();
      $('progress', card).value = Math.round(j.percent);
      $('.store-job__msg', card).textContent = j.message;
      $('pre', card).textContent = st.log.join('\n');
    });
    scope.on('store.changed', async (s) => { st = s; installedApps = await ensureApps(true); draw(); });
    scope.on('store.finished', (f) => {
      const names = f.ids.map((id) => appById(id)?.name ?? id).join(', ');
      if (f.ok) setStatus('ok', f.action === 'install' ? 'store.done_install' : 'store.done_remove', { names });
      else setStatus('error', 'store.failed', { names });
    });

    try {
      await load();
    } catch (e) {
      render(body, html`<p class="store__empty">${t(e?.key ?? 'errors.internal')}</p>`);
    }
    // Catalogue en ligne : rafraîchi en arrière-plan à l'ouverture.
    post('/store/refresh').then((s) => { st = s; draw(); }).catch(() => {});
  },
};
