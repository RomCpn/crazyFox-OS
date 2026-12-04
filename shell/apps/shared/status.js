// Rendus partagés de l'état du système (son, batterie, Wi-Fi).
import { html, raw, icon } from '../../core/dom.js';
import { t, formatDuration } from '../../core/i18n.js';

export const audioIcon = (a) =>
  icon(!a || a.muted || a.volume === 0 ? 'volume-mute' : a.volume < 0.4 ? 'volume-low' : 'volume');

export const batteryIcon = (b) => {
  const w = Math.max(1, Math.round((14 * b.percent) / 100));
  const bolt = b.state === 'charging'
    ? '<path d="M12 8.5 9.5 12h3l-1 3.5" stroke="var(--surface)" stroke-width="3"/><path d="M12 8.5 9.5 12h3l-1 3.5"/>' : '';
  return raw(`<svg class="icon" viewBox="0 0 24 24" aria-hidden="true" focusable="false">
    <rect x="2" y="7" width="18" height="10" rx="2"/><path d="M22 11v2"/>
    <rect x="4" y="9" width="${w}" height="6" rx="1" fill="currentColor" stroke="none"/>${bolt}</svg>`);
};

export const isLow = (b) => b?.present && b.state === 'discharging' && b.percent <= 15;

/** « 72 % — 3 h 20 restantes », « En charge — 85 % »… */
export function batteryText(b) {
  if (!b?.present) return '';
  const pct = t('battery.percent', { value: b.percent });
  if (b.state === 'charging') {
    return b.minutes_left ? t('battery.charging_eta', { pct, time: formatDuration(b.minutes_left) }) : t('battery.charging', { pct });
  }
  if (b.state === 'full') return t('battery.full');
  return b.minutes_left ? t('battery.remaining', { pct, time: formatDuration(b.minutes_left) }) : pct;
}

const bars = (signal) => (signal >= 75 ? 4 : signal >= 50 ? 3 : signal >= 25 ? 2 : 1);

/** Barres du signal Wi-Fi (barre des tâches, centre de contrôle, liste des réseaux). */
export const signalIcon = (signal) => html`
  <svg class="icon wifi-bars" viewBox="0 0 24 24" aria-hidden="true" data-level="${bars(signal)}">
    <path class="b1" d="M10.5 19.5a2 2 0 0 1 3 0"/><path class="b2" d="M8 16.5a6 6 0 0 1 8 0"/>
    <path class="b3" d="M5 13a10 10 0 0 1 14 0"/><path class="b4" d="M2 9.5a15 15 0 0 1 20 0"/>
  </svg>`;
