// Mise en forme d'une copie par rsync (utilitaire torrent, sauvegarde) : débit et temps restant.
import { t, formatSize } from '../../core/i18n.js';

/** Débit de rsync (« 11.71MB/s », LC_ALL=C) au format de la langue : « 11,7 Mo/s ». */
export function speedText(s) {
  const m = /^([\d.]+)([kMGT]?)B\/s$/.exec(s ?? '');
  if (!m) return '';
  return `${formatSize(Number(m[1]) * 1024 ** ' kMGT'.indexOf(m[2] || ' '))}/s`;
}

/** Temps restant de rsync (« 1:04:11 ») en heures et minutes, ou secondes sous la minute. */
export function etaText(eta) {
  const [h, min, sec] = (eta ?? '').split(':').map(Number);
  if ([h, min, sec].some(Number.isNaN)) return '';
  if (h) return t('ct.eta_h', { h, min });
  return min ? t('ct.eta_min', { min, count: min }) : t('ct.eta_s', { sec });
}
