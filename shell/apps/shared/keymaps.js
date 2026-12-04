// Aperçu visuel des dispositions de clavier (Réglages > Clavier, accueil) : les quatre rangées principales,
// caractères sans Maj. Décoratif pour les lecteurs d'écran (la disposition est nommée par la liste).
import { html } from '../../core/dom.js';

// [chiffres, rangée du haut, rangée du milieu, rangée du bas] ; clé : « disposition:variante ».
const AZERTY = ['²&é"\'(-è_çà)=', 'azertyuiop^$', 'qsdfghjklmù*', '<wxcvbn,;:!'];
const US = ['`1234567890-=', 'qwertyuiop[]', 'asdfghjkl;\'\\', 'zxcvbnm,./'];
const KEYMAPS = {
  'fr:': AZERTY,
  'fr:oss': AZERTY,
  'fr:mac': ['@&é"\'(§è!çà)-', 'azertyuiop^$', 'qsdfghjklmù`', '<wxcvbn,;:='],
  'fr:bepo': ['$"«»()@+-/*=%', 'bépoè^vdljzw', 'auie,ctsrnmç', 'êàyx.k\'qghf'],
  'be:': ['²&é"\'(§è!çà)-', 'azertyuiop^$', 'qsdfghjklmùµ', '<wxcvbn,;:='],
  'ch:fr': ['§1234567890\'^', 'qwertzuiopè¨', 'asdfghjkléà$', '<yxcvbnm,.-'],
  'ca:fr': ['#1234567890-=', 'qwertyuiop^¸', 'asdfghjkl;`<', '«zxcvbnm,.é'],
  'us:': US,
  'us:mac': US,
  'us:intl': US,
  'gb:': ['`1234567890-=', 'qwertyuiop[]', 'asdfghjkl;\'#', '\\zxcvbnm,./'],
  'de:': ['^1234567890ß´', 'qwertzuiopü+', 'asdfghjklöä#', '<yxcvbnm,.-'],
  'es:': ['º1234567890\'¡', 'qwertyuiop`+', 'asdfghjklñ´ç', '<zxcvbnm,.-'],
  'it:': ['\\1234567890\'ì', 'qwertyuiopè+', 'asdfghjklòàù', '<zxcvbnm,.-'],
  'pt:': ['\\1234567890\'«', 'qwertyuiop+´', 'asdfghjklçº~', '<zxcvbnm,.-'],
};

/** Aperçu du clavier pour « disposition:variante » (vide si inconnue). */
export function keyboardPreview(key) {
  const rows = KEYMAPS[key];
  if (!rows) return '';
  return html`
    <div class="kbd-preview" aria-hidden="true">
      ${rows.map((r, i) => html`<div class="kbd-preview__row kbd-preview__row--${i}">${[...r].map((c) => html`<span class="kbd-preview__key">${c.toLocaleUpperCase()}</span>`)}</div>`)}
    </div>`;
}
