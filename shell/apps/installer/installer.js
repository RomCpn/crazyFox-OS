// Installer CrazyFox (session live) : présentation, choix du disque, confirmation, installation avec sa
// progression, puis redémarrage. Même mise en page que l'accueil ; le travail est fait par foxd-helper.
import { html, render, icon, $, useStyle } from '../../core/dom.js';
import { t, formatNumber, formatSize } from '../../core/i18n.js';
import { get, post } from '../../core/api.js';
import * as store from '../../core/store.js';
import * as shell from '../../core/shell.js';
import { say } from '../../core/announce.js';
import { preloadFox } from '../../components/fx-fox.js';
import { statusBox } from '../../core/status.js';

const STEPS = ['intro', 'disk', 'confirm', 'install'];
const TRANSPORT = { nvme: 'NVMe', sata: 'SATA', usb: 'USB', mmc: 'SD', ata: 'IDE', virtio: 'Virtio' };

export default {
  async mount(root, scope) {
    useStyle('apps/welcome/welcome.css');
    // Avant la copie : pendant, la clé est trop occupée pour lire les planches à temps.
    preloadFox(['run', 'jump', 'hurt']);
    let step = 0, disks = null, disk = null, st = await get('/installer').catch(() => ({}));
    if (st.running || st.done) step = 3;

    render(root, html`
      <main class="welcome installer">
        <aside class="welcome__fox"><fx-fox anim="idle" id="in-fox"></fx-fox></aside>
        <section class="welcome__card" aria-labelledby="in-title">
          <ol class="welcome__steps" id="in-steps" aria-label="${t('installer.steps')}"></ol>
          <div class="welcome__body" id="in-body"></div>
          ${statusBox('in-status')}
          <div class="welcome__nav" id="in-nav">
            <button class="btn btn--ghost" type="button" id="in-cancel">${t('common.cancel')}</button>
            <span class="welcome__spacer"></span>
            <button class="btn" type="button" id="in-prev">${icon('chevron-left')}<span>${t('welcome.prev')}</span></button>
            <button class="btn btn--accent" type="button" id="in-next"></button>
          </div>
        </section>
      </main>`);
    const body = $('#in-body', root), status = $('#in-status', root), fox = $('#in-fox', root);
    const next = $('#in-next', root);

    const diskName = (d) => `${d.model || d.path.replace('/dev/', '')} - ${formatSize(d.size)}${TRANSPORT[d.transport] ? ` - ${TRANSPORT[d.transport]}` : ''}`;

    const views = {
      intro: () => {
        const b = store.get('battery');
        return html`
          <h1 id="in-title" tabindex="-1">${t('installer.title')}</h1>
          <p class="welcome__lead">${t('installer.lead')}</p>
          <ul class="welcome__tips">
            <li>${t('installer.tip_time')}</li>
            <li>${t('installer.tip_erase')}</li>
            <li>${t('installer.tip_keep')}</li>
          </ul>
          ${b?.present && !b.charging && !b.plugged ? html`<p class="section-status section-status--error">${t('installer.on_battery')}</p>` : ''}
          <details class="installer__classic"><summary>${t('installer.classic')}</summary>
            <p class="row__hint">${t('installer.classic_hint')}</p>
            <button class="btn" type="button" id="in-classic">${t('installer.classic_button')}</button>
          </details>`;
      },
      disk: () => {
        if (!disks) return html`<h1 id="in-title" tabindex="-1">${t('installer.disk_title')}</h1><p class="settings__loading">${t('common.loading')}</p>`;
        const usable = disks.filter((d) => !d.too_small && !d.live_medium);
        return html`
          <h1 id="in-title" tabindex="-1">${t('installer.disk_title')}</h1>
          <p class="welcome__lead">${t('installer.disk_lead')}</p>
          ${usable.length ? '' : html`<p class="section-status section-status--error">${t('installer.no_disk')}</p>`}
          <fieldset class="choice-list installer__disks">
            <legend class="visually-hidden">${t('installer.disk_title')}</legend>
            ${disks.map((d) => {
              const off = d.too_small || d.live_medium;
              return html`
                <label class="choice installer__disk${off ? ' is-off' : ''}">
                  <input type="radio" name="disk" value="${d.path}" ${off ? 'disabled' : ''} ${disk?.path === d.path ? 'checked' : ''}>
                  <span class="installer__disk-text">
                    <strong>${diskName(d)}</strong>
                    <span class="row__hint">${d.live_medium ? t('installer.disk_live') : d.too_small ? t('installer.disk_small', { size: formatSize(16 * 2 ** 30) })
                      : d.systems.length ? t('installer.disk_contains', { list: d.systems.join(', ') }) : t('installer.disk_empty')}</span>
                  </span>
                </label>`;
            })}
          </fieldset>`;
      },
      confirm: () => html`
        <h1 id="in-title" tabindex="-1">${t('installer.confirm_title')}</h1>
        <div class="card installer__recap">
          <p><strong>${diskName(disk)}</strong></p>
          <p class="installer__warn">${t('installer.confirm_erase')}</p>
          ${disk.systems.length ? html`<p class="row__hint">${t('installer.disk_contains', { list: disk.systems.join(', ') })}</p>` : ''}
        </div>
        <label class="choice installer__agree"><input type="checkbox" id="in-agree"><span>${t('installer.agree')}</span></label>`,
      install: () => st.done && !st.ok ? html`
        <h1 id="in-title" tabindex="-1">${t('installer.failed_title')}</h1>
        <p class="welcome__lead">${t('installer.failed_lead')}</p>
        <details><summary>${t('installer.details')}</summary><pre class="installer__log">${st.error || ''}</pre></details>`
        : st.done ? html`
        <h1 id="in-title" tabindex="-1">${t('installer.done_title')}</h1>
        <p class="welcome__lead">${t('installer.done_lead')}</p>`
        : html`
        <h1 id="in-title" tabindex="-1">${t('installer.running_title')}</h1>
        <p class="welcome__lead">${t('installer.running_lead')}</p>
        <progress class="installer__bar" id="in-bar" max="100" value="${st.percent || 0}" aria-labelledby="in-step"></progress>
        <p class="installer__step" id="in-step">${t(`installer.step_${st.step || 'disk'}`)} - ${formatNumber((st.percent || 0) / 100, { style: 'percent' })}</p>`,
    };

    const draw = (focus = true) => {
      const id = STEPS[step];
      render($('#in-steps', root), html`${STEPS.map((s, i) => html`
        <li aria-current="${i === step ? 'step' : 'false'}" class="${i < step ? 'is-done' : ''}">${t(`installer.nav_${s}`)}</li>`)}`);
      render(body, views[id]());
      const running = id === 'install' && !st.done;
      $('#in-cancel', root).hidden = id === 'install';
      $('#in-prev', root).hidden = step === 0 || id === 'install';
      next.hidden = running;
      render(next, id === 'confirm' ? html`<span>${t('installer.erase_install')}</span>`
        : id === 'install' && st.ok ? html`${icon('reboot')}<span>${t('installer.reboot')}</span>`
          : id === 'install' ? html`<span>${t('installer.retry')}</span>`
            : html`<span>${t('welcome.next')}</span>${icon('chevron-right')}`);
      next.disabled = (id === 'disk' && !disk) || id === 'confirm';
      fox.setAttribute('anim', running ? 'run' : st.done && !st.ok ? 'hurt' : st.ok ? 'jump' : 'idle');
      if (focus) $('#in-title', root)?.focus();
    };

    body.addEventListener('change', (e) => {
      if (e.target.name === 'disk') { disk = disks.find((d) => d.path === e.target.value); next.disabled = !disk; }
      if (e.target.id === 'in-agree') next.disabled = !e.target.checked;
    });
    body.addEventListener('click', (e) => {
      if (e.target.closest('#in-classic')) post('/power/ask', { action: 'install' }).then(() => shell.open('power')).catch(() => {});
    });
    $('#in-cancel', root).addEventListener('click', () => shell.close('installer'));
    $('#in-prev', root).addEventListener('click', () => { step -= 1; status.textContent = ''; draw(); });
    next.addEventListener('click', async () => {
      const id = STEPS[step];
      status.textContent = '';
      if (id === 'intro') {
        step = 1; draw();
        disks = await get('/installer/disks').catch(() => []);
        const usable = disks.filter((d) => !d.too_small && !d.live_medium);
        if (usable.length === 1) disk = usable[0];
        draw(false);
        return;
      }
      if (id === 'disk' && disk) { step = 2; draw(); return; }
      if (id === 'confirm') {
        if (!$('#in-agree', root)?.checked) return;
        try {
          st = { running: true, percent: 0, step: 'disk' };
          step = 3; draw();
          await post('/installer/start', { disk: disk.path });
        } catch (err) { st = { done: true, ok: false, error: t(err?.key ?? 'errors.internal') }; draw(); }
        return;
      }
      if (id === 'install' && st.ok) { post('/power/reboot', {}).catch(() => {}); return; }
      if (id === 'install') { st = {}; step = 1; draw(); }
    });

    // Progression : barre mise à jour sans tout redessiner (le lecteur d'écran annonce chaque nouvelle étape).
    let lastStep = st.step;
    scope.on('installer.state', (s) => {
      const was = st;
      st = s;
      if (STEPS[step] !== 'install') return;
      if (s.done !== was.done) { draw(); say(t(s.ok ? 'installer.done_title' : 'installer.failed_title')); return; }
      const bar = $('#in-bar', root), label = $('#in-step', root);
      if (bar) bar.value = s.percent;
      if (label) label.textContent = `${t(`installer.step_${s.step}`)} - ${formatNumber(s.percent / 100, { style: 'percent' })}`;
      if (s.step !== lastStep) { lastStep = s.step; say(t(`installer.step_${s.step}`)); }
    });
    draw();
  },
};
