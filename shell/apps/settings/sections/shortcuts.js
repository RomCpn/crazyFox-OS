// Réglages > Raccourcis : raccourcis personnels du bureau (nom, adresse web, partage, dossier ou fichier,
// icône). Liste dans le réglage « links » ; icônes (logo du site, image) gardées par foxd (module links).
import { html, render, icon, $, focusSoon } from '../../../core/dom.js';
import { t } from '../../../core/i18n.js';
import { post } from '../../../core/api.js';
import { say } from '../../../core/announce.js';
import * as store from '../../../core/store.js';
import { saveSettings } from '../../../core/settings.js';
import { askConfirm } from '../../shared/confirm.js';
import { openLink, normalizeTarget, isWeb } from '../../shared/links.js';
import { linkIcon } from '../../shared/applications.js';
import { statusBox, status } from '../ui.js';

const PICTOS = ['globe', 'play', 'book', 'folder', 'school', 'calendar', 'notes', 'headphones', 'monitor', 'map-pin', 'user', 'store'];
const MAX_IMAGE = 1 << 20;

const toBase64 = async (f) => {
  const bytes = new Uint8Array(await f.arrayBuffer());
  let bin = '';
  for (let i = 0; i < bytes.length; i += 0x8000) bin += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  return btoa(bin);
};

export default {
  async mount(main, scope) {
    render(main, html`
      <h2 id="section-title">${t('settings.shortcuts')}</h2>${statusBox()}
      <div class="card">
        <p class="row__hint">${t('links.intro')}</p>
        <ul class="device-list" role="list" id="ln-list"></ul>
        <button class="btn btn--accent" type="button" id="ln-add">${t('links.new')}</button>
      </div>
      <dialog class="confirm users-dialog" id="ln-dialog" aria-labelledby="ln-dialog-title"></dialog>`);
    const m = status(main);
    const list = $('#ln-list', main), dialog = $('#ln-dialog', main);
    const links = () => store.get('settings')?.links ?? [];
    const onDesktop = (id) => (store.get('settings')?.desktop ?? []).includes(id);

    const draw = () => render(list, links().length ? html`${links().map((l) => html`
      <li class="device" data-id="${l.id}">
        ${linkIcon(l, 'link-row__icon')}
        <span class="device__name">${l.name}<span class="row__hint link-row__target">${l.target}</span>
          ${onDesktop(l.id) ? '' : html`<span class="row__hint">${t('links.not_on_desktop')}</span>`}</span>
        <span class="device__actions">
          <button class="btn" type="button" data-act="open" aria-label="${t('links.open_name', { name: l.name })}">${t('menu.open')}</button>
          <button class="btn" type="button" data-act="edit" aria-label="${t('links.edit_name', { name: l.name })}">${t('links.edit')}</button>
          <button class="btn btn--ghost" type="button" data-act="delete" aria-label="${t('links.delete_name', { name: l.name })}">${t('links.delete')}</button>
        </span>
      </li>`)}` : html`<li class="row__hint">${t('links.none')}</li>`);
    draw();
    scope.watch('settings', draw);

    // Enregistre la liste ; le raccourci est posé sur le bureau ou retiré (avec sa place) selon desktop.
    const saveLinks = (next, id, desktop) => {
      const s = store.get('settings') ?? {};
      const items = s.desktop ?? [];
      const pos = { ...(s.desktop_pos ?? {}) };
      if (!desktop) delete pos[id];
      return saveSettings({ links: next, desktop_pos: pos,
        desktop: !desktop ? items.filter((x) => x !== id) : items.includes(id) ? items : [...items, id] });
    };

    const edit = (link) => {
      const cur = link ?? { id: `link-${Date.now().toString(36)}`, name: '', target: '', icon: '' };
      const kind0 = cur.icon.split(':')[0] || (link ? 'letter' : 'site');
      const picto0 = cur.icon.startsWith('icon:') ? cur.icon.slice(5) : 'globe';
      render(dialog, html`
        <form method="dialog" class="users-form" novalidate>
          <h2 id="ln-dialog-title">${t(link ? 'links.edit_title' : 'links.new_title')}</h2>
          <div class="form-field"><label for="ln-name">${t('links.name')}</label>
            <input class="field" id="ln-name" name="name" required maxlength="64" value="${cur.name}" autocomplete="off"></div>
          <div class="form-field"><label for="ln-target">${t('links.target')}</label>
            <input class="field" id="ln-target" name="target" required maxlength="2048" value="${cur.target}" autocomplete="off"
              spellcheck="false" inputmode="url" placeholder="http://192.168.1.10:8096" aria-describedby="ln-target-hint"></div>
          <p class="row__hint" id="ln-target-hint">${t('links.target_hint')}</p>
          <fieldset class="segmented" id="ln-kind">
            <legend class="settings__label">${t('links.icon')}</legend>
            ${['site', 'image', 'icon', 'letter'].map((k) => html`
              <label><input type="radio" name="kind" value="${k}" ${kind0 === k ? 'checked' : ''}><span>${t(`links.icon_${k}`)}</span></label>`)}
          </fieldset>
          <p class="row__hint" data-for="site">${t('links.site_hint')}</p>
          <div data-for="image" class="link-image">
            <label class="btn"><span>${t('links.choose_image')}</span>
              <input type="file" accept="image/png,image/jpeg,image/gif,image/webp,image/x-icon,.ico" class="visually-hidden" id="ln-file"></label>
            <span class="row__hint" id="ln-file-name" aria-live="polite">${kind0 === 'image' ? t('links.image_kept') : ''}</span>
          </div>
          <fieldset class="link-pictos" data-for="icon">
            <legend class="visually-hidden">${t('links.icon_icon')}</legend>
            ${PICTOS.map((p) => html`
              <label class="link-picto" title="${t(`links.picto_${p.replace('-', '_')}`)}">
                <input type="radio" name="picto" value="${p}" aria-label="${t(`links.picto_${p.replace('-', '_')}`)}" ${picto0 === p ? 'checked' : ''}>
                ${icon(p)}
              </label>`)}
          </fieldset>
          <label class="wifi-check"><input type="checkbox" name="desktop" ${!link || onDesktop(cur.id) ? 'checked' : ''}> ${t('links.on_desktop')}</label>
          <p class="dialog-error" role="alert"></p>
          <div class="confirm__actions">
            <button class="btn" value="cancel" formnovalidate>${t('common.cancel')}</button>
            <button class="btn btn--accent" value="ok">${t('common.save')}</button>
          </div>
        </form>`);
      const form = $('form', dialog), f = form.elements;
      let file = null;
      const showKind = () => {
        const k = f.kind.value;
        for (const el of form.querySelectorAll('[data-for]')) el.hidden = el.dataset.for !== k;
      };
      showKind();
      form.addEventListener('change', (e) => {
        if (e.target.name === 'kind') showKind();
      });
      $('#ln-file', dialog).addEventListener('change', (e) => {
        const picked = e.target.files?.[0];
        e.target.value = '';
        if (!picked) return;
        const big = picked.size > MAX_IMAGE;
        file = big ? null : picked;
        $('#ln-file-name', dialog).textContent = big ? t('errors.link_bad_image') : picked.name;
      });
      const fail = (key) => {
        const el = $('.dialog-error', dialog);
        el.textContent = t(key);
        say(el.textContent);
      };
      form.addEventListener('submit', async (e) => {
        if (e.submitter?.value !== 'ok') return;
        e.preventDefault();
        const name = f.name.value.trim();
        const target = normalizeTarget(f.target.value);
        if (!name) { fail('links.name_missing'); f.name.focus(); return; }
        if (!target) { fail('links.target_bad'); f.target.focus(); return; }
        const kind = f.kind.value;
        const btn = e.submitter;
        btn.disabled = true;
        btn.setAttribute('aria-busy', 'true');
        let iconValue = '', notice = 'settings.saved';
        try {
          if (kind === 'icon') iconValue = `icon:${f.picto.value}`;
          if (kind === 'image') {
            if (file) iconValue = (await post('/links/icon', { id: cur.id, data: await toBase64(file) })).icon;
            else if (cur.icon.startsWith('image:')) iconValue = cur.icon;
            else { fail('links.image_missing'); return; }
          }
          if (kind === 'site') {
            // Logo cherché seulement si l'adresse a changé ; introuvable : l'initiale, avec un message.
            if (cur.icon.startsWith('site:') && target === cur.target) iconValue = cur.icon;
            else if (isWeb(target)) iconValue = (await post('/links/icon', { id: cur.id, url: target }).catch(() => ({ icon: '' }))).icon;
            if (!iconValue) notice = 'links.saved_no_logo';
          }
          const next = { id: cur.id, name, target, icon: iconValue };
          const all = links();
          await saveLinks(link ? all.map((l) => (l.id === cur.id ? next : l)) : [...all, next], cur.id, f.desktop.checked);
          dialog.close();
          m.ok(notice);
          say(t(notice));
          $(`[data-id="${cur.id}"] [data-act="edit"]`, list)?.focus();
        } catch (err) {
          fail(err.key ?? 'errors.internal');
        } finally {
          btn.disabled = false;
          btn.removeAttribute('aria-busy');
        }
      });
      dialog.showModal();
      focusSoon(() => $('#ln-name', dialog), scope);
    };

    $('#ln-add', main).addEventListener('click', () => edit(null));
    list.addEventListener('click', async (e) => {
      const btn = e.target.closest('[data-act]');
      const l = btn && links().find((x) => x.id === btn.closest('[data-id]').dataset.id);
      if (!l) return;
      m.clear();
      if (btn.dataset.act === 'open') openLink(l).catch((err) => m.error(err));
      if (btn.dataset.act === 'edit') edit(l);
      if (btn.dataset.act === 'delete') {
        if (!(await askConfirm({ title: t('links.delete_confirm', { name: l.name }), text: t('links.delete_text'), ok: t('links.delete'), danger: true, scope }))) return;
        try {
          await saveLinks(links().filter((x) => x.id !== l.id), l.id, false);
          m.ok('links.deleted');
          say(t('links.deleted'));
          $('#ln-add', main).focus();
        } catch (err) { m.error(err); }
      }
    });
  },
};
