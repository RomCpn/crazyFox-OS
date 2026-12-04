// Réglages > Stockage : clés et disques branchés, et leur formatage (foxd : UDisks). La liste suit les
// branchements (« storage.drives ») ; le formatage efface tout, après confirmation avec le nom et la taille.
import { html, render, icon, $ } from '../../../core/dom.js';
import { t, formatSize } from '../../../core/i18n.js';
import { get, post } from '../../../core/api.js';
import { say } from '../../../core/announce.js';

/** Systèmes de fichiers proposés, dans l'ordre : le premier est choisi par défaut. */
const FORMATS = ['exfat', 'vfat', 'ext4'];
const LABEL_MAX = { exfat: 15, vfat: 11, ext4: 16 };

/** Nom lisible d'un système de fichiers. */
export const fsName = (fs) => ({ vfat: 'FAT32', exfat: 'exFAT', ext4: 'ext4', ntfs: 'NTFS', btrfs: 'Btrfs' }[fs] ?? fs ?? '');

/** Nom affiché d'un disque : nom de son premier volume, sinon son modèle. */
export const driveLabel = (d) => d.volumes.find((v) => v.label)?.label || d.name || formatSize(d.size);

/**
 * Monte la carte dans box ; m : zone de message de la section (statusOf). Renvoie de quoi la recharger.
 */
export async function mountDrives(box, scope, m) {
  let st = { drives: [], formatting: '' };

  const draw = () => {
    render(box, html`
      <div class="card">
        <h3 class="settings__label">${t('drives.title')}</h3>
        ${st.drives.length ? html`
          <ul class="device-list" role="list">${st.drives.map((d) => html`
            <li class="device">
              <span class="device__icon">${icon('usb')}</span>
              <span class="device__name">${driveLabel(d)} - ${formatSize(d.size)}
                <span class="row__hint">${d.name}${d.volumes.map((v) => html` · ${v.label || t('drives.no_label')} (${fsName(v.fs_type)})`)}</span>
                ${st.formatting === d.id ? html`<span class="row__hint">${t('drives.formatting')}</span>` : ''}
              </span>
              <span class="device__actions">
                <button class="btn" type="button" data-format="${d.id}" ${st.formatting ? 'disabled' : ''}
                  aria-label="${t('drives.format_name', { name: driveLabel(d), size: formatSize(d.size) })}">${t('drives.format')}</button>
              </span>
            </li>`)}
          </ul>` : html`<p class="row__hint">${t('drives.none')}</p>`}
      </div>`);
  };

  const load = async () => {
    try { st = await get('/storage/drives'); draw(); } catch (e) { m.error(e); }
  };
  scope.on('storage.drives', load);

  // Boîte de formatage : nom, usage (système de fichiers), avertissement ; résout { fs, label } ou null.
  const ask = (d) => new Promise((resolve) => {
    const dialog = document.createElement('dialog');
    dialog.className = 'confirm drives-dialog';
    dialog.setAttribute('aria-labelledby', 'drv-title');
    const name = driveLabel(d);
    render(dialog, html`
      <form method="dialog">
        <h2 id="drv-title">${t('drives.dialog_title', { name })}</h2>
        <p class="drives__warn">${icon('alert')}<span>${t('drives.warning', { name, size: formatSize(d.size) })}</span></p>
        <fieldset class="choice-list" aria-describedby="drv-fs-hint">
          <legend class="settings__label">${t('drives.use')}</legend>
          ${FORMATS.map((fs, i) => html`
            <label class="choice"><input type="radio" name="fs" value="${fs}" ${i === 0 ? 'checked' : ''}>
              <span><span>${t(`drives.fs_${fs}`)}</span><span class="row__hint">${t(`drives.fs_${fs}_hint`)}</span></span></label>`)}
        </fieldset>
        <p class="row__hint" id="drv-fs-hint">${t('drives.fs_hint')}</p>
        <label class="settings__label" for="drv-label">${t('drives.label')}</label>
        <input class="field" id="drv-label" type="text" autocomplete="off" spellcheck="false" maxlength="${LABEL_MAX.exfat}"
          value="${(d.volumes.find((v) => v.label)?.label ?? '').slice(0, LABEL_MAX.exfat)}">
        <div class="confirm__actions">
          <button class="btn" value="no">${t('common.cancel')}</button>
          <button class="btn btn--danger" value="yes">${t('drives.confirm')}</button>
        </div>
      </form>`);
    document.body.append(dialog);
    const label = $('#drv-label', dialog);
    dialog.addEventListener('change', (e) => {
      if (e.target.name !== 'fs') return;
      label.maxLength = LABEL_MAX[e.target.value];
      label.value = label.value.slice(0, label.maxLength);
    });
    dialog.addEventListener('close', () => {
      const fs = dialog.querySelector('input[name="fs"]:checked').value;
      resolve(dialog.returnValue === 'yes' ? { fs, label: label.value.trim() } : null);
      dialog.remove();
    }, { once: true });
    dialog.showModal();
    dialog.querySelector('button[value="no"]').focus(); // action destructrice : Annuler par défaut
  });

  box.addEventListener('click', async (e) => {
    const btn = e.target.closest('[data-format]');
    const d = btn && st.drives.find((x) => x.id === btn.dataset.format);
    if (!d) return;
    const choice = await ask(d);
    if (!choice) { btn.focus(); return; }
    const name = driveLabel(d);
    m.set('', 'drives.formatting_name', { name });
    say(t('drives.formatting_name', { name }));
    try {
      const v = await post('/storage/format', { id: d.id, fs: choice.fs, label: choice.label });
      m.ok('drives.done', { name: v.label || name, fs: fsName(v.fs_type) });
      say(t('drives.done', { name: v.label || name, fs: fsName(v.fs_type) }));
    } catch (err) {
      m.error(err);
      say(t(err?.key ?? 'errors.internal'));
    }
    load();
  });

  await load();
  return { load };
}
