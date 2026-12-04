// Chronomètre (repris de lastOS) : démarrer, pause, reprendre, tours (durée et total), remise à zéro, et mesure
// du pouls ou de la respiration sur 15 secondes. L'état est gardé au niveau du module : il continue de tourner
// quand on passe à un autre outil de la même fenêtre. L'affichage n'est rafraîchi que pendant la mesure, sur
// place (textContent), sans annonce à chaque instant.
import { html, render, $, focusSoon } from '../../core/dom.js';
import { t } from '../../core/i18n.js';
import { say } from '../../core/announce.js';
import { clock, spoken, tone } from './shared.js';

const TICK_MS = 100;
const C = { start: 0, acc: 0, running: false, laps: [] };
const elapsed = () => C.acc + (C.running ? Date.now() - C.start : 0);

export default {
  async mount(el, scope) {
    render(el, html`
      <div class="tools__grid">
        <section class="card chrono" aria-labelledby="chrono-h">
          <h2 class="visually-hidden" id="chrono-h">${t('tools.stopwatch.name')}</h2>
          <p class="tools__big" id="chrono-disp">${clock(0, true)}</p>
          <div class="tools__actions tools__actions--center">
            <button class="btn btn--accent" type="button" id="chrono-go"></button>
            <button class="btn" type="button" id="chrono-lap">${t('tools.stopwatch.lap')}</button>
            <button class="btn" type="button" id="chrono-reset">${t('tools.stopwatch.reset')}</button>
          </div>
          <div class="chrono__laps-wrap" id="chrono-laps-wrap">
            <table class="data-table tools__table">
              <caption class="visually-hidden">${t('tools.stopwatch.laps')}</caption>
              <thead><tr>
                <th scope="col">${t('tools.stopwatch.lap')}</th>
                <th scope="col" class="tools__num">${t('tools.stopwatch.lap_time')}</th>
                <th scope="col" class="tools__num">${t('tools.stopwatch.total')}</th>
              </tr></thead>
              <tbody id="chrono-laps"></tbody>
            </table>
          </div>
        </section>
        <section class="card" aria-labelledby="pulse-h">
          <h2 class="tools__h2" id="pulse-h">${t('tools.stopwatch.pulse_title')}</h2>
          <p class="tools__text">${t('tools.stopwatch.pulse_help')}</p>
          <div class="tools__actions">
            <button class="btn" type="button" id="pulse-go">${t('tools.stopwatch.pulse_start')}</button>
          </div>
          <div class="tools__field">
            <label class="tools__label" for="pulse-n">${t('tools.stopwatch.counted')}</label>
            <input class="field" id="pulse-n" type="number" min="0" max="300" inputmode="numeric" aria-describedby="pulse-res">
          </div>
          <p class="tools__result" id="pulse-res"></p>
          <p class="row__hint">${t('tools.stopwatch.norms')}</p>
        </section>
      </div>`);

    const disp = $('#chrono-disp', el), go = $('#chrono-go', el), tbody = $('#chrono-laps', el);
    let ui = 0;

    const draw = () => { disp.textContent = clock(elapsed(), true); };
    const drawButton = () => {
      go.textContent = t(C.running ? 'tools.stopwatch.pause' : C.acc ? 'tools.stopwatch.resume' : 'tools.stopwatch.start');
    };
    const drawLaps = () => {
      let prev = 0;
      const rows = C.laps.map((total, i) => { const d = total - prev; prev = total; return { n: i + 1, d, total }; }).reverse();
      $('#chrono-laps-wrap', el).hidden = !rows.length;
      render(tbody, rows.map((r) => html`<tr><th scope="row">${r.n}</th><td class="tools__num">${clock(r.d, true)}</td><td class="tools__num">${clock(r.total, true)}</td></tr>`));
    };
    // Rafraîchissement seulement pendant la mesure et fenêtre visible.
    const loop = () => {
      clearInterval(ui);
      ui = C.running ? setInterval(() => { if (!document.hidden) draw(); }, TICK_MS) : 0;
    };

    go.addEventListener('click', () => {
      if (C.running) {
        C.acc += Date.now() - C.start;
        C.running = false;
        say(t('tools.stopwatch.paused_said', { time: spoken(C.acc, true) }));
      } else {
        C.start = Date.now();
        C.running = true;
        say(t(C.acc ? 'tools.stopwatch.resumed_said' : 'tools.stopwatch.started_said'));
      }
      loop();
      draw();
      drawButton();
    });
    $('#chrono-lap', el).addEventListener('click', () => {
      const now = elapsed();
      if (!now) { say(t('tools.stopwatch.lap_none')); return; }
      const d = now - (C.laps.at(-1) ?? 0);
      C.laps.push(now);
      drawLaps();
      say(t('tools.stopwatch.lap_said', { n: C.laps.length, time: spoken(d, true) }));
    });
    $('#chrono-reset', el).addEventListener('click', () => {
      Object.assign(C, { start: 0, acc: 0, running: false, laps: [] });
      loop();
      draw();
      drawButton();
      drawLaps();
      say(t('tools.stopwatch.reset_said'));
    });

    // Pouls : 15 s comptées, un bip au début et à la fin ; le bouton montre le temps restant et arrête le comptage.
    const pulseBtn = $('#pulse-go', el), pulseN = $('#pulse-n', el), pulseRes = $('#pulse-res', el);
    let pulseTimer = 0;
    const pulseStop = () => { clearInterval(pulseTimer); pulseTimer = 0; pulseBtn.textContent = t('tools.stopwatch.pulse_start'); };
    pulseBtn.addEventListener('click', () => {
      if (pulseTimer) { pulseStop(); say(t('tools.stopwatch.pulse_cancelled')); return; }
      let left = 15;
      tone(880, 0.2);
      say(t('tools.stopwatch.pulse_go'));
      pulseBtn.textContent = t('tools.stopwatch.counting', { n: left });
      pulseTimer = setInterval(() => {
        left--;
        pulseBtn.textContent = t('tools.stopwatch.counting', { n: left });
        if (left > 0) return;
        pulseStop();
        tone(660, 0.5);
        say(t('tools.stopwatch.pulse_done'));
        focusSoon(pulseN, scope);
      }, 1000);
    });
    const pulseResult = () => {
      const n = Math.floor(+pulseN.value);
      pulseRes.textContent = n > 0 ? t('tools.stopwatch.per_minute', { n: n * 4 }) : '';
      return pulseRes.textContent;
    };
    pulseN.addEventListener('input', pulseResult);
    pulseN.addEventListener('change', () => { const r = pulseResult(); if (r) say(r); });

    scope.cleanup(() => { clearInterval(ui); clearInterval(pulseTimer); });
    draw();
    drawButton();
    drawLaps();
    loop();
  },
};
