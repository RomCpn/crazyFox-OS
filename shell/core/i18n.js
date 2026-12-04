// Traductions : un fichier i18n/<code>.json par langue, repli sur la langue de secours puis l'anglais.

let lang = 'en';
let dict = {};
let fallback = {};
let plural = new Intl.PluralRules('en');
const DEV = location.protocol === 'http:';

async function load(code) {
  try {
    const res = await fetch(`i18n/${code}.json`);
    return res.ok ? await res.json() : {};
  } catch {
    return {};
  }
}

export async function setLanguage(code) {
  const main = await load(code);
  const fb = main.meta?.fallback ?? 'en';
  fallback = fb === code ? {} : await load(fb);
  if (!main.meta && code !== 'en') return setLanguage('en');
  dict = main;
  lang = code;
  plural = new Intl.PluralRules(code);
  const root = document.documentElement;
  root.lang = code;
  root.dir = main.meta?.dir === 'rtl' ? 'rtl' : 'ltr';
}

export const currentLanguage = () => lang;

/**
 * Ex. : t('cc.title'), t('about.cores', { count: 4 }).
 * Une valeur objet { one, other, … } est un pluriel choisi selon params.count.
 */
export function t(key, params = {}) {
  let v = dict[key] ?? fallback[key];
  if (v === undefined) {
    if (DEV) console.warn(`[i18n] clé manquante : ${key}`);
    return key;
  }
  if (typeof v === 'object') v = v[plural.select(params.count ?? 0)] ?? v.other ?? key;
  return v.replace(/\{(\w+)\}/g, (m, name) =>
    name in params ? (typeof params[name] === 'number' ? formatNumber(params[name]) : params[name]) : m);
}

export const formatNumber = (n, opts) => new Intl.NumberFormat(lang, opts).format(n);

/** Taille lisible : 350 Mo, 1,4 Go (unités décimales, comme les fabricants de disques). */
export function formatSize(bytes) {
  const fmt = (v, d) => formatNumber(v, { maximumFractionDigits: d });
  if (!(bytes > 0)) return t('units.kb', { n: fmt(0, 0) });
  if (bytes >= 1e9) return t('units.gb', { n: fmt(bytes / 1e9, 1) });
  if (bytes >= 1e6) return t('units.mb', { n: fmt(bytes / 1e6, 0) });
  return t('units.kb', { n: fmt(Math.max(1, bytes / 1e3), 0) });
}

/** Avancement d'un téléchargement : « 350 Mo / 1,4 Go ». */
export const formatProgress = (got, size) => `${formatSize(got)} / ${formatSize(size)}`;

/** Taille donnée en Mio par foxd (mémoire, place libre). */
export const formatMiB = (mib) => formatSize(mib * 1048576);

/**
 * Temps écoulé depuis ms : « À l'instant », « il y a 5 minutes », « il y a 3 heures », « avant-hier »…
 * dateAfterDay : au-delà d'un jour, la date (« 12 oct. ») plutôt que le nombre de jours.
 */
export function formatAgo(ms, { dateAfterDay = false } = {}) {
  const min = Math.round((Date.now() - ms) / 60000);
  if (min < 1) return t('time.now');
  const rtf = new Intl.RelativeTimeFormat(lang, { numeric: 'auto' });
  if (min < 60) return rtf.format(-min, 'minute');
  if (dateAfterDay && min >= 1440) return formatDateTime(ms, { day: 'numeric', month: 'short' });
  if (min < 2880) return rtf.format(-Math.round(min / 60), 'hour');
  return rtf.format(-Math.round(min / 1440), 'day');
}
/** Date ou heure dans la langue de l'interface (opts : ceux d'Intl.DateTimeFormat). */
export const formatDateTime = (d, opts) => new Intl.DateTimeFormat(lang, opts).format(d);
export const formatTime = (d = new Date()) => formatDateTime(d, { timeStyle: 'short' });
export const formatDate = (d = new Date()) => formatDateTime(d, { weekday: 'long', day: 'numeric', month: 'long' });

/** Durée en minutes → « 3 h 20 » selon la langue. */
export function formatDuration(minutes) {
  const h = Math.floor(minutes / 60), m = minutes % 60;
  return h ? t('time.hours_minutes', { h, m: String(m).padStart(2, '0') }) : t('time.minutes', { m });
}
