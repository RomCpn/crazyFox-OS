// QR code (repris de lastOS) : texte libre, réseau Wi-Fi, position GPS, carte de contact ; niveau de correction,
// contenu encodé, enregistrement en PNG, et lecture d'une photo quand le moteur sait détecter les codes
// (BarcodeDetector : absent de WebKitGTK aujourd'hui, la partie lecture n'est alors pas affichée).
import { html, render, icon, $ } from '../../core/dom.js';
import { t } from '../../core/i18n.js';
import { say } from '../../core/announce.js';
import { load, save, noticeOf, copyText, saveFile } from './shared.js';
import { encode, toCanvas } from './qr.js';

const escWifi = (s) => s.replace(/([\\;,:"])/g, '\\$1');
const coord = (s) => s.replace(',', '.').replace(/\s/g, '');

// Types : champs [nom, type de champ, autocomplete], fabrication du texte encodé.
const TYPES = {
  text: { fields: [['text', 'textarea']], build: (v) => v.text },
  wifi: {
    fields: [['ssid', 'text'], ['password', 'text'], ['security', 'select']],
    build: (v) => `WIFI:T:${v.security || 'nopass'};S:${escWifi(v.ssid)};P:${v.security ? escWifi(v.password) : ''};;`,
  },
  geo: { fields: [['lat', 'text'], ['lon', 'text']], build: (v) => (v.lat || v.lon ? `geo:${coord(v.lat)},${coord(v.lon)}` : '') },
  contact: {
    fields: [['name', 'text', 'name'], ['phone', 'tel', 'tel'], ['email', 'email', 'email']],
    build: (v) => `BEGIN:VCARD\nVERSION:3.0\nFN:${v.name}\nTEL:${v.phone}\n${v.email ? `EMAIL:${v.email}\n` : ''}END:VCARD`,
  },
};
const SECURITY = [['WPA', 'wpa'], ['WEP', 'wep'], ['', 'none']];
const LEVELS = ['L', 'M', 'Q', 'H'];

export default {
  async mount(el) {
    const prefs = { type: 'text', ecl: 'M', ...load('qrcode.options', {}) };
    if (!TYPES[prefs.type]) prefs.type = 'text';
    if (!LEVELS.includes(prefs.ecl)) prefs.ecl = 'M';
    const canRead = 'BarcodeDetector' in globalThis;

    render(el, html`
      <p class="section-status" id="qr-msg"></p>
      <div class="tools__grid">
        <section class="card tools__stack" aria-labelledby="qr-h">
          <h2 class="tools__h2" id="qr-h">${t('tools.qrcode.content')}</h2>
          <div class="tools__field">
            <label class="tools__label" for="qr-type">${t('tools.qrcode.type')}</label>
            <select class="field" id="qr-type">
              ${Object.keys(TYPES).map((k) => html`<option value="${k}" ${k === prefs.type ? 'selected' : ''}>${t(`tools.qrcode.type_${k}`)}</option>`)}
            </select>
          </div>
          <div class="tools__stack" id="qr-fields"></div>
          <div class="tools__field">
            <label class="tools__label" for="qr-ecl">${t('tools.qrcode.ecl')}</label>
            <select class="field tools__wide" id="qr-ecl">
              ${LEVELS.map((l) => html`<option value="${l}" ${l === prefs.ecl ? 'selected' : ''}>${t(`tools.qrcode.ecl_${l}`)}</option>`)}
            </select>
          </div>
          <details class="qr__raw">
            <summary>${t('tools.qrcode.raw')}</summary>
            <pre id="qr-raw"></pre>
          </details>
        </section>
        <div class="tools__stack">
          <section class="card qr__box" aria-labelledby="qr-img-h">
            <h2 class="visually-hidden" id="qr-img-h">${t('tools.qrcode.image')}</h2>
            <canvas class="qr__canvas" id="qr-canvas" width="300" height="300" role="img"></canvas>
            <p class="row__hint" id="qr-meta"></p>
            <div class="tools__actions tools__actions--center">
              <button class="btn btn--accent" type="button" id="qr-save">${icon('download')}${t('tools.qrcode.save_png')}</button>
              <button class="btn" type="button" id="qr-copy">${icon('copy')}${t('tools.qrcode.copy_content')}</button>
            </div>
          </section>
          ${canRead ? html`<section class="card tools__stack" aria-labelledby="qr-read-h">
            <h2 class="tools__h2" id="qr-read-h">${t('tools.qrcode.read_title')}</h2>
            <label class="btn">${icon('folder')}<span>${t('tools.qrcode.choose_photo')}</span>
              <input type="file" accept="image/*" class="visually-hidden" id="qr-read"></label>
            <pre class="qr__read-out" id="qr-read-out"></pre>
          </section>` : ''}
        </div>
      </div>`);

    const notice = noticeOf($('#qr-msg', el));
    const typeSel = $('#qr-type', el), eclSel = $('#qr-ecl', el), canvas = $('#qr-canvas', el);
    let current = '';
    let tooLong = false; // l'erreur n'est dite qu'à son apparition, pas à chaque frappe

    const fields = () => {
      const type = typeSel.value;
      render($('#qr-fields', el), TYPES[type].fields.map(([k, kind, ac]) => {
        const id = `qr-f-${k}`, label = html`<label class="tools__label" for="${id}">${t(`tools.qrcode.field_${k}`)}</label>`;
        if (kind === 'textarea') {
          return html`<div class="tools__field">${label}<textarea class="field tools__wide tools__area" id="${id}" data-f="${k}" rows="4">${t('tools.qrcode.sample_text')}</textarea></div>`;
        }
        if (kind === 'select') {
          return html`<div class="tools__field">${label}<select class="field" id="${id}" data-f="${k}">
            ${SECURITY.map(([v, n]) => html`<option value="${v}">${t(`tools.qrcode.security_${n}`)}</option>`)}</select></div>`;
        }
        return html`<div class="tools__field">${label}<input class="field tools__wide" id="${id}" data-f="${k}" type="${kind}"
          autocomplete="${ac || 'off'}" spellcheck="false" ${k === 'lat' || k === 'lon' ? html`inputmode="decimal"` : ''}></div>`;
      }));
    };

    const draw = () => {
      const v = {};
      for (const f of el.querySelectorAll('[data-f]')) v[f.dataset.f] = f.value.trim();
      current = TYPES[typeSel.value].build(v);
      $('#qr-raw', el).textContent = current;
      try {
        const qr = encode(current || ' ', eclSel.value);
        toCanvas(qr, canvas, Math.max(4, Math.floor(600 / (qr.size + 8))));
        canvas.setAttribute('aria-label', current ? t('tools.qrcode.image_of', { content: current.replace(/\n/g, ', ') }) : t('tools.qrcode.image_empty'));
        $('#qr-meta', el).textContent = t('tools.qrcode.meta', { v: qr.version, size: qr.size, count: new TextEncoder().encode(current).length });
        $('#qr-save', el).disabled = false;
        if (tooLong) notice('', '');
        tooLong = false;
      } catch {
        canvas.getContext('2d').clearRect(0, 0, canvas.width, canvas.height);
        canvas.setAttribute('aria-label', t('tools.qrcode.too_long'));
        $('#qr-meta', el).textContent = '';
        $('#qr-save', el).disabled = true;
        if (!tooLong) notice('error', t('tools.qrcode.too_long'));
        tooLong = true;
      }
    };
    const remember = () => save('qrcode.options', { type: typeSel.value, ecl: eclSel.value });

    typeSel.addEventListener('change', () => { remember(); fields(); draw(); });
    eclSel.addEventListener('change', () => { remember(); draw(); });
    $('#qr-fields', el).addEventListener('input', draw);
    $('#qr-save', el).addEventListener('click', () => {
      const name = `qrcode-${typeSel.value}.png`;
      canvas.toBlob((b) => {
        if (!b) return;
        saveFile(b, name, 'image/png');
        notice('ok', t('tools.qrcode.saved', { name }));
      }, 'image/png');
    });
    $('#qr-copy', el).addEventListener('click', () => { if (current) copyText(current, notice); });
    if (canRead) {
      $('#qr-read', el).addEventListener('change', async (e) => {
        const [f] = e.target.files;
        if (!f) return;
        const outEl = $('#qr-read-out', el);
        try {
          const bmp = await createImageBitmap(f);
          const codes = await new globalThis.BarcodeDetector({ formats: ['qr_code'] }).detect(bmp);
          outEl.textContent = codes.length ? codes.map((c) => c.rawValue).join('\n\n') : t('tools.qrcode.none_found');
          say(codes.length ? t('tools.qrcode.read_ok', { content: outEl.textContent }) : outEl.textContent);
        } catch (err) {
          outEl.textContent = t('tools.qrcode.read_failed', { msg: err.message });
          say(outEl.textContent);
        }
      });
    }

    fields();
    draw();
  },
};
