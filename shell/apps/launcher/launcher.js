// Lanceur : recherche instantanée, catégories, navigation au clavier, épinglage au dock.
import { html, render, icon, $, $$ } from '../../core/dom.js';
import { t } from '../../core/i18n.js';
import * as shell from '../../core/shell.js';
import { get, post } from '../../core/api.js';
import { ensureApps, appIcon, launch, isPinned, togglePin, categoryOf, CATEGORIES, setDragApp, appMenuItems, orderApps, saveOrder } from '../shared/applications.js';
import { say } from '../../core/announce.js';
import * as store from '../../core/store.js';
import { bindContextMenu } from '../shared/menu.js';
import { fold } from '../../core/search.js';

// Recherche sans accents ni casse : « reglages » trouve « Réglages ».

function score(app, q) {
  if (!q) return 1;
  const name = fold(app.name);
  if (name.startsWith(q)) return 4;
  if (name.split(/\s+/).some((w) => w.startsWith(q))) return 3;
  if (name.includes(q)) return 2;
  const other = [app.generic_name, app.comment, ...(app.keywords ?? [])].map(fold).join(' ');
  return other.includes(q) ? 1 : 0;
}

export default {
  async mount(root, scope) {
    let category = 'all';
    let query = '';

    render(root, html`
      <main class="launcher" aria-labelledby="launcher-title">
        <h1 class="visually-hidden" id="launcher-title">${t('launcher.title')}</h1>
        <div class="launcher__search">
          ${icon('search')}
          <label class="visually-hidden" for="launcher-q">${t('launcher.search')}</label>
          <input id="launcher-q" type="search" placeholder="${t('launcher.search')}" autocomplete="off" spellcheck="false">
        </div>
        <div class="launcher__cats" role="radiogroup" aria-label="${t('launcher.categories')}" id="launcher-cats"></div>
        <ul class="launcher__grid" id="launcher-grid" role="list"></ul>
        <p class="visually-hidden" id="launcher-move-hint">${t('launcher.move_hint')}</p>
        <button class="launcher__ask" type="button" id="launcher-ask" hidden></button>
        <section class="launcher__zim" id="launcher-zim" hidden></section>
        <p class="launcher__count visually-hidden" id="launcher-count" aria-live="polite"></p>
      </main>`);

    const input = $('#launcher-q', root), grid = $('#launcher-grid', root), cats = $('#launcher-cats', root);
    let results = [];

    const visible = () => {
      const q = fold(query.trim());
      const apps = q ? allApps : orderApps(allApps); // recherche : par pertinence ; sinon, ordre choisi
      return apps
        .map((a) => [a, score(a, q)])
        .filter(([a, s]) => s > 0 && (q || category === 'all' || categoryOf(a) === category))
        .sort((x, y) => y[1] - x[1])
        .map(([a]) => a);
    };

    const renderCats = () => {
      const used = new Set(allApps.map(categoryOf));
      const items = [['all'], ...CATEGORIES.filter(([c]) => used.has(c))];
      render(cats, html`${items.map(([c]) => html`
        <button type="button" role="radio" class="launcher__cat" data-cat="${c}" aria-checked="${String(c === category)}"
          tabindex="${c === category ? 0 : -1}">${t(`category.${c}`)}</button>`)}`);
    };

    const renderGrid = () => {
      results = visible();
      render(grid, results.length ? html`${results.map((app, i) => html`
        <li class="launcher__item">
          <button class="launcher__app" type="button" data-index="${i}" data-id="${app.id}" draggable="true" aria-describedby="launcher-move-hint">
            ${appIcon(app, 'launcher__icon')}<span class="launcher__name">${app.name}</span>
          </button>
          <button class="launcher__pin" type="button" data-pin="${app.id}" aria-pressed="${String(isPinned(app.id))}"
            aria-label="${t(isPinned(app.id) ? 'launcher.unpin' : 'launcher.pin', { name: app.name })}"
            title="${t(isPinned(app.id) ? 'launcher.unpin' : 'launcher.pin', { name: app.name })}">${icon('pin')}</button>
        </li>`)}` : html`<li class="launcher__empty">${t('launcher.empty')}</li>`);
      $('#launcher-count', root).textContent = query ? t('launcher.results', { count: results.length }) : '';
      // Application déplacée au clavier : le focus la suit à sa nouvelle place.
      if (focusAfter) { grid.querySelector(`[data-id="${CSS.escape(focusAfter)}"]`)?.focus(); focusAfter = ''; }
      searchLibrary();
    };

    // Réorganisation du menu (sans recherche en cours) : id placé avant ou après l'application target.
    let focusAfter = '';
    const move = (id, targetId, after) => {
      if (id === targetId) return;
      const ids = orderApps(allApps).map((a) => a.id).filter((x) => x !== id);
      const at = ids.indexOf(targetId);
      if (at < 0) return;
      ids.splice(after ? at + 1 : at, 0, id);
      saveOrder(ids).catch(() => {});
      return ids.indexOf(id);
    };

    // Contenus hors ligne : titres et plein texte (après une courte pause de frappe).
    const zim = $('#launcher-zim', root);
    let hasBooks = false, zimTimer = 0, zimSeq = 0;
    const refreshBooks = () => get('/library').then((l) => { hasBooks = l.books.length > 0; }).catch(() => {});
    refreshBooks();
    scope.on('library.changed', (l) => { hasBooks = l.books.length > 0; });
    // Assistant : proposé dès qu'un modèle est installé.
    const askBtn = $('#launcher-ask', root);
    let canAsk = false;
    const refreshAssistant = (a) => { canAsk = Boolean(a?.model && a.engine_installed); };
    get('/assistant').then(refreshAssistant).catch(() => {});
    scope.on('assistant.changed', refreshAssistant);
    const ask = async () => {
      const q = query.trim();
      shell.close('launcher');
      await post('/assistant/ask', { message: q, sources: { zim: hasBooks } }).catch(() => {});
      shell.open('assistant');
    };
    askBtn.addEventListener('click', ask);
    const searchLibrary = () => {
      const q0 = query.trim();
      askBtn.hidden = !canAsk || q0.length < 3;
      if (!askBtn.hidden) render(askBtn, html`${icon('sparkle')}<span>${t('launcher.ask', { q: q0 })}</span>`);
      clearTimeout(zimTimer);
      const q = query.trim();
      if (!hasBooks || q.length < 3) { zim.hidden = true; render(zim, ''); return; }
      const mine = ++zimSeq;
      zimTimer = setTimeout(async () => {
        const found = await get(`/library/search?q=${encodeURIComponent(q)}`).catch(() => []);
        if (mine !== zimSeq) return;
        zim.hidden = found.length === 0;
        render(zim, found.length ? html`
          <h2 class="launcher__zim-title">${icon('book')}${t('launcher.in_library')}</h2>
          <ul role="list">${found.slice(0, 5).map((r) => html`
            <li><a class="launcher__zim-item" href="${r.url}" target="_blank" rel="noopener">
              <span class="launcher__zim-name">${r.title}</span><span class="launcher__zim-book">${r.book}</span>
            </a></li>`)}</ul>` : '');
      }, 300);
    };
    zim.addEventListener('click', (e) => { if (e.target.closest('a')) setTimeout(() => shell.close('launcher'), 50); });

    const open = async (app) => {
      shell.close('launcher');
      await launch(app).catch(() => {});
    };

    const reset = () => {
      query = '';
      input.value = '';
      category = 'all';
      renderCats();
      renderGrid();
      grid.scrollTop = 0;
      input.focus();
    };

    let allApps = await ensureApps();
    reset();
    scope.watch('apps', (apps) => { allApps = apps; renderCats(); renderGrid(); });
    // Réglages changés : la grille n'est redessinée que si l'épinglage ou l'ordre du menu ont changé (le
    // thème, le son… ne la concernent pas ; elle a beaucoup d'icônes).
    const gridKey = (s) => JSON.stringify([s?.pinned ?? [], s?.app_order ?? []]);
    let lastKey = gridKey(store.get('settings'));
    scope.watch('settings', (s) => {
      const key = gridKey(s);
      if (key === lastKey) return;
      lastKey = key;
      renderGrid();
    });

    input.addEventListener('input', () => { query = input.value; renderGrid(); });
    input.addEventListener('keydown', (e) => {
      if (e.key === 'Enter' && results[0]) {
        // Sinon, la touche « rebondit » sur le bouton qui récupère le focus et rouvre le lanceur.
        e.preventDefault();
        open(results[0]);
      } else if (e.key === 'Enter' && !askBtn.hidden) {
        e.preventDefault(); // aucune application : la question part à l'assistant
        ask();
      }
      if (e.key === 'ArrowDown') { e.preventDefault(); $('.launcher__app', grid)?.focus(); }
    });

    cats.addEventListener('click', (e) => {
      const btn = e.target.closest('[data-cat]');
      if (!btn) return;
      category = btn.dataset.cat;
      query = '';
      input.value = '';
      renderCats();
      renderGrid();
      $(`[data-cat="${category}"]`, cats)?.focus();
    });
    // Groupe de boutons radio : flèches gauche/droite.
    cats.addEventListener('keydown', (e) => {
      if (e.key !== 'ArrowRight' && e.key !== 'ArrowLeft') return;
      const btns = $$('[data-cat]', cats);
      const i = btns.indexOf(document.activeElement);
      const next = btns[(i + (e.key === 'ArrowRight' ? 1 : -1) + btns.length) % btns.length];
      next?.click();
    });

    grid.addEventListener('click', (e) => {
      const pin = e.target.closest('[data-pin]');
      if (pin) return void togglePin(pin.dataset.pin).catch(() => {});
      const btn = e.target.closest('[data-index]');
      if (btn) open(results[+btn.dataset.index]);
    });

    // Glisser une application sur le bureau y crée un raccourci ; la déposer sur une autre application du
    // menu la range à cette place. Clic droit ou touche Menu : actions.
    let dragId = '', movedHere = false;
    const clearDrop = () => $$('.launcher__item--drop', grid).forEach((li) => li.classList.remove('launcher__item--drop', 'launcher__item--after'));
    grid.addEventListener('dragstart', (e) => {
      const btn = e.target.closest('[data-index]');
      if (!btn) return;
      setDragApp(e, results[+btn.dataset.index]);
      e.dataTransfer.effectAllowed = 'copyMove';
      dragId = btn.dataset.id;
      movedHere = false;
    });
    grid.addEventListener('dragover', (e) => {
      const li = e.target.closest('.launcher__item');
      if (!dragId || query || !li) return;
      e.preventDefault();
      e.dataTransfer.dropEffect = 'move';
      const r = li.getBoundingClientRect();
      clearDrop();
      li.classList.add('launcher__item--drop');
      li.classList.toggle('launcher__item--after', e.clientX > r.left + r.width / 2);
    });
    grid.addEventListener('dragleave', (e) => { if (!grid.contains(e.relatedTarget)) clearDrop(); });
    grid.addEventListener('drop', (e) => {
      const li = e.target.closest('.launcher__item');
      const target = li?.querySelector('[data-id]')?.dataset.id;
      if (!dragId || query || !target) return;
      e.preventDefault();
      const r = li.getBoundingClientRect();
      move(dragId, target, e.clientX > r.left + r.width / 2);
      movedHere = true;
      clearDrop();
    });
    grid.addEventListener('dragend', (e) => {
      clearDrop();
      dragId = '';
      if (!movedHere && e.dataTransfer.dropEffect !== 'none') shell.close('launcher'); // déposée sur le bureau
    });
    bindContextMenu(grid, '[data-index]', (btn) => {
      const app = results[+btn.dataset.index];
      const ordered = (store.get('settings')?.app_order ?? []).length > 0;
      return app && { label: t('menu.app_label', { name: app.name }), items: [
        ...appMenuItems(app, { open: () => open(app) }),
        { label: t('launcher.move_first'), icon: 'chevron-left', action: () => { focusAfter = app.id; move(app.id, orderApps(allApps)[0].id, false); } },
        ...(ordered ? [{ label: t('launcher.order_reset'), icon: 'refresh', action: () => { saveOrder([]).catch(() => {}); say(t('launcher.order_reset_done')); } }] : []),
      ] };
    });

    // Grille : flèches pour se déplacer, Échap pour revenir à la recherche.
    grid.addEventListener('keydown', (e) => {
      const btns = $$('.launcher__app', grid);
      const i = btns.indexOf(document.activeElement);
      if (i < 0) return;
      const cols = Math.max(1, Math.round(grid.clientWidth / btns[0].parentElement.offsetWidth));
      const moves = { ArrowRight: 1, ArrowLeft: -1, ArrowDown: cols, ArrowUp: -cols };
      // Alt + flèches : l'application qui a le focus change de place (réorganisation au clavier).
      if (e.altKey && e.key in moves) {
        e.preventDefault();
        if (query) return;
        const j = Math.max(0, Math.min(results.length - 1, i + moves[e.key]));
        if (j === i) return;
        const app = results[i];
        focusAfter = app.id;
        move(app.id, results[j].id, j > i);
        say(t('launcher.moved', { name: app.name, pos: j + 1 }));
        return;
      }
      if (e.key in moves) {
        e.preventDefault();
        const j = i + moves[e.key];
        if (j < 0) input.focus();
        else btns[Math.min(j, btns.length - 1)]?.focus();
      }
    });

    // Échap ferme ; chaque ouverture repart d'une recherche vide.
    const onKey = (e) => { if (e.key === 'Escape') shell.close('launcher'); };
    addEventListener('keydown', onKey);
    scope.cleanup(() => removeEventListener('keydown', onKey));
    const onSurface = (e) => { if (e.detail.surface === 'launcher' && e.detail.open) reset(); };
    addEventListener('fx-surface', onSurface);
    scope.cleanup(() => removeEventListener('fx-surface', onSurface));
    if (shell.isNative) scope.cleanup(shell.fitSurface('launcher', root.querySelector('.launcher')));
  },
};
