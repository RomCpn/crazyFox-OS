// Morse (repris de lastOS) : texte vers Morse et Morse vers texte (sens détecté), son, signal lumineux plein
// écran, SOS en boucle, vitesse réglable et table de référence qui tape les signes.
// Signal lumineux : au plus 3 éclairs par seconde (WCAG 2.3.1), d'où une vitesse plafonnée pour la lumière.
import { html, render, $ } from '../../core/dom.js';
import { t } from '../../core/i18n.js';
import { say } from '../../core/announce.js';
import { load, save, copyText, audioContext } from './shared.js';

const CODE = {
  A: '.-', B: '-...', C: '-.-.', D: '-..', E: '.', F: '..-.', G: '--.', H: '....', I: '..', J: '.---',
  K: '-.-', L: '.-..', M: '--', N: '-.', O: '---', P: '.--.', Q: '--.-', R: '.-.', S: '...', T: '-',
  U: '..-', V: '...-', W: '.--', X: '-..-', Y: '-.--', Z: '--..',
  0: '-----', 1: '.----', 2: '..---', 3: '...--', 4: '....-', 5: '.....', 6: '-....', 7: '--...', 8: '---..', 9: '----.',
  '.': '.-.-.-', ',': '--..--', '?': '..--..', "'": '.----.', '!': '-.-.--', '/': '-..-.', '(': '-.--.', ')': '-.--.-',
  '&': '.-...', ':': '---...', ';': '-.-.-.', '=': '-...-', '+': '.-.-.', '-': '-....-', '_': '..--.-', '"': '.-..-.',
  '@': '.--.-.', 'É': '..-..',
};
const DECODE = Object.fromEntries(Object.entries(CODE).map(([k, v]) => [v, k]));
// Tous les caractères de la table (pour savoir si un texte est déjà du Morse).
const isMorse = (s) => /^[\s.\-/·•–\u2014\u2212_]+$/.test(s) && /[.\-·•–\u2014\u2212]/.test(s);
const pretty = (code) => code.replace(/\./g, '·').replace(/-/g, '\u2212'); // point médian et signe moins, centrés

export const toMorse = (text) => text.toUpperCase().replace(/É/g, '\u0001').normalize('NFD').replace(/[̀-ͯ]/g, '')
  .replace(/\u0001/g, 'É').trim().split(/\s+/)
  .map((w) => [...w].map((c) => CODE[c] || '').filter(Boolean).join(' ')).filter(Boolean).join(' / ');

export const fromMorse = (code) => code.trim().replace(/[·•]/g, '.').replace(/[–\u2014\u2212_]/g, '-')
  .split(/\s*\/\s*|\s{3,}/)
  .map((w) => w.trim().split(/\s+/).map((s) => DECODE[s] || (s ? '�' : '')).join('')).join(' ');

const FLASH_UNIT_MIN = 1 / 6; // s : un point allumé puis éteint = 1/3 s, soit 3 éclairs par seconde au plus
const SOS = '... --- ...';

export default {
  async mount(el, scope) {
    const wpm0 = Math.min(30, Math.max(5, +load('morse.wpm', 12) || 12));
    render(el, html`
      <div class="tools__grid">
        <section class="card tools__stack" aria-labelledby="morse-h">
          <h2 class="visually-hidden" id="morse-h">${t('tools.morse.translate')}</h2>
          <div class="tools__field">
            <label class="tools__label" for="morse-in">${t('tools.morse.input')}</label>
            <textarea class="field tools__wide tools__area" id="morse-in" rows="3" spellcheck="false">${t('tools.morse.sample')}</textarea>
          </div>
          <p class="tools__eyebrow" id="morse-dir"></p>
          <p class="morse__out" id="morse-out"></p>
          <div class="tools__actions">
            <button class="btn btn--accent" type="button" id="morse-play">${t('tools.morse.play')}</button>
            <button class="btn" type="button" id="morse-flash">${t('tools.morse.flash')}</button>
            <button class="btn" type="button" id="morse-sos">${t('tools.morse.sos_loop')}</button>
            <button class="btn" type="button" id="morse-copy">${t('tools.morse.copy')}</button>
            <button class="btn btn--danger" type="button" id="morse-stop" hidden>${t('tools.morse.stop')}</button>
          </div>
          <div class="tools__field">
            <label class="tools__label" for="morse-wpm" id="morse-wpm-l">${t('tools.morse.speed', { n: wpm0 })}</label>
            <input class="range" id="morse-wpm" type="range" min="5" max="30" value="${wpm0}" aria-valuetext="${t('tools.morse.speed_value', { n: wpm0 })}">
          </div>
          <p class="row__hint">${t('tools.morse.note')}</p>
        </section>
        <section class="card" aria-labelledby="morse-table-h">
          <h2 class="tools__h2" id="morse-table-h">${t('tools.morse.table_title')}</h2>
          <p class="row__hint">${t('tools.morse.table_help')}</p>
          <div class="morse__table" id="morse-table">
            ${Object.entries(CODE).map(([k, v]) => html`<button class="morse__key" type="button" data-key="${k}"
              aria-label="${k}, ${[...v].map((s) => t(s === '.' ? 'tools.morse.dot' : 'tools.morse.dash')).join(' ')}"><b>${k}</b><span aria-hidden="true">${pretty(v)}</span></button>`)}
            <button class="morse__key morse__key--wide" type="button" data-key=" "><b>${t('tools.morse.space')}</b></button>
            <button class="morse__key morse__key--wide" type="button" data-key="back" aria-label="${t('tools.morse.back_label')}"><b>${t('tools.morse.back')}</b></button>
          </div>
        </section>
      </div>
      <dialog class="morse__flash" id="morse-overlay" aria-label="${t('tools.morse.flash')}">
        <button class="btn" type="button" id="morse-overlay-stop">${t('tools.morse.stop')}</button>
      </dialog>`);

    const input = $('#morse-in', el), out = $('#morse-out', el), wpm = $('#morse-wpm', el);
    const overlay = $('#morse-overlay', el), stopBtn = $('#morse-stop', el);
    let player = null;

    const update = () => {
      const v = input.value, morse = isMorse(v);
      $('#morse-dir', el).textContent = t(morse ? 'tools.morse.to_text' : 'tools.morse.to_morse');
      out.textContent = morse ? fromMorse(v) : pretty(toMorse(v));
    };
    const code = () => (isMorse(input.value) ? input.value.replace(/[·•]/g, '.').replace(/[–\u2014\u2212_]/g, '-') : toMorse(input.value));

    function stop(announce = true) {
      if (!player) return;
      player.timers.forEach(clearTimeout);
      if (player.gain) {
        player.gain.gain.cancelScheduledValues(0);
        player.gain.gain.value = 0;
        try { player.osc.stop(); } catch { /* déjà arrêté */ }
      }
      const light = player.light, from = player.from;
      player = null;
      if (overlay.open) overlay.close();
      overlay.classList.remove('morse__flash--lit');
      stopBtn.hidden = true;
      if (light && from?.isConnected) from.focus();
      if (announce) say(t('tools.morse.stopped'));
    }

    function play(morse, { light = false, loop = false } = {}, from = null) {
      stop(false);
      if (!morse.trim()) { say(t('tools.morse.nothing')); return; }
      let unit = 1.2 / +wpm.value;
      if (light) unit = Math.max(unit, FLASH_UNIT_MIN);
      const events = [];
      let at = 0;
      morse.trim().split(/\s*\/\s*/).forEach((word, wi) => {
        if (wi) at += unit * 4; // 3 unités après la lettre + 4 = 7 entre les mots
        word.split(/\s+/).forEach((letter, li) => {
          if (li) at += unit * 2;
          [...letter].forEach((s, si) => {
            if (si) at += unit;
            const d = s === '-' ? unit * 3 : unit;
            events.push([at, d]);
            at += d;
          });
        });
      });
      const total = at + unit * 7;
      player = { timers: [], light, from };
      const ctx = audioContext();
      if (ctx) {
        const osc = ctx.createOscillator(), gain = ctx.createGain();
        osc.frequency.value = 650;
        gain.gain.value = 0;
        osc.connect(gain);
        gain.connect(ctx.destination);
        const t0 = ctx.currentTime + 0.1;
        const reps = loop ? 20 : 1;
        for (let r = 0; r < reps; r++) {
          for (const [s, d] of events) {
            const a = t0 + r * total + s;
            gain.gain.setValueAtTime(0, a);
            gain.gain.linearRampToValueAtTime(0.3, a + 0.004);
            gain.gain.setValueAtTime(0.3, a + d - 0.004);
            gain.gain.linearRampToValueAtTime(0, a + d);
          }
        }
        osc.start(t0);
        osc.stop(t0 + reps * total);
        Object.assign(player, { osc, gain });
      }
      stopBtn.hidden = false;
      if (light) overlay.showModal(); // plein écran, focus sur « Arrêter », Échap ferme

      let cycles = 0;
      const cycle = () => {
        const p = player;
        if (light) {
          for (const [s, d] of events) {
            p.timers.push(setTimeout(() => overlay.classList.add('morse__flash--lit'), 100 + s * 1000));
            p.timers.push(setTimeout(() => overlay.classList.remove('morse__flash--lit'), 100 + (s + d) * 1000));
          }
        }
        p.timers.push(setTimeout(() => {
          if (player !== p) return;
          if (loop && ++cycles < 20) cycle();
          else stop(false);
        }, 100 + total * 1000));
      };
      cycle();
      say(t(loop ? 'tools.morse.sos_started' : light ? 'tools.morse.flash_started' : 'tools.morse.playing'));
    }

    input.addEventListener('input', update);
    // La table tape : une lettre dans un texte, son code dans du Morse (lettres séparées par une espace, mots par « / »).
    $('#morse-table', el).addEventListener('click', (e) => {
      const b = e.target.closest('button[data-key]');
      if (!b) return;
      const k = b.dataset.key, v = input.value, morse = v.trim() && isMorse(v);
      if (k === 'back') input.value = morse ? v.replace(/\s*\S+\s*$/, '') : v.slice(0, -1);
      else if (morse) input.value = v.replace(/\s*$/, '') + (k === ' ' ? ' / ' : ` ${CODE[k]}`);
      else input.value = v + k;
      update();
    });
    wpm.addEventListener('input', () => {
      $('#morse-wpm-l', el).textContent = t('tools.morse.speed', { n: +wpm.value });
      wpm.setAttribute('aria-valuetext', t('tools.morse.speed_value', { n: +wpm.value }));
      wpm.style.setProperty('--fill', `${((wpm.value - 5) / 25) * 100}%`);
    });
    wpm.addEventListener('change', () => save('morse.wpm', +wpm.value));
    wpm.style.setProperty('--fill', `${((wpm0 - 5) / 25) * 100}%`);
    $('#morse-play', el).addEventListener('click', (e) => play(code(), {}, e.currentTarget));
    $('#morse-flash', el).addEventListener('click', (e) => play(code(), { light: true }, e.currentTarget));
    $('#morse-sos', el).addEventListener('click', (e) => play(SOS, { light: true, loop: true }, e.currentTarget));
    $('#morse-copy', el).addEventListener('click', () => copyText(out.textContent));
    stopBtn.addEventListener('click', () => stop());
    overlay.addEventListener('click', () => stop());
    overlay.addEventListener('close', () => stop());
    const onKey = (e) => { if (e.key === 'Escape' && player) { e.preventDefault(); stop(); } };
    document.addEventListener('keydown', onKey);

    scope.cleanup(() => { stop(false); document.removeEventListener('keydown', onKey); });
    update();
  },
};
