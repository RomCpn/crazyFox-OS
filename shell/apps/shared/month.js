// Agenda : grille d'un mois (panneau de l'heure, appli Agenda), dates et lecture de l'API.
// Grille au modèle APG du choix de date : tableau role="grid", une seule case dans l'ordre de tabulation,
// flèches pour changer de jour, Page préc./suiv. pour le mois, Début/Fin pour la semaine.
import { html, icon } from '../../core/dom.js';
import { t, formatDateTime, formatTime } from '../../core/i18n.js';
import { get } from '../../core/api.js';

const pad = (n) => String(n).padStart(2, '0');
/** « 2026-10-23 » (date locale). */
export const iso = (d) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
/** « 2026-10-23 » ou « 2026-10-23T14:00 » en Date locale. */
export const parse = (s) => {
  const [y, m, d] = s.slice(0, 10).split('-').map(Number);
  const [h, mi] = s.length > 10 ? s.slice(11).split(':').map(Number) : [0, 0];
  return new Date(y, m - 1, d, h, mi);
};
export const addDays = (d, n) => new Date(d.getFullYear(), d.getMonth(), d.getDate() + n);
export const addMonths = (d, n) => {
  const day = Math.min(d.getDate(), new Date(d.getFullYear(), d.getMonth() + n + 1, 0).getDate());
  return new Date(d.getFullYear(), d.getMonth() + n, day);
};
/** Lundi de la semaine de d. */
export const weekStart = (d) => addDays(d, -((d.getDay() + 6) % 7));
export const today = () => iso(new Date());

/** Première et dernière case (exclue) de la grille d'un mois : semaines complètes, du lundi au dimanche. */
export function monthSpan(month) {
  const first = weekStart(new Date(month.getFullYear(), month.getMonth(), 1));
  const last = new Date(month.getFullYear(), month.getMonth() + 1, 0);
  return [first, addDays(weekStart(last), 7)];
}

/** Rendez-vous et jours fériés entre deux dates (Date, fin exclue). */
export const fetchRange = (from, to) => get(`/calendar?from=${iso(from)}&to=${iso(to)}`);

/** Jours (« 2026-10-23 ») couverts par une occurrence. */
export function daysOf(o) {
  const first = o.at.slice(0, 10);
  let last = o.to.slice(0, 10);
  // Fin à minuit : le jour suivant n'est pas touché.
  if (!o.all_day && o.to > o.at && o.to.endsWith('T00:00')) last = iso(addDays(parse(last), -1));
  if (last < first) last = first;
  const out = [];
  for (let d = parse(first); iso(d) <= last && out.length < 400; d = addDays(d, 1)) out.push(iso(d));
  return out;
}

/** Occurrences par jour : Map date → liste. */
export function byDay(items) {
  const map = new Map();
  for (const o of items) for (const d of daysOf(o)) (map.get(d) ?? map.set(d, []).get(d)).push(o);
  return map;
}

export const holidayName = (key) => t(`agenda.holiday_${key}`);
export const longDate = (s) => formatDateTime(parse(s), { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' });
export const monthTitle = (d) => formatDateTime(d, { month: 'long', year: 'numeric' });

/** Titre affiché d'une occurrence (anniversaire : avec l'âge). */
export const titleOf = (o) => (o.birthday
  ? (o.age ? t('agenda.birthday_age', { name: o.title, age: o.age }) : t('agenda.birthday_of', { name: o.title }))
  : o.title);

/** Heure d'une occurrence pour la journée day : « 14:00 - 15:00 », « Toute la journée », « Jusqu'à 18:00 »… */
export function whenOf(o, day) {
  if (o.all_day) {
    return o.at === o.to ? t('agenda.all_day') : t('agenda.until_day', { date: formatDateTime(parse(o.to), { day: 'numeric', month: 'long' }) });
  }
  const start = o.at.slice(0, 10), end = o.to.slice(0, 10);
  const from = formatTime(parse(o.at)), to = formatTime(parse(o.to));
  if (start === end || !day) return o.at === o.to ? from : t('agenda.range', { from, to });
  if (day === start) return t('agenda.from_time', { time: from });
  if (day === end) return t('agenda.until_time', { time: to });
  return t('agenda.all_day');
}

/** Ligne d'un rendez-vous (liste du jour). */
export const eventLine = (o, day, extra = '') => html`
  <span class="ev__when">${o.birthday ? icon('cake') : ''}${whenOf(o, day)}</span>
  <span class="ev__title">${titleOf(o)}</span>
  ${o.place ? html`<span class="ev__place">${icon('map-pin')}${o.place}</span>` : ''}
  ${extra}`;

/**
 * Grille du mois de month. selected : jour choisi (« 2026-10-23 ») ; days : Map date → occurrences ;
 * holidays : Map date → clé ; full : titres des rendez-vous dans les cases (appli Agenda).
 */
export function monthGrid({ month, selected, days, holidays, full = false, labelledby }) {
  const [first, end] = monthSpan(month);
  const now = today();
  const heads = Array.from({ length: 7 }, (_, i) => addDays(first, i));
  const weeks = [];
  for (let d = first; d < end; d = addDays(d, 7)) weeks.push(Array.from({ length: 7 }, (_, i) => addDays(d, i)));
  const cell = (d) => {
    const key = iso(d), items = days.get(key) ?? [], hol = holidays.get(key);
    const outside = d.getMonth() !== month.getMonth();
    const label = [formatDateTime(d, { weekday: 'long', day: 'numeric', month: 'long' }),
      hol ? holidayName(hol) : '', items.length ? t('agenda.count', { count: items.length }) : ''].filter(Boolean).join(', ');
    return html`
      <td role="gridcell" class="month__day ${outside ? 'is-outside' : ''} ${hol ? 'is-holiday' : ''}" data-date="${key}"
        tabindex="${key === selected ? 0 : -1}" aria-selected="${key === selected}" ${key === now ? html`aria-current="date"` : ''}>
        <span class="month__num" aria-hidden="true">${d.getDate()}</span>
        ${full ? html`<span class="month__items" aria-hidden="true">
          ${hol ? html`<span class="month__item is-holiday">${holidayName(hol)}</span>` : ''}
          ${items.slice(0, 3).map((o) => html`<span class="month__item ${o.birthday ? 'is-birthday' : ''}">${o.birthday ? html`${icon('cake')}${o.title}`
            : html`${o.all_day ? '' : html`<b>${formatTime(parse(o.at))}</b> `}${o.title}`}</span>`)}
          ${items.length > 3 ? html`<span class="month__more">${t('agenda.more', { count: items.length - 3 })}</span>` : ''}
        </span>` : html`<span class="month__dots" aria-hidden="true">${items.slice(0, 3).map(() => html`<i></i>`)}</span>`}
        <span class="visually-hidden">${label}</span>
      </td>`;
  };
  return html`
    <table class="month ${full ? 'month--full' : ''}" role="grid" aria-labelledby="${labelledby}">
      <thead><tr>${heads.map((d) => html`<th scope="col" abbr="${formatDateTime(d, { weekday: 'long' })}">${formatDateTime(d, { weekday: full ? 'short' : 'narrow' })}</th>`)}</tr></thead>
      <tbody>${weeks.map((w) => html`<tr>${w.map(cell)}</tr>`)}</tbody>
    </table>`;
}

/** Clavier et clic sur une grille : onPick(date) à chaque jour choisi (le propriétaire redessine). */
export function bindMonth(el, onPick) {
  el.addEventListener('click', (e) => {
    const td = e.target.closest('td[data-date]');
    if (td) onPick(td.dataset.date, e);
  });
  el.addEventListener('keydown', (e) => {
    const td = e.target.closest('td[data-date]');
    if (!td) return;
    const d = parse(td.dataset.date);
    const rtl = document.dir === 'rtl' ? -1 : 1;
    const next = {
      ArrowLeft: () => addDays(d, -rtl), ArrowRight: () => addDays(d, rtl),
      ArrowUp: () => addDays(d, -7), ArrowDown: () => addDays(d, 7),
      Home: () => weekStart(d), End: () => addDays(weekStart(d), 6),
      PageUp: () => addMonths(d, e.shiftKey ? -12 : -1), PageDown: () => addMonths(d, e.shiftKey ? 12 : 1),
    }[e.key];
    if (next) {
      e.preventDefault();
      onPick(iso(next()), e);
    } else if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      onPick(td.dataset.date, e);
    }
  });
}

/** Focus sur la case d'un jour (après un nouveau dessin de la grille). */
export const focusDay = (el, date) => el.querySelector(`td[data-date="${date}"]`)?.focus();
