// Réglages > Imprimantes : imprimantes installées, ajout (détection ou adresse), page de test, file d'attente.
import { html, render, icon, $ } from '../../../core/dom.js';
import { t } from '../../../core/i18n.js';
import { say } from '../../../core/announce.js';
import { get, post } from '../../../core/api.js';
import { statusBox, status } from '../ui.js';
import * as shell from '../../../core/shell.js';

export default {
  async mount(main) {
    render(main, html`
      <h2 id="section-title">${t('settings.printers')}</h2>${statusBox()}
      <ul class="device-list card" role="list" id="pr-list"></ul>
      <p class="row__hint settings__note" id="pr-standard" hidden>${t('printers.admin_only')}</p>
      <section class="card" aria-labelledby="pr-add-title" id="pr-add">
        <div class="card__head">
          <h3 class="settings__label" id="pr-add-title">${t('printers.add')}</h3>
          <button class="btn btn--ghost" type="button" id="pr-search">${t('printers.search')}</button>
        </div>
        <ul class="device-list" role="list" id="pr-found"></ul>
        <form class="pr-manual" id="pr-manual">
          <div class="form-field">
            <label for="pr-uri">${t('printers.address')}</label>
            <input class="field" id="pr-uri" placeholder="ipp://192.168.1.20/ipp/print" required pattern="(ipp|ipps|socket|lpd)://.+" spellcheck="false" autocomplete="off">
          </div>
          <p class="row__hint">${t('printers.address_hint')}</p>
          <button class="btn" type="submit">${t('printers.add_address')}</button>
        </form>
      </section>
      <section class="card" aria-labelledby="pr-drv-title">
        <h3 class="settings__label" id="pr-drv-title">${t('printers.drivers')}</h3>
        <p class="row__hint">${t('printers.drivers_hint')}</p>
        <button class="btn" type="button" id="pr-drivers">${icon('store')}<span>${t('printers.drivers_open')}</span></button>
      </section>`);
    // Pilotes : la logithèque s'ouvre sur la catégorie « Pilotes » (lue au chargement, voir store.js).
    $('#pr-drivers', main).addEventListener('click', () => {
      try { localStorage.setItem('crazyfox.store.view', 'drivers'); } catch { /* stockage indisponible */ }
      shell.open('store');
    });
    const m = status(main);
    let printers = [];
    // Compte standard : il imprime et choisit son imprimante par défaut ; ajouter ou retirer une imprimante
    // est réservé aux administrateurs (groupe lpadmin de CUPS).
    let admin = true;
    try { admin = (await get('/users')).find((u) => u.current)?.admin ?? true; } catch { /* inconnu : tout afficher */ }
    $('#pr-add', main).hidden = !admin;
    $('#pr-standard', main).hidden = admin;

    const draw = () => render($('#pr-list', main), printers.length ? html`${printers.map((p) => html`
      <li class="device" data-name="${p.name}">
        <span class="device__icon">${icon('printer')}</span>
        <span class="device__name">${p.info}
          <span class="row__hint">${[p.default ? t('printers.default') : '', t(`printers.state_${p.state}`),
            p.jobs ? t('printers.jobs', { count: p.jobs }) : ''].filter(Boolean).join(' · ')}</span>
        </span>
        <span class="device__actions">
          <button class="btn btn--ghost" type="button" data-act="test">${t('printers.test')}</button>
          ${!p.default ? html`<button class="btn btn--ghost" type="button" data-act="default">${t('printers.make_default')}</button>` : ''}
          ${p.jobs ? html`<button class="btn btn--ghost" type="button" data-act="cancel">${t('printers.cancel_jobs')}</button>` : ''}
          ${admin ? html`<button class="btn btn--ghost btn--danger" type="button" data-act="remove" aria-label="${t('printers.remove', { name: p.info })}">${icon('close')}</button>` : ''}
        </span>
      </li>`)}` : html`<li class="row__hint">${t('printers.none')}</li>`);

    const act = async (path, body, okKey) => {
      try { printers = await post(path, body); draw(); if (okKey) m.ok(okKey); } catch (e) { m.error(e); }
    };

    $('#pr-list', main).addEventListener('click', (e) => {
      const btn = e.target.closest('[data-act]');
      if (!btn) return;
      const name = btn.closest('[data-name]').dataset.name;
      act(`/printers/${name}/${btn.dataset.act}`, {}, btn.dataset.act === 'test' ? 'printers.test_sent' : null);
    });

    $('#pr-search', main).addEventListener('click', async () => {
      const box = $('#pr-found', main);
      render(box, html`<li class="row__hint">${t('printers.searching')}</li>`);
      try {
        const found = (await get('/printers/discover')).filter((f) => !printers.some((p) => p.uri === f.uri));
        render(box, found.length ? html`${found.map((f) => html`
          <li class="device">
            <span class="device__icon">${icon('printer')}</span>
            <span class="device__name">${f.info || f.uri}<span class="row__hint">${f.uri.split(':')[0].toUpperCase()}</span></span>
            <span class="device__actions"><button class="btn" type="button" data-uri="${f.uri}" data-info="${f.info}">${t('printers.add_this')}</button></span>
          </li>`)}` : html`<li class="row__hint">${t('printers.none_found')}</li>`);
        say(found.length ? t('printers.found', { count: found.length }) : t('printers.none_found'));
      } catch (e) { m.error(e); render(box, ''); }
    });
    $('#pr-found', main).addEventListener('click', (e) => {
      const btn = e.target.closest('[data-uri]');
      if (btn) act('/printers', { uri: btn.dataset.uri, info: btn.dataset.info || btn.dataset.uri }, 'printers.added').then(() => btn.closest('li')?.remove());
    });
    $('#pr-manual', main).addEventListener('submit', (e) => {
      e.preventDefault();
      const uri = $('#pr-uri', main).value.trim();
      act('/printers', { uri, info: uri.split('/')[2] || uri }, 'printers.added');
    });

    try { printers = await get('/printers'); draw(); } catch (e) { m.error(e); }
  },
};
