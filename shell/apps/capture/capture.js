// Enregistrement de l'écran (surface « capture », par-dessus tout) : Super+C ouvre « capture#full »,
// Super+Maj+C « capture#zone » ; l'un ou l'autre arrête un enregistrement en cours. Décompte 3, 2, 1 ;
// pour une zone, masque sombre autour, contour, durée et bouton Arrêter au-dessus d'elle : rien de cela
// n'est filmé (wf-recorder ne copie que la zone). Tout l'écran : la surface se retire avant le début,
// seule l'icône rouge de la barre des tâches reste. Mode léger : simple barre en haut de l'écran.
import { html, render, icon, $ } from '../../core/dom.js';
import { t } from '../../core/i18n.js';
import { get, post } from '../../core/api.js';
import { say } from '../../core/announce.js';
import * as shell from '../../core/shell.js';

const native = globalThis.webkit?.messageHandlers?.foxshell;
const sleep = (ms) => new Promise((r) => { setTimeout(r, ms); });
const pad = (n) => String(n).padStart(2, '0');
export const duration = (ms) => { const s = Math.max(0, Math.floor(ms / 1000)); return `${pad(Math.floor(s / 60))}:${pad(s % 60)}`; };

/** « 120,80 640x360 » → { x, y, w, h } */
export function parseZone(z) {
  const m = /^(\d+),(\d+) (\d+)x(\d+)$/.exec(z ?? '');
  return m ? { x: +m[1], y: +m[2], w: +m[3], h: +m[4] } : null;
}

/** Place des commandes (hauteur h) : au-dessus de la zone, sinon dessous, sinon dans son coin. */
export function controlsTop(zone, h, screenH, gap = 12) {
  if (zone.y - h - gap >= 0) return zone.y - h - gap;
  if (zone.y + zone.h + gap + h <= screenH) return zone.y + zone.h + gap;
  return zone.y + gap;
}

export default {
  mount(root, scope) {
    const soft = document.documentElement.dataset.render === 'soft';
    render(root, html`<div class="capture${soft ? ' capture--soft' : ''}" id="capture"></div>`);
    const box = $('#capture', root);
    let busy = false, cancelled = false, timer = null, zone = null;

    // Coordonnées de l'écran (slurp, Wayland) ↔ pixels de la page (zoom du texte possible).
    const k = () => (shell.isNative ? window.innerWidth / (screen.width || window.innerWidth) : 1);
    const inputRect = (r) => {
      if (!native || soft) return;
      const f = 1 / k();
      native.postMessage({ cmd: 'input-rect', surface: 'capture', x: Math.round((r?.x ?? 0) * f), y: Math.round((r?.y ?? 0) * f),
        w: Math.round((r?.w ?? 0) * f), h: Math.round((r?.h ?? 0) * f) });
    };
    const clear = () => { clearInterval(timer); timer = null; render(box, ''); inputRect(null); };
    const done = () => { clear(); zone = null; shell.close('capture'); };

    // Masque autour de la zone (en pixels de la page) ; sans zone : léger voile sur tout l'écran.
    const mask = (z, content) => {
      if (soft) return content;
      if (!z) return html`<div class="capture__veil"></div>${content}`;
      const s = k();
      const r = { x: z.x * s, y: z.y * s, w: z.w * s, h: z.h * s };
      return html`
        <div class="capture__mask" style="inset:0 0 auto 0;block-size:${r.y}px"></div>
        <div class="capture__mask" style="inset:${r.y + r.h}px 0 0 0"></div>
        <div class="capture__mask" style="inset-block-start:${r.y}px;block-size:${r.h}px;inset-inline-start:0;inline-size:${r.x}px"></div>
        <div class="capture__mask" style="inset-block-start:${r.y}px;block-size:${r.h}px;inset-inline-start:${r.x + r.w}px;inset-inline-end:0"></div>
        <div class="capture__frame" style="inset-block-start:${r.y}px;inset-inline-start:${r.x}px;inline-size:${r.w}px;block-size:${r.h}px"></div>
        ${content}`;
    };

    const countdown = async (z) => {
      say(t('capture.countdown', { n: 3 }));
      const s = k();
      const center = z && !soft ? `inset-block-start:${(z.y + z.h / 2) * s}px;inset-inline-start:${(z.x + z.w / 2) * s}px` : '';
      for (const n of [3, 2, 1]) {
        if (cancelled) return false;
        render(box, mask(z, html`
          <div class="capture__count" style="${center}" aria-hidden="true">
            <span class="capture__num">${n}</span>
            <span class="capture__hint">${t('capture.hint')}</span>
          </div>`));
        await sleep(1000);
      }
      return !cancelled;
    };

    // Commandes pendant l'enregistrement d'une zone (et barre du mode léger).
    const controls = (st) => {
      const s = k();
      const draw = () => {
        const time = duration(Date.now() - st.started);
        const bar = html`
          <div class="capture__bar" id="capture-bar">
            <span class="capture__dot" aria-hidden="true"></span>
            <span class="capture__time">${t('capture.recording')} ${time}</span>
            <button class="btn capture__stop" type="button" id="capture-stop" aria-label="${t('capture.stop_label')}">${icon('stop')}<span>${t('capture.stop')}</span></button>
          </div>`;
        if (soft || !zone) { render(box, bar); return; }
        render(box, mask(zone, html`<div class="capture__place" style="inset-block-start:${controlsTop(zone, 56 / s, innerHeight / s) * s}px;inset-inline-start:${zone.x * s}px">${bar}</div>`));
        const b = $('#capture-bar', box).getBoundingClientRect();
        inputRect({ x: b.left / s, y: b.top / s, w: b.width / s, h: b.height / s });
      };
      draw();
      timer = setInterval(draw, 1000);
    };

    const stop = async () => {
      clear();
      shell.close('capture');
      await post('/capture/stop', {}).catch(() => {});
    };
    box.addEventListener('click', (e) => { if (e.target.closest('#capture-stop')) stop(); });

    const handle = async (req) => {
      if (busy) { cancelled = true; return; } // Super+C pendant le décompte ou le choix : annulé
      const st = await get('/capture').catch(() => null);
      if (!st) return done();
      if (st.recording) { await stop(); return; }
      if (!st.available) { say(t('capture.missing')); done(); shell.open('store#q-wf-recorder'); return; }
      busy = true; cancelled = false; zone = null;
      try {
        inputRect(null); // tout passe à travers (slurp, puis le décompte)
        if (req === 'zone') {
          if (soft) render(box, html`<div class="capture__bar"><span class="capture__time">${t('capture.choose_zone')}</span></div>`);
          const r = await post('/capture/select', {}).catch(() => ({ zone: '' }));
          zone = parseZone(r.zone);
          if (!zone) return done();
        }
        if (!(await countdown(zone))) return done();
        // Tout l'écran : la surface se retire avant le début (rien d'elle dans la vidéo), l'icône rouge de la
        // barre des tâches suffit. Zone : masque et commandes restent, hors de l'image filmée.
        if (!zone) { clear(); shell.close('capture'); await sleep(300); }
        const started = await post('/capture/start', { zone: zone ? `${zone.x},${zone.y} ${zone.w}x${zone.h}` : '' }).catch(() => null);
        if (!started?.recording) return done();
        if (zone) controls(started);
      } finally { busy = false; }
    };

    // Fin de l'enregistrement ailleurs (icône de la barre, wf-recorder arrêté) : la surface se retire.
    scope.on('capture.state', (st) => { if (!st.recording && !busy && box.childElementCount) done(); });

    const onHash = () => {
      const req = location.hash.slice(1);
      if (req !== 'full' && req !== 'zone') return;
      history.replaceState(null, '', location.pathname + location.search);
      handle(req);
    };
    addEventListener('hashchange', onHash);
    // Session de développement (navigateur) : la surface simulée appelle directement window.foxCapture.
    window.foxCapture = handle;
    scope.cleanup(() => { removeEventListener('hashchange', onHash); clearInterval(timer); delete window.foxCapture; });
    if (shell.isNative) onHash();
  },
};
