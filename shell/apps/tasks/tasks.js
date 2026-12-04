// Gestionnaire de tâches (surface « tasks », Ctrl+Maj+Échap) : mémoire et processeur de l'ordinateur,
// applications et programmes de l'utilisateur, arrêt d'une application qui ne répond plus (foxd, module
// tasks : fermeture demandée, puis forcée après 3 s).
// La liste est redemandée toutes les 2 s tant que la fenêtre est ouverte (foxshell la détruit à la
// fermeture). Les lignes sont mises à jour sur place : le focus et la lecture d'Orca ne sautent pas, et
// l'ordre ne change pas pendant que le focus est dans le tableau.
import { html, render, icon, $, $$ } from '../../core/dom.js';
import { t, formatSize, formatNumber } from '../../core/i18n.js';
import { statusOf, statusBox } from '../../core/status.js';
import { get, post } from '../../core/api.js';
import { say } from '../../core/announce.js';
import { appIcon, letterIcon } from '../shared/applications.js';
import { askConfirm } from '../shared/confirm.js';

const REFRESH_MS = 2000;
// Attente de mémoire (pour cent du temps sur 10 s) à partir de laquelle l'ordinateur rame visiblement.
const PRESSURE_ALERT = 10;

const percent = (v) => formatNumber(v / 100, { style: 'percent', maximumFractionDigits: v > 0 && v < 10 ? 1 : 0 });

/** Nom affiché d'une ligne. */
export const nameOf = (g) => (g.kind === 'system' ? t('tasks.system') : g.name_key ? t(g.name_key) : g.name);

/** Ordre du tableau : mémoire ou processeur décroissants, nom alphabétique ; le système toujours après. */
export function sortGroups(groups, key) {
  const by = {
    mem: (a, b) => b.mem - a.mem,
    cpu: (a, b) => b.cpu - a.cpu || b.mem - a.mem,
    name: (a, b) => nameOf(a).localeCompare(nameOf(b)),
  }[key];
  return [...groups].sort((a, b) => (a.kind === 'system') - (b.kind === 'system') || by(a, b));
}

export default {
  async mount(root, scope) {
    let snap = null;
    let sortKey = 'mem';
    let alerted = false;
    let ending = null; // ligne en cours d'arrêt (id)
    const rows = new Map(); // id → <tr>

    render(root, html`
      <div class="tm app-page">
        <a class="skip-link" href="#tm-list-h">${t('tasks.skip_to_list')}</a>
        <main class="app-page__main" id="tm-main" tabindex="-1">
          <h1 class="app-page__title">${icon('activity')}${t('tasks.title')}</h1>
          ${statusBox('tm-status')}
          <section class="card tm__summary" aria-labelledby="tm-sum-h">
            <h2 class="visually-hidden" id="tm-sum-h">${t('tasks.summary')}</h2>
            <div class="tm__gauges" id="tm-gauges"></div>
            <p class="tm__alert" id="tm-alert" hidden>${icon('alert')}<span>${t('tasks.pressure_alert')}</span></p>
          </section>
          <section class="card tm__list" aria-labelledby="tm-list-h">
            <h2 id="tm-list-h" tabindex="-1">${t('tasks.list_title')}</h2>
            <p class="row__hint">${t('tasks.list_hint')}</p>
            <div class="tm__table-wrap">
              <table class="data-table tm__table">
                <thead><tr>
                  <th scope="col" data-col="name"><button class="tm__sort" type="button" data-sort="name">${t('tasks.col_name')}</button></th>
                  <th scope="col" class="tm__num" data-col="mem"><button class="tm__sort" type="button" data-sort="mem">${t('tasks.col_mem')}</button></th>
                  <th scope="col" class="tm__num" data-col="cpu"><button class="tm__sort" type="button" data-sort="cpu">${t('tasks.col_cpu')}</button></th>
                  <th scope="col"><span class="visually-hidden">${t('tasks.col_action')}</span></th>
                </tr></thead>
                <tbody id="tm-rows"></tbody>
              </table>
            </div>
          </section>
        </main>
      </div>`);

    const box = statusOf($('#tm-status', root));
    const tbody = $('#tm-rows', root);

    const drawGauges = () => {
      const used = snap.mem_total ? (snap.mem_used / snap.mem_total) * 100 : 0;
      const gauge = (id, label, value, text) => html`
        <div class="tm__gauge">
          <span class="tm__gauge-label" id="${id}">${label}</span>
          <span class="tm__gauge-value">${text}</span>
          <meter class="tm__meter" min="0" max="100" low="70" high="90" optimum="0" value="${Math.round(value)}" aria-hidden="true"></meter>
        </div>`;
      render($('#tm-gauges', root), html`
        ${gauge('tm-mem', t('tasks.memory'), used, t('tasks.memory_value', { used: formatSize(snap.mem_used), total: formatSize(snap.mem_total), percent: percent(used) }))}
        ${gauge('tm-cpu', t('tasks.cpu'), snap.cpu, t('tasks.cpu_value', { percent: percent(snap.cpu), count: snap.cores }))}
        ${snap.swap_total > 0 ? gauge('tm-swap', t('tasks.swap'), (snap.swap_used / snap.swap_total) * 100,
          t('tasks.swap_value', { used: formatSize(snap.swap_used), total: formatSize(snap.swap_total) })) : ''}`);
      // Mémoire saturée : prévenir une fois (et à nouveau si elle revient après être redescendue).
      const short = snap.pressure >= PRESSURE_ALERT || used >= 95;
      $('#tm-alert', root).hidden = !short;
      if (short && !alerted) say(t('tasks.pressure_alert'));
      alerted = short;
    };

    const hintOf = (g) => {
      if (g.kind === 'system') return t('tasks.system_hint');
      // Ligne de commande raccourcie, la même à l'écran et pour le lecteur d'écran.
      const detail = g.detail?.length > 90 ? `${g.detail.slice(0, 90)}…` : g.detail;
      if (g.kind === 'background') return detail ? t('tasks.background_detail', { detail }) : t('tasks.background');
      return g.count > 1 ? t('tasks.processes', { count: g.count }) : '';
    };
    const iconOf = (g) => {
      if (g.kind === 'system') return html`<span class="app-icon app-icon--virtual">${icon('monitor')}</span>`;
      if (g.kind === 'app') return appIcon({ id: g.app_id, name: g.name, has_icon: g.has_icon });
      return letterIcon(nameOf(g), g.name);
    };

    const newRow = (g) => {
      const tpl = document.createElement('template');
      tpl.innerHTML = String(html`
        <tr data-id="${g.id}">
          <th scope="row" class="tm__name">
            <span class="tm__app">${iconOf(g)}<span class="tm__label"><span class="tm__app-name">${nameOf(g)}</span>
              <span class="row__hint tm__hint"></span></span></span>
          </th>
          <td class="tm__num tm__mem"></td>
          <td class="tm__num tm__cpu"></td>
          <td class="tm__action">${g.kind === 'system' ? ''
            : html`<button class="btn btn--danger" type="button" data-end="${g.id}" aria-label="${t('tasks.end_name', { name: nameOf(g) })}">${t('tasks.end')}</button>`}</td>
        </tr>`).trim();
      return tpl.content.firstElementChild;
    };

    const drawRows = () => {
      const groups = sortGroups(snap.groups, sortKey);
      const seen = new Set();
      for (const g of groups) {
        seen.add(g.id);
        let tr = rows.get(g.id);
        if (!tr) {
          tr = newRow(g);
          rows.set(g.id, tr);
        }
        const hint = hintOf(g);
        const hintEl = $('.tm__hint', tr);
        if (hintEl.textContent !== hint) hintEl.textContent = hint;
        $('.tm__mem', tr).textContent = formatSize(g.mem);
        $('.tm__cpu', tr).textContent = percent(g.cpu);
        const btn = $('[data-end]', tr);
        if (btn) btn.disabled = ending === g.id;
      }
      // Lignes disparues (application fermée) : si le focus y était, il passe à la ligne suivante.
      for (const [id, tr] of rows) {
        if (seen.has(id)) continue;
        if (tr.contains(document.activeElement)) {
          const next = tr.nextElementSibling ?? tr.previousElementSibling;
          ($('[data-end]', next ?? tbody) ?? $('#tm-list-h', root)).focus();
        }
        tr.remove();
        rows.delete(id);
      }
      // Ordre : réappliqué seulement hors du tableau (déplacer la ligne qui a le focus le lui ferait perdre).
      const focusIn = tbody.contains(document.activeElement);
      groups.forEach((g, i) => {
        const tr = rows.get(g.id);
        if (tr.parentNode !== tbody) tbody.append(tr);
        else if (!focusIn && tbody.children[i] !== tr) tbody.insertBefore(tr, tbody.children[i]);
      });
      for (const th of $$('th[data-col]', root)) {
        if (th.dataset.col === sortKey) th.setAttribute('aria-sort', sortKey === 'name' ? 'ascending' : 'descending');
        else th.removeAttribute('aria-sort');
      }
    };

    let timer = 0;
    const refresh = async () => {
      clearTimeout(timer);
      try {
        // Fenêtre réduite ou masquée : rien à relire.
        if (!document.hidden || !snap) {
          snap = await get('/tasks');
          if (scope.disposed) return;
          drawGauges();
          drawRows();
        }
      } catch (e) {
        box.error(e);
      }
      if (!scope.disposed) timer = setTimeout(refresh, REFRESH_MS);
    };
    scope.cleanup(() => clearTimeout(timer));

    root.addEventListener('click', (e) => {
      const sort = e.target.closest('[data-sort]');
      if (sort && snap) {
        sortKey = sort.dataset.sort;
        drawRows();
        say(t('tasks.sorted', { column: sort.textContent }));
        return;
      }
      const end = e.target.closest('[data-end]');
      if (end) confirmEnd(snap.groups.find((g) => g.id === end.dataset.end), end);
    });

    const confirmEnd = async (g, button) => {
      if (!g) return;
      const yes = await askConfirm({ title: t('tasks.confirm_title', { name: nameOf(g) }), ok: t('tasks.end'), focusCancel: true, scope,
        text: t(g.kind === 'background' ? 'tasks.confirm_background' : 'tasks.confirm_app') });
      if (scope.disposed) return;
      if (!yes) {
        if (button.isConnected) button.focus();
        return;
      }
      const name = nameOf(g);
      ending = g.id;
      button.disabled = true;
      // Le bouton désactivé perd le focus : il reste sur le tableau, en attendant le résultat.
      $('#tm-list-h', root).focus();
      box.set('', 'tasks.ending', { name });
      say(t('tasks.ending', { name }));
      try {
        const r = await post('/tasks/end', { id: g.id });
        const key = r.forced ? 'tasks.ended_forced' : 'tasks.ended';
        box.ok(key, { name });
        say(t(key, { name }));
      } catch (e) {
        box.error(e);
        say(t(e?.key ?? 'errors.internal'));
      }
      ending = null;
      refresh();
    };

    await refresh();
  },
};

