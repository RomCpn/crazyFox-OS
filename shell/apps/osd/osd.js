// Indicateur à l'écran (OSD) : retour visuel des touches de volume et de luminosité.
// foxshell appelle window.foxKey('volume-up') quand une touche est pressée (foxshell --key …).
import { html, render, icon } from '../../core/dom.js';
import { t } from '../../core/i18n.js';
import { get, post } from '../../core/api.js';
import * as store from '../../core/store.js';
import * as shell from '../../core/shell.js';
import { audioIcon } from '../shared/status.js';
import { saveSettings } from '../../core/settings.js';
import { LAYOUTS } from '../settings/sections/keyboard.js';

const DURATION = 1500;

const KEYS = {
  'volume-up': () => post('/audio/volume', { step: 0.05 }).then((a) => { store.set('audio', a); return 'audio'; }),
  'volume-down': () => post('/audio/volume', { step: -0.05 }).then((a) => { store.set('audio', a); return 'audio'; }),
  mute: () => post('/audio/mute', { muted: !store.get('audio')?.muted }).then((a) => { store.set('audio', a); return 'audio'; }),
  'brightness-up': () => post('/display/brightness', { step: 5 }).then((b) => { store.set('brightness', b); return 'brightness'; }),
  'screen-reader': () => saveSettings({ screen_reader: !store.get('settings')?.screen_reader }).then(() => 'reader'),
  'brightness-down': () => post('/display/brightness', { step: -5 }).then((b) => { store.set('brightness', b); return 'brightness'; }),
};

export default {
  mount(root, scope) {
    let timer = null;
    // Zone d'annonce permanente (lecteurs d'écran) : seul son texte change, une zone recréée à chaque
    // affichage n'est pas toujours annoncée. La partie visuelle est masquée aux lecteurs d'écran.
    root.innerHTML = '<div class="osd-view" aria-hidden="true"></div><p class="visually-hidden" role="status" aria-live="polite" aria-atomic="true"></p>';
    const view = root.querySelector('.osd-view'), live = root.querySelector('[role="status"]');
    const announce = (text) => { live.textContent = ''; requestAnimationFrame(() => { live.textContent = text; }); };

    const show = (kind) => {
      let value, label, ic;
      if (kind === 'reader') {
        const on = store.get('settings')?.screen_reader;
        render(view, html`
          <div class="osd osd--text">
            <span class="osd__icon">${icon('accessibility')}</span><span>${t(on ? 'osd.screen_reader_on' : 'osd.screen_reader_off')}</span>
          </div>`);
        announce(t(on ? 'osd.screen_reader_on' : 'osd.screen_reader_off'));
        shell.open('osd');
        clearTimeout(timer);
        timer = setTimeout(() => shell.close('osd'), DURATION);
        return;
      }
      if (kind === 'audio') {
        const a = store.get('audio');
        value = a.muted ? 0 : Math.round(a.volume * 100);
        label = a.muted ? t('audio.muted') : t('audio.volume_value', { value });
        ic = audioIcon(a);
      } else {
        value = store.get('brightness')?.percent ?? 0;
        label = `${t('display.brightness')} ${t('audio.percent', { value })}`;
        ic = icon('brightness');
      }
      render(view, html`
        <div class="osd">
          <span class="osd__icon">${ic}</span>
          <span class="osd__bar"><span class="osd__fill" style="transform:scaleX(${value / 100})"></span></span>
          <span class="osd__value">${value}</span>
        </div>`);
      announce(label);
      shell.open('osd');
      clearTimeout(timer);
      timer = setTimeout(() => shell.close('osd'), DURATION);
    };

    // Touches rémanentes : modificateur maintenu ou verrouillé (crazyfox-accessx, via foxd).
    let keysShown = false;
    scope.on('keys.state', (st) => {
      const names = (list, kind) => (list ?? []).map((k) => t(`osd.key_${k}`) + ' ' + t(`osd.key_${kind}`));
      const parts = [...names(st.locked, 'locked'), ...names(st.latched, 'latched')];
      if (!parts.length && !keysShown) return;
      keysShown = parts.length > 0;
      const text = parts.length ? parts.join(', ') : t('osd.keys_released');
      render(view, html`<div class="osd osd--text"><span class="osd__icon">${icon('keyboard')}</span><span>${text}</span></div>`);
      announce(text);
      shell.open('osd');
      clearTimeout(timer);
      timer = setTimeout(() => shell.close('osd'), parts.length ? 4000 : DURATION);
    });

    // Disposition du clavier (Super+Espace) : nom traduit d'après la liste du système, sinon celui de xkb.
    window.foxLayout = async (index, xkbName) => {
      let name = xkbName;
      try {
        const sys = await get('/sysconf');
        const key = `${(sys.layout || '').split(',')[index] ?? ''}:${(sys.variant || '').split(',')[index] ?? ''}`;
        const l = LAYOUTS.find(([a, b]) => `${a}:${b}` === key);
        if (l) name = t(`keyboard.l_${l[2]}`);
      } catch { /* nom de xkb */ }
      const text = t('osd.layout', { name });
      render(view, html`<div class="osd osd--text"><span class="osd__icon">${icon('keyboard')}</span><span>${text}</span></div>`);
      announce(text);
      shell.open('osd');
      clearTimeout(timer);
      timer = setTimeout(() => shell.close('osd'), DURATION);
    };

    // Point d'entrée appelé par foxshell (ou par la session de développement).
    window.foxKey = (name) => KEYS[name]?.().then(show).catch(() => {});
    scope.cleanup(() => { clearTimeout(timer); delete window.foxKey; delete window.foxLayout; });
  },
};
