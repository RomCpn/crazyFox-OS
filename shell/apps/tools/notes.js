// Notes : des notes en texte brut (pas de Markdown rendu, c'est voulu), rangées en fichiers .txt dans
// Documents/Notes par foxd (/api/notes) : visibles dans Thunar, ouvertes par l'éditeur de texte, emportées par la
// sauvegarde. La première ligne sert de titre et de nom de fichier. Enregistrement automatique après une courte
// pause de frappe ; la zone de texte n'est jamais redessinée pendant la saisie (le focus et la lecture d'Orca
// ne sautent pas) : la liste est mise à jour sur place. Annonces seulement pour les actions, pas pour
// l'enregistrement automatique (le texte « Enregistré » reste visible). Le texte en cours d'enregistrement est
// aussi gardé dans la mémoire locale (brouillon) : fenêtre fermée ou foxd absent, il est rendu à l'ouverture.
import { html, render, icon, $, focusSoon } from '../../core/dom.js';
import { t, formatTime, formatDateTime } from '../../core/i18n.js';
import { say } from '../../core/announce.js';
import { fold, debounce } from '../../core/search.js';
import { askConfirm } from '../shared/confirm.js';
import { get, post } from '../../core/api.js';
import { load, save, noticeOf, copyText } from './shared.js';

const LEGACY = 'notes'; // crazyfox.tools.notes : notes d'avant 0.2.28, rangées en fichiers à la première ouverture
const CURRENT = 'notes.current'; // fichier de la note ouverte à la dernière visite
const DRAFT = 'notes.draft'; // { id, text, modified } : texte pas encore confirmé par foxd
const SAVE_MS = 700; // pause de frappe avant l'enregistrement
const TITLE_MAX = 80;

/** Titre : première ligne non vide, raccourcie. */
const titleOf = (n) => {
  const line = n.text.split('\n').map((s) => s.trim()).find(Boolean) ?? '';
  return line.length > TITLE_MAX ? `${line.slice(0, TITLE_MAX - 1)}…` : line;
};
const shownTitle = (n) => titleOf(n) || t('tools.notes.untitled');

/** Date de modification : « Aujourd'hui à 14:32 », sinon la date seule. */
function whenOf(ms) {
  const d = new Date(ms), now = new Date();
  const time = formatTime(d);
  if (d.toDateString() === now.toDateString()) return t('tools.notes.today', { time });
  const date = formatDateTime(d, { dateStyle: 'medium' });
  return t('tools.notes.on_date', { date });
}

// Clé d'une note dans la page (son fichier, lui, change de nom avec le titre).
let seq = 0;
const newKey = () => `n${++seq}`;
/** Note de la page : id (nom du fichier, null avant le premier enregistrement), date du fichier (mtime). */
const fromFile = (f) => ({ key: newKey(), id: f.id, text: f.text, modified: f.modified, mtime: f.modified });

export default {
  async mount(el, scope) {
    let notes = [];
    let current = null;
    let query = '';
    let timer = 0; // enregistrement en attente (pause de frappe)
    let chain = Promise.resolve(); // enregistrements, un à la fois et dans l'ordre
    let failed = false; // dernier enregistrement refusé : message dit une seule fois

    const newest = () => [...notes].sort((a, b) => b.modified - a.modified)[0] ?? null;

    render(el, html`
      <p class="section-status" id="notes-msg"></p>
      <div class="notes">
        <section class="card notes__side" aria-labelledby="notes-list-h">
          <h2 class="tools__h2" id="notes-list-h">${t('tools.notes.list_title')}</h2>
          <button class="btn btn--accent notes__new" type="button" id="notes-new">${icon('plus')}${t('tools.notes.new')}</button>
          <div class="tools__field">
            <label class="tools__label" for="notes-q">${t('tools.notes.search')}</label>
            <input class="field tools__wide" id="notes-q" type="search" autocomplete="off" spellcheck="false">
          </div>
          <p class="row__hint" id="notes-count"></p>
          <ul class="plain notes__list" id="notes-list" aria-labelledby="notes-list-h"></ul>
        </section>
        <section class="card notes__editor" aria-labelledby="notes-ed-h">
          <h2 class="visually-hidden" id="notes-ed-h">${t('tools.notes.editor_title')}</h2>
          <div class="tools__field">
            <label class="tools__label" for="notes-text">${t('tools.notes.text')}</label>
            <textarea class="field tools__wide tools__area notes__area" id="notes-text" rows="14" aria-describedby="notes-hint"></textarea>
            <span class="row__hint" id="notes-hint">${t('tools.notes.hint')}</span>
          </div>
          <p class="notes__state" id="notes-state"></p>
          <div class="tools__actions notes__actions">
            <button class="btn" type="button" id="notes-copy">${icon('copy')}${t('tools.notes.copy')}</button>
            <button class="btn" type="button" id="notes-folder">${icon('folder')}${t('tools.notes.open_folder')}</button>
            <button class="btn btn--danger" type="button" id="notes-delete">${icon('trash')}${t('tools.notes.delete')}</button>
          </div>
          <p class="row__hint">${t('tools.notes.local')}</p>
        </section>
      </div>`);

    const msg = $('#notes-msg', el);
    const notice = noticeOf(msg);
    const area = $('#notes-text', el), list = $('#notes-list', el), state = $('#notes-state', el);
    const count = $('#notes-count', el), q = $('#notes-q', el);
    const showState = (n, key) => { if (n === current) state.textContent = key ? t(key) : ''; };

    /** Écriture d'une note par foxd (création, ou enregistrement : renommée si son titre change). */
    const write = async (n) => {
      const text = n.text;
      if (!n.id && !text.trim()) { save(DRAFT, null); return true; } // note vide : aucun fichier
      try {
        const f = n.id ? await post('/notes/save', { id: n.id, text, modified: n.mtime }) : await post('/notes', { text });
        n.id = f.id;
        n.mtime = f.modified;
        if (n === current) save(CURRENT, n.id);
        if (f.conflict) {
          notice('error', t('tools.notes.conflict', { name: f.id }));
          addMissing();
        }
        else if (failed) notice('', '');
        failed = false;
        if (n.text === text) { // rien tapé entre-temps : le brouillon n'a plus lieu d'être
          save(DRAFT, null);
          showState(n, 'tools.notes.saved');
        }
        return true;
      } catch (e) {
        showState(n, 'tools.notes.not_saved');
        if (!failed) notice('error', t(e?.key === 'errors.note_too_large' ? 'tools.notes.too_large' : 'tools.notes.save_failed'));
        failed = true;
        return false;
      }
    };
    /** Fichiers apparus ailleurs (version modifiée dans l'éditeur de texte) : ajoutés à la liste, rien d'autre ne change. */
    const addMissing = async () => {
      try {
        const files = (await get('/notes')).notes;
        const added = files.filter((f) => !notes.some((n) => n.id === f.id)).map(fromFile);
        if (!added.length || scope.disposed) return;
        notes.push(...added);
        drawList(); // la note ouverte y reste marquée ; la zone de texte n'est pas touchée
      } catch { /* liste relue à la prochaine ouverture */ }
    };
    /** Enregistrement mis à la suite des autres ; renvoie sa réussite. */
    const persist = (n = current) => {
      clearTimeout(timer);
      timer = 0;
      if (!n) return Promise.resolve(true);
      const p = chain.then(() => write(n));
      chain = p.catch(() => {});
      return p;
    };
    const flush = () => (timer ? persist() : chain);

    const visible = () => {
      const f = fold(query.trim());
      const sorted = [...notes].sort((a, b) => b.modified - a.modified);
      return f ? sorted.filter((n) => fold(n.text).includes(f)) : sorted;
    };

    const item = (n) => html`
      <li><button class="notes__item" type="button" data-key="${n.key}" aria-current="${n === current ? 'true' : 'false'}">
        <span class="notes__item-title">${shownTitle(n)}</span>
        <span class="notes__item-date">${whenOf(n.modified)}</span>
        <span class="visually-hidden notes__item-open"${n === current ? '' : ' hidden'}>${t('tools.notes.is_open')}</span>
      </button></li>`;

    /** Liste entière (ouverture, recherche, création, suppression) : jamais pendant la frappe. */
    const drawList = () => {
      const shown = visible();
      render(list, html`${shown.map(item)}`);
      count.textContent = query.trim()
        ? (shown.length ? t('tools.notes.found', { count: shown.length }) : t('tools.notes.none_found', { q: query.trim() }))
        : (notes.length ? t('tools.notes.count', { count: notes.length }) : t('tools.notes.empty'));
      return shown.length;
    };

    /** Note ouverte : seul endroit où la zone de texte change de valeur (jamais pendant la frappe). */
    const open = (n) => {
      flush();
      current = n;
      area.value = n?.text ?? '';
      save(CURRENT, n?.id ?? '');
      state.textContent = n?.id ? t('tools.notes.saved') : '';
      for (const b of list.querySelectorAll('.notes__item')) {
        const on = b.dataset.key === n?.key;
        b.setAttribute('aria-current', on ? 'true' : 'false');
        b.querySelector('.notes__item-open').hidden = !on;
      }
    };

    const create = (text = '') => {
      const n = { key: newKey(), id: null, text, modified: Date.now(), mtime: 0 };
      notes.push(n);
      return n;
    };

    // Frappe : la note change en mémoire (et dans le brouillon), la liste est retouchée sur place, l'écriture
    // attend une pause.
    area.addEventListener('input', () => {
      if (!current) {
        current = create(area.value);
        if (!query.trim()) drawList();
      }
      current.text = area.value;
      current.modified = Date.now();
      save(DRAFT, { id: current.id, text: current.text, modified: current.mtime });
      const b = list.querySelector(`.notes__item[data-key="${current.key}"]`);
      if (b) {
        const title = shownTitle(current);
        const tEl = b.querySelector('.notes__item-title'), dEl = b.querySelector('.notes__item-date');
        if (tEl.textContent !== title) tEl.textContent = title;
        const when = whenOf(current.modified);
        if (dEl.textContent !== when) dEl.textContent = when;
        const li = b.parentElement;
        if (li !== list.firstElementChild) list.prepend(li); // la plus récente en tête (le focus est dans la zone)
      }
      state.textContent = t('tools.notes.saving');
      clearTimeout(timer);
      const n = current;
      timer = setTimeout(() => persist(n), SAVE_MS);
    });
    area.addEventListener('blur', flush);

    $('#notes-new', el).addEventListener('click', () => {
      flush();
      // Une note vide déjà ouverte sert telle quelle (pas d'accumulation de notes vides).
      const n = current && !current.text.trim() ? current : create();
      if (query) { query = ''; q.value = ''; }
      open(n); // avant drawList : la liste marque la note ouverte
      drawList();
      say(t('tools.notes.created'));
      focusSoon(area, scope);
    });

    list.addEventListener('click', (e) => {
      const b = e.target.closest('.notes__item');
      const n = b && notes.find((x) => x.key === b.dataset.key);
      if (!n || n === current) return;
      open(n);
      say(t('tools.notes.opened', { title: shownTitle(n) }));
    });

    const runSearch = debounce(() => {
      if (scope.disposed) return;
      const found = drawList();
      say(query.trim() ? (found ? t('tools.notes.found', { count: found }) : t('tools.notes.none_found', { q: query.trim() })) : '');
    }, 250);
    q.addEventListener('input', () => { query = q.value; runSearch(); });

    $('#notes-copy', el).addEventListener('click', () => {
      if (current && current.text.trim()) copyText(current.text, notice);
      else notice('error', t('tools.notes.empty_note'));
    });

    $('#notes-folder', el).addEventListener('click', async () => {
      await flush();
      post('/notes/open-folder').catch(() => notice('error', t('tools.notes.folder_failed')));
    });

    $('#notes-delete', el).addEventListener('click', async () => {
      if (!current) { notice('error', t('tools.notes.nothing_open')); return; }
      const n = current;
      const ok = !n.text.trim() || await askConfirm({
        title: t('tools.notes.delete_title'),
        text: t('tools.notes.delete_text', { title: shownTitle(n) }),
        ok: t('tools.notes.delete'),
        danger: true,
      });
      if (!ok || scope.disposed) return;
      await flush();
      if (n.id) {
        try {
          await post('/notes/trash', { id: n.id });
        } catch (e) {
          if (e?.key !== 'errors.note_missing') { notice('error', t('tools.notes.delete_failed')); return; }
        }
      }
      if (load(DRAFT, null)?.id === n.id) save(DRAFT, null);
      notes = notes.filter((x) => x !== n);
      current = null;
      const next = visible()[0] ?? newest();
      drawList();
      open(next);
      if (n.text.trim()) notice('ok', t('tools.notes.deleted', { title: shownTitle(n) }));
    });

    // Fermeture de la fenêtre ou changement d'outil : ce qui attend part tout de suite (le brouillon reste
    // dans la mémoire locale si l'envoi n'aboutit pas).
    addEventListener('pagehide', flush);
    scope.cleanup(() => { flush(); removeEventListener('pagehide', flush); });

    // Notes d'avant 0.2.28 (mémoire du navigateur) : rangées en fichiers une fois, puis effacées.
    const legacy = load(LEGACY, null);
    if (Array.isArray(legacy)) {
      const kept = legacy.filter((n) => n && typeof n.text === 'string' && n.text.trim());
      try {
        if (kept.length) await post('/notes/import', { notes: kept.map((n) => ({ text: n.text, modified: Number(n.modified) || 0 })) });
        localStorage.removeItem(`crazyfox.tools.${LEGACY}`);
        if (kept.length) notice('ok', t('tools.notes.migrated', { count: kept.length }));
      } catch { /* réessayé à la prochaine ouverture */ }
    }

    try {
      notes = (await get('/notes')).notes.map(fromFile);
    } catch (e) {
      notice('error', t(e?.key ?? 'tools.notes.load_failed'));
    }
    if (scope.disposed) return;
    // Brouillon d'une session précédente (fenêtre fermée avant la fin de l'enregistrement) : rendu à sa note.
    const draft = load(DRAFT, null);
    if (draft && typeof draft.text === 'string') {
      let n = draft.id && notes.find((x) => x.id === draft.id);
      if (!n) n = create();
      if (n.text !== draft.text) {
        Object.assign(n, { id: draft.id || n.id, text: draft.text, mtime: Number(draft.modified) || n.mtime, modified: Date.now() });
        persist(n);
      } else save(DRAFT, null);
    }
    current = notes.find((n) => n.id && n.id === load(CURRENT, '')) ?? newest();
    drawList();
    open(current);
  },
};
