// Calculatrice (repris de lastOS) : expressions avec priorités, parenthèses, puissances, pourcentages,
// fonctions (angles en degrés), conversions d'unités et historique des 12 derniers calculs (mémoire locale).
import { html, render, $ } from '../../core/dom.js';
import { t, formatNumber } from '../../core/i18n.js';
import { say } from '../../core/announce.js';
import { load, save, copyText, decimalSep } from './shared.js';

const DEG = Math.PI / 180;
const FUN = {
  sqrt: Math.sqrt, abs: Math.abs, ln: Math.log, log: Math.log10, exp: Math.exp,
  sin: (x) => Math.sin(x * DEG), cos: (x) => Math.cos(x * DEG), tan: (x) => Math.tan(x * DEG),
};

/** Erreur de saisie : clé de traduction et paramètres. */
class InputError extends Error {
  constructor(key, params) { super(key); this.key = key; this.params = params; }
}

/** Analyse descendante : + - ; × ÷ ; signe ; ^ ; % ; nombres, constantes, fonctions, parenthèses. */
export function evaluate(src) {
  const s = src.replace(/×/g, '*').replace(/÷/g, '/').replace(/−/g, '-').replace(/,/g, '.')
    .replace(/π/g, 'pi').replace(/√/g, 'sqrt');
  let i = 0;
  const peek = () => { while (s[i] === ' ') i++; return s[i]; };
  const expr = () => {
    let v = term();
    for (;;) {
      const c = peek();
      if (c === '+') { i++; v += term(); } else if (c === '-') { i++; v -= term(); } else return v;
    }
  };
  const term = () => {
    let v = unary();
    for (;;) {
      const c = peek();
      if (c === '*') { i++; v *= unary(); } else if (c === '/') { i++; v /= unary(); } else return v;
    }
  };
  const unary = () => {
    const c = peek();
    if (c === '-') { i++; return -unary(); }
    if (c === '+') { i++; return unary(); }
    return power();
  };
  const power = () => {
    const b = postfix();
    if (peek() === '^') { i++; return Math.pow(b, unary()); }
    return b;
  };
  const postfix = () => {
    let v = atom();
    while (peek() === '%') { i++; v /= 100; }
    return v;
  };
  const atom = () => {
    const c = peek();
    if (c === '(') {
      i++;
      const v = expr();
      if (peek() !== ')') throw new InputError('tools.calculator.err_paren');
      i++;
      return v;
    }
    const num = /^(\d+\.?\d*|\.\d+)(e[+-]?\d+)?/i.exec(s.slice(i));
    if (num) { i += num[0].length; return parseFloat(num[0]); }
    const id = /^[a-z]+/i.exec(s.slice(i));
    if (id) {
      i += id[0].length;
      const n = id[0].toLowerCase();
      if (n === 'pi') return Math.PI;
      if (n === 'e') return Math.E;
      if (!FUN[n]) throw new InputError('tools.calculator.err_function', { name: n });
      return FUN[n](atom());
    }
    throw new InputError('tools.calculator.err_incomplete');
  };
  const v = expr();
  if (peek() !== undefined) throw new InputError('tools.calculator.err_char', { c: s[i] });
  return v;
}

// Conversions : unité de départ, d'arrivée, formule. Les noms d'unités changent avec la langue (clé), les symboles non.
const U = (k) => ({ key: `tools.calculator.unit_${k}` });
const CONV = [
  ['°C', '°F', (v) => v * 9 / 5 + 32], ['°F', '°C', (v) => (v - 32) * 5 / 9],
  ['km', U('miles'), (v) => v / 1.609344], [U('miles'), 'km', (v) => v * 1.609344],
  ['m', U('feet'), (v) => v / 0.3048], [U('feet'), 'm', (v) => v * 0.3048],
  ['cm', U('inches'), (v) => v / 2.54], [U('inches'), 'cm', (v) => v * 2.54],
  ['kg', U('pounds'), (v) => v / 0.45359237], [U('pounds'), 'kg', (v) => v * 0.45359237],
  [U('litres'), U('us_gallons'), (v) => v / 3.785411784], [U('us_gallons'), U('litres'), (v) => v * 3.785411784],
  [U('knots'), 'km/h', (v) => v * 1.852], ['km/h', U('knots'), (v) => v / 1.852],
  [U('nautical_miles'), 'km', (v) => v * 1.852], ['hPa', 'mmHg', (v) => v * 0.750062],
];
const unit = (u) => (typeof u === 'string' ? u : t(u.key));

// Touches : texte inséré, texte affiché, nom pour le lecteur d'écran (sinon le texte affiché suffit).
const keys = () => {
  const k = (ins, label, name) => ({ ins, label: label ?? ins, name: name && t(`tools.calculator.key_${name}`) });
  const dec = decimalSep();
  return [
    k('sin(', 'sin', 'sin'), k('cos(', 'cos', 'cos'), k('tan(', 'tan', 'tan'), k('√(', '√', 'sqrt'), k('^', '^', 'pow'),
    k('7'), k('8'), k('9'), k('(', '(', 'open'), k(')', ')', 'close'),
    k('4'), k('5'), k('6'), k('×', '×', 'times'), k('÷', '÷', 'divide'),
    k('1'), k('2'), k('3'), k('+', '+', 'plus'), k('−', '−', 'minus'),
    k('0'), k(dec, dec, 'decimal'), k('π', 'π', 'pi'), k('%', '%', 'percent'), k('=', '=', 'equals'),
  ];
};

const HISTORY_MAX = 12;

export default {
  async mount(el) { // écouteurs posés sur le contenu de l'outil : rien à libérer
    const history = load('calc.history', []).filter((h) => Array.isArray(h) && h.length === 2).slice(0, HISTORY_MAX);
    const convIndex = Math.min(Math.max(0, +load('calc.conversion', 0) || 0), CONV.length - 1);
    const show = (v) => (Number.isFinite(v) ? formatNumber(v, { maximumFractionDigits: 10 }) : t('tools.calculator.err_div_zero'));

    render(el, html`
      <div class="tools__grid">
        <section class="card calc" aria-labelledby="calc-h">
          <h2 class="tools__h2" id="calc-h">${t('tools.calculator.calc_title')}</h2>
          <label class="tools__label" for="calc-in">${t('tools.calculator.expression')}</label>
          <input class="field tools__wide calc__input" id="calc-in" type="text" inputmode="decimal" autocomplete="off"
            spellcheck="false" placeholder="${t('tools.calculator.placeholder')}" aria-describedby="calc-help">
          <p class="calc__screen"><span class="visually-hidden">${t('tools.calculator.result')} </span><span id="calc-value">0</span></p>
          <div class="calc__keys">
            ${keys().map((k) => html`<button class="btn calc__key ${/^[0-9]$/.test(k.ins) ? 'calc__key--digit' : ''} ${k.ins === '=' ? 'btn--accent' : ''}"
              type="button" data-k="${k.ins}" ${k.name ? html`aria-label="${k.name}"` : ''}>${k.label}</button>`)}
          </div>
          <div class="tools__actions">
            <button class="btn" type="button" data-k="C">${t('tools.calculator.clear')}</button>
            <button class="btn" type="button" data-k="⌫">${t('tools.calculator.backspace')}</button>
            <button class="btn" type="button" id="calc-copy">${t('tools.calculator.copy_result')}</button>
          </div>
          <p class="row__hint" id="calc-help">${t('tools.calculator.help')}</p>
        </section>
        <div class="tools__stack">
          <section class="card" aria-labelledby="conv-h">
            <h2 class="tools__h2" id="conv-h">${t('tools.calculator.conversions')}</h2>
            <div class="tools__fields">
              <div class="tools__field">
                <label class="tools__label" for="conv-v">${t('tools.calculator.value')}</label>
                <input class="field" id="conv-v" type="text" inputmode="decimal" autocomplete="off" value="20">
              </div>
              <div class="tools__field tools__field--grow">
                <label class="tools__label" for="conv-t">${t('tools.calculator.conversion')}</label>
                <select class="field" id="conv-t">
                  ${CONV.map(([from, to], i) => html`<option value="${i}" ${i === convIndex ? 'selected' : ''}>${t('tools.calculator.conv_option', { from: unit(from), to: unit(to) })}</option>`)}
                </select>
              </div>
            </div>
            <p class="calc__conv" id="conv-out"></p>
          </section>
          <section class="card" aria-labelledby="hist-h">
            <div class="card__head">
              <h2 class="tools__h2" id="hist-h">${t('tools.calculator.history')}</h2>
              <button class="btn btn--ghost" type="button" id="hist-clear">${t('tools.calculator.history_clear')}</button>
            </div>
            <ul class="plain calc__history" id="calc-hist"></ul>
          </section>
        </div>
      </div>`);

    const inp = $('#calc-in', el), value = $('#calc-value', el), hist = $('#calc-hist', el);
    const message = (e) => t(e.key ?? 'tools.calculator.err_incomplete', e.params);

    const preview = () => {
      inp.removeAttribute('aria-invalid');
      if (!inp.value.trim()) { value.textContent = '0'; value.classList.remove('calc__pending'); return; }
      try { value.textContent = show(evaluate(inp.value)); value.classList.remove('calc__pending'); }
      catch { value.classList.add('calc__pending'); } // saisie en cours : dernier résultat valable, estompé
    };

    const drawHistory = () => {
      $('#hist-clear', el).hidden = !history.length;
      render(hist, history.length
        ? history.map(([expr, res], i) => html`<li><button class="btn btn--ghost calc__past" type="button" data-h="${i}"
            aria-label="${t('tools.calculator.history_item', { expr, result: res })}"><span>${expr}</span><b>= ${res}</b></button></li>`)
        : html`<li class="row__hint">${t('tools.calculator.history_empty')}</li>`);
    };

    const run = () => {
      if (!inp.value.trim()) return;
      try {
        const v = evaluate(inp.value);
        const r = show(v);
        history.unshift([inp.value, r]);
        history.length = Math.min(history.length, HISTORY_MAX);
        save('calc.history', history);
        drawHistory();
        value.textContent = r;
        value.classList.remove('calc__pending');
        say(Number.isFinite(v) ? t('tools.calculator.result_said', { result: r }) : r);
        if (Number.isFinite(v)) inp.value = String(+v.toPrecision(12)).replace('.', decimalSep());
      } catch (e) {
        value.textContent = message(e);
        value.classList.remove('calc__pending');
        inp.setAttribute('aria-invalid', 'true');
        say(message(e));
      }
    };

    el.addEventListener('click', (e) => {
      const b = e.target.closest('[data-k]');
      if (b) {
        const k = b.dataset.k;
        if (k === '=') return run();
        if (k === 'C') { inp.value = ''; say(t('tools.calculator.cleared')); }
        else if (k === '⌫') inp.value = inp.value.slice(0, -1);
        else inp.value += k;
        return preview();
      }
      const h = e.target.closest('[data-h]');
      if (h) {
        inp.value = history[+h.dataset.h][0];
        preview();
        inp.focus();
      }
    });
    inp.addEventListener('input', preview);
    inp.addEventListener('keydown', (e) => { if (e.key === 'Enter') { e.preventDefault(); run(); } });
    $('#calc-copy', el).addEventListener('click', () => copyText(value.textContent));
    $('#hist-clear', el).addEventListener('click', () => {
      history.length = 0;
      save('calc.history', history);
      drawHistory();
      say(t('tools.calculator.history_cleared'));
      inp.focus();
    });

    const convOut = $('#conv-out', el), convV = $('#conv-v', el), convT = $('#conv-t', el);
    const convert = () => {
      const [, to, f] = CONV[+convT.value];
      const v = parseFloat(convV.value.replace(',', '.').replace(/\s/g, ''));
      convOut.textContent = Number.isFinite(v)
        ? t('tools.calculator.conv_result', { value: formatNumber(f(v), { maximumFractionDigits: 3 }), unit: unit(to) })
        : t('tools.calculator.conv_invalid');
      return convOut.textContent;
    };
    convV.addEventListener('input', convert);
    convV.addEventListener('keydown', (e) => { if (e.key === 'Enter') say(convert()); });
    convT.addEventListener('change', () => { save('calc.conversion', +convT.value); say(convert()); });

    convert();
    drawHistory();
  },
};
