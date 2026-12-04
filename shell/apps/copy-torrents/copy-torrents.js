// Utilitaire torrent (surface « copy-torrents ») : copie le dossier des torrents terminés vers un autre PC
// du réseau (foxd, module copytorrents : rsync par SSH, clé limitée à l'ajout de fichiers dans un dossier).
// Deux vues. Réglage (PC de destination pas encore prêt) : dossier et clients torrent, PC de destination,
// guide des commandes à lancer là-bas (rempli avec les réglages, bouton Copier), options, puis test de la
// connexion. Usage (dès que la liste des fichiers à envoyer s'obtient, lue à l'ouverture) : options repliées,
// liste avec cases « envoyer » et « nettoyer le nom », envoi avec progression ; les réglages passent dans
// la fenêtre Paramètres, où mène aussi une erreur de connexion. Carte « Noms pour Jellyfin » : vérifie à la
// demande les noms de tout le dossier de destination, propose les corrections sûres (cases à cocher) et
// signale le reste.
import { html, render, icon, $, $$, focusSoon } from '../../core/dom.js';
import { t, formatSize } from '../../core/i18n.js';
import { statusOf, statusBox } from '../../core/status.js';
import { get, post } from '../../core/api.js';
import { say } from '../../core/announce.js';
import { speedText, etaText } from '../shared/transfer.js';

const STEPS = ['install', 'check', 'fingerprint', 'config', 'script', 'key', 'restart'];
// Mise à jour du PC de destination réglé avant la vérification des noms.
const UPDATE_STEPS = ['install', 'script', 'key'];
// Problèmes corrigés (case à cocher) ; les autres sont seulement signalés, dans cet ordre.
const FIX = ['clean', 'group', 'res', 'chars', 'epnum', 'sub'];
const SIGNALS = ['taken', 'encoding', 'partial', 'ep_movie', 'loose', 'season_dir', 'episode', 'season', 'year'];
const KINDS = ['movies', 'shows', 'other'];
const SHOWN = 300; // chemins affichés par problème signalé

export default {
  async mount(root, scope) {
    let st = null;
    let mode = 'setup'; // « setup » : réglage dans la page ; « use » : liste et envoi
    let plan = null; // liste des fichiers à envoyer (essai à blanc)
    let planning = false;
    let planError = null;
    let dirty = false; // réglage changé dans la fenêtre Paramètres : liste à relire en la fermant
    const sel = new Map(); // chemin : { send, clean }, tout coché par défaut (oublié à la fermeture)
    let draft = null; // fenêtre des remplacements : { rules, keep } en cours de modification
    let scanned = ''; // empreinte lue, en attente de confirmation
    let lastSaid = 0;
    let report = null; // vérification des noms du PC de destination
    let auditing = false;
    let auditError = null;
    let renaming = false;
    let renamed = null; // bilan des derniers renommages
    const fixSel = new Map(); // chemin : correction cochée (rien de coché par défaut)

    render(root, html`
      <div class="ct app-page">
        <a class="skip-link" href="#ct-main">${t('common.skip_to_content')}</a>
        <main class="app-page__main" id="ct-main" tabindex="-1">
          <div class="ct__head">
            <h1 class="app-page__title">${icon('upload')}${t('ct.title')}</h1>
            <button class="btn" type="button" id="ct-settings-open" hidden>${icon('settings')}${t('ct.settings')}</button>
          </div>
          <p class="ct__intro" id="ct-intro">${t('ct.intro')}</p>
          ${statusBox('ct-status')}
          <div id="ct-tools"></div>

          <div class="ct__config" id="ct-config">
            <section class="card ct__section" aria-labelledby="ct-h-source">
              <h2 id="ct-h-source"><span class="ct__num">1</span>${t('ct.source_title')}</h2>
              <p class="row__hint">${t('ct.source_hint')}</p>
              <form class="ct__form" id="ct-source-form">
                <label class="ct__label" for="ct-source">${t('ct.source')}</label>
                <div class="ct__inline">
                  <input class="field ct__wide" id="ct-source" type="text" autocomplete="off" spellcheck="false" required>
                  <button class="btn" type="submit">${t('common.save')}</button>
                </div>
              </form>
              <div id="ct-folders"></div>
              <form class="ct__inline" id="ct-folder-form">
                <label class="visually-hidden" for="ct-folder">${t('ct.new_folder')}</label>
                <input class="field" id="ct-folder" type="text" autocomplete="off" placeholder="${t('ct.new_folder_example')}">
                <button class="btn" type="submit">${icon('plus')}${t('ct.new_folder')}</button>
              </form>
              <div id="ct-clients"></div>
            </section>

            <section class="card ct__section" aria-labelledby="ct-h-target">
              <h2 id="ct-h-target"><span class="ct__num">2</span>${t('ct.target_title')}</h2>
              <p class="row__hint">${t('ct.target_hint')}</p>
              <form class="ct__grid" id="ct-target-form">
                <label class="ct__label" for="ct-host">${t('ct.host')}</label>
                <input class="field" id="ct-host" type="text" inputmode="url" autocomplete="off" spellcheck="false" placeholder="192.168.1.20" required>
                <label class="ct__label" for="ct-user">${t('ct.user')}</label>
                <input class="field" id="ct-user" type="text" autocomplete="off" spellcheck="false" required>
                <label class="ct__label" for="ct-dest">${t('ct.dest')}</label>
                <input class="field" id="ct-dest" type="text" autocomplete="off" spellcheck="false" placeholder="/mnt/media" required>
                <div class="ct__grid-end"><button class="btn btn--accent" type="submit">${t('common.save')}</button></div>
              </form>
            </section>

            <section class="card ct__section" aria-labelledby="ct-h-guide">
              <h2 id="ct-h-guide"><span class="ct__num">3</span>${t('ct.guide_title')}</h2>
              <div id="ct-guide"></div>
            </section>
          </div>

          <section class="card ct__section" id="ct-options-card" aria-labelledby="ct-h-options">
            <h2 id="ct-h-options"><span class="ct__num">4</span>${t('ct.options_title')}</h2>
            <div class="ct__options" id="ct-options">
              <div class="row">
                <label class="row__label" for="ct-delete"><span>${t('ct.delete_after')}</span><span class="row__hint">${t('ct.delete_after_hint')}</span></label>
                <input class="switch" id="ct-delete" type="checkbox" role="switch">
              </div>
              <div class="row">
                <label class="row__label" for="ct-auto"><span>${t('ct.auto')}</span><span class="row__hint">${t('ct.auto_hint')}</span></label>
                <input class="switch" id="ct-auto" type="checkbox" role="switch">
              </div>
            </div>
          </section>
          <details class="card ct__fold" id="ct-options-fold" hidden>
            <summary><span class="ct__fold-title">${icon('chevron-right')}${t('ct.options_title')}</span><span class="ct__muted" id="ct-options-sum"></span></summary>
          </details>

          <section class="card ct__section" id="ct-send-card" aria-labelledby="ct-h-send" hidden>
            <h2 id="ct-h-send"></h2>
            <div id="ct-send"></div>
          </section>

          <section class="card ct__section" id="ct-names-card" aria-labelledby="ct-h-names" hidden>
            <h2 id="ct-h-names">${icon('search')}${t('ct.names_title')}</h2>
            <div id="ct-names"></div>
          </section>
        </main>

        <dialog class="confirm ct__dialog" id="ct-settings" aria-labelledby="ct-settings-title">
          <div class="ct__dialog-head">
            <h2 id="ct-settings-title">${t('ct.settings')}</h2>
            <button class="btn" type="button" id="ct-settings-close">${icon('close')}${t('common.close')}</button>
          </div>
          ${statusBox('ct-settings-status')}
          <div class="ct__dialog-body" id="ct-settings-body"></div>
        </dialog>
        <dialog class="confirm ct__dialog" id="ct-rules" aria-labelledby="ct-rules-title"></dialog>
      </div>`);
    const field = (id) => $(`#${id}`, root);
    const settings = field('ct-settings');
    const rulesDialog = field('ct-rules');
    // Messages : zone visible (celle de la fenêtre Paramètres quand elle est ouverte), et lus par Orca
    // (role="status" n'est pas transmis par WebKitGTK).
    const pageBox = statusOf(field('ct-status'));
    const dialogBox = statusOf(field('ct-settings-status'));
    const box = () => (settings.open ? dialogBox : pageBox);
    const m = {
      ok: (key, params) => { box().ok(key, params); say(t(key, params)); },
      error: (e, params) => { box().error(e, params); say(t(typeof e === 'string' ? e : e?.key ?? 'errors.internal', params)); },
      set: (...a) => box().set(...a),
      clear: () => { pageBox.clear(); dialogBox.clear(); },
    };
    const fail = (e) => m.error(e);
    const cfg = () => st.config;
    // PC de destination renseigné et empreinte acceptée : la liste peut être demandée.
    const ready = () => st.tools && cfg().host && cfg().user && cfg().dest && st.fingerprint;
    const errKey = (e) => (typeof e === 'string' ? e : e?.key ?? 'errors.internal');

    // Réglages enregistrés (toujours complets : foxd remplace l'ensemble).
    const save = (patch, okKey = 'ct.saved') => post('/copy-torrents/config', { ...cfg(), ...patch })
      .then((s) => { st = s; dirty = true; m.ok(okKey); draw(); }).catch(fail);

    const fillFields = () => {
      for (const [id, key] of [['ct-source', 'source'], ['ct-host', 'host'], ['ct-user', 'user'], ['ct-dest', 'dest']]) {
        if (document.activeElement !== field(id)) field(id).value = cfg()[key] ?? '';
      }
      field('ct-delete').checked = cfg().delete_after;
      field('ct-auto').checked = cfg().auto;
      field('ct-options-sum').textContent = `${t(cfg().auto ? 'ct.sum_auto' : 'ct.sum_manual')} · ${t(cfg().delete_after ? 'ct.sum_delete' : 'ct.sum_keep')}`;
    };

    const drawTools = () => {
      if (st.tools) return render(field('ct-tools'), '');
      const busy = st.installing != null;
      render(field('ct-tools'), html`
        <div class="card ct__warn" role="group" aria-labelledby="ct-tools-h">
          <h2 id="ct-tools-h">${icon('alert')}${t('ct.tools_title')}</h2>
          <p class="row__hint">${t('ct.tools_hint')}</p>
          ${busy ? html`<progress max="100" value="${Math.round(st.installing)}" aria-label="${t('ct.tools_installing')}"></progress>`
            : html`<button class="btn btn--accent" type="button" id="ct-tools-install">${t('ct.tools_install')}</button>`}
        </div>`);
    };

    const drawFolders = () => {
      const box = field('ct-folders');
      if (!st.source_ok) {
        return render(box, html`<p class="ct__note">${icon('alert')}${t('ct.source_missing')}</p>`);
      }
      render(box, st.folders.length ? html`
        <p class="ct__label" id="ct-folders-l">${t('ct.folders')}</p>
        <ul class="ct__chips" role="list" aria-labelledby="ct-folders-l">${st.folders.map((f) => html`<li class="ct__chip">${icon('folder')}${f}</li>`)}</ul>`
        : html`<p class="ct__note">${t('ct.folders_none')}</p>`);
    };

    const drawClients = () => {
      const box = field('ct-clients');
      if (!st.clients.length) return render(box, '');
      render(box, html`
        <h3 class="ct__h3">${t('ct.clients_title')}</h3>
        <p class="row__hint">${t('ct.clients_hint')}</p>
        <ul class="ct__list" role="list">${st.clients.map((c) => html`
          <li class="ct__client">
            <span class="ct__client-name">${c.name}</span>
            ${c.set ? html`<span class="badge">${icon('check')}${t('ct.client_set')}</span>` : ''}
            ${c.running ? html`<span class="ct__muted">${t('ct.client_close', { name: c.name })}</span>` : ''}
            <button class="btn" type="button" data-client="${c.id}" ${c.running ? 'disabled' : ''}>${t(c.set ? 'ct.client_reapply' : 'ct.client_apply', { name: c.name })}</button>
          </li>`)}</ul>`);
    };

    // prefix : même étape affichée à deux endroits (guide, mise à jour du PC de destination).
    const commandBlock = (id, command, prefix = '') => html`
      <div class="ct__cmd">
        <pre class="ct__code" id="ct-cmd-${prefix}${id}"><code>${command}</code></pre>
        <button class="btn ct__copy" type="button" data-copy="${prefix}${id}" aria-label="${t('ct.copy_step', { step: t(`ct.step.${id}`) })}">${icon('copy')}${t('ct.copy')}</button>
      </div>`;

    // Dernière étape du guide : la connexion essayée (la liste des fichiers à envoyer), qui ouvre la vue d'usage.
    const drawTest = () => {
      if (!st.fingerprint) return '';
      return html`
        <li class="ct__step">
          <h3 class="ct__h3">${t('ct.step.test')}</h3>
          <p class="row__hint">${t('ct.step.test_hint')}</p>
          <p><button class="btn btn--accent" type="button" id="ct-test" ${planning ? 'disabled' : ''}>${icon('refresh')}${t('ct.test')}</button></p>
          ${planning ? html`<p class="ct__muted">${t('ct.planning')}</p>` : ''}
          ${planError ? html`<p class="ct__error">${icon('alert')}${t(errKey(planError))}</p>` : ''}
        </li>`;
    };

    const drawGuide = () => {
      const box = field('ct-guide');
      const c = cfg();
      if (!c.host || !c.user || !c.dest) return render(box, html`<p class="ct__note">${t('ct.guide_wait')}</p>`);
      if (!st.tools) return render(box, html`<p class="ct__note">${t('ct.guide_tools')}</p>`);
      if (!st.local_ip) return render(box, html`<p class="ct__note">${icon('alert')}${t('ct.guide_no_ip', { host: c.host })}</p>`);
      const steps = Object.fromEntries(st.guide.map((s) => [s.id, s.command]));
      render(box, html`
        <p class="row__hint">${t('ct.guide_hint', { host: c.host, ip: st.local_ip })}</p>
        <ol class="ct__steps">${STEPS.filter((id) => steps[id]).map((id) => html`
          <li class="ct__step">
            <h3 class="ct__h3">${t(`ct.step.${id}`)}</h3>
            <p class="row__hint">${t(`ct.step.${id}_hint`, { dest: c.dest, user: c.user, ip: st.local_ip })}</p>
            ${commandBlock(id, steps[id])}
            ${id === 'fingerprint' ? drawFingerprint() : ''}
          </li>`)}
          <li class="ct__step">
            <h3 class="ct__h3">${t('ct.step.box')}</h3>
            <p class="row__hint">${t('ct.step.box_hint', { ip: st.local_ip, host: c.host })}</p>
          </li>
          ${drawTest()}
        </ol>`);
    };

    const drawFingerprint = () => {
      if (st.fingerprint && !scanned) {
        return html`<p class="ct__ok">${icon('check')}${t('ct.fp_trusted')} <code class="ct__fp">${st.fingerprint}</code>
          <button class="btn" type="button" id="ct-scan">${t('ct.fp_rescan')}</button></p>`;
      }
      if (scanned) {
        return html`<div class="ct__fp-box">
          <p>${t('ct.fp_read', { host: cfg().host })}</p>
          <p><code class="ct__fp">${scanned}</code></p>
          <p class="row__hint">${t('ct.fp_compare')}</p>
          <div class="ct__inline">
            <button class="btn btn--accent" type="button" id="ct-trust">${t('ct.fp_same')}</button>
            <button class="btn" type="button" id="ct-untrust">${t('ct.fp_different')}</button>
          </div></div>`;
      }
      return html`<p><button class="btn" type="button" id="ct-scan">${t('ct.fp_scan')}</button></p>`;
    };

    // --- Liste et envoi ---
    const chosen = () => (plan?.files ?? []).filter((f) => sel.get(f.path)?.send);
    const chosenBytes = () => chosen().reduce((n, f) => n + f.size, 0);
    const runLabel = () => t('ct.run', { count: chosen().length, size: formatSize(chosenBytes()) });
    const planHeading = () => {
      if (!plan.files.length) return t('ct.plan_empty', { host: cfg().host });
      return t(cfg().auto ? 'ct.plan_left' : 'ct.plan_title', { count: plan.files.length, size: formatSize(plan.bytes) });
    };

    // Cases « tout » (cochée, décochée ou mixte) et bouton d'envoi, sans redessiner la liste (sa position
    // de défilement et le focus restent).
    const syncChecks = () => {
      if (!plan?.files.length) return;
      const set = (el, values) => {
        if (!el) return;
        el.checked = values.length > 0 && values.every(Boolean);
        el.indeterminate = values.some(Boolean) && !el.checked;
      };
      set(field('ct-all'), plan.files.map((f) => sel.get(f.path).send));
      set(field('ct-all-clean'), plan.files.filter((f) => f.clean).map((f) => sel.get(f.path).clean));
      const run = field('ct-run');
      if (run) {
        run.disabled = !chosen().length;
        run.lastElementChild.textContent = runLabel();
      }
    };

    const drawList = () => html`
      <div class="ct__table-wrap"><table class="data-table ct__table" aria-labelledby="ct-plan-h">
        <thead><tr>
          <th scope="col" class="ct__check"><input type="checkbox" id="ct-all" aria-label="${t('ct.send_all')}"></th>
          <th scope="col">${t('ct.file')}
            ${plan.files.some((f) => f.clean) ? html`<label class="ct__clean ct__clean--all"><input type="checkbox" id="ct-all-clean">${t('ct.clean_all')}</label>` : ''}</th>
          <th scope="col" class="ct__size">${t('ct.size')}</th>
        </tr></thead>
        <tbody>${plan.files.map((f, i) => html`<tr>
          <td class="ct__check"><input type="checkbox" data-send="${i}" ${sel.get(f.path).send ? 'checked' : ''} aria-label="${t('ct.send_one', { name: f.path })}"></td>
          <td><span class="ct__path">${f.path}</span>
            ${f.clean ? html`<label class="ct__clean"><input type="checkbox" data-clean="${i}" ${sel.get(f.path).clean ? 'checked' : ''}>
              <span>${t('ct.clean_one')} <span class="ct__clean-name">${f.clean}</span></span></label>` : ''}
            ${f.found ? html`<div class="ct__found">
              <p>${t('ct.found', { host: cfg().host })} <span class="ct__clean-name">${f.found}</span></p>
              <button class="btn" type="button" data-sent="${i}" aria-label="${t('ct.found_mark_one', { name: f.path })}">${icon('check')}${t('ct.found_mark')}</button>
            </div>` : ''}</td>
          <td class="ct__size">${formatSize(f.size)}</td>
        </tr>`)}</tbody>
      </table></div>
      <div class="ct__inline">
        <button class="btn btn--accent" type="button" id="ct-run">${icon('upload')}<span>${runLabel()}</span></button>
        <button class="btn" type="button" id="ct-rules-open">${icon('pencil')}${t('ct.rules')}</button>
        ${plan.files.filter((f) => f.found).length > 1 ? html`<button class="btn" type="button" id="ct-sent-all">${icon('check')}${t('ct.found_mark_all', { count: plan.files.filter((f) => f.found).length })}</button>` : ''}
      </div>`;

    const drawSend = () => {
      if (mode !== 'use') return;
      const box = field('ct-send');
      const c = cfg();
      field('ct-h-send').textContent = t(c.auto ? 'ct.auto_title' : 'ct.send_title');
      if (!ready() && st.running !== 'copy') {
        return render(box, html`<p class="ct__note">${t('ct.send_wait')}</p>
          <button class="btn btn--accent" type="button" data-settings>${icon('settings')}${t('ct.settings_open')}</button>`);
      }
      if (st.running === 'copy') {
        const p = st.progress ?? {};
        const pct = Math.round(p.percent ?? 0);
        return render(box, html`
          <p class="ct__label" id="ct-progress-l">${t('ct.sending', { host: c.host })}</p>
          <progress class="ct__progress" max="100" value="${pct}" aria-labelledby="ct-progress-l"></progress>
          <p class="ct__muted">${t('ct.progress', { sent: formatSize(p.bytes ?? 0), total: formatSize(p.total ?? 0), pct,
            file: Math.min((p.done ?? 0) + 1, p.count ?? 0), count: p.count ?? 0 })}
            ${speedText(p.speed) ? html` · ${speedText(p.speed)} · ${etaText(p.eta)}` : ''}</p>
          ${p.file ? html`<p class="ct__muted ct__file">${p.file}</p>` : ''}
          <button class="btn" type="button" id="ct-cancel">${t('common.cancel')}</button>`);
      }
      const last = st.last;
      render(box, html`
        ${last ? html`<div class="ct__result ${last.ok ? 'ct__result--ok' : 'ct__result--error'}">
          <p>${last.ok ? t('ct.result_ok', { count: last.copied, size: formatSize(last.bytes), host: c.host })
            : t(`errors.${last.error}`)}</p>
          ${last.deleted ? html`<p>${t('ct.result_deleted', { count: last.deleted })}</p>` : ''}
          ${last.different?.length ? html`<p>${t('ct.result_different', { count: last.different.length })}</p>
            <ul class="ct__files" role="list">${last.different.map((f) => html`<li>${f}</li>`)}</ul>` : ''}
        </div>` : ''}
        <p class="row__hint">${t(c.auto ? 'ct.auto_hint_on' : c.delete_after ? 'ct.send_hint_delete' : 'ct.send_hint', { dest: c.dest, host: c.host })}</p>
        ${planning ? html`<p class="ct__muted">${t('ct.planning')}</p>` : ''}
        ${!planning && planError ? html`<div class="ct__result ct__result--error">
            <p>${t(errKey(planError))}</p>
            <p class="row__hint">${t('ct.fix_hint')}</p>
            <div class="ct__inline">
              <button class="btn btn--accent" type="button" data-settings>${icon('settings')}${t('ct.settings_open')}</button>
              <button class="btn" type="button" id="ct-plan">${icon('refresh')}${t('ct.retry')}</button>
            </div>
          </div>` : ''}
        ${!planning && plan ? html`
          <div class="ct__plan-head">
            <h3 class="ct__h3" id="ct-plan-h" tabindex="-1">${planHeading()}</h3>
            <button class="btn" type="button" id="ct-plan">${icon('refresh')}${t('ct.plan_refresh')}</button>
          </div>
          ${plan.files.length ? drawList() : ''}` : ''}`);
      syncChecks();
    };

    // --- Noms pour Jellyfin ---
    const fixes = () => (report?.issues ?? []).filter((i) => i.name);
    const fixChosen = () => fixes().filter((i) => fixSel.get(i.path));
    const syncFix = () => {
      const audit = field('ct-audit');
      if (audit) audit.disabled = auditing || renaming || !ready();
      const all = field('ct-fix-all');
      if (all) {
        const v = fixes().map((i) => !!fixSel.get(i.path));
        all.checked = v.length > 0 && v.every(Boolean);
        all.indeterminate = v.some(Boolean) && !all.checked;
      }
      const run = field('ct-rename');
      if (run) {
        run.disabled = !fixChosen().length || renaming || !!st.running;
        run.lastElementChild.textContent = t('ct.rename_run', { count: fixChosen().length });
      }
    };

    const drawAuditError = () => {
      const key = errKey(auditError);
      if (key !== 'ct_remote_update') {
        return html`<div class="ct__result ct__result--error"><p>${t(key)}</p></div>`;
      }
      const steps = Object.fromEntries(st.guide.map((s) => [s.id, s.command]));
      return html`<div class="ct__result ct__result--error">
        <p>${t('errors.ct_remote_update')}</p>
        <p class="row__hint">${t('ct.update_hint', { host: cfg().host })}</p>
        <ol class="ct__steps">${UPDATE_STEPS.filter((id) => steps[id]).map((id) => html`
          <li class="ct__step">
            <h4 class="ct__h3">${t(`ct.step.${id}`)}</h4>
            ${commandBlock(id, steps[id], 'up-')}
          </li>`)}</ol>
      </div>`;
    };

    const drawReport = () => {
      const fx = fixes();
      const groups = SIGNALS.map((code) => [code, report.issues.filter((i) => i.codes.includes(code))]).filter(([, l]) => l.length);
      const signalled = new Set(groups.flatMap(([, l]) => l.map((i) => i.path))).size;
      return html`
        ${report.libraries.length ? html`<div class="ct__libs" role="group" aria-labelledby="ct-libs-l">
          <p class="ct__label" id="ct-libs-l">${t('ct.libs_title')}</p>
          <p class="row__hint">${t('ct.libs_hint')}</p>
          <div class="ct__grid">${report.libraries.map((l, i) => html`
            <label class="ct__label" for="ct-lib-${i}">${l.name}</label>
            <select class="field" id="ct-lib-${i}" data-lib="${i}" ${auditing ? 'disabled' : ''}>${KINDS.map((k) => html`
              <option value="${k}" ${l.kind === k ? 'selected' : ''}>${t(`ct.kind.${k}`)}</option>`)}</select>`)}</div>
        </div>` : ''}
        <h3 class="ct__h3" id="ct-names-h" tabindex="-1">${t(fx.length || signalled ? 'ct.names_videos' : 'ct.names_ok', { count: report.videos })}</h3>
        ${fx.length ? html`
          <h4 class="ct__h3" id="ct-fix-h">${t('ct.fix_title', { count: fx.length })}</h4>
          <p class="row__hint">${t('ct.fix_hint_names')}</p>
          <div class="ct__table-wrap"><table class="data-table ct__table" aria-labelledby="ct-fix-h">
            <thead><tr>
              <th scope="col" class="ct__check"><input type="checkbox" id="ct-fix-all" aria-label="${t('ct.fix_all')}"></th>
              <th scope="col">${t('ct.fix_now')}</th>
              <th scope="col">${t('ct.fix_new')}</th>
            </tr></thead>
            <tbody>${fx.map((f, i) => html`<tr>
              <td class="ct__check"><input type="checkbox" data-fix="${i}" ${fixSel.get(f.path) ? 'checked' : ''} aria-label="${t('ct.fix_one', { name: f.path, new: f.name })}"></td>
              <td><span class="ct__path">${f.path}</span>
                <span class="ct__muted ct__why">${f.codes.filter((c) => FIX.includes(c)).map((c) => t(`ct.pb.${c}`)).join(' · ')}</span></td>
              <td class="ct__clean-name">${f.name}</td>
            </tr>`)}</tbody>
          </table></div>
          <button class="btn btn--accent" type="button" id="ct-rename">${icon('pencil')}<span>${t('ct.rename_run', { count: 0 })}</span></button>` : ''}
        ${groups.length ? html`
          <h4 class="ct__h3">${t('ct.signals_title', { count: signalled })}</h4>
          <p class="row__hint">${t('ct.signals_hint')}</p>
          ${groups.map(([code, list]) => html`<details class="ct__group">
            <summary>${icon('chevron-right')}<span>${t(`ct.pb.${code}`)} (${list.length})</span></summary>
            <p class="row__hint">${t(`ct.pb.${code}_hint`)}</p>
            <ul class="ct__files" role="list">${list.slice(0, SHOWN).map((i) => html`<li>${i.path}</li>`)}</ul>
            ${list.length > SHOWN ? html`<p class="ct__muted">${t('ct.more', { count: list.length - SHOWN })}</p>` : ''}
          </details>`)}` : ''}`;
    };

    const drawNames = () => {
      if (mode !== 'use') return;
      const c = cfg();
      render(field('ct-names'), html`
        <p class="row__hint">${t('ct.names_hint', { dest: c.dest, host: c.host })}</p>
        <button class="btn ${report ? '' : 'btn--accent'}" type="button" id="ct-audit" ${auditing || renaming || !ready() ? 'disabled' : ''}>${icon('search')}${t(report ? 'ct.names_refresh' : 'ct.names_check')}</button>
        ${auditing ? html`<p class="ct__muted">${t('ct.names_reading', { host: c.host })}</p>` : ''}
        ${renaming ? html`<p class="ct__muted">${t('ct.renaming')}</p>` : ''}
        ${renamed && !renaming ? html`<div class="ct__result ${renamed.failed.length ? 'ct__result--error' : 'ct__result--ok'}">
          <p>${t('ct.renamed', { count: renamed.renamed, host: c.host })}</p>
          ${renamed.failed.length ? html`<p>${t('ct.rename_failed', { count: renamed.failed.length })}</p>
            <ul class="ct__files" role="list">${renamed.failed.map((f) => html`<li>${f.path} : ${t(`ct.rename_why.${f.reason}`)}</li>`)}</ul>` : ''}
        </div>` : ''}
        ${auditError && !auditing ? drawAuditError() : ''}
        ${report && !auditing ? drawReport() : ''}`);
      syncFix();
    };

    const runAudit = (refresh) => {
      if (auditing || renaming) return;
      auditing = true;
      auditError = null;
      renamed = refresh ? null : renamed;
      drawNames();
      post('/copy-torrents/audit', { refresh }).then((r) => {
        report = r;
        auditing = false;
        for (const i of r.issues) if (i.name && !fixSel.has(i.path)) fixSel.set(i.path, false);
        drawNames();
        say(field('ct-names-h')?.textContent ?? '');
        if (refresh) focusSoon(() => field('ct-names-h'), scope);
      }).catch((err) => {
        auditing = false;
        auditError = err;
        drawNames();
        say(t(errKey(err)));
      });
    };

    field('ct-names').addEventListener('change', (e) => {
      const el = e.target;
      if (el.dataset.lib != null) {
        const lib = report.libraries[el.dataset.lib];
        post('/copy-torrents/config', { ...cfg(), kinds: { ...(cfg().kinds ?? {}), [lib.name]: el.value } })
          .then((s) => { st = s; say(t('ct.kind_saved', { name: lib.name, kind: t(`ct.kind.${el.value}`) })); runAudit(false); })
          .catch(fail);
        return;
      }
      if (el.id === 'ct-fix-all') {
        for (const f of fixes()) fixSel.set(f.path, el.checked);
        $$('[data-fix]', root).forEach((b) => { b.checked = el.checked; });
      } else if (el.dataset.fix != null) {
        fixSel.set(fixes()[el.dataset.fix].path, el.checked);
      } else return;
      syncFix();
    });

    const runRename = () => {
      const files = fixChosen().map((i) => ({ path: i.path, name: i.name }));
      if (!files.length || renaming) return;
      renaming = true;
      renamed = null;
      drawNames();
      post('/copy-torrents/rename', { files }).then((r) => {
        renaming = false;
        renamed = r;
        report = r.report;
        for (const f of files) fixSel.delete(f.path);
        for (const i of report.issues) if (i.name && !fixSel.has(i.path)) fixSel.set(i.path, false);
        drawNames();
        say(t('ct.renamed', { count: r.renamed, host: cfg().host }) + (r.failed.length ? ` ${t('ct.rename_failed', { count: r.failed.length })}` : ''));
        focusSoon(() => field('ct-audit'), scope);
      }).catch((err) => {
        renaming = false;
        auditError = err;
        drawNames();
        say(t(errKey(err)));
      });
    };

    // --- Fenêtre des remplacements ---
    const drawRules = () => {
      const tags = plan?.tags ?? [];
      render(rulesDialog, html`
        <form class="ct__rules" id="ct-rules-form">
          <h2 id="ct-rules-title">${t('ct.rules_title')}</h2>
          <p class="row__hint">${t('ct.rules_hint')}</p>
          <h3 class="ct__h3" id="ct-tags-h">${t('ct.tags_title')}</h3>
          ${tags.length ? html`<ul class="choice-list" role="list" aria-labelledby="ct-tags-h">${tags.map((tag, i) => html`
            <li><label class="choice"><input type="checkbox" data-tag="${i}" ${draft.keep.includes(tag) ? '' : 'checked'}>${t('ct.tag_remove', { tag })}</label></li>`)}</ul>`
            : html`<p class="ct__muted">${t('ct.tags_none')}</p>`}
          <h3 class="ct__h3" id="ct-mine-h">${t('ct.mine_title')}</h3>
          ${draft.rules.length ? html`<ul class="ct__rule-list" role="list" aria-labelledby="ct-mine-h">${draft.rules.map((r, i) => html`
            <li class="ct__rule"><span>${t(r.to ? 'ct.rule_replace' : 'ct.rule_remove', { from: r.from, to: r.to })}</span>
              <button class="btn" type="button" data-rule-del="${i}" aria-label="${t('ct.rule_delete', { from: r.from })}">${icon('trash')}</button></li>`)}</ul>`
            : html`<p class="ct__muted">${t('ct.mine_none')}</p>`}
          <div class="ct__rule-add">
            <label class="ct__label" for="ct-rule-from">${t('ct.rule_from')}</label>
            <input class="field" id="ct-rule-from" type="text" autocomplete="off" spellcheck="false" maxlength="200">
            <label class="ct__label" for="ct-rule-to">${t('ct.rule_to')}</label>
            <input class="field" id="ct-rule-to" type="text" autocomplete="off" spellcheck="false" maxlength="200">
            <div class="ct__grid-end"><button class="btn" type="button" id="ct-rule-add">${icon('plus')}${t('ct.rule_add')}</button></div>
          </div>
          <p class="dialog-error" id="ct-rules-error"></p>
          <div class="confirm__actions">
            <button class="btn" type="button" id="ct-rules-cancel">${t('common.cancel')}</button>
            <button class="btn btn--accent" type="submit">${t('common.save')}</button>
          </div>
        </form>`);
    };
    const addRule = () => {
      const from = field('ct-rule-from').value;
      if (!from.trim()) return focusSoon(field('ct-rule-from'), scope);
      if (from.includes('/') || field('ct-rule-to').value.includes('/')) {
        field('ct-rules-error').textContent = t('errors.ct_bad_rule');
        say(t('errors.ct_bad_rule'));
        return;
      }
      draft.rules.push({ from, to: field('ct-rule-to').value });
      drawRules();
      say(t('ct.rule_added', { from }));
      focusSoon(() => $('#ct-rule-from', rulesDialog), scope);
    };
    rulesDialog.addEventListener('submit', (e) => {
      e.preventDefault();
      // Entrée dans les champs d'ajout : ajoute le remplacement au lieu d'enregistrer.
      if (['ct-rule-from', 'ct-rule-to'].includes(document.activeElement?.id) && field('ct-rule-from').value.trim()) return addRule();
      const tags = plan?.tags ?? [];
      const unchecked = tags.filter((_, i) => !$(`[data-tag="${i}"]`, rulesDialog).checked);
      const keep = [...draft.keep.filter((k) => !tags.includes(k)), ...unchecked];
      post('/copy-torrents/config', { ...cfg(), rules: draft.rules, keep })
        .then((s) => { st = s; rulesDialog.close(); m.ok('ct.rules_saved'); loadPlan(true); })
        .catch((err) => { field('ct-rules-error').textContent = t(errKey(err)); say(t(errKey(err))); });
    });
    rulesDialog.addEventListener('close', () => focusSoon(() => field('ct-rules-open') ?? field('ct-plan-h'), scope));

    // --- Vues ---
    const toUse = () => {
      if (mode === 'use') return;
      mode = 'use';
      field('ct-settings-body').append(field('ct-config'));
      field('ct-options-fold').append(field('ct-options'));
      field('ct-options-fold').open = !!cfg().auto;
      field('ct-options-card').hidden = true;
      field('ct-intro').hidden = true;
      field('ct-options-fold').hidden = false;
      field('ct-send-card').hidden = false;
      field('ct-settings-open').hidden = false;
      field('ct-names-card').hidden = false;
      drawNames();
    };

    // Liste des fichiers à envoyer. Réussie, elle prouve que la connexion marche : vue d'usage.
    const loadPlan = (focus = false) => {
      if (!ready() || st.running || planning) return;
      planning = true;
      planError = null;
      draw();
      post('/copy-torrents/plan').then((p) => {
        plan = p;
        planning = false;
        // Fichier sans doute déjà là-bas sous un autre nom (même taille) : décoché.
        for (const f of p.files) if (!sel.has(f.path)) sel.set(f.path, { send: !f.found, clean: true });
        const wasSetup = mode === 'setup';
        toUse();
        if (settings.open) settings.close();
        m.clear();
        draw();
        say(planHeading());
        if (focus || wasSetup) focusSoon(() => field('ct-plan-h'), scope);
      }).catch((err) => {
        planning = false;
        planError = err;
        draw();
        say(t(errKey(err)));
      });
    };

    const draw = () => {
      if (!st) return;
      fillFields();
      drawTools();
      drawFolders();
      drawClients();
      drawGuide();
      drawSend();
      syncFix(); // la carte des noms n'est pas redessinée à chaque état (groupes ouverts, défilement)
    };

    const openSettings = () => {
      dirty = false;
      dialogBox.clear();
      settings.showModal();
      focusSoon(() => field('ct-settings-close'), scope);
    };
    settings.addEventListener('close', () => {
      focusSoon(() => field('ct-settings-open'), scope);
      if (dirty || planError) loadPlan();
    });

    // --- Actions ---
    field('ct-source-form').addEventListener('submit', (e) => { e.preventDefault(); save({ source: field('ct-source').value }); });
    field('ct-target-form').addEventListener('submit', (e) => {
      e.preventDefault();
      scanned = '';
      save({ host: field('ct-host').value, user: field('ct-user').value, dest: field('ct-dest').value });
    });
    field('ct-folder-form').addEventListener('submit', (e) => {
      e.preventDefault();
      const name = field('ct-folder').value.trim();
      if (!name) return;
      post('/copy-torrents/folders', { names: [name] }).then((s) => { st = s; field('ct-folder').value = ''; m.ok('ct.folder_created', { name }); draw(); }).catch(fail);
    });
    field('ct-delete').addEventListener('change', (e) => save({ delete_after: e.target.checked }));
    field('ct-auto').addEventListener('change', (e) => save({ auto: e.target.checked }, e.target.checked ? 'ct.auto_on' : 'ct.saved'));

    root.addEventListener('change', (e) => {
      const el = e.target;
      if (!plan) return;
      if (el.id === 'ct-all' || el.id === 'ct-all-clean') {
        const key = el.id === 'ct-all' ? 'send' : 'clean';
        for (const f of plan.files) sel.get(f.path)[key] = el.checked;
        $$(key === 'send' ? '[data-send]' : '[data-clean]', root).forEach((b) => { b.checked = el.checked; });
      } else if (el.dataset.send != null) {
        sel.get(plan.files[el.dataset.send].path).send = el.checked;
      } else if (el.dataset.clean != null) {
        sel.get(plan.files[el.dataset.clean].path).clean = el.checked;
      } else return;
      syncChecks();
    });

    root.addEventListener('click', async (e) => {
      const b = e.target.closest('button');
      if (!b) return;
      if (b.dataset.copy) {
        const text = $(`#ct-cmd-${b.dataset.copy}`, root).textContent;
        navigator.clipboard?.writeText(text).then(() => m.ok('ct.copied')).catch(() => m.error('ct.copy_failed'));
      } else if (b.dataset.client) {
        post(`/copy-torrents/client/${b.dataset.client}`).then((s) => { st = s; m.ok('ct.client_done'); draw(); }).catch(fail);
      } else if (b.dataset.settings != null || b.id === 'ct-settings-open') {
        openSettings();
      } else if (b.id === 'ct-settings-close') {
        settings.close();
      } else if (b.id === 'ct-tools-install') {
        post('/copy-torrents/tools').then((s) => { st = s; draw(); }).catch(fail);
      } else if (b.id === 'ct-scan') {
        m.set('', 'ct.fp_reading');
        post('/copy-torrents/scan').then((r) => { scanned = r.fingerprint; m.clear(); draw(); say(t('ct.fp_read', { host: cfg().host })); focusSoon(() => $('#ct-trust', root), scope); }).catch(fail);
      } else if (b.id === 'ct-trust') {
        post('/copy-torrents/trust').then((s) => { st = s; scanned = ''; dirty = true; m.ok('ct.fp_saved'); draw(); }).catch(fail);
      } else if (b.id === 'ct-untrust') {
        scanned = '';
        m.error('ct.fp_refused');
        draw();
      } else if (b.id === 'ct-test' || b.id === 'ct-plan') {
        loadPlan(true);
      } else if (b.dataset.sent != null || b.id === 'ct-sent-all') {
        // « Déjà là-bas » : inscrits au registre des envois, retirés de la liste sans la relire.
        const list = b.id === 'ct-sent-all' ? plan?.files.filter((f) => f.found) ?? [] : [plan?.files[b.dataset.sent]].filter(Boolean);
        if (!list.length) return;
        post('/copy-torrents/sent', { paths: list.map((f) => f.path) }).then(() => {
          plan.files = plan.files.filter((x) => !list.includes(x));
          plan.bytes -= list.reduce((n, f) => n + f.size, 0);
          for (const f of list) sel.delete(f.path);
          if (list.length === 1) m.ok('ct.found_done', { name: list[0].path });
          else m.ok('ct.found_done_all', { count: list.length });
          drawSend();
          focusSoon(() => $('[data-sent]', root) ?? field('ct-plan-h'), scope);
        }).catch(fail);
      } else if (b.id === 'ct-run') {
        const files = chosen().map((f) => ({ path: f.path, clean: !!f.clean && sel.get(f.path).clean }));
        if (!files.length) return;
        plan = null;
        post('/copy-torrents/run', { files }).then((s) => { st = s; m.clear(); draw(); watch(); }).catch(fail);
      } else if (b.id === 'ct-audit') {
        runAudit(true);
      } else if (b.id === 'ct-rename') {
        runRename();
      } else if (b.id === 'ct-cancel') {
        post('/copy-torrents/cancel').catch(fail);
      } else if (b.id === 'ct-rules-open') {
        draft = { rules: (cfg().rules ?? []).map((r) => ({ ...r })), keep: [...(cfg().keep ?? [])] };
        drawRules();
        rulesDialog.showModal();
        focusSoon(() => $('input', rulesDialog), scope);
      } else if (b.id === 'ct-rules-cancel') {
        rulesDialog.close();
      } else if (b.id === 'ct-rule-add') {
        addRule();
      } else if (b.dataset.ruleDel != null) {
        const [r] = draft.rules.splice(Number(b.dataset.ruleDel), 1);
        drawRules();
        say(t('ct.rule_deleted', { from: r.from }));
        focusSoon(() => $('[data-rule-del]', rulesDialog) ?? $('#ct-rule-from', rulesDialog), scope);
      }
    });

    // Pendant une copie, la page relit l'état si foxd se tait plus de 3 s (événement perdu : la fin
    // ne doit jamais rester affichée comme en cours).
    let watchdog = null;
    const watch = () => {
      clearTimeout(watchdog);
      if (st?.running) watchdog = setTimeout(() => get('/copy-torrents').then(onState).catch(() => {}), 3000);
    };
    scope.cleanup(() => {
      clearTimeout(watchdog);
      if (settings.open) settings.close();
      if (rulesDialog.open) rulesDialog.close();
    });
    const onState = (s) => {
      const was = st?.running;
      st = s;
      if (s.running === 'copy') toUse();
      draw();
      watch();
      // Orca : progression toutes les 10 % au plus, et la fin.
      const pct = Math.round(s.progress?.percent ?? 0);
      if (s.running === 'copy' && pct >= lastSaid + 10) { lastSaid = pct - (pct % 10); say(t('ct.progress_say', { pct: lastSaid })); }
      if (was === 'copy' && !s.running) {
        lastSaid = 0;
        say(s.last?.ok ? t('ct.result_ok', { count: s.last.copied, size: formatSize(s.last.bytes), host: s.config.host }) : t(`errors.${s.last?.error ?? 'ct_failed'}`));
        plan = null;
        loadPlan(); // ce qui reste à envoyer
      }
    };
    scope.on('copy-torrents.state', onState);
    // À l'ouverture : PC de destination prêt, la liste est lue tout de suite (l'appli ne sert qu'à ça) ;
    // une copie en cours s'affiche sans relire la liste.
    try {
      st = await get('/copy-torrents');
      if (ready() || st.running === 'copy') toUse();
      draw();
      watch();
      loadPlan();
    } catch (e) { fail(e); }
  },
};
