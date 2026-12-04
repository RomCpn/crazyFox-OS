// Réglages > À propos : bilan de cet ordinateur (foxd : /api/system/checkup). Mesures du disque, du
// processeur (indice 100 = PC de référence de 2015), de la mémoire, du démarrage et de la batterie, avec un
// avis en mots (jamais seulement en couleur) et des conseils concrets pour le rendre plus agréable.
import { html, render, icon, $ } from '../../../core/dom.js';
import { t, formatNumber, formatAgo } from '../../../core/i18n.js';
import { get, post } from '../../../core/api.js';
import { say } from '../../../core/announce.js';

const num = (v, d = 0) => formatNumber(v, { maximumFractionDigits: d });
// En milieu de phrase : « Bilan fait à l'instant », et non « À l'instant ».
const lowerFirst = (s) => s.charAt(0).toLocaleLowerCase() + s.slice(1);

/**
 * Avis par mesure : { key, value, level } (level : good, ok, slow) et conseils (clés de traduction), dans
 * l'ordre où ils aident le plus.
 */
export function assess(c) {
  const rows = [];
  const tips = [];
  // Disque : le temps d'accès sépare nettement disque dur (5 à 20 ms) et SSD (moins de 1 ms).
  if (c.disk_skipped) {
    rows.push({ key: 'disk', value: t(`checkup.disk_skipped_${c.disk_skipped}`), level: 'ok' });
  } else {
    const hdd = c.disk_rotational || c.disk_access_ms > 3;
    const level = hdd ? 'slow' : c.disk_read_mb < 150 ? 'ok' : 'good';
    rows.push({ key: 'disk', level, value: t(hdd ? 'checkup.disk_hdd' : 'checkup.disk_ssd', {
      read: num(c.disk_read_mb), write: num(c.disk_write_mb), access: num(c.disk_access_ms, 1), model: c.disk_model || '-' }) });
    if (hdd) tips.push('checkup.tip_ssd');
  }
  const cpu = c.cpu_single;
  rows.push({ key: 'cpu', level: cpu >= 80 ? 'good' : cpu >= 40 ? 'ok' : 'slow',
    value: t('checkup.cpu_value', { single: num(cpu), multi: num(c.cpu_multi), count: c.cores, name: c.cpu || '-' }) });
  if (cpu < 40) tips.push('checkup.tip_light');
  const gb = c.mem_mb / 1024;
  rows.push({ key: 'memory', level: c.mem_mb >= 5800 ? 'good' : c.mem_mb >= 3500 ? 'ok' : 'slow',
    value: t('checkup.memory_value', { gb: num(gb, 1), zram: num(c.swap_mb / 1024, 1) }) });
  if (c.mem_mb < 3500) tips.push('checkup.tip_memory');
  if (c.boot_seconds) {
    rows.push({ key: 'boot', level: c.boot_seconds <= 30 ? 'good' : c.boot_seconds <= 60 ? 'ok' : 'slow',
      value: t('checkup.boot_value', { s: num(c.boot_seconds) }) });
  }
  if (c.battery_health) {
    const h = c.battery_health;
    rows.push({ key: 'battery', level: h >= 80 ? 'good' : h >= 60 ? 'ok' : 'slow', value: t('checkup.battery_value', { pct: num(h) }) });
    if (h < 60) tips.push('checkup.tip_battery');
  }
  if (c.render === 'soft') tips.push('checkup.tip_soft');
  return { rows, tips };
}

export async function mountCheckup(box, scope) {
  let st = { running: false, last: null };
  let wasRunning = false;

  const draw = () => {
    const c = st.last;
    const a = c && assess(c);
    render(box, html`
      <div class="card checkup">
        <h3 class="settings__label">${t('checkup.title')}</h3>
        <p class="row__hint">${t('checkup.intro')}</p>
        ${a ? html`
          <p class="checkup__summary">${a.tips.length ? t('checkup.summary_tips', { count: a.tips.length }) : t('checkup.summary_good')}</p>
          <dl class="settings__facts checkup__facts">
            ${a.rows.map((r) => html`
              <dt>${t(`checkup.${r.key}`)}</dt>
              <dd><span class="checkup__level checkup__level--${r.level}">${icon(r.level === 'slow' ? 'alert' : 'check')}${t(`checkup.level_${r.level}`)}</span>
                <span class="checkup__value">${r.value}</span></dd>`)}
          </dl>
          ${a.tips.length ? html`
            <h4 class="checkup__tips-title">${t('checkup.tips')}</h4>
            <ul class="checkup__tips">${a.tips.map((k) => html`<li>${t(k)}</li>`)}</ul>` : ''}
          <p class="row__hint">${t('checkup.when', { when: lowerFirst(formatAgo(c.time)) })}</p>` : ''}
        <div class="checkup__actions">
          <button class="btn ${c ? '' : 'btn--accent'}" type="button" id="ck-run" ${st.running ? 'disabled' : ''}>
            ${st.running ? t('checkup.running') : t(c ? 'checkup.again' : 'checkup.run')}</button>
        </div>
      </div>`);
    if (wasRunning && !st.running && c) {
      say(`${t('checkup.done')} ${a.tips.length ? t('checkup.summary_tips', { count: a.tips.length }) : t('checkup.summary_good')}`);
      $('.checkup__summary', box)?.setAttribute('tabindex', '-1');
      $('.checkup__summary', box)?.focus();
    }
    wasRunning = st.running;
  };

  const load = async () => {
    try { st = await get('/system/checkup'); draw(); } catch { /* bilan indisponible : la carte reste vide */ }
  };
  scope.on('system.checkup', load);
  box.addEventListener('click', async (e) => {
    if (!e.target.closest('#ck-run')) return;
    try {
      await post('/system/checkup', {});
      st.running = true;
      wasRunning = true;
      draw();
      say(t('checkup.running'));
    } catch { /* déjà en cours */ }
  });
  await load();
}
