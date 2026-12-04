// Réglages > Sauvegarde : copie du dossier personnel sur une clé ou un disque USB (foxd, module backup).
// La sauvegarde n'occupe qu'un dossier du disque, choisi ici ; le reste n'est jamais touché. Sauvegarde à la
// demande, ou dès que ce disque est branché ; fichiers modifiés et supprimés gardés dans « Versions ».
import { html, render, icon, $ } from '../../../core/dom.js';
import { t, formatSize, formatAgo, formatNumber, formatDateTime } from '../../../core/i18n.js';
import { get, post } from '../../../core/api.js';
import { say } from '../../../core/announce.js';
import { askConfirm } from '../../shared/confirm.js';
import { speedText, etaText } from '../../shared/transfer.js';
import { statusBox, status, row, switchCtl, selectCtl } from '../ui.js';
import { fsName } from './drives.js';

/** Nom d'un dossier de versions (« 2026-10-16 15h04 ») en date lisible : « 16/10/2026 15:04 ». */
const versionDate = (name) => {
  const m = /^(\d{4})-(\d\d)-(\d\d) (\d\d)h(\d\d)$/.exec(name ?? '');
  if (!m) return name ?? '';
  return formatDateTime(new Date(+m[1], m[2] - 1, +m[3], +m[4], +m[5]), { dateStyle: 'short', timeStyle: 'short' });
};

const volumeText = (v) => `${v.label || t('drives.no_label')} - ${formatSize(v.size)} (${fsName(v.fs_type)})`;

export default {
  async mount(main, scope) {
    render(main, html`
      <h2 id="section-title">${t('settings.backup')}</h2>${statusBox()}
      <p class="row__hint backup__intro">${t('backup.intro')}</p>
      <section class="card" aria-labelledby="bk-where-h">
        <h3 class="settings__label" id="bk-where-h">${t('backup.where')}</h3>
        <div id="bk-where"></div>
      </section>
      <section class="card" aria-labelledby="bk-run-h">
        <h3 class="settings__label" id="bk-run-h">${t('backup.run_title')}</h3>
        <div id="bk-run"></div>
      </section>
      <section class="card" aria-labelledby="bk-restore-h">
        <h3 class="settings__label" id="bk-restore-h">${t('backup.restore_title')}</h3>
        <div id="bk-restore"></div>
      </section>`);
    const m = status(main);
    let st = null;
    let wasRunning = false;

    const label = () => st.config.volume_label || st.config.drive_name || t('drives.no_label');

    const drawWhere = () => {
      const c = st.config;
      const known = st.volumes.some((v) => v.uuid === c.volume_uuid);
      const box = $('#bk-where', main);
      // Champ en cours de saisie : pas redessiné (la progression publie souvent).
      if (box.contains(document.activeElement) && box.dataset.drawn) return;
      box.dataset.drawn = '1';
      render(box, html`
        ${!st.volumes.length && !c.volume_uuid ? html`<p class="row__hint">${t('backup.plug')}</p>` : html`
        <form class="backup__form" id="bk-form">
          <label class="settings__label" for="bk-volume">${t('backup.drive')}</label>
          <select class="field" id="bk-volume" required>
            ${!c.volume_uuid ? html`<option value="">${t('backup.choose_drive')}</option>` : ''}
            ${c.volume_uuid && !known ? html`<option value="${c.volume_uuid}" selected>${t('backup.unplugged', { name: label() })}</option>` : ''}
            ${st.volumes.map((v) => html`<option value="${v.uuid}" ${v.uuid === c.volume_uuid ? 'selected' : ''}>${volumeText(v)}</option>`)}
          </select>
          <p class="row__hint" id="bk-fat" hidden>${icon('alert')}${t('backup.fat_warning')}</p>
          <label class="settings__label" for="bk-folder">${t('backup.folder')}</label>
          <input class="field" id="bk-folder" type="text" list="bk-folders" autocomplete="off" spellcheck="false" required
            aria-describedby="bk-folder-hint" value="${c.folder || st.default_folder}">
          <datalist id="bk-folders">${(st.target.folders ?? []).map((f) => html`<option value="${f}"></option>`)}</datalist>
          <p class="row__hint" id="bk-folder-hint">${t('backup.folder_hint')}</p>
          <div><button class="btn btn--accent" type="submit">${t('common.save')}</button></div>
        </form>`}`);
      showFat();
    };

    const showFat = () => {
      const sel = $('#bk-volume', main);
      const v = st.volumes.find((x) => x.uuid === sel?.value);
      const fat = $('#bk-fat', main);
      if (fat) fat.hidden = v?.fs_type !== 'vfat';
    };

    const lastText = (l) => {
      if (!l) return t('backup.never');
      // En milieu de phrase : « Dernière sauvegarde à l'instant », et non « À l'instant ».
      const ago = formatAgo(l.time);
      const when = ago.charAt(0).toLocaleLowerCase() + ago.slice(1);
      if (l.ok) return t('backup.last_ok', { when, count: l.copied, files: formatNumber(l.copied), size: formatSize(l.bytes) });
      if (l.error === 'backup_cancelled') return t('backup.last_cancelled', { when });
      if (l.error === 'backup_no_space') return t('backup.last_no_space', { when, need: formatSize(l.need), free: formatSize(l.free) });
      return t('backup.last_failed', { when, reason: t(`errors.${l.error}`) });
    };

    // Progression : textes et barre mis à jour sur place, sans redessiner le bouton Annuler (le focus et
    // Orca ne bougent pas pendant toute la copie).
    const progressText = (p) => (p.phase === 'check' ? t('backup.checking') : t('backup.copying', {
      pct: formatNumber(p.percent / 100, { style: 'percent' }), sent: formatSize(p.bytes), total: formatSize(p.total) })
      + (speedText(p.speed) ? ` · ${speedText(p.speed)} · ${etaText(p.eta)}` : ''));
    const updateRun = (p) => {
      const now = $('#bk-now', main);
      if (!now) return false;
      now.textContent = progressText(p);
      const bar = $('#bk-progress', main);
      if (p.phase === 'copy') bar.value = Math.round(p.percent); else bar.removeAttribute('value');
      $('#bk-file', main).textContent = p.file ?? '';
      return true;
    };

    const drawRun = () => {
      const c = st.config;
      const p = st.running;
      if (p && updateRun(p)) return;
      const ready = c.volume_uuid && c.folder;
      const l = st.last;
      render($('#bk-run', main), html`
        ${p ? html`
          <p class="backup__now" id="bk-now">${progressText(p)}</p>
          <progress class="backup__progress" id="bk-progress" max="100" ${p.phase === 'copy' ? html`value="${Math.round(p.percent)}"` : ''}
            aria-label="${t('backup.progress')}"></progress>
          <p class="row__hint backup__file" id="bk-file">${p.file ?? ''}</p>
          <div><button class="btn" type="button" id="bk-cancel">${t('backup.cancel')}</button></div>` : html`
          <p class="${l && !l.ok ? 'backup__bad' : ''}">${lastText(l)}</p>
          ${l?.ok && l.skipped?.length ? html`
            <details class="backup__skipped"><summary>${t('backup.skipped', { count: l.skipped.length })}</summary>
              <p class="row__hint">${t('backup.skipped_hint')}</p>
              <ul>${l.skipped.map((f) => html`<li>${f}</li>`)}</ul></details>` : ''}
          ${ready && !st.target.connected ? html`<p class="row__hint">${t('backup.plug_named', { name: label() })}</p>` : ''}
          ${ready && st.target.connected ? html`<p class="row__hint">${t('backup.free', { free: formatSize(st.target.free) })}</p>` : ''}
          <div><button class="btn btn--accent" type="button" id="bk-run-now" ${ready && st.target.connected ? '' : 'disabled'}>${t('backup.run_now')}</button></div>`}
        ${ready ? row('bk-auto', t('backup.auto'), t('backup.auto_hint'), switchCtl('bk-auto', c.auto)) : ''}
        ${ready ? row('bk-keep', t('backup.keep'), t('backup.keep_hint'),
          selectCtl('bk-keep', c.keep_versions ?? 0, [0, 1, 3, 10].map((n) => [n, n ? t('backup.keep_n', { count: n }) : t('backup.keep_none')]))) : ''}`);
    };

    const drawRestore = () => {
      const c = st.config;
      const tg = st.target;
      render($('#bk-restore', main), c.folder ? html`
        <p class="row__hint">${t('backup.restore_hint', { folder: c.folder })}</p>
        <div class="backup__actions">
          <button class="btn" type="button" id="bk-open" ${tg.connected ? '' : 'disabled'}>${icon('folder')}${t('backup.open')}</button>
        </div>
        ${tg.connected ? html`
          <p>${tg.versions ? t('backup.versions', { count: tg.versions, oldest: versionDate(tg.oldest) }) : t('backup.versions_none')}</p>
          ${tg.versions ? html`<div><button class="btn btn--danger" type="button" id="bk-clean" ${st.running ? 'disabled' : ''}>${t('backup.clean')}</button></div>` : ''}` : ''}`
        : html`<p class="row__hint">${t('backup.restore_none')}</p>`);
    };

    const draw = () => {
      drawWhere();
      drawRun();
      drawRestore();
      // Fin d'une sauvegarde lancée d'ici : bilan annoncé.
      if (wasRunning && !st.running) say(lastText(st.last));
      wasRunning = Boolean(st.running);
    };

    const load = async () => {
      try { st = await get('/backup'); draw(); } catch (e) { m.error(e); }
    };
    scope.on('backup.state', load);
    scope.on('storage.drives', () => { delete $('#bk-where', main).dataset.drawn; load(); });

    main.addEventListener('change', async (e) => {
      if (e.target.id === 'bk-volume') showFat();
      if (e.target.id === 'bk-keep') {
        try { st = await post('/backup/config', { ...st.config, keep_versions: Number(e.target.value) }); m.ok('backup.saved'); draw(); } catch (err) { m.error(err); load(); }
      }
      if (e.target.id === 'bk-auto') {
        try { st = await post('/backup/config', { ...st.config, auto: e.target.checked }); m.ok(e.target.checked ? 'backup.auto_on' : 'backup.auto_off'); draw(); } catch (err) { m.error(err); load(); }
      }
    });
    main.addEventListener('submit', async (e) => {
      if (e.target.id !== 'bk-form') return;
      e.preventDefault();
      const volume = $('#bk-volume', main).value;
      const folder = $('#bk-folder', main).value.trim();
      try {
        st = await post('/backup/config', { ...st.config, volume_uuid: volume, folder });
        delete $('#bk-where', main).dataset.drawn;
        m.ok('backup.saved');
        say(t('backup.saved'));
        draw();
      } catch (err) { m.error(err); say(t(err?.key ?? 'errors.internal')); }
    });
    main.addEventListener('click', async (e) => {
      const id = e.target.closest('button')?.id;
      try {
        if (id === 'bk-run-now') {
          st = await post('/backup/run');
          m.clear();
          say(t('backup.started'));
          draw();
          $('#bk-cancel', main)?.focus();
        } else if (id === 'bk-cancel') {
          await post('/backup/cancel');
        } else if (id === 'bk-open') {
          await post('/backup/open');
        } else if (id === 'bk-clean') {
          if (!(await askConfirm({ title: t('backup.clean_confirm'), text: t('backup.clean_confirm_text', { count: st.target.versions }), ok: t('backup.clean'), danger: true }))) return;
          st = await post('/backup/versions/clean');
          m.ok('backup.cleaned');
          say(t('backup.cleaned'));
          draw();
        }
      } catch (err) { m.error(err); say(t(err?.key ?? 'errors.internal')); }
    });

    await load();
  },
};
