// Panneau de l'heure (surface « calendar », clic sur l'heure de la barre) : date du jour, mois, rendez-vous
// du jour choisi (foxd, module calendar). « Nouveau rendez-vous » et « Ouvrir l'agenda » ouvrent l'appli
// Agenda (surface « agenda ») sur ce jour.
import { html, render, icon, $ } from '../../core/dom.js';
import { t, formatTime } from '../../core/i18n.js';
import * as shell from '../../core/shell.js';
import { say } from '../../core/announce.js';
import { everyMinute } from '../../core/apps.js';
import {
  iso, parse, addMonths, monthSpan, fetchRange, byDay, monthGrid, bindMonth, focusDay, longDate, monthTitle,
  holidayName, eventLine, today,
} from '../shared/month.js';

export default {
  mount(root, scope) {
    let selected = today();
    let month = parse(selected);
    let data = { items: [], holidays: [] };
    let loaded = ''; // mois lu (« 2026-10 »)

    render(root, html`
      <main class="calp" aria-labelledby="calp-title" tabindex="-1">
        <div class="calp__head">
          <p class="calp__time" id="calp-time" aria-hidden="true"></p>
          <h1 class="calp__title" id="calp-title" tabindex="-1"></h1>
        </div>
        <div class="calp__nav">
          <button class="btn btn--icon btn--ghost" type="button" id="calp-prev" aria-label="${t('agenda.prev_month')}">${icon('chevron-left')}</button>
          <h2 class="calp__month" id="calp-month"></h2>
          <button class="btn btn--icon btn--ghost" type="button" id="calp-next" aria-label="${t('agenda.next_month')}">${icon('chevron-right')}</button>
        </div>
        <div id="calp-grid"></div>
        <section class="calp__day" aria-labelledby="calp-day-title">
          <h2 class="calp__day-title" id="calp-day-title"></h2>
          <div id="calp-list"></div>
        </section>
        <div class="calp__actions">
          <button class="btn" type="button" id="calp-new">${icon('plus')}<span>${t('agenda.add')}</span></button>
          <button class="btn btn--ghost" type="button" id="calp-open">${icon('calendar')}<span>${t('agenda.open')}</span></button>
        </div>
      </main>`);

    const grid = $('#calp-grid', root);
    const draw = () => {
      const days = byDay(data.items);
      const hol = new Map(data.holidays.map((h) => [h.date, h.key]));
      $('#calp-month', root).textContent = monthTitle(month);
      render(grid, monthGrid({ month, selected, days, holidays: hol, labelledby: 'calp-month' }));
      const items = days.get(selected) ?? [];
      $('#calp-day-title', root).textContent = selected === today() ? t('agenda.today') : longDate(selected);
      render($('#calp-list', root), html`
        ${hol.get(selected) ? html`<p class="calp__holiday">${holidayName(hol.get(selected))}</p>` : ''}
        ${items.length ? html`<ul class="ev-list" role="list">${items.map((o) => html`
          <li><button class="ev" type="button" data-day="${selected}">${eventLine(o, selected)}</button></li>`)}</ul>`
          : html`<p class="calp__empty">${t('agenda.nothing')}</p>`}`);
    };

    // Lecture des semaines affichées (le mois change : nouvelle lecture).
    const load = async (force = false) => {
      const key = iso(month).slice(0, 7);
      if (!force && key === loaded) return draw();
      const [from, to] = monthSpan(month);
      try {
        data = await fetchRange(from, to);
        loaded = key;
      } catch { data = { items: [], holidays: [] }; }
      draw();
    };

    const pick = async (date, e) => {
      const was = month.getMonth();
      selected = date;
      month = parse(date);
      await load();
      if (e?.type === 'keydown' || grid.contains(document.activeElement)) focusDay(grid, date);
      if (month.getMonth() !== was) say(monthTitle(month));
    };
    bindMonth(grid, pick);
    const step = (n) => {
      month = addMonths(new Date(month.getFullYear(), month.getMonth(), 1), n);
      selected = iso(month);
      load().then(() => say(monthTitle(month)));
    };
    $('#calp-prev', root).addEventListener('click', () => step(-1));
    $('#calp-next', root).addEventListener('click', () => step(1));

    const openAgenda = (what) => {
      shell.open(`agenda#${what}-${selected.replaceAll('-', '')}`);
      shell.close('calendar');
    };
    $('#calp-new', root).addEventListener('click', () => openAgenda('new'));
    $('#calp-open', root).addEventListener('click', () => openAgenda('day'));
    $('#calp-list', root).addEventListener('click', (e) => { if (e.target.closest('.ev')) openAgenda('day'); });

    everyMinute(scope, (now) => {
      $('#calp-time', root).textContent = formatTime(now);
      $('#calp-title', root).textContent = longDate(iso(now));
    });
    scope.on('calendar.changed', () => load(true));

    // Chaque ouverture : aujourd'hui, relu (rendez-vous ajoutés entre-temps), focus sur le titre (lu par Orca).
    const onSurface = (e) => {
      if (e.detail.surface !== 'calendar' || !e.detail.open) return;
      selected = today();
      month = parse(selected);
      load(true);
      setTimeout(() => $('#calp-title', root)?.focus(), 150);
    };
    addEventListener('fx-surface', onSurface);
    scope.cleanup(() => removeEventListener('fx-surface', onSurface));
    const onKey = (e) => { if (e.key === 'Escape') shell.close('calendar'); };
    addEventListener('keydown', onKey);
    scope.cleanup(() => removeEventListener('keydown', onKey));
    if (shell.isNative) scope.cleanup(shell.fitSurface('calendar', root.querySelector('.calp')));
    load(true);
  },
};
