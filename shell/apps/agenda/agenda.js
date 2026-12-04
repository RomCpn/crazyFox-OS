// Agenda (surface « agenda ») : vue du mois ou de la semaine, rendez-vous du jour choisi, ajout et
// modification (journée entière, répétition, rappel, lieu, notes, anniversaire), import et export .ics.
// Rendez-vous rangés par foxd (module calendar) dans Documents/Agenda/agenda.ics. Ancre « day-20261023 » :
// ouverte sur ce jour ; « new-20261023 » : avec le formulaire d'un nouveau rendez-vous ce jour-là.
import { html, render, icon, useStyle, markInvalid, focusSoon, $ } from '../../core/dom.js';
import { t, formatDateTime } from '../../core/i18n.js';
import { post, get } from '../../core/api.js';
import { statusBox, statusOf } from '../../core/status.js';
import { say } from '../../core/announce.js';
import { askConfirm } from '../shared/confirm.js';
import { saveFile } from '../tools/shared.js';
import {
  iso, parse, addDays, addMonths, weekStart, monthSpan, fetchRange, byDay, monthGrid, bindMonth, focusDay,
  longDate, monthTitle, holidayName, eventLine, titleOf, today,
} from '../shared/month.js';

useStyle('apps/calendar/calendar.css');

const REPEATS = ['', 'daily', 'weekly', 'monthly', 'yearly'];
// Rappels proposés (minutes avant le début ; négatif : après minuit, pour une journée entière).
const REMIND_TIMED = [null, 0, 5, 15, 30, 60, 120, 1440];
const REMIND_DAY = [null, -540, 900, 9540];
const DEFAULT_TIMED = 15;
const DEFAULT_BIRTHDAY = -540;

const remindLabel = (v) => (v === null ? t('agenda.remind_none') : t(`agenda.remind_${v < 0 ? 'm' : ''}${Math.abs(v)}`));
const pad = (n) => String(n).padStart(2, '0');
const hhmm = (d) => `${pad(d.getHours())}:${pad(d.getMinutes())}`;

export default {
  async mount(root, scope) {
    let view = 'month';
    let selected = today();
    let data = { items: [], holidays: [], config: { holidays: 'fr' }, file: '' };
    let days = new Map(), hol = new Map();
    let editing = null; // occurrence modifiée (null : nouveau rendez-vous)

    render(root, html`
      <div class="ag app-page">
        <a class="skip-link" href="#ag-day-title">${t('agenda.skip_to_day')}</a>
        <main class="app-page__main" id="ag-main" tabindex="-1">
          <div class="ag__top">
            <h1 class="app-page__title">${icon('calendar')}${t('agenda.title')}</h1>
            <div class="ag__tools">
              <button class="btn btn--accent" type="button" id="ag-new">${icon('plus')}<span>${t('agenda.new')}</span></button>
              <button class="btn btn--ghost" type="button" id="ag-opts-btn">${icon('settings')}<span>${t('agenda.options')}</span></button>
            </div>
          </div>
          ${statusBox('ag-status')}
          <div class="ag__bar">
            <button class="btn" type="button" id="ag-today">${t('agenda.today')}</button>
            <button class="btn btn--icon btn--ghost" type="button" id="ag-prev"></button>
            <button class="btn btn--icon btn--ghost" type="button" id="ag-next"></button>
            <h2 class="ag__period" id="ag-period"></h2>
            <fieldset class="segmented ag__views" id="ag-views">
              <legend class="visually-hidden">${t('agenda.view')}</legend>
              <label><input type="radio" name="ag-view" value="month" checked><span>${t('agenda.view_month')}</span></label>
              <label><input type="radio" name="ag-view" value="week"><span>${t('agenda.view_week')}</span></label>
            </fieldset>
          </div>
          <div class="ag__body">
            <div class="ag__view" id="ag-view"></div>
            <section class="card ag__day" aria-labelledby="ag-day-title">
              <h2 class="ag__day-title" id="ag-day-title" tabindex="-1"></h2>
              <div id="ag-day-list"></div>
              <button class="btn" type="button" id="ag-day-add">${icon('plus')}<span>${t('agenda.add_this_day')}</span></button>
            </section>
          </div>
        </main>

        <dialog class="confirm ag-form" id="ag-form" aria-labelledby="ag-form-title">
          <form method="dialog" id="ag-form-el" novalidate>
            <h2 id="ag-form-title"></h2>
            <p class="dialog-error" id="ag-form-error" role="alert"></p>
            <div class="form-field">
              <label for="ag-f-title">${t('agenda.f_title')}</label>
              <input id="ag-f-title" type="text" required maxlength="500" autocomplete="off">
            </div>
            <label class="ag-check"><input type="checkbox" id="ag-f-birthday"><span>${t('agenda.f_birthday')}</span></label>
            <label class="ag-check" id="ag-allday-row"><input type="checkbox" id="ag-f-allday"><span>${t('agenda.f_all_day')}</span></label>
            <div class="ag-form__row">
              <div class="form-field">
                <label for="ag-f-start-date" id="ag-start-label">${t('agenda.f_start')}</label>
                <input id="ag-f-start-date" type="date" required>
              </div>
              <div class="form-field ag-time">
                <label for="ag-f-start-time">${t('agenda.f_start_time')}</label>
                <input id="ag-f-start-time" type="time" required step="300">
              </div>
            </div>
            <p class="row__hint" id="ag-birthday-hint" hidden>${t('agenda.f_birthday_hint')}</p>
            <div class="ag-form__row" id="ag-end-row">
              <div class="form-field">
                <label for="ag-f-end-date">${t('agenda.f_end')}</label>
                <input id="ag-f-end-date" type="date" required>
              </div>
              <div class="form-field ag-time">
                <label for="ag-f-end-time">${t('agenda.f_end_time')}</label>
                <input id="ag-f-end-time" type="time" required step="300">
              </div>
            </div>
            <div class="ag-form__row">
              <div class="form-field" id="ag-repeat-row">
                <label for="ag-f-repeat">${t('agenda.f_repeat')}</label>
                <select id="ag-f-repeat"></select>
              </div>
              <div class="form-field">
                <label for="ag-f-reminder">${t('agenda.f_reminder')}</label>
                <select id="ag-f-reminder"></select>
              </div>
            </div>
            <p class="row__hint" id="ag-series-hint" hidden>${t('agenda.f_series_hint')}</p>
            <div class="form-field">
              <label for="ag-f-place">${t('agenda.f_place')}</label>
              <input id="ag-f-place" type="text" maxlength="500" autocomplete="off">
            </div>
            <div class="form-field">
              <label for="ag-f-notes">${t('agenda.f_notes')}</label>
              <textarea id="ag-f-notes" rows="3" maxlength="20000"></textarea>
            </div>
            <div class="confirm__actions ag-form__actions">
              <button class="btn btn--danger ag-form__delete" type="button" id="ag-f-delete">${icon('trash')}<span>${t('agenda.delete')}</span></button>
              <button class="btn" type="button" id="ag-f-cancel">${t('common.cancel')}</button>
              <button class="btn btn--accent" type="submit" id="ag-f-save">${t('common.save')}</button>
            </div>
          </form>
        </dialog>

        <dialog class="confirm" id="ag-del" aria-labelledby="ag-del-title" aria-describedby="ag-del-text">
          <form method="dialog">
            <h2 id="ag-del-title">${t('agenda.delete_title')}</h2>
            <p id="ag-del-text">${t('agenda.delete_series_text')}</p>
            <div class="confirm__actions ag-del__actions">
              <button class="btn" value="no">${t('common.cancel')}</button>
              <button class="btn btn--danger" value="one">${t('agenda.delete_one')}</button>
              <button class="btn btn--danger" value="all">${t('agenda.delete_all')}</button>
            </div>
          </form>
        </dialog>

        <dialog class="confirm" id="ag-opts" aria-labelledby="ag-opts-title">
          <form method="dialog">
            <h2 id="ag-opts-title">${t('agenda.options')}</h2>
            <div class="form-field">
              <label for="ag-o-holidays">${t('agenda.o_holidays')}</label>
              <select id="ag-o-holidays">
                <option value="fr">${t('agenda.o_holidays_fr')}</option>
                <option value="none">${t('agenda.o_holidays_none')}</option>
              </select>
            </div>
            <h3 class="ag-opts__label">${t('agenda.o_file')}</h3>
            <p class="row__hint" id="ag-o-file"></p>
            <div class="ag-opts__actions">
              <label class="btn">${icon('download')}<span>${t('agenda.o_import')}</span>
                <input type="file" accept=".ics,text/calendar" class="visually-hidden" id="ag-o-import"></label>
              <button class="btn" type="button" id="ag-o-export">${icon('upload')}<span>${t('agenda.o_export')}</span></button>
              <button class="btn" type="button" id="ag-o-folder">${icon('folder')}<span>${t('agenda.o_folder')}</span></button>
            </div>
            <p class="row__hint">${t('agenda.o_import_hint')}</p>
            <div class="confirm__actions">
              <button class="btn btn--accent" value="close">${t('common.close')}</button>
            </div>
          </form>
        </dialog>
      </div>`);

    const m = statusOf($('#ag-status', root));
    const fail = (err) => { m.error(err); say(t(err?.key ?? 'errors.internal')); };
    const viewEl = $('#ag-view', root);

    // --- Période affichée ---
    const span = () => (view === 'month' ? monthSpan(parse(selected)) : [weekStart(parse(selected)), addDays(weekStart(parse(selected)), 7)]);
    let loaded = '';
    const load = async (force = false) => {
      const [from, to] = span();
      const key = `${iso(from)}|${iso(to)}`;
      if (force || key !== loaded) {
        try {
          data = await fetchRange(from, to);
          loaded = key;
        } catch (err) { fail(err); }
        days = byDay(data.items);
        hol = new Map(data.holidays.map((h) => [h.date, h.key]));
      }
      draw();
    };

    const periodTitle = () => {
      if (view === 'month') return monthTitle(parse(selected));
      const [from] = span(), to = addDays(from, 6);
      return t('agenda.week_of', { from: formatDateTime(from, { day: 'numeric', month: 'long' }), to: formatDateTime(to, { day: 'numeric', month: 'long', year: 'numeric' }) });
    };

    const weekView = () => {
      const [from] = span();
      const now = today();
      return html`<ul class="wk" role="list">${Array.from({ length: 7 }, (_, i) => {
        const d = iso(addDays(from, i)), items = days.get(d) ?? [];
        return html`
          <li class="wk__day ${d === selected ? 'is-selected' : ''} ${d === now ? 'is-today' : ''}">
            <h3 class="wk__head" id="wk-${d}">
              <button class="wk__pick" type="button" data-date="${d}" aria-pressed="${d === selected}">
                <span class="wk__name">${formatDateTime(parse(d), { weekday: 'short' })}</span>
                <span class="wk__num">${parse(d).getDate()}</span>
                <span class="visually-hidden">${formatDateTime(parse(d), { month: 'long' })}${d === now ? `, ${t('agenda.today')}` : ''}</span>
              </button>
            </h3>
            ${hol.get(d) ? html`<p class="wk__holiday">${holidayName(hol.get(d))}</p>` : ''}
            ${items.length ? html`<ul class="ev-list" role="list">${items.map((o) => html`
              <li><button class="ev" type="button" data-edit="${o.id}" data-at="${o.at}">${eventLine(o, d)}</button></li>`)}</ul>`
              : html`<p class="wk__empty">${t('agenda.nothing_short')}</p>`}
          </li>`;
      })}</ul>`;
    };

    const draw = () => {
      const unit = view === 'month' ? 'month' : 'week';
      $('#ag-period', root).textContent = periodTitle();
      root.querySelector('.ag__body').classList.toggle('is-week', view === 'week');
      for (const [id, dir] of [['#ag-prev', 'prev'], ['#ag-next', 'next']]) {
        const b = $(id, root);
        b.setAttribute('aria-label', t(`agenda.${dir}_${unit}`));
        render(b, icon(dir === 'prev' ? 'chevron-left' : 'chevron-right'));
      }
      render(viewEl, view === 'month'
        ? monthGrid({ month: parse(selected), selected, days, holidays: hol, full: true, labelledby: 'ag-period' })
        : weekView());
      const items = days.get(selected) ?? [];
      $('#ag-day-title', root).textContent = longDate(selected);
      render($('#ag-day-list', root), html`
        ${hol.get(selected) ? html`<p class="ag__holiday">${holidayName(hol.get(selected))}</p>` : ''}
        ${items.length ? html`<ul class="ev-list" role="list">${items.map((o) => html`
          <li><button class="ev" type="button" data-edit="${o.id}" data-at="${o.at}"
            aria-label="${t('agenda.edit_label', { title: titleOf(o) })}">${eventLine(o, selected,
              o.notes ? html`<span class="ev__notes">${o.notes}</span>` : '')}</button></li>`)}</ul>`
          : html`<p class="ag__empty">${t('agenda.nothing')}</p>`}`);
    };

    const select = async (date, { focus = null, announce = false } = {}) => {
      const before = periodTitle();
      selected = date;
      await load();
      if (focus === 'grid') view === 'month' ? focusDay(viewEl, date) : viewEl.querySelector(`[data-date="${date}"]`)?.focus();
      if (announce || periodTitle() !== before) say(periodTitle());
    };
    bindMonth(viewEl, (date, e) => {
      if (view !== 'month') return;
      select(date, { focus: e.type === 'keydown' ? 'grid' : null });
    });
    viewEl.addEventListener('click', (e) => {
      const pick = e.target.closest('.wk__pick');
      if (pick) select(pick.dataset.date, { focus: 'grid' });
    });
    const step = (n) => {
      const d = parse(selected);
      select(iso(view === 'month' ? addMonths(new Date(d.getFullYear(), d.getMonth(), 1), n) : addDays(d, 7 * n)), { announce: true });
    };
    $('#ag-prev', root).addEventListener('click', () => step(-1));
    $('#ag-next', root).addEventListener('click', () => step(1));
    $('#ag-today', root).addEventListener('click', () => select(today(), { announce: true }));
    $('#ag-views', root).addEventListener('change', (e) => {
      view = e.target.value;
      loaded = '';
      load().then(() => say(periodTitle()));
    });

    // --- Formulaire ---
    const dlg = $('#ag-form', root), field = (id) => $(`#ag-f-${id}`, root);
    const fillSelect = (sel, values, label, current) => {
      const list = [...values];
      if (current !== undefined && !list.includes(current)) list.push(current);
      render(sel, html`${list.map((v) => html`<option value="${v ?? ''}" ${v === current ? 'selected' : ''}>${label(v)}</option>`)}`);
    };
    const remindOptions = (current) => {
      const allDay = field('allday').checked || field('birthday').checked;
      fillSelect(field('reminder'), allDay ? REMIND_DAY : REMIND_TIMED,
        (v) => ((allDay ? REMIND_DAY : REMIND_TIMED).includes(v) ? remindLabel(v) : t('agenda.remind_custom', { minutes: v })), current);
    };
    // Forme du formulaire : anniversaire (une date, sans heure ni fin), journée entière (sans heures).
    const shape = () => {
      const bday = field('birthday').checked, allDay = bday || field('allday').checked;
      $('#ag-allday-row', root).hidden = bday;
      $('#ag-end-row', root).hidden = bday;
      $('#ag-repeat-row', root).hidden = bday;
      $('#ag-birthday-hint', root).hidden = !bday;
      for (const el of root.querySelectorAll('.ag-time')) el.hidden = allDay;
      $('#ag-start-label', root).textContent = t(bday ? 'agenda.f_birth_date' : allDay ? 'agenda.f_start_day' : 'agenda.f_start');
      $('#ag-series-hint', root).hidden = !(editing && editing.repeat && !editing.id.includes('/'));
    };
    let lastAllDay = false;
    const onShape = () => {
      const allDay = field('allday').checked || field('birthday').checked;
      if (allDay !== lastAllDay) { // rappel par défaut de la nouvelle forme
        lastAllDay = allDay;
        remindOptions(allDay ? (field('birthday').checked ? DEFAULT_BIRTHDAY : null) : DEFAULT_TIMED);
      }
      shape();
    };
    field('birthday').addEventListener('change', onShape);
    field('allday').addEventListener('change', onShape);
    // Début déplacé : la fin suit (même durée).
    let duration = 60 * 60000;
    const startOf = () => parse(`${field('start-date').value}T${field('start-time').value || '00:00'}`);
    const endOf = () => parse(`${field('end-date').value}T${field('end-time').value || '00:00'}`);
    const keepDuration = () => {
      if (!field('start-date').value) return;
      const end = new Date(startOf().getTime() + duration);
      field('end-date').value = iso(end);
      field('end-time').value = hhmm(end);
    };
    for (const id of ['start-date', 'start-time']) field(id).addEventListener('change', keepDuration);
    for (const id of ['end-date', 'end-time']) {
      field(id).addEventListener('change', () => { if (field('end-date').value) duration = Math.max(0, endOf() - startOf()); });
    }

    const openForm = (o, day) => {
      editing = o;
      $('#ag-form-title', root).textContent = t(o ? 'agenda.edit' : 'agenda.new');
      $('#ag-form-error', root).textContent = '';
      field('delete').hidden = !o;
      const now = new Date();
      // Nouveau : l'heure ronde qui suit, sur le jour choisi.
      const start = o ? parse(o.start) : parse(`${day}T${pad(Math.min(23, now.getHours() + 1))}:00`);
      const end = o ? parse(o.end) : new Date(start.getTime() + 3600000);
      field('title').value = o?.title ?? '';
      field('birthday').checked = Boolean(o?.birthday);
      field('allday').checked = Boolean(o?.all_day);
      field('start-date').value = iso(start);
      field('start-time').value = o?.all_day ? '09:00' : hhmm(start);
      field('end-date').value = iso(end);
      field('end-time').value = o?.all_day ? '10:00' : hhmm(end);
      duration = o?.all_day ? 3600000 : Math.max(0, end - start);
      field('place').value = o?.place ?? '';
      field('notes').value = o?.notes ?? '';
      const repeat = o?.repeat ?? '';
      fillSelect(field('repeat'), REPEATS, (v) => t(`agenda.repeat_${v || 'none'}`), repeat === 'custom' ? 'custom' : repeat);
      field('repeat').disabled = Boolean(o?.id.includes('/'));
      lastAllDay = Boolean(o?.all_day || o?.birthday);
      remindOptions(o ? o.reminder : DEFAULT_TIMED);
      shape();
      dlg.showModal();
      focusSoon(field('title'), scope);
    };
    $('#ag-new', root).addEventListener('click', () => openForm(null, selected));
    $('#ag-day-add', root).addEventListener('click', () => openForm(null, selected));
    $('#ag-f-cancel', root).addEventListener('click', () => dlg.close());
    root.addEventListener('click', (e) => {
      const b = e.target.closest('[data-edit]');
      if (!b) return;
      const o = data.items.find((x) => x.id === b.dataset.edit && x.at === b.dataset.at);
      if (o) openForm({ ...o, at: b.dataset.at }, selected);
    });

    const formEvent = () => {
      const bday = field('birthday').checked, allDay = bday || field('allday').checked;
      const reminder = field('reminder').value === '' ? null : Number(field('reminder').value);
      const start = field('start-date').value, end = bday ? start : field('end-date').value;
      return {
        id: editing?.id ?? '', title: field('title').value.trim(), birthday: bday, all_day: allDay,
        start: allDay ? start : `${start}T${field('start-time').value}`,
        end: allDay ? end : `${end}T${field('end-time').value}`,
        repeat: bday ? 'yearly' : field('repeat').value, reminder,
        place: field('place').value, notes: field('notes').value,
      };
    };
    const invalid = (id, key) => {
      const err = $('#ag-form-error', root);
      err.textContent = t(key);
      markInvalid(field(id), err);
      return false;
    };
    const check = (ev) => {
      if (!ev.title) return invalid('title', 'agenda.err_title');
      if (!field('start-date').value) return invalid('start-date', 'agenda.err_date');
      if (!ev.all_day && !field('start-time').value) return invalid('start-time', 'agenda.err_time');
      if (!ev.birthday && (!field('end-date').value || (!ev.all_day && !field('end-time').value))) return invalid('end-date', 'agenda.err_date');
      if (ev.end < ev.start) return invalid('end-date', 'agenda.err_end');
      return true;
    };
    $('#ag-form-el', root).addEventListener('submit', async (e) => {
      e.preventDefault();
      const ev = formEvent();
      if (!check(ev)) return;
      try {
        const saved = await post('/calendar/save', ev);
        dlg.close();
        const day = saved.start.slice(0, 10);
        m.ok(editing ? 'agenda.saved' : 'agenda.added', { title: saved.title });
        say(t(editing ? 'agenda.saved' : 'agenda.added', { title: saved.title }));
        editing = null;
        if (!saved.repeat || !days.has(selected)) selected = day;
        await load(true);
        focusSoon(() => $('#ag-day-title', root), scope);
      } catch (err) {
        $('#ag-form-error', root).textContent = t(err?.key ?? 'errors.internal');
      }
    });

    // --- Suppression : une date d'une série, ou tout ---
    const remove = async (all) => {
      const o = editing;
      try {
        await post('/calendar/delete', { id: o.id, at: all ? '' : o.at });
        dlg.close();
        editing = null;
        m.ok('agenda.deleted', { title: o.title });
        say(t('agenda.deleted', { title: o.title }));
        await load(true);
        focusSoon(() => $('#ag-day-title', root), scope);
      } catch (err) { $('#ag-form-error', root).textContent = t(err?.key ?? 'errors.internal'); }
    };
    field('delete').addEventListener('click', async () => {
      const o = editing;
      if (o.repeat && !o.id.includes('/')) {
        const del = $('#ag-del', root);
        $('#ag-del-text', root).textContent = t('agenda.delete_series_text', { title: titleOf(o), date: longDate(o.at.slice(0, 10)) });
        del.returnValue = 'no';
        del.showModal();
        del.querySelector('button[value="no"]').focus();
        del.addEventListener('close', () => {
          if (del.returnValue === 'one') remove(false);
          else if (del.returnValue === 'all') remove(true);
          else field('delete').focus();
        }, { once: true });
        return;
      }
      if (await askConfirm({ title: t('agenda.delete_title'), text: t('agenda.delete_text', { title: titleOf(o) }), ok: t('agenda.delete'), danger: true, scope })) remove(true);
      else field('delete').focus();
    });

    // --- Options : jours fériés, import, export, dossier ---
    const opts = $('#ag-opts', root);
    $('#ag-opts-btn', root).addEventListener('click', () => {
      $('#ag-o-holidays', root).value = data.config?.holidays ?? 'fr';
      $('#ag-o-file', root).textContent = data.file;
      opts.showModal();
    });
    opts.addEventListener('close', () => $('#ag-opts-btn', root).focus());
    $('#ag-o-holidays', root).addEventListener('change', (e) => {
      post('/calendar/config', { holidays: e.target.value }).then(() => load(true)).catch(fail);
    });
    $('#ag-o-import', root).addEventListener('change', async (e) => {
      const file = e.target.files?.[0];
      e.target.value = '';
      if (!file) return;
      try {
        const r = await post('/calendar/import', { ics: await file.text() });
        opts.close();
        m.ok('agenda.imported', { added: r.added, updated: r.updated });
        say(t('agenda.imported', { added: r.added, updated: r.updated }));
        await load(true);
      } catch (err) { opts.close(); fail(err); }
    });
    $('#ag-o-export', root).addEventListener('click', async () => {
      try {
        const r = await get('/calendar/export');
        saveFile(r.ics, 'agenda.ics', 'text/calendar');
        m.ok('agenda.exported');
        say(t('agenda.exported'));
      } catch (err) { fail(err); }
    });
    $('#ag-o-folder', root).addEventListener('click', () => post('/calendar/open-folder').catch(fail));

    // --- Ancre (ouverture depuis le panneau de l'heure, la fenêtre déjà ouverte comprise) ---
    const onHash = async () => {
      const h = location.hash.match(/^#(day|new)-(\d{4})(\d{2})(\d{2})$/);
      if (!h) return;
      const [, what, y, mo, dd] = h, d = `${y}-${mo}-${dd}`;
      history.replaceState(null, '', location.pathname + location.search);
      if (dlg.open) dlg.close();
      await select(d, { announce: false });
      if (what === 'new') openForm(null, d);
      else focusSoon(() => $('#ag-day-title', root), scope);
    };
    addEventListener('hashchange', onHash);
    scope.cleanup(() => removeEventListener('hashchange', onHash));
    scope.on('calendar.changed', () => { if (!dlg.open) load(true); });
    scope.cleanup(() => { for (const d of root.querySelectorAll('dialog[open]')) d.close(); });

    await load(true);
    await onHash();
  },
};
