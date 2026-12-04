// Réglages > VPN : connexions OpenVPN et WireGuard (NetworkManager) ; import du fichier fourni par le
// service VPN (.ovpn, .conf, ou le .zip qui les contient, avec certificats et clés à part), connexion,
// déconnexion, modification (nom, identifiants, protection contre les fuites), suppression.
import { html, render, raw, $, focusSoon } from '../../../core/dom.js';
import { t } from '../../../core/i18n.js';
import { get, post } from '../../../core/api.js';
import { say } from '../../../core/announce.js';
import { askConfirm } from '../../shared/confirm.js';
import { statusBox, status } from '../ui.js';

const KIND = { openvpn: 'OpenVPN', wireguard: 'WireGuard', vpn: 'VPN' };
const MAX = 256 * 1024;
// Directives d'un .ovpn qui citent un fichier à joindre (même liste que foxd).
const CITED = new Set(['ca', 'cert', 'key', 'tls-auth', 'tls-crypt', 'tls-crypt-v2', 'extra-certs', 'pkcs12']);
const base = (p) => p.slice(Math.max(p.lastIndexOf('/'), p.lastIndexOf('\\')) + 1);

/** Fichiers cités par un .ovpn (hors blocs déjà intégrés et commentaires). */
export function citedFiles(text) {
  const out = [];
  let block = '';
  for (const raw of text.split('\n')) {
    const l = raw.trim();
    if (block) { if (l.toLowerCase() === `</${block}>`) block = ''; continue; }
    const open = /^<([a-z0-9-]+)>$/i.exec(l);
    if (open) { block = open[1].toLowerCase(); continue; }
    if (/^[#;]/.test(l)) continue;
    const m = /^(\S+)\s+(?:"([^"]+)"|'([^']+)'|(\S+))/.exec(l);
    if (m && CITED.has(m[1].toLowerCase()) && (m[2] ?? m[3] ?? m[4]) !== '[inline]') out.push(base(m[2] ?? m[3] ?? m[4]));
  }
  return out;
}

const toBase64 = async (f) => {
  const bytes = new Uint8Array(await f.arrayBuffer());
  let bin = '';
  for (let i = 0; i < bytes.length; i += 0x8000) bin += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  return btoa(bin);
};

export default {
  async mount(main, scope) {
    render(main, html`
      <h2 id="section-title">${t('settings.vpn')}</h2>${statusBox()}
      <div class="card">
        <ul class="device-list" role="list" id="vpn-list"><li class="settings__loading">${t('common.loading')}</li></ul>
        <p class="row__hint">${t('vpn.torrent_hint')}</p>
      </div>
      <form class="card vpn-form" id="vpn-form" novalidate>
        <h3 class="settings__label">${t('vpn.add')}</h3>
        <p class="row__hint">${t('vpn.add_hint')}</p>
        <label class="btn" id="vpn-pick-label"><span>${t('vpn.choose_file')}</span>
          <input type="file" multiple accept=".ovpn,.conf,.zip,.crt,.key,.pem,.p12,.pfx,.txt" class="visually-hidden" id="vpn-file"></label>
        <ul class="vpn-files row__hint" id="vpn-files" role="list" aria-label="${t('vpn.files')}"></ul>
        <p class="row__hint ssh__warn" id="vpn-missing" hidden></p>
        <div id="vpn-details" class="vpn-form__fields" hidden>
          <div class="row"><label class="row__label" for="vpn-name">${t('vpn.name')}</label><input class="field" id="vpn-name" maxlength="64" autocomplete="off"></div>
          <div id="vpn-creds" class="vpn-form__fields">
            <div class="row"><label class="row__label" for="vpn-user">${t('vpn.user')}</label><input class="field" id="vpn-user" autocomplete="username" spellcheck="false"></div>
            <div class="row"><label class="row__label" for="vpn-pass">${t('vpn.password')}</label><input class="field" id="vpn-pass" type="password" autocomplete="current-password"></div>
            <p class="row__hint">${t('vpn.creds_hint')}</p>
          </div>
          <label class="wifi-check"><input type="checkbox" id="vpn-leaks" checked> ${t('vpn.block_leaks')}</label>
          <p class="row__hint">${t('vpn.block_leaks_hint')}</p>
        </div>
        <button class="btn btn--accent" type="submit" id="vpn-import" disabled>${t('vpn.import')}</button>
      </form>
      <dialog class="confirm users-dialog" id="vpn-dialog" aria-labelledby="vpn-dialog-title"></dialog>`);
    const m = status(main);
    const list = $('#vpn-list', main), dialog = $('#vpn-dialog', main);
    let vpns = [];
    const busy = new Set(); // VPN en cours de connexion
    // Fichiers choisis : { name: { data (base64), text (pour un .ovpn) } } ; le premier .ovpn/.conf/.zip est le principal.
    let files = new Map();

    const sub = (v) => [KIND[v.kind] ?? 'VPN', v.server, busy.has(v.uuid) ? t('vpn.connecting') : v.active ? t('vpn.connected') : '']
      .filter(Boolean).join(' · ');
    const draw = () => render(list, vpns.length ? html`${vpns.map((v) => html`
      <li class="device" data-uuid="${v.uuid}">
        <span class="device__name">${v.name}<span class="row__hint">${sub(v)}</span>
          ${v.missing ? html`<span class="row__hint ssh__warn">${t('vpn.missing_saved')}</span>` : ''}</span>
        <span class="device__actions">
          ${busy.has(v.uuid) ? html`<span class="spinner" aria-hidden="true"></span>` : ''}
          <button class="btn ${v.active ? '' : 'btn--accent'}" type="button" data-act="${v.active ? 'down' : 'up'}"
            ${busy.has(v.uuid) ? raw('disabled aria-busy="true"') : ''}
            aria-label="${t(v.active ? 'vpn.disconnect_name' : 'vpn.connect_name', { name: v.name })}">${t(v.active ? 'vpn.disconnect' : 'vpn.connect')}</button>
          <button class="btn" type="button" data-act="edit" aria-label="${t('vpn.edit_name', { name: v.name })}">${t('vpn.edit')}</button>
          <button class="btn btn--ghost" type="button" data-act="delete" aria-label="${t('vpn.delete_name', { name: v.name })}">${t('vpn.delete')}</button>
        </span>
      </li>`)}` : html`<li class="row__hint">${t('vpn.none')}</li>`);

    const load = async () => { try { vpns = await get('/net/vpn'); draw(); } catch (e) { m.error(e); render(list, ''); } };
    await load();
    scope.on('net.state', load);

    const edit = (v) => {
      render(dialog, html`
        <form method="dialog" class="users-form">
          <h2 id="vpn-dialog-title">${t('vpn.edit_title', { name: v.name })}</h2>
          <div class="form-field"><label for="vd-name">${t('vpn.name')}</label>
            <input class="field" id="vd-name" name="name" required maxlength="64" value="${v.name}" autocomplete="off"></div>
          ${v.kind === 'openvpn' ? html`
            <div class="form-field"><label for="vd-user">${t('vpn.user')}</label>
              <input class="field" id="vd-user" name="user" maxlength="256" value="${v.user ?? ''}" autocomplete="off" spellcheck="false"></div>
            <div class="form-field"><label for="vd-pass">${t('vpn.password')}</label>
              <input class="field" id="vd-pass" name="password" type="password" maxlength="256" autocomplete="new-password" aria-describedby="vd-pass-hint"></div>
            <p class="row__hint" id="vd-pass-hint">${t('vpn.password_keep')}</p>` : ''}
          ${v.kind === 'openvpn' || v.kind === 'wireguard' ? html`
            <label class="wifi-check"><input type="checkbox" name="block_leaks" ${v.block_leaks ? 'checked' : ''}> ${t('vpn.block_leaks')}</label>
            <p class="row__hint">${t('vpn.block_leaks_hint')}</p>` : ''}
          ${v.active ? html`<p class="row__hint">${t('vpn.edit_reconnect')}</p>` : ''}
          <p class="dialog-error" role="alert"></p>
          <div class="confirm__actions">
            <button class="btn" value="cancel" formnovalidate>${t('common.cancel')}</button>
            <button class="btn btn--accent" value="ok">${t('common.save')}</button>
          </div>
        </form>`);
      const form = $('form', dialog);
      form.addEventListener('submit', async (e) => {
        if (e.submitter?.value !== 'ok') return;
        e.preventDefault();
        if (!form.reportValidity()) return;
        const fd = new FormData(form);
        try {
          await post(`/net/vpn/${v.uuid}/edit`, {
            name: fd.get('name').trim(), user: (fd.get('user') ?? '').trim(), password: fd.get('password') ?? '', block_leaks: fd.has('block_leaks'),
          });
          dialog.close();
          m.ok('settings.saved');
          say(t('settings.saved'));
          await load();
        } catch (err) {
          const el = $('.dialog-error', dialog);
          el.textContent = t(err.key ?? 'errors.internal');
          say(el.textContent);
        }
      });
      dialog.showModal();
      focusSoon(() => $('#vd-name', dialog), scope);
    };

    list.addEventListener('click', async (e) => {
      const btn = e.target.closest('[data-act]');
      if (!btn) return;
      const v = vpns.find((x) => x.uuid === btn.closest('[data-uuid]').dataset.uuid);
      if (!v) return;
      const act = btn.dataset.act;
      if (act === 'edit') { edit(v); return; }
      if (act === 'delete' && !(await askConfirm({ title: t('vpn.delete_confirm', { name: v.name }), text: t('vpn.delete_text'), ok: t('vpn.delete'), danger: true }))) return;
      if (act === 'up') {
        busy.add(v.uuid);
        draw();
        say(t('vpn.connecting_name', { name: v.name }));
      } else btn.disabled = true;
      try {
        await post(`/net/vpn/${v.uuid}/${act}`, {});
        if (act === 'up') { m.ok('vpn.connected_name', { name: v.name }); say(t('vpn.connected_name', { name: v.name })); } else m.clear();
      } catch (err) {
        m.error(err);
        say(t(err.key ?? 'errors.internal'));
      }
      busy.delete(v.uuid);
      await load();
      $(`[data-uuid="${v.uuid}"] [data-act="${act === 'up' ? 'down' : act === 'down' ? 'up' : 'edit'}"]`, list)?.focus();
    });

    // --- Ajout ---
    const mainFile = () => [...files.keys()].find((n) => /\.(ovpn|conf|zip)$/i.test(n));
    const kindOf = (name) => {
      if (/\.zip$/i.test(name)) return 'zip';
      if (/\.ovpn$/i.test(name)) return 'openvpn';
      return /\[interface\]/i.test(files.get(name)?.text ?? '') ? 'wireguard' : 'openvpn';
    };
    const missing = () => {
      const f = mainFile();
      if (!f || kindOf(f) !== 'openvpn') return [];
      return [...new Set(citedFiles(files.get(f).text))].filter((n) => !files.has(n));
    };
    const refresh = () => {
      const f = mainFile();
      render($('#vpn-files', main), html`${[...files.keys()].map((n) => html`<li>${n}${n === f && kindOf(n) !== 'zip' ? ` (${KIND[kindOf(n)]})` : ''}</li>`)}`);
      const lack = missing();
      const warn = $('#vpn-missing', main);
      warn.hidden = !lack.length;
      warn.textContent = lack.length ? t('vpn.missing', { files: lack.join(', ') }) : '';
      $('#vpn-details', main).hidden = !f;
      $('#vpn-creds', main).hidden = !f || kindOf(f) === 'wireguard';
      $('#vpn-import', main).disabled = !f || lack.length > 0;
      return lack;
    };

    $('#vpn-file', main).addEventListener('change', async (e) => {
      const picked = [...(e.target.files ?? [])];
      e.target.value = '';
      if (!picked.length) return;
      m.clear();
      const hadMain = mainFile();
      // Un nouveau fichier principal remplace l'ajout en cours ; sinon les fichiers s'ajoutent (certificats oubliés).
      if (picked.some((f) => /\.(ovpn|conf|zip)$/i.test(f.name))) files = new Map();
      for (const f of picked) {
        if (f.size > MAX) { m.error({ key: 'vpn.bad_file' }); continue; }
        const isText = !/\.(zip|p12|pfx)$/i.test(f.name);
        files.set(f.name, { data: await toBase64(f), text: isText ? await f.text() : '' });
      }
      const f = mainFile();
      if (!f) { m.error({ key: 'vpn.bad_file' }); refresh(); return; }
      if (f !== hadMain) $('#vpn-name', main).value = f.replace(/\.(ovpn|conf|zip)$/i, '');
      const lack = refresh();
      say(lack.length ? t('vpn.missing', { files: lack.join(', ') }) : t('vpn.file_ready', { name: f }));
    });

    $('#vpn-form', main).addEventListener('submit', async (e) => {
      e.preventDefault();
      const f = mainFile();
      if (!f || missing().length) return;
      const btn = $('#vpn-import', main);
      btn.disabled = true;
      try {
        await post('/net/vpn/import', {
          name: $('#vpn-name', main).value.trim(), file: f, data: files.get(f).data,
          files: [...files].filter(([n]) => n !== f).map(([name, x]) => ({ name, data: x.data })),
          user: $('#vpn-user', main).value.trim(), password: $('#vpn-pass', main).value, block_leaks: $('#vpn-leaks', main).checked,
        });
        m.ok('vpn.imported');
        say(t('vpn.imported'));
        files = new Map();
        $('#vpn-form', main).reset();
        refresh();
        await load();
      } catch (err) { m.error(err); say(t(err.key ?? 'errors.internal')); btn.disabled = false; }
    });
  },
};
