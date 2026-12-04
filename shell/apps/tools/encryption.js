// Chiffrement : fichiers et messages protégés par mot de passe, AES-256-GCM avec une clé
// dérivée par PBKDF2-SHA-256, par le moteur du navigateur (WebCrypto, asynchrone : la page reste réactive).
// Format d'un fichier : magique (4 octets), itérations (4), sel (16), IV (12), puis chiffré de
// [longueur du nom (2), nom d'origine, contenu]. Un message est ce même format en base64, précédé d'un préfixe.
import { html, render, icon, $, $$, markInvalid } from '../../core/dom.js';
import { t, formatNumber, formatSize } from '../../core/i18n.js';
import { say } from '../../core/announce.js';
import { noticeOf, copyText, saveFile } from './shared.js';

const MAGIC = [0x43, 0x46, 0x58, 0x31]; // « CFX1 »
const EXT = '.crazyfox';
const TEXT_PREFIX = 'CRAZYFOX1:';
const ITER = 600000;
const ITER_MIN = 100000, ITER_MAX = 10000000; // acceptées au déchiffrement
const MIN_LENGTH = 8;

class CryptoError extends Error {
  constructor(key, params) { super(key); this.key = key; this.params = params; }
}

async function deriveKey(pass, salt, iter) {
  const base = await crypto.subtle.importKey('raw', new TextEncoder().encode(pass), 'PBKDF2', false, ['deriveKey']);
  return crypto.subtle.deriveKey({ name: 'PBKDF2', salt, iterations: iter, hash: 'SHA-256' }, base,
    { name: 'AES-GCM', length: 256 }, false, ['encrypt', 'decrypt']);
}

export async function encrypt(data, name, pass) {
  const salt = crypto.getRandomValues(new Uint8Array(16));
  const iv = crypto.getRandomValues(new Uint8Array(12));
  const key = await deriveKey(pass, salt, ITER);
  const nameBytes = new TextEncoder().encode(name || '');
  const plain = new Uint8Array(2 + nameBytes.length + data.length);
  new DataView(plain.buffer).setUint16(0, nameBytes.length);
  plain.set(nameBytes, 2);
  plain.set(data, 2 + nameBytes.length);
  const ct = new Uint8Array(await crypto.subtle.encrypt({ name: 'AES-GCM', iv }, key, plain));
  const out = new Uint8Array(36 + ct.length);
  out.set(MAGIC, 0);
  new DataView(out.buffer).setUint32(4, ITER);
  out.set(salt, 8);
  out.set(iv, 24);
  out.set(ct, 36);
  return out;
}

export async function decrypt(buf, pass) {
  const is = (magic) => magic.every((b, i) => buf[i] === b);
  if (buf.length < 36 || !is(MAGIC)) throw new CryptoError('tools.encryption.err_not_ours');
  const iter = new DataView(buf.buffer, buf.byteOffset).getUint32(4);
  // En-tête abîmé ou forgé : des milliards d'itérations figeraient la page, trop peu affaibliraient la clé.
  if (iter < ITER_MIN || iter > ITER_MAX) {
    throw new CryptoError('tools.encryption.err_header', { n: formatNumber(iter), min: formatNumber(ITER_MIN), max: formatNumber(ITER_MAX) });
  }
  const key = await deriveKey(pass, buf.slice(8, 24), iter);
  let plain;
  try {
    plain = new Uint8Array(await crypto.subtle.decrypt({ name: 'AES-GCM', iv: buf.slice(24, 36) }, key, buf.slice(36)));
  } catch {
    throw new CryptoError('tools.encryption.err_password');
  }
  const n = new DataView(plain.buffer).getUint16(0);
  return { name: new TextDecoder().decode(plain.subarray(2, 2 + n)), data: plain.subarray(2 + n) };
}

const b64 = (u8) => {
  let s = '';
  for (let i = 0; i < u8.length; i += 0x8000) s += String.fromCharCode(...u8.subarray(i, i + 0x8000));
  return btoa(s);
};
const unb64 = (s) => Uint8Array.from(atob(s.replace(/\s/g, '')), (c) => c.charCodeAt(0));
// Nom d'enregistrement sans chemin ni caractère de contrôle (le nom vient du fichier chiffré).
const safeName = (name) => name.replace(/[/\\\0-\x1f]/g, '_').replace(/^\.+/, '').slice(0, 200);

export default {
  async mount(el) {
    if (!globalThis.crypto?.subtle) {
      render(el, html`<p class="section-status section-status--error">${t('tools.encryption.no_crypto')}</p>`);
      return;
    }
    render(el, html`
      <p class="section-status" id="enc-msg"></p>
      <div class="tools__grid">
        <section class="card tools__stack" aria-labelledby="enc-pass-h">
          <h2 class="tools__h2" id="enc-pass-h">${t('tools.encryption.password_title')}</h2>
          <div class="tools__field">
            <label class="tools__label" for="enc-p1">${t('tools.encryption.password')}</label>
            <input class="field tools__wide" id="enc-p1" type="password" data-reveal="off" autocomplete="new-password" spellcheck="false">
          </div>
          <div class="tools__field">
            <label class="tools__label" for="enc-p2">${t('tools.encryption.confirm')}</label>
            <input class="field tools__wide" id="enc-p2" type="password" data-reveal="off" autocomplete="new-password" spellcheck="false" aria-describedby="enc-p2-hint">
            <span class="row__hint" id="enc-p2-hint">${t('tools.encryption.confirm_hint')}</span>
          </div>
          <label class="tools__check"><input type="checkbox" id="enc-show"> ${t('tools.encryption.show')}</label>
          <p class="row__hint">${t('tools.encryption.no_recovery')} <a href="#password">${t('tools.encryption.passphrase_link')}</a></p>
        </section>
        <section class="card tools__stack" aria-labelledby="enc-what-h">
          <h2 class="tools__h2" id="enc-what-h">${t('tools.encryption.what')}</h2>
          <fieldset class="segmented">
            <legend class="visually-hidden">${t('tools.encryption.what')}</legend>
            <label><input type="radio" name="enc-mode" value="file" checked>${t('tools.encryption.tab_files')}</label>
            <label><input type="radio" name="enc-mode" value="text">${t('tools.encryption.tab_text')}</label>
          </fieldset>
          <div class="tools__stack" id="enc-file">
            <div class="enc__drop" id="enc-drop">
              <p class="row__hint">${t('tools.encryption.drop')}</p>
              <label class="btn">${icon('folder')}<span>${t('tools.encryption.pick')}</span>
                <input type="file" multiple class="visually-hidden" id="enc-pick"></label>
            </div>
            <ul class="plain enc__files" id="enc-files" aria-label="${t('tools.encryption.files')}"></ul>
            <div class="tools__actions">
              <button class="btn btn--accent" type="button" data-act="enc-file">${icon('lock')}${t('tools.encryption.encrypt')}</button>
              <button class="btn" type="button" data-act="dec-file">${t('tools.encryption.decrypt')}</button>
            </div>
            <p class="row__hint">${t('tools.encryption.file_note', { ext: EXT })}</p>
          </div>
          <div class="tools__stack" id="enc-text" hidden>
            <div class="tools__field">
              <label class="tools__label" for="enc-msg-in">${t('tools.encryption.message')}</label>
              <textarea class="field tools__wide tools__area" id="enc-msg-in" rows="7" spellcheck="false"></textarea>
            </div>
            <div class="tools__actions">
              <button class="btn btn--accent" type="button" data-act="enc-text">${icon('lock')}${t('tools.encryption.encrypt_msg')}</button>
              <button class="btn" type="button" data-act="dec-text">${t('tools.encryption.decrypt_msg')}</button>
              <button class="btn" type="button" data-act="copy">${icon('copy')}${t('tools.encryption.copy')}</button>
            </div>
            <p class="row__hint">${t('tools.encryption.text_note', { prefix: TEXT_PREFIX })}</p>
          </div>
          <p class="enc__busy" id="enc-busy" hidden><span class="spinner" aria-hidden="true"></span><span id="enc-busy-text"></span></p>
        </section>
      </div>
      <p class="row__hint tools__about">${t('tools.encryption.about', { n: formatNumber(ITER) })}</p>`);

    const notice = noticeOf($('#enc-msg', el));
    const p1 = $('#enc-p1', el), p2 = $('#enc-p2', el), msgIn = $('#enc-msg-in', el);
    let files = [];
    let busy = false;

    const pass = (forEnc) => {
      const a = p1.value;
      const fail = (field, key, params) => { notice('error', t(key, params)); markInvalid(field, $('#enc-msg', el)); return null; };
      if (!a) return fail(p1, 'tools.encryption.enter_password');
      if (forEnc && a.length < MIN_LENGTH) return fail(p1, 'tools.encryption.too_short', { count: MIN_LENGTH });
      if (forEnc && a !== p2.value) return fail(p2, 'tools.encryption.mismatch');
      return a;
    };
    const drawFiles = () => render($('#enc-files', el), files.map((f) => html`<li class="enc__file"><span>${f.name}</span><span class="row__hint">${formatSize(f.size)}</span></li>`));
    const setFiles = (list) => {
      files = list;
      drawFiles();
      if (files.length) say(t('tools.encryption.files_chosen', { count: files.length }));
    };
    // Opération en cours : les boutons restent en place (le focus ne se perd pas), les clics sont ignorés.
    const work = async (key, fn) => {
      if (busy) return;
      busy = true;
      $('#enc-busy-text', el).textContent = t(key);
      $('#enc-busy', el).hidden = false;
      notice('', '');
      say(t(key));
      el.setAttribute('aria-busy', 'true');
      try { await fn(); } catch (e) {
        notice('error', e instanceof CryptoError ? t(e.key, e.params) : t('tools.encryption.failed', { msg: e.message }));
      }
      busy = false;
      $('#enc-busy', el).hidden = true;
      el.removeAttribute('aria-busy');
    };

    const actions = {
      'enc-file': () => {
        const p = pass(true);
        if (!p) return;
        if (!files.length) { notice('error', t('tools.encryption.choose_file')); return; }
        work('tools.encryption.encrypting', async () => {
          for (const f of files) saveFile(await encrypt(new Uint8Array(await f.arrayBuffer()), f.name, p), f.name + EXT);
          notice('ok', t('tools.encryption.encrypted', { count: files.length }));
        });
      },
      'dec-file': () => {
        const p = pass(false);
        if (!p) return;
        if (!files.length) { notice('error', t('tools.encryption.choose_encrypted', { ext: EXT })); return; }
        work('tools.encryption.decrypting', async () => {
          for (const f of files) {
            const { name, data } = await decrypt(new Uint8Array(await f.arrayBuffer()), p);
            saveFile(data, safeName(name) || f.name.replace(/\.crazyfox$/i, ''));
          }
          notice('ok', t('tools.encryption.decrypted', { count: files.length }));
        });
      },
      'enc-text': () => {
        const p = pass(true);
        if (!p) return;
        if (!msgIn.value) { notice('error', t('tools.encryption.empty_message')); msgIn.focus(); return; }
        work('tools.encryption.encrypting', async () => {
          msgIn.value = TEXT_PREFIX + b64(await encrypt(new TextEncoder().encode(msgIn.value), '', p));
          notice('ok', t('tools.encryption.msg_encrypted'));
        });
      },
      'dec-text': () => {
        const p = pass(false);
        if (!p) return;
        const v = msgIn.value.trim();
        const prefix = v.startsWith(TEXT_PREFIX) ? TEXT_PREFIX : '';
        if (!prefix) { notice('error', t('tools.encryption.no_prefix', { prefix: TEXT_PREFIX })); return; }
        work('tools.encryption.decrypting', async () => {
          let bytes;
          try { bytes = unb64(v.slice(prefix.length)); } catch { throw new CryptoError('tools.encryption.err_damaged'); }
          msgIn.value = new TextDecoder().decode((await decrypt(bytes, p)).data);
          notice('ok', t('tools.encryption.msg_decrypted'));
        });
      },
      copy: () => { if (msgIn.value) copyText(msgIn.value, notice); },
    };

    el.addEventListener('click', (e) => {
      const b = e.target.closest('[data-act]');
      if (b) actions[b.dataset.act]();
    });
    for (const r of $$('input[name="enc-mode"]', el)) {
      r.addEventListener('change', () => {
        $('#enc-file', el).hidden = r.value !== 'file';
        $('#enc-text', el).hidden = r.value !== 'text';
        notice('', '');
      });
    }
    $('#enc-show', el).addEventListener('change', (e) => { p1.type = p2.type = e.target.checked ? 'text' : 'password'; });
    $('#enc-pick', el).addEventListener('change', (e) => setFiles([...e.target.files]));
    const drop = $('#enc-drop', el);
    drop.addEventListener('dragover', (e) => { e.preventDefault(); drop.classList.add('enc__drop--over'); });
    drop.addEventListener('dragleave', () => drop.classList.remove('enc__drop--over'));
    drop.addEventListener('drop', (e) => {
      e.preventDefault();
      drop.classList.remove('enc__drop--over');
      setFiles([...(e.dataTransfer?.files ?? [])]);
    });
  },
};
