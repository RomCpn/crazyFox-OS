// Mots de passe (repris de lastOS) : générateur (caractères ou phrase de passe), entropie, temps de cassage
// estimé, et test d'un mot de passe saisi (rien n'est envoyé ni enregistré). Tirage par crypto.getRandomValues.
import { html, render, $, $$ } from '../../core/dom.js';
import { t, formatNumber } from '../../core/i18n.js';
import { say } from '../../core/announce.js';
import { load, save, copyText, randInt } from './shared.js';

// Liste de mots français (donnée, gardée dans toutes les langues) : ASCII simple, facile à taper sur tout clavier.
const WORDS = Array.from(new Set((
  'abri acier agneau aigle algue ananas ancre anneau arbre arche argent arome astre atlas aube avion avoine bague baie balcon ' +
  'balle bambou banane banc barque bateau bazar bison blason bocal bois bonnet botte bouche bougie boule bourse brebis brique ' +
  'brume bureau cabane cacao cadre cafe caillou calme camion canal canard canne canon carte castor cerf cerise chalet chameau ' +
  'champ charbon chat chene cheval chien citron clou cobra coffre colline comete compas corde coton coude crabe craie crayon ' +
  'cristal cube cuivre cygne dauphin delta dent desert disque dragon drap dune eclair ecorce encre epice epine etang etoile ' +
  'fable falaise farine faucon fenetre feuille figue flamme fleur fleuve foret forge fougere fourmi fraise frene fromage fusee ' +
  'galet gazon genou girafe givre gland globe gorille gourde grain granit grenier grotte guitare hamac hameau harpe herbe hibou ' +
  'hiver horloge jade jardin jasmin jungle kayak laine lampe lapin laurier lavande lezard lierre lion loup lune lynx marais ' +
  'marbre melon menthe miel miroir moulin mousse mouton muscle nacre neige noisette nuage oasis ocean olive ombre onde orage ' +
  'orange orchidee orge ours paille palmier panda papier parfum pelle perle phare piano pierre pigeon pinceau piment pirate ' +
  'plage plume poivre pomme pont prairie prune puits quartz radeau radis raisin rameau recif renard requin riviere robot roche ' +
  'rose rubis ruche sable safran sapin saule savon seigle serpent silex sirop soleil source sucre tambour tapis terre tigre ' +
  'tilleul toit tomate tonnerre torche tortue trefle tresor tulipe tunnel vague vallee vapeur velo vent verger vigne violon ' +
  'volcan wagon yaourt zebre zinc'
).split(' ')));

// Entropie d'une phrase de passe, d'après la taille réelle de la liste : bits par mot, et pour 8 mots, sans et avec
// le nombre (inférieur à 100, placé à l'une des 9 places).
const WORD_BITS = Math.log2(WORDS.length);
const PHRASE_8 = 8 * WORD_BITS, PHRASE_8_NUM = PHRASE_8 + Math.log2(100) + Math.log2(9);

const SETS = { lower: 'abcdefghijklmnopqrstuvwxyz', upper: 'ABCDEFGHIJKLMNOPQRSTUVWXYZ', digits: '0123456789', symbols: '!#$%&*+-=?@^_~.:;' };
const AMBIG = /[Il1O0o]/g;
const SEPARATORS = [['-', 'dash'], [' ', 'space'], ['.', 'dot'], ['_', 'underscore']];

/** Robustesse : [niveau (classe), clé du libellé]. */
const strength = (bits) => (bits < 40 ? ['weak', 'tools.password.weak'] : bits < 60 ? ['medium', 'tools.password.medium']
  : bits < 80 ? ['strong', 'tools.password.strong'] : ['strong', 'tools.password.very_strong']);

const crackTime = (bits) => {
  const sec = Math.pow(2, bits - 1) / 1e10;
  if (sec < 60) return t('tools.password.crack_less_minute');
  if (sec < 3600) return t('tools.password.crack_minutes', { count: Math.round(sec / 60) });
  if (sec < 86400) return t('tools.password.crack_hours', { count: Math.round(sec / 3600) });
  if (sec < 3.15e7) return t('tools.password.crack_days', { count: Math.round(sec / 86400) });
  if (sec < 3.15e10) return t('tools.password.crack_years', { count: Math.round(sec / 3.15e7) });
  return t('tools.password.crack_over_thousand');
};

/** Estimation grossière pour un mot de passe saisi. */
export function estimate(pw) {
  let pool = 0;
  if (/[a-z]/.test(pw)) pool += 26;
  if (/[A-Z]/.test(pw)) pool += 26;
  if (/[0-9]/.test(pw)) pool += 10;
  if (/[^a-zA-Z0-9]/.test(pw)) pool += 20;
  let bits = pw.length * Math.log2(pool || 1);
  if (/(.)\1{2,}/.test(pw)) bits *= 0.8;
  if (/^(?:azerty|qwerty|password|motdepasse|123456|soleil|marseille|bonjour)/i.test(pw)) bits = Math.min(bits, 10);
  if (/^[a-z]+\d{1,4}!?$/i.test(pw)) bits = Math.min(bits, 30);
  return bits;
}

export default {
  async mount(el, scope) {
    const opts = { mode: 'chars', length: 20, sets: ['lower', 'upper', 'digits', 'symbols'], noAmbig: true, words: 8, sep: '-', number: true,
      ...load('password.options', {}) };
    const fill = (v, min, max) => `${((v - min) / (max - min)) * 100}%`;

    render(el, html`
      <div class="tools__grid">
        <section class="card tools__stack" aria-labelledby="pw-h">
          <h2 class="tools__h2" id="pw-h">${t('tools.password.generator')}</h2>
          <fieldset class="segmented">
            <legend class="visually-hidden">${t('tools.password.kind')}</legend>
            <label><input type="radio" name="pw-mode" value="chars" ${opts.mode === 'chars' ? 'checked' : ''}>${t('tools.password.tab_chars')}</label>
            <label><input type="radio" name="pw-mode" value="words" ${opts.mode === 'words' ? 'checked' : ''}>${t('tools.password.tab_words')}</label>
          </fieldset>
          <p class="pw__out" id="pw-out"></p>
          <div class="pw__meter" aria-hidden="true"><i id="pw-meter"></i></div>
          <p class="row__hint" id="pw-info"></p>
          <div class="tools__actions">
            <button class="btn btn--accent" type="button" id="pw-gen">${t('tools.password.generate')}</button>
            <button class="btn" type="button" id="pw-copy">${t('tools.password.copy')}</button>
          </div>
          <div class="tools__stack" id="pw-opt-chars">
            <p class="row__hint">${t('tools.password.chars_why')}</p>
            <div class="tools__field">
              <label class="tools__label" for="pw-len" id="pw-len-l"></label>
              <input class="range" id="pw-len" type="range" min="8" max="64" value="${opts.length}">
            </div>
            <fieldset class="tools__checks">
              <legend class="tools__label">${t('tools.password.sets')}</legend>
              ${Object.keys(SETS).map((k) => html`<label class="tools__check"><input type="checkbox" data-set="${k}" ${opts.sets.includes(k) ? 'checked' : ''}> ${t(`tools.password.set_${k}`)}</label>`)}
              <label class="tools__check"><input type="checkbox" id="pw-amb" ${opts.noAmbig ? 'checked' : ''}> ${t('tools.password.no_ambiguous')}</label>
            </fieldset>
          </div>
          <div class="tools__stack" id="pw-opt-words">
            <p class="row__hint">${t('tools.password.words_why')}</p>
            <div class="tools__field">
              <label class="tools__label" for="pw-nw" id="pw-nw-l"></label>
              <input class="range" id="pw-nw" type="range" min="5" max="12" value="${opts.words}">
            </div>
            <div class="tools__fields">
              <div class="tools__field">
                <label class="tools__label" for="pw-sep">${t('tools.password.separator')}</label>
                <select class="field" id="pw-sep">
                  ${SEPARATORS.map(([v, k]) => html`<option value="${v}" ${opts.sep === v ? 'selected' : ''}>${t(`tools.password.sep_${k}`)}</option>`)}
                </select>
              </div>
              <label class="tools__check"><input type="checkbox" id="pw-num" ${opts.number ? 'checked' : ''}> ${t('tools.password.add_number')}</label>
            </div>
            <p class="row__hint">${t('tools.password.words_note', { count: WORDS.length, bits: formatNumber(WORD_BITS, { maximumFractionDigits: 1 }),
              p8: formatNumber(Math.round(PHRASE_8)), p8num: formatNumber(Math.round(PHRASE_8_NUM)) })}</p>
          </div>
        </section>
        <div class="tools__stack">
          <section class="card tools__stack" aria-labelledby="pw-test-h">
            <h2 class="tools__h2" id="pw-test-h">${t('tools.password.test_title')}</h2>
            <div class="tools__field">
              <label class="tools__label" for="pw-test">${t('tools.password.test_label')}</label>
              <input class="field tools__wide" id="pw-test" type="password" autocomplete="off" spellcheck="false" aria-describedby="pw-tinfo">
            </div>
            <label class="tools__check"><input type="checkbox" id="pw-show"> ${t('tools.password.show')}</label>
            <div class="pw__meter" aria-hidden="true"><i id="pw-tmeter"></i></div>
            <p class="row__hint" id="pw-tinfo">${t('tools.password.nothing_sent')}</p>
          </section>
          <section class="card" aria-labelledby="pw-tips-h">
            <h2 class="tools__h2" id="pw-tips-h">${t('tools.password.tips_title')}</h2>
            <ul class="pw__tips">${[1, 2, 3].map((i) => html`<li>${t(`tools.password.tip_${i}`)}</li>`)}</ul>
          </section>
        </div>
      </div>`);

    const out = $('#pw-out', el), len = $('#pw-len', el), nw = $('#pw-nw', el);
    let current = '';

    const meter = (bar, info, bits, chars) => {
      const [level, key] = strength(bits);
      bar.className = `pw__level pw__level--${level}`;
      bar.style.transform = `scaleX(${Math.min(1, bits / 128)})`;
      info.textContent = [
        t('tools.password.strength', { level: t(key) }),
        t(chars ? 'tools.password.entropy' : 'tools.password.entropy_estimate', { n: formatNumber(Math.round(bits)) }),
        chars ? t('tools.password.chars', { count: chars }) : '',
        t('tools.password.crack_at', { time: crackTime(bits) }),
      ].filter(Boolean).join(' - ');
      return t(key);
    };

    const sync = () => {
      opts.mode = $('input[name="pw-mode"]:checked', el).value;
      opts.length = +len.value;
      opts.words = +nw.value;
      opts.sets = $$('[data-set]', el).filter((c) => c.checked).map((c) => c.dataset.set);
      opts.noAmbig = $('#pw-amb', el).checked;
      opts.sep = $('#pw-sep', el).value;
      opts.number = $('#pw-num', el).checked;
      $('#pw-opt-chars', el).hidden = opts.mode !== 'chars';
      $('#pw-opt-words', el).hidden = opts.mode !== 'words';
      $('#pw-len-l', el).textContent = t('tools.password.length', { count: opts.length });
      $('#pw-nw-l', el).textContent = t('tools.password.word_count', { count: opts.words });
      len.style.setProperty('--fill', fill(opts.length, 8, 64));
      nw.style.setProperty('--fill', fill(opts.words, 5, 12));
      save('password.options', opts);
    };

    /** Génère ; announce : dire le résultat (bouton Générer), pas à chaque mouvement d'un curseur. */
    const generate = (announce = false) => {
      let bits;
      if (opts.mode === 'chars') {
        let pool = opts.sets.map((k) => SETS[k]).join('');
        if (opts.noAmbig) pool = pool.replace(AMBIG, '');
        if (!pool) {
          current = '';
          out.textContent = t('tools.password.no_set');
          $('#pw-info', el).textContent = '';
          $('#pw-meter', el).style.transform = 'scaleX(0)';
          if (announce) say(t('tools.password.no_set'));
          return;
        }
        current = Array.from({ length: opts.length }, () => pool[randInt(pool.length)]).join('');
        bits = opts.length * Math.log2(pool.length);
      } else {
        const words = Array.from({ length: opts.words }, () => WORDS[randInt(WORDS.length)]);
        bits = opts.words * WORD_BITS;
        if (opts.number) {
          words.splice(randInt(opts.words + 1), 0, String(randInt(100)));
          bits += Math.log2(100) + Math.log2(opts.words + 1);
        }
        current = words.join(opts.sep);
      }
      out.textContent = current;
      const level = meter($('#pw-meter', el), $('#pw-info', el), bits, current.length);
      if (announce) say(t('tools.password.generated', { level }));
    };

    el.addEventListener('change', (e) => {
      if (e.target.type === 'range' || e.target.closest('#pw-test, #pw-show')) return;
      sync();
      generate(e.target.type === 'radio');
    });
    for (const r of [len, nw]) r.addEventListener('input', () => { sync(); generate(); });
    $('#pw-gen', el).addEventListener('click', () => generate(true));
    $('#pw-copy', el).addEventListener('click', () => { if (current) copyText(current); });

    // Test : estimation à chaque frappe, dite une fois la saisie arrêtée (pas à chaque touche).
    const test = $('#pw-test', el), tinfo = $('#pw-tinfo', el), tmeter = $('#pw-tmeter', el);
    let sayTimer = 0;
    $('#pw-show', el).addEventListener('change', (e) => { test.type = e.target.checked ? 'text' : 'password'; });
    test.addEventListener('input', () => {
      clearTimeout(sayTimer);
      if (!test.value) {
        tmeter.className = '';
        tmeter.style.transform = 'scaleX(0)';
        tinfo.textContent = t('tools.password.nothing_sent');
        return;
      }
      const level = meter(tmeter, tinfo, estimate(test.value), 0);
      sayTimer = setTimeout(() => say(t('tools.password.strength', { level })), 900);
    });
    scope.cleanup(() => clearTimeout(sayTimer));

    sync();
    generate();
  },
};
