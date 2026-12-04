// Photo des comptes : affichage (photo ou initiale) et recadrage d'une image choisie, en PNG carrée de 256 px.
import { html, render, icon, $ } from '../../core/dom.js';
import { t } from '../../core/i18n.js';
import { get } from '../../core/api.js';

const SIZE = 256;
// Avatars dessinés proposés (shell/assets/fox/avatars, licence de la mascotte).
const PRESETS = ['fox', 'wolf', 'dog', 'fish'];

/** Avatar d'un compte : la photo (src) si elle existe, sinon l'initiale. Décoratif (le nom est écrit à côté). */
export function userAvatar(u, src) {
  const initial = (u.full_name || u.name || '?')[0].toUpperCase();
  return u.avatar
    ? html`<img class="user__avatar user__avatar--photo" src="${src}" alt="" aria-hidden="true">`
    : html`<span class="user__avatar" aria-hidden="true">${initial}</span>`;
}

/**
 * Recadrage dans une boîte de dialogue : choisir une image, zoomer (curseur, + et -), déplacer (souris,
 * doigt ou flèches du clavier). onSave(base64 | '') : '' retire la photo. Renvoie quand la boîte est ouverte.
 */
export function cropAvatar(dialog, u, onSave) {
  const name = u.full_name || u.name;
  render(dialog, html`
    <form method="dialog" class="users-form avatar-form">
      <h2 id="st-dialog-title">${t('avatar.title', { name })}</h2>
      <fieldset class="avatar-form__presets">
        <legend class="settings__label">${t('avatar.presets')}</legend>
        <div class="avatar-form__grid">
          ${PRESETS.map((n) => html`<button class="avatar-form__choice" type="button" data-src="assets/fox/avatars/${n}.png" aria-label="${t(`avatar.preset_${n}`)}">
            <img src="assets/fox/avatars/${n}.png" alt="" width="56" height="56"></button>`)}
        </div>
      </fieldset>
      <fieldset class="avatar-form__presets" id="av-mine" hidden>
        <legend class="settings__label">${t('avatar.my_images')}</legend>
        <div class="avatar-form__grid" id="av-mine-grid"></div>
      </fieldset>
      <label class="btn avatar-form__pick">${icon('plus')}<span>${t('avatar.choose')}</span>
        <input type="file" accept="image/png,image/jpeg,image/webp,image/gif" class="visually-hidden" id="av-file">
      </label>
      <canvas class="avatar-form__canvas" id="av-canvas" width="${SIZE}" height="${SIZE}" tabindex="0"
        role="img" aria-label="${t('avatar.canvas')}" aria-describedby="av-help"></canvas>
      <p class="row__hint" id="av-help">${t('avatar.help')}</p>
      <div class="row">
        <label class="row__label" for="av-zoom">${t('avatar.zoom')}</label>
        <input class="range settings__range" id="av-zoom" type="range" min="1" max="4" step="0.05" value="1" disabled>
      </div>
      <p class="dialog-error" role="alert"></p>
      <div class="confirm__actions">
        ${u.avatar ? html`<button class="btn btn--ghost" type="button" id="av-remove">${t('avatar.remove')}</button>` : ''}
        <button class="btn" value="cancel">${t('common.cancel')}</button>
        <button class="btn btn--accent" type="button" id="av-save" disabled>${t('common.save')}</button>
      </div>
    </form>`);
  const canvas = $('#av-canvas', dialog), ctx = canvas.getContext('2d'), zoomEl = $('#av-zoom', dialog);
  const err = $('.dialog-error', dialog);
  let img = null, zoom = 1, ox = 0, oy = 0;

  const base = () => Math.max(SIZE / img.width, SIZE / img.height); // l'image couvre tout le carré
  const clamp = () => { // jamais de bord vide dans le carré
    const s = base() * zoom, mx = Math.max(0, (img.width * s - SIZE) / 2), my = Math.max(0, (img.height * s - SIZE) / 2);
    ox = Math.min(mx, Math.max(-mx, ox));
    oy = Math.min(my, Math.max(-my, oy));
  };
  const draw = () => {
    ctx.clearRect(0, 0, SIZE, SIZE);
    if (!img) return;
    clamp();
    const s = base() * zoom, w = img.width * s, h = img.height * s;
    ctx.drawImage(img, (SIZE - w) / 2 + ox, (SIZE - h) / 2 + oy, w, h);
  };
  const setZoom = (z) => { zoom = Math.min(4, Math.max(1, z)); zoomEl.value = zoom; draw(); };

  // Image choisie (fichier, avatar proposé ou image du dossier Images) : chargée dans le recadrage.
  const load = (url) => {
    const next = new Image();
    next.onload = () => {
      img = next; zoom = 1; ox = 0; oy = 0;
      if (!url.startsWith('blob:')) dialog.querySelector('#av-file').value = '';
      zoomEl.disabled = false; zoomEl.value = 1;
      $('#av-save', dialog).disabled = false;
      err.textContent = '';
      draw();
      canvas.focus();
    };
    next.onerror = () => { err.textContent = t('avatar.bad_image'); };
    next.src = url;
  };
  $('#av-file', dialog).addEventListener('change', (e) => {
    const file = e.target.files?.[0];
    if (file) load(URL.createObjectURL(file));
  });
  $('.avatar-form', dialog).addEventListener('click', (e) => {
    const choice = e.target.closest('[data-src]');
    if (!choice) return;
    dialog.querySelectorAll('[data-src]').forEach((b) => b.setAttribute('aria-pressed', String(b === choice)));
    load(choice.dataset.src);
  });
  // Les images de l'utilisateur (Images, Téléchargements), les 8 plus récentes.
  get('/wallpaper/images').then((list) => {
    const mine = list.slice(0, 8);
    if (!mine.length) return;
    render($('#av-mine-grid', dialog), html`${mine.map((im) => html`
      <button class="avatar-form__choice" type="button" data-src="/api/wallpaper/image?path=${encodeURIComponent(im.path)}" aria-label="${im.name}">
        <img src="/api/wallpaper/image?path=${encodeURIComponent(im.path)}" alt="" width="56" height="56" loading="lazy"></button>`)}`);
    $('#av-mine', dialog).hidden = false;
  }).catch(() => {});
  zoomEl.addEventListener('input', () => setZoom(+zoomEl.value));
  canvas.addEventListener('keydown', (e) => {
    if (!img) return;
    const step = e.shiftKey ? 40 : 10;
    const moves = { ArrowLeft: [step, 0], ArrowRight: [-step, 0], ArrowUp: [0, step], ArrowDown: [0, -step] };
    if (moves[e.key]) { ox += moves[e.key][0]; oy += moves[e.key][1]; draw(); e.preventDefault(); }
    else if (e.key === '+' || e.key === '=') { setZoom(zoom + 0.1); e.preventDefault(); }
    else if (e.key === '-') { setZoom(zoom - 0.1); e.preventDefault(); }
  });
  let drag = null;
  canvas.addEventListener('pointerdown', (e) => { if (img) { drag = { x: e.clientX, y: e.clientY }; canvas.setPointerCapture(e.pointerId); } });
  canvas.addEventListener('pointermove', (e) => {
    if (!drag) return;
    const k = SIZE / canvas.getBoundingClientRect().width; // le carré peut être affiché plus petit
    ox += (e.clientX - drag.x) * k; oy += (e.clientY - drag.y) * k;
    drag = { x: e.clientX, y: e.clientY };
    draw();
  });
  canvas.addEventListener('pointerup', () => { drag = null; });
  canvas.addEventListener('wheel', (e) => { if (img) { setZoom(zoom - Math.sign(e.deltaY) * 0.1); e.preventDefault(); } }, { passive: false });

  const finish = async (data) => {
    try { await onSave(data); dialog.close(); } catch (e) { err.textContent = t(e?.key ?? 'errors.internal'); }
  };
  $('#av-save', dialog).addEventListener('click', () => finish(canvas.toDataURL('image/png').split(',')[1]));
  $('#av-remove', dialog)?.addEventListener('click', () => finish(''));
  dialog.showModal();
  $('#av-file', dialog).closest('label').focus?.();
}
