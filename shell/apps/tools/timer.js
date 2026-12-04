// Minuteur (repris de lastOS) : durée en heures, minutes, secondes ou préréglage, pause, reprise, sonnerie
// (Web Audio) et annonce au lecteur d'écran à la fin. L'état et la fin sont gardés au niveau du module : le
// minuteur continue, et sonne, quand on passe à un autre outil de la même fenêtre (Échap arrête alors la
// sonnerie). Il s'arrête avec la fenêtre. L'affichage est mis à jour sur place, seulement pendant le décompte.
import { html, render, $, $$, focusSoon } from '../../core/dom.js';
import { t } from '../../core/i18n.js';
import { say } from '../../core/announce.js';
import { load, save, clock, spoken, tone, audioContext } from './shared.js';

const TICK_MS = 250;
const RING_MS = 900;
const RING_MAX = 120; // environ 2 minutes de sonnerie
// Préréglages : clé du libellé, durée en secondes.
const PRESETS = [['tea', 240], ['soft_egg', 180], ['hard_egg', 540], ['pasta', 600], ['rice', 720], ['break', 900], ['nap', 1200]];

const T = { end: 0, left: 0, total: 0, running: false, label: '', title: '', ringing: false, endTimer: 0, alarm: 0 };
let ui = null; // { draw, onRing } de l'outil affiché, null sinon

function stopRing() {
  clearInterval(T.alarm);
  T.alarm = 0;
  if (!T.ringing) return;
  T.ringing = false;
  document.removeEventListener('keydown', escStop, true);
  document.title = T.title;
}
function escStop(e) {
  if (e.key !== 'Escape' || !T.ringing) return;
  e.preventDefault();
  stopRing();
  T.left = 0;
  T.total = 0;
  say(t('tools.timer.alarm_stopped'));
  ui?.draw();
}

function ring() {
  T.ringing = true;
  let n = 0;
  const beep = () => {
    tone(988, 0.15, 0.4, 'square');
    setTimeout(() => tone(1319, 0.15, 0.4, 'square'), 180);
    if (++n > RING_MAX) { stopRing(); ui?.draw(); }
  };
  beep();
  clearInterval(T.alarm);
  T.alarm = setInterval(beep, RING_MS);
  document.addEventListener('keydown', escStop, true);
  T.title = document.title;
  document.title = t('tools.timer.done_title');
  say(ui ? t('tools.timer.done_said', { label: T.label || t('tools.timer.name') }) : t('tools.timer.done_elsewhere'));
  ui?.onRing();
}

function finish() {
  T.left = 0;
  T.running = false;
  T.endTimer = 0;
  ring();
  ui?.draw();
}

function start(ms) {
  audioContext(); // créé pendant le geste de l'utilisateur, pour pouvoir sonner plus tard
  if (!T.left) { T.total = ms; T.left = ms; }
  if (T.left <= 0) return false;
  T.end = Date.now() + T.left;
  T.running = true;
  clearTimeout(T.endTimer);
  T.endTimer = setTimeout(finish, T.left);
  return true;
}
function pause() {
  T.running = false;
  clearTimeout(T.endTimer);
  T.left = Math.max(0, T.end - Date.now());
}
function reset() {
  stopRing();
  pause();
  Object.assign(T, { left: 0, total: 0, label: '' });
}

export default {
  async mount(el, scope) {
    const last = load('timer.last', { h: 0, m: 5, s: 0 });
    const num = (v, max) => Math.min(max, Math.max(0, Math.floor(+v) || 0));

    render(el, html`
      <div class="tools__grid">
        <section class="card timer" aria-labelledby="timer-h">
          <h2 class="visually-hidden" id="timer-h">${t('tools.timer.name')}</h2>
          <p class="timer__label" id="timer-label"></p>
          <p class="tools__big" id="timer-disp"></p>
          <div class="timer__bar" aria-hidden="true"><i id="timer-bar"></i></div>
          <fieldset class="timer__inputs" id="timer-inputs">
            <legend class="tools__label">${t('tools.timer.duration')}</legend>
            ${[['h', 99, last.h], ['m', 59, last.m], ['s', 59, last.s]].map(([k, max, v]) => html`
              <div class="tools__field">
                <label class="tools__label" for="timer-${k}">${t(`tools.timer.unit_${k}`)}</label>
                <input class="field timer__num" id="timer-${k}" type="number" min="0" max="${max}" inputmode="numeric" value="${num(v, max)}">
              </div>`)}
          </fieldset>
          <div class="tools__actions tools__actions--center">
            <button class="btn btn--accent" type="button" id="timer-go"></button>
            <button class="btn" type="button" id="timer-reset">${t('tools.timer.reset')}</button>
          </div>
          <button class="btn btn--accent timer__stop" type="button" id="timer-stop" hidden>${t('tools.timer.stop_alarm')}</button>
        </section>
        <section class="card" aria-labelledby="presets-h">
          <h2 class="tools__h2" id="presets-h">${t('tools.timer.presets')}</h2>
          <ul class="plain timer__presets">
            ${PRESETS.map(([k, sec], i) => html`<li><button class="btn btn--ghost timer__preset" type="button" data-p="${i}"
              aria-label="${t('tools.timer.preset_start', { label: t(`tools.timer.preset_${k}`), duration: spoken(sec * 1000) })}">
              <span>${t(`tools.timer.preset_${k}`)}</span><b class="tools__num">${clock(sec * 1000)}</b></button></li>`)}
          </ul>
          <p class="row__hint">${t('tools.timer.note')}</p>
        </section>
      </div>`);

    const disp = $('#timer-disp', el), bar = $('#timer-bar', el), go = $('#timer-go', el), stop = $('#timer-stop', el);
    const fields = { h: $('#timer-h', el), m: $('#timer-m', el), s: $('#timer-s', el) };
    const inputsMs = () => (num(fields.h.value, 99) * 3600 + num(fields.m.value, 59) * 60 + num(fields.s.value, 59)) * 1000;
    let tick = 0;

    const drawTime = () => {
      const ms = T.running ? Math.max(0, T.end - Date.now()) : T.left || (T.ringing ? 0 : inputsMs());
      disp.textContent = clock(Math.ceil(ms / 1000) * 1000);
      bar.style.transform = `scaleX(${T.total ? 1 - ms / T.total : 0})`;
    };
    const draw = () => {
      drawTime();
      go.textContent = t(T.running ? 'tools.timer.pause' : T.left ? 'tools.timer.resume' : 'tools.timer.start');
      $('#timer-label', el).textContent = T.label;
      stop.hidden = !T.ringing;
      clearInterval(tick);
      tick = T.running ? setInterval(() => { if (!document.hidden) drawTime(); }, TICK_MS) : 0;
    };
    const onRing = () => {
      // Le bouton d'arrêt apparaît : il prend le focus si celui-ci était dans l'outil (ou nulle part).
      const a = document.activeElement;
      if (!a || a === document.body || el.contains(a)) focusSoon(() => T.ringing && stop, scope);
    };
    ui = { draw, onRing };

    const begin = (label) => {
      const ms = T.left || inputsMs();
      if (!start(ms)) { say(t('tools.timer.zero')); fields.m.focus(); return; }
      if (label !== undefined) T.label = label;
      save('timer.last', { h: num(fields.h.value, 99), m: num(fields.m.value, 59), s: num(fields.s.value, 59) });
      draw();
      say(t('tools.timer.started_said', { duration: spoken(T.left) }));
    };

    go.addEventListener('click', () => {
      stopRing();
      if (T.running) {
        pause();
        draw();
        say(t('tools.timer.paused_said', { duration: spoken(T.left) }));
      } else begin();
    });
    $('#timer-reset', el).addEventListener('click', () => { reset(); draw(); say(t('tools.timer.reset_said')); });
    stop.addEventListener('click', () => {
      stopRing();
      T.left = 0;
      T.total = 0;
      draw();
      go.focus();
      say(t('tools.timer.alarm_stopped'));
    });
    for (const f of Object.values(fields)) {
      f.addEventListener('input', () => { if (!T.running) { T.left = 0; T.total = 0; T.label = ''; draw(); } });
    }
    for (const b of $$('[data-p]', el)) {
      b.addEventListener('click', () => {
        const [k, sec] = PRESETS[+b.dataset.p];
        reset();
        fields.h.value = Math.floor(sec / 3600);
        fields.m.value = Math.floor(sec / 60) % 60;
        fields.s.value = sec % 60;
        begin(t(`tools.timer.preset_${k}`));
      });
    }

    scope.cleanup(() => { clearInterval(tick); if (ui?.draw === draw) ui = null; });
    draw();
  },
};
