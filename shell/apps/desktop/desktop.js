// Bureau : fond d'écran, horloge, salutation, renard et raccourcis (glissés depuis le menu des applications, ou
// raccourcis personnels créés dans Réglages > Raccourcis).
import { html, render, icon, $ } from '../../core/dom.js';
import { saveSettings } from '../../core/settings.js';
import { isLive } from '../../core/api.js';
import { ensureApps, appIcon, launchTracker, dragApp, appMenuItems, askInstall } from '../shared/applications.js';
import { bindContextMenu, openMenu } from '../shared/menu.js';
import { t, formatTime, formatDate } from '../../core/i18n.js';
import { everyMinute } from '../../core/apps.js';
import * as shell from '../../core/shell.js';
import * as store from '../../core/store.js';

const greeting = (h) =>
  h >= 5 && h < 12 ? 'desktop.greeting_morning'
    : h >= 12 && h < 18 ? 'desktop.greeting_afternoon'
      : h >= 18 && h < 23 ? 'desktop.greeting_evening' : 'desktop.greeting_night';

export default {
  mount(root, scope) {
    render(root, html`
      <main class="desktop">
        <h1 class="visually-hidden">${t('desktop.title')}</h1>
        <div class="desktop__clock">
          <p class="desktop__time" id="dt-time"></p>
          <p class="desktop__date" id="dt-date"></p>
          <p class="desktop__greeting" id="dt-greeting"></p>
        </div>
        <ul class="desktop__shortcuts" id="dt-shortcuts" role="list" aria-label="${t('desktop.shortcuts')}"></ul>
      </main>`);

    everyMinute(scope, (now) => {
      $('#dt-time', root).textContent = formatTime(now);
      $('#dt-date', root).textContent = formatDate(now);
      $('#dt-greeting', root).textContent = t(greeting(now.getHours()));
    });


    // Clic : le renard s'anime puis « parle » (le saut ne rend pas bien sur le bureau).

    // Raccourcis : applications posées sur le bureau (réglage « desktop »), chacune dans une case de grille
    // comptée depuis le coin haut droit (réglage « desktop_pos ») : la place tient si la résolution change.
    const list = $('#dt-shortcuts', root);
    let apps = [];
    const settings = () => store.get('settings') ?? {};
    const rem = () => parseFloat(getComputedStyle(document.documentElement).fontSize) || 16;
    const cellW = () => 7 * rem(), cellH = () => 7 * rem();
    const grid = () => {
      const r = list.getBoundingClientRect();
      return { r, cols: Math.max(1, Math.floor(r.width / cellW())), rows: Math.max(1, Math.floor(r.height / cellH())) };
    };
    const key = (c) => `${c[0]},${c[1]}`;
    // Cases de tous les raccourcis : celle mémorisée si libre et visible, sinon la première libre
    // (colonne par colonne, depuis la droite).
    const layout = () => {
      const { cols, rows } = grid();
      const pos = settings().desktop_pos ?? {};
      const taken = new Set(), out = new Map();
      const items = (settings().desktop ?? []).map((id) => apps.find((a) => a.id === id)).filter(Boolean);
      for (const app of items) {
        const c = pos[app.id];
        if (c && c[0] < cols && c[1] < rows && !taken.has(key(c))) { out.set(app.id, c); taken.add(key(c)); }
      }
      for (const app of items) {
        if (out.has(app.id)) continue;
        for (let i = 0; i < cols * rows; i++) {
          const c = [Math.floor(i / rows), i % rows];
          if (!taken.has(key(c))) { out.set(app.id, c); taken.add(key(c)); break; }
        }
      }
      return { items, cells: out };
    };
    const place = (el, c) => {
      el.style.right = `${c[0] * cellW()}px`;
      el.style.top = `${c[1] * cellH()}px`;
    };
    // Lancement en cours : l'icône rebondit, comme dans la barre (launchTracker).
    const launching = launchTracker(scope, (id) => list.querySelector(`[data-id="${CSS.escape(id)}"]`));
    const draw = () => {
      const { items, cells } = layout();
      render(list, html`${items.filter((app) => cells.has(app.id)).map((app) => html`
        <li class="desktop__shortcut-slot" data-slot="${app.id}">
          <button class="desktop__shortcut${launching.has(app.id) ? ' is-launching' : ''}" type="button" data-id="${app.id}"
            aria-busy="${launching.has(app.id)}" title="${t('desktop.shortcut_hint')}">
            ${appIcon(app, 'desktop__shortcut-icon')}<span class="desktop__shortcut-name">${app.name}</span>
          </button></li>`)}`);
      for (const li of list.children) place(li, cells.get(li.dataset.slot));
    };
    ensureApps().then((a) => { apps = a; draw(); });
    scope.watch('apps', (a) => { apps = a; draw(); });
    scope.watch('settings', draw);
    addEventListener('resize', draw);
    scope.cleanup(() => removeEventListener('resize', draw));
    const appOf = (el) => apps.find((a) => a.id === el.dataset.id);
    const start = (app) => launching.start(app);

    // Case sous un point de l'écran (bornée à la grille).
    const cellAt = (x, y) => {
      const { r, cols, rows } = grid();
      return [Math.min(cols - 1, Math.max(0, Math.floor((r.right - x) / cellW()))),
        Math.min(rows - 1, Math.max(0, Math.floor((y - r.top) / cellH())))];
    };
    // Pose id dans la case c ; si elle est prise, l'occupant prend l'ancienne case de id (échange).
    const moveTo = (id, c) => {
      const { cells } = layout();
      const pos = Object.fromEntries(cells);
      const from = pos[id];
      const other = Object.keys(pos).find((k) => k !== id && key(pos[k]) === key(c));
      if (other) {
        if (from) pos[other] = from;
        else delete pos[other];
      }
      pos[id] = c;
      return pos;
    };

    // Déplacer un raccourci : glisser à la souris (au-delà de 6 px, sinon c'est un clic).
    let drag = null, suppressClick = false;
    list.addEventListener('pointerdown', (e) => {
      const btn = e.target.closest('[data-id]');
      if (!btn || e.button !== 0) return;
      const li = btn.parentElement;
      drag = { id: btn.dataset.id, li, x: e.clientX, y: e.clientY, right: parseFloat(li.style.right), top: parseFloat(li.style.top), moved: false };
      btn.setPointerCapture(e.pointerId);
    });
    list.addEventListener('pointermove', (e) => {
      if (!drag) return;
      const dx = e.clientX - drag.x, dy = e.clientY - drag.y;
      if (!drag.moved && Math.hypot(dx, dy) < 6) return;
      drag.moved = true;
      drag.li.classList.add('is-dragging');
      drag.li.style.right = `${drag.right - dx}px`;
      drag.li.style.top = `${drag.top + dy}px`;
    });
    const endDrag = (e) => {
      if (!drag) return;
      const d = drag;
      drag = null;
      d.li.classList.remove('is-dragging');
      if (!d.moved) return;
      suppressClick = true;
      setTimeout(() => { suppressClick = false; });
      const pos = moveTo(d.id, cellAt(e.clientX, e.clientY));
      saveSettings({ desktop_pos: pos }).then(draw, draw);
    };
    list.addEventListener('pointerup', endDrag);
    list.addEventListener('pointercancel', (e) => { if (drag) { drag.moved = false; endDrag(e); draw(); } });

    list.addEventListener('click', (e) => {
      if (suppressClick) return;
      const btn = e.target.closest('[data-id]');
      const app = btn && appOf(btn);
      if (app) start(app);
    });
    bindContextMenu(list, '[data-id]', (btn) => {
      const app = appOf(btn);
      return app && { label: t('menu.app_label', { name: app.name }), items: appMenuItems(app, { open: () => start(app) }) };
    });
    // Clic droit ailleurs sur le bureau : nouveau raccourci (le bureau ne prend pas le focus clavier : au clavier,
    // c'est Réglages > Raccourcis).
    list.addEventListener('contextmenu', (e) => e.stopPropagation());

    // Dépôt d'une application glissée depuis le menu (le contenu n'est lisible qu'au dépôt) :
    // le raccourci prend la case visée.
    const main = $('.desktop', root);
    main.addEventListener('contextmenu', (e) => {
      if (e.target.closest('.desktop__install')) return;
      e.preventDefault();
      openMenu({ x: e.clientX, y: e.clientY, label: t('desktop.title'), items: [
        { label: t('links.new'), icon: 'plus', action: () => shell.open('settings#shortcuts') }] });
    });
    const accepts = (e) => [...(e.dataTransfer?.types ?? [])].includes('text/plain');
    main.addEventListener('dragover', (e) => {
      if (!accepts(e)) return;
      e.preventDefault();
      e.dataTransfer.dropEffect = 'copy';
      main.classList.add('is-drop');
    });
    main.addEventListener('dragleave', (e) => { if (e.target === main) main.classList.remove('is-drop'); });
    main.addEventListener('drop', (e) => {
      main.classList.remove('is-drop');
      const id = dragApp(e);
      if (!id) return;
      e.preventDefault();
      const items = settings().desktop ?? [];
      const pos = moveTo(id, cellAt(e.clientX, e.clientY));
      saveSettings({ desktop: items.includes(id) ? items : [...items, id], desktop_pos: pos }).catch(() => {});
    });

    // Session live (clé USB) : invitation à installer CrazyFox.
    isLive().then((live) => {
      if (!live) return;
      const box = document.createElement('div');
      box.className = 'desktop__install';
      render(box, html`<p>${t('desktop.install_hint')}</p>
        <button class="btn btn--accent" type="button">${icon('download')}<span>${t('desktop.install')}</span></button>`);
      box.querySelector('button').addEventListener('click', askInstall);
      $('.desktop', root).append(box);
    }).catch(() => {});

    // Agent polkit (foxd) : une action demande le mot de passe d'un administrateur.
    if (shell.isNative) scope.on('auth.request', () => shell.open('auth'));

    // Premier démarrage : l'accueil guide les premiers réglages.
    if (shell.isNative && store.get('settings')?.welcome_done === false) shell.open('welcome');

    // Un clic sur le bureau ferme les panneaux ouverts (le bureau ne prend pas le focus clavier,
    // foxshell ne peut donc pas s'appuyer sur la perte de focus du panneau).
    if (shell.isNative) {
      root.addEventListener('pointerdown', () => {
        shell.close('control-center');
        shell.close('launcher');
      });
    }
  },
};
