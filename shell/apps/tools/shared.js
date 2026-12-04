// Outils communs aux petits outils : mémoire locale (commodités seulement), messages visibles et annoncés,
// copie, enregistrement de fichier, durées affichées et dites, sons (Web Audio), tirage au sort sûr.
import { t, formatNumber } from '../../core/i18n.js';
import { say } from '../../core/announce.js';
import { statusOf } from '../../core/status.js';

const PREFIX = 'crazyfox.tools.';

/** Lecture en mémoire locale ; fallback si elle est vide, illisible ou refusée. */
export function load(key, fallback) {
  try {
    const v = localStorage.getItem(PREFIX + key);
    return v == null ? fallback : JSON.parse(v);
  } catch {
    return fallback;
  }
}

export function save(key, value) {
  try { localStorage.setItem(PREFIX + key, JSON.stringify(value)); } catch { /* mémoire refusée : sans conséquence */ }
}

/**
 * Zone de message visible (sans rôle d'annonce : le texte est dit une seule fois, par say()).
 * kind : « ok », « error » ou "" ; text : texte déjà traduit.
 */
export const noticeOf = (el) => {
  const box = statusOf(el);
  return (kind, text) => {
    box.show(kind, text);
    if (text) say(text);
  };
};

/** Copie dans le presse-papiers et l'annonce. */
export async function copyText(text, notice) {
  try {
    await navigator.clipboard.writeText(text);
    (notice ?? ((_, s) => say(s)))('ok', t('tools.common.copied'));
    return true;
  } catch {
    (notice ?? ((_, s) => say(s)))('error', t('tools.common.copy_failed'));
    return false;
  }
}

/** Enregistre un fichier (dossier Téléchargements dans CrazyFox). */
export function saveFile(data, name, type = 'application/octet-stream') {
  const blob = data instanceof Blob ? data : new Blob([data], { type });
  const url = URL.createObjectURL(blob);
  const a = Object.assign(document.createElement('a'), { href: url, download: name, hidden: true });
  document.body.append(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 30000);
}

/** Séparateur décimal de la langue (virgule en français, point en anglais). */
export const decimalSep = () => formatNumber(1.5).charAt(1);

/** Durée affichée : 05:00, 1:02:03 ; avec centièmes : 00:12,34. */
export function clock(ms, hundredths = false) {
  ms = Math.max(0, ms);
  const h = Math.floor(ms / 3600000), m = Math.floor(ms / 60000) % 60, s = Math.floor(ms / 1000) % 60;
  const p = (v) => String(v).padStart(2, '0');
  let out = `${h ? `${h}:${p(m)}` : p(m)}:${p(s)}`;
  if (hundredths) out += decimalSep() + p(Math.floor(ms / 10) % 100);
  return out;
}

/** Durée dite par le lecteur d'écran : « 1 heure 5 minutes », « 12,34 secondes ». */
export function spoken(ms, hundredths = false) {
  ms = Math.max(0, ms);
  const h = Math.floor(ms / 3600000), m = Math.floor(ms / 60000) % 60;
  const s = hundredths ? Math.floor((ms % 60000) / 10) / 100 : Math.floor(ms / 1000) % 60;
  const parts = [];
  if (h) parts.push(t('tools.common.hours', { count: h }));
  if (m) parts.push(t('tools.common.minutes', { count: m }));
  if (s || !parts.length) parts.push(t('tools.common.seconds', { count: s }));
  return parts.join(' ');
}

let audio = null;
/** Contexte audio partagé, créé au premier geste (Démarrer, Jouer) puis réveillé si besoin. */
export function audioContext() {
  if (!audio) {
    const AC = globalThis.AudioContext ?? globalThis.webkitAudioContext;
    if (!AC) return null;
    audio = new AC();
  }
  if (audio.state === 'suspended') audio.resume().catch(() => {});
  return audio;
}

/** Bip : fréquence (Hz), durée (s), volume, forme d'onde. */
export function tone(freq = 880, dur = 0.12, vol = 0.3, type = 'sine') {
  const c = audioContext();
  if (!c) return;
  const at = c.currentTime + 0.01;
  const o = c.createOscillator(), g = c.createGain();
  o.type = type;
  o.frequency.value = freq;
  g.gain.setValueAtTime(0, at);
  g.gain.linearRampToValueAtTime(vol, at + 0.005);
  g.gain.setValueAtTime(vol, at + Math.max(0.01, dur - 0.01));
  g.gain.linearRampToValueAtTime(0, at + dur);
  o.connect(g);
  g.connect(c.destination);
  o.start(at);
  o.stop(at + dur + 0.02);
}

/** Entier aléatoire dans [0, max[, sans biais (générateur cryptographique). */
export function randInt(max) {
  const lim = Math.floor(0x100000000 / max) * max;
  const buf = new Uint32Array(1);
  do crypto.getRandomValues(buf); while (buf[0] >= lim);
  return buf[0] % max;
}
