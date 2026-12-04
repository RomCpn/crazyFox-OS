// Assistant : discussion avec un modèle local (llama.cpp), sources hors ligne et en ligne, historique.
import { html, render, icon, $, raw, useStyle } from '../../core/dom.js';
import { t, formatSize, formatAgo, formatMiB, formatProgress } from '../../core/i18n.js';
import { statusOf, statusBox } from '../../core/status.js';
import { get, post } from '../../core/api.js';
import * as store from '../../core/store.js';
import { markdown } from '../../core/markdown.js';
import { askConfirm } from '../shared/confirm.js';

export default {
  async mount(root, scope) {
    useStyle('apps/settings/settings.css');
    useStyle('apps/store/store.css'); // fiches (taille, licence…)
    let st = await get('/assistant');
    let convs = await get('/assistant/conversations').catch(() => []);
    let conv = null; // conversation affichée
    let live = null; // réponse en cours : { text }
    let phase = '';
    let hasBooks = false;
    let showSettings = false;
    const sources = store.get('ui.assistant.sources') ?? { zim: true, wiki: false, web: false };
    get('/library').then((l) => { hasBooks = l.books.length > 0; drawComposer(); }).catch(() => {});

    render(root, html`
      <div class="assistant">
        <a class="skip-link" href="#as-main">${t('common.skip_to_content')}</a>
        <nav class="assistant__side" aria-label="${t('assistant.history')}">
          <h1 class="settings__title">${t('assistant.title')}</h1>
          <button class="btn btn--accent assistant__new" type="button" id="as-new">${icon('plus')}${t('assistant.new')}</button>
          <h2 class="assistant__h">${t('assistant.history')}</h2>
          <ul class="assistant__convs" role="list" id="as-convs"></ul>
          <button class="btn btn--ghost assistant__clear" type="button" id="as-clear">${icon('trash')}${t('assistant.clear')}</button>
        </nav>
        <main class="assistant__main" id="as-main" tabindex="-1">
          <header class="assistant__bar" id="as-bar"></header>
          ${statusBox('as-status')}
          <div class="assistant__body" id="as-body"></div>
          <p class="visually-hidden" id="as-announce" aria-live="polite"></p>
        </main>
      </div>`);
    const body = $('#as-body', root), bar = $('#as-bar', root), statusEl = $('#as-status', root);
    const setStatus = statusOf(statusEl).set;
    const fail = (e) => setStatus('error', e?.key ?? 'errors.internal');
    const model = () => st.models.find((m) => m.id === st.model);

    // role="none" : un élément de liste qui ne contient que des boutons faisait planter WebKitGTK 2.54 quand Orca
    // lisait ses attributs de texte (dépassement dans AccessibilityObjectAtspi::textAttributesWithUTF8Offset).
    const drawConvs = () => {
      render($('#as-convs', root), convs.length ? html`${convs.map((c) => html`
        <li class="assistant__conv" role="none">
          <button class="assistant__conv-open" type="button" data-conv="${c.id}" aria-current="${conv?.id === c.id ? 'page' : 'false'}">
            <span class="assistant__conv-title">${c.title}</span><span class="row__hint">${formatAgo(c.updated, { dateAfterDay: true })}</span>
          </button>
          <button class="btn btn--icon btn--ghost" type="button" data-del="${c.id}" aria-label="${t('assistant.delete_conv', { title: c.title })}">${icon('close')}</button>
        </li>`)}` : html`<li class="row__hint">${t('assistant.no_history')}</li>`);
      $('#as-clear', root).hidden = convs.length === 0;
    };

    const engineLabel = () => {
      const e = st.engine;
      if (e.state === 'loading') return t('assistant.engine_loading');
      if (e.state === 'ready') return t('assistant.engine_ready', { ram: formatMiB(e.rss_mb) });
      return t('assistant.engine_stopped');
    };

    const drawBar = () => {
      const m = model();
      render(bar, html`
        <p class="assistant__model">${icon('sparkle')}<span>${m ? m.name : t('assistant.title')}</span>
          ${m ? html`<span class="badge assistant__engine assistant__engine--${st.engine.state}">${engineLabel()}</span>` : ''}</p>
        ${st.speech?.speaking ? html`<button class="btn" type="button" id="as-mute" aria-keyshortcuts="Escape">${icon('volume-mute')}${t('assistant.speech_stop')}</button>` : ''}
        <button class="btn btn--ghost" type="button" id="as-settings" aria-expanded="${String(showSettings)}">${icon('settings')}${t('assistant.settings')}</button>`);
    };

    // ---- Installation d'un modèle
    const modelCard = (m) => {
      const dl = st.download?.id === m.id ? st.download : null;
      return html`
      <li class="card assistant-model">
        <div class="assistant-model__head">
          <h3>${m.name}</h3>
          ${m.id === st.recommended ? html`<span class="badge badge--ok">${icon('check')}${t('assistant.recommended')}</span>` : ''}
          ${!m.fits ? html`<span class="badge badge--warn">${t('assistant.too_big')}</span>` : ''}
          ${m.id === st.model ? html`<span class="badge">${t('assistant.in_use')}</span>` : ''}
        </div>
        <p class="row__hint">${m.summary}</p>
        <p class="store-app__meta"><span>${formatSize(m.size)}</span><span>${t('assistant.min_ram', { ram: formatSize(m.min_ram_mb * 1e6) })}</span>
          ${m.tps ? html`<span>${t('assistant.speed', { tps: Math.round(m.tps) })}</span>` : ''}<span>${m.license}</span></p>
        ${dl ? html`
          <progress max="${dl.size}" value="${dl.got}" aria-label="${t('assistant.download_progress', { name: m.name })}"></progress>
          <p class="row__hint">${dl.state === 'error' ? html`<span class="lib-error">${t(`errors.${dl.error}`)}</span>` : t(dl.state === 'verifying' ? 'library.state.verifying' : 'library.state.downloading')}
            · ${formatProgress(dl.got, dl.size)}</p>
          <button class="btn" type="button" id="as-dl-cancel">${t(dl.state === 'error' ? 'common.close' : 'common.cancel')}</button>`
          : m.installed ? html`<div class="assistant-model__actions">
              ${m.id !== st.model ? html`<button class="btn" type="button" data-select="${m.id}">${t('assistant.use')}</button>` : ''}
              <button class="btn btn--ghost btn--danger" type="button" data-mdel="${m.id}" aria-label="${t('assistant.delete_model', { name: m.name })}">${icon('trash')}${t('library.delete')}</button></div>`
          : html`<button class="btn ${m.id === st.recommended ? 'btn--accent' : ''}" type="button" data-download="${m.id}" ${st.download && st.download.state !== 'error' ? 'disabled' : ''}
              aria-label="${t('assistant.download_model', { name: m.name, size: formatSize(m.size) })}">${icon('download')}${t('assistant.download', { size: formatSize(m.size) })}</button>`}
      </li>`;
    };

    const drawSetup = () => {
      const h = st.hardware;
      render(body, html`
        <section class="assistant__setup" aria-labelledby="as-setup-title">
          <h2 id="as-setup-title">${t('assistant.setup_title')}</h2>
          <p class="welcome__lead">${t('assistant.setup_text')}</p>
          <p class="assistant__hw">${t('assistant.hardware', { ram: formatMiB(h.ram_mb), cores: h.cores })}
            ${h.avx2 ? 'AVX2' : h.avx ? 'AVX' : 'SSE'}</p>
          ${!st.engine_installed ? html`<p class="section-status section-status--error">${t('assistant.no_engine')}</p>` : ''}
          ${!st.recommended ? html`<p class="section-status section-status--error">${t('assistant.low_ram')}</p>` : ''}
          ${!st.writable ? html`<p class="section-status section-status--error">${t('library.not_writable')}</p>` : ''}
          <ul class="assistant-models" role="list">${st.models.map(modelCard)}</ul>
        </section>`);
    };

    // Lecture à voix haute : désactivée par défaut ; muette quand le lecteur d'écran est actif (il lit déjà).
    const speechHint = () => {
      const sp = st.speech ?? {};
      if (!sp.available) return t('assistant.speech_unavailable');
      if (sp.reader) return t('assistant.speech_reader');
      return t('assistant.speech_hint');
    };

    const drawSettings = () => {
      render(body, html`
        <section class="assistant__setup" aria-labelledby="as-set-title">
          <h2 id="as-set-title">${t('assistant.settings')}</h2>
          <div class="card">
            <div class="row"><label class="row__label" for="as-searx"><span>${t('assistant.searx')}</span>
              <span class="row__hint">${t('assistant.searx_hint')}</span></label>
              <input class="field" id="as-searx" type="url" inputmode="url" placeholder="https://searx.exemple.org" value="${st.searx}"></div>
            <div class="row"><label class="row__label" for="as-idle"><span>${t('assistant.idle')}</span>
              <span class="row__hint">${t('assistant.idle_hint')}</span></label>
              <select class="field" id="as-idle">${[5, 10, 20, 30, 60].map((v) => html`<option value="${v}" ${st.idle_min === v ? 'selected' : ''}>${t('time.minutes', { m: v })}</option>`)}</select></div>
            <div class="row"><label class="row__label" for="as-speak"><span>${t('assistant.speech')}</span>
              <span class="row__hint">${speechHint()}</span></label>
              <input class="switch" id="as-speak" type="checkbox" role="switch" ${st.speech?.enabled ? 'checked' : ''} ${st.speech?.available ? '' : 'disabled'}></div>
          </div>
          <h3 class="store__h">${t('assistant.models')}</h3>
          <ul class="assistant-models" role="list">${st.models.map(modelCard)}</ul>
          <p class="row__hint">${t('assistant.privacy')}</p>
        </section>`);
    };

    // ---- Discussion
    const sourceList = (srcs, prefix) => (srcs?.length ? html`
      <details class="assistant__sources" open>
        <summary>${t('assistant.sources', { count: srcs.length })}</summary>
        <ol>${srcs.map((s) => html`<li id="${prefix}-${s.n}" value="${s.n}">${s.kind === 'doc'
          ? html`<button class="assistant__doc" type="button" data-doc="${s.url}">${s.title}</button>`
          : html`<a href="${s.url}" target="_blank" rel="noopener">${s.title}</a>`}
          <span class="row__hint">${s.kind === 'zim' ? t('assistant.src_zim', { book: s.from }) : s.kind === 'doc' ? t('assistant.src_doc', { folder: s.from }) : s.from}</span></li>`)}</ol>
      </details>` : '');

    const turnHTML = (turn, i) => {
      if (turn.role === 'user') return html`<li class="msg msg--user"><p class="visually-hidden">${t('assistant.you')}</p><div class="msg__bubble">${turn.content}</div></li>`;
      const prefix = `src-${i}`;
      const nums = new Set((turn.sources ?? []).map((s) => s.n));
      const cite = (n) => (nums.has(n) ? `<a class="cite" href="#${prefix}-${n}" aria-label="${t('assistant.cite', { n })}">[${n}]</a>` : undefined);
      return html`
        <li class="msg msg--bot"><p class="visually-hidden">${t('assistant.title')}</p>
          <div class="msg__bubble">${raw(markdown(turn.content, cite))}
            ${turn.stopped ? html`<p class="row__hint">${t('assistant.stopped')}</p>` : ''}
            ${turn.error ? html`<p class="lib-error">${t(`errors.${turn.error}`)}</p>` : ''}
            ${sourceList(turn.sources, prefix)}
            ${turn.tps ? html`<p class="msg__meta">${t('assistant.speed', { tps: Math.round(turn.tps) })}</p>` : ''}
          </div></li>`;
    };

    const drawChat = () => {
      const turns = conv?.turns ?? [];
      const busyHere = st.busy && st.busy === conv?.id;
      render(body, html`
        <ol class="assistant__log" id="as-log" aria-label="${t('assistant.conversation')}">
          ${turns.length || busyHere ? '' : html`<li class="assistant__empty">
            <img class="fox" src="assets/fox/fox.webp" alt="" width="521" height="512" decoding="async">
            <p class="welcome__lead">${t('assistant.empty')}</p>
            <ul class="assistant__examples" role="list">${['ex1', 'ex2', 'ex3'].map((k) => html`
              <li><button class="btn" type="button" data-example="${t(`assistant.${k}`)}">${t(`assistant.${k}`)}</button></li>`)}</ul></li>`}
          ${turns.map(turnHTML)}
          ${busyHere ? html`<li class="msg msg--bot msg--live"><div class="msg__bubble">
            ${live?.text ? raw(markdown(live.text)) : html`<p class="assistant__phase">${t(`assistant.phase_${phase || 'thinking'}`)}</p>`}</div></li>` : ''}
        </ol>
        <form class="assistant__composer" id="as-form"></form>`);
      drawComposer();
      const log = $('#as-log', root);
      log.scrollTop = log.scrollHeight;
    };

    const drawComposer = () => {
      const form = $('#as-form', root);
      if (!form) return;
      const busy = Boolean(st.busy);
      const draft = $('#as-q', root)?.value ?? store.get('ui.assistant.draft') ?? '';
      render(form, html`
        <fieldset class="assistant__srcs">
          <legend class="visually-hidden">${t('assistant.sources_legend')}</legend>
          <label class="chip"><input type="checkbox" name="zim" ${sources.zim && hasBooks ? 'checked' : ''} ${hasBooks ? '' : 'disabled'}>${icon('book')}${t('assistant.src_library')}</label>
          <label class="chip" title="${t('assistant.src_docs_hint')}"><input type="checkbox" name="docs" ${sources.docs ? 'checked' : ''}>${icon('folder')}${t('assistant.src_docs')}</label>
          <label class="chip"><input type="checkbox" name="wiki" ${sources.wiki ? 'checked' : ''}>${icon('globe')}${t('assistant.src_wiki')}</label>
          <label class="chip" title="${st.searx ? '' : t('assistant.web_needs_searx')}"><input type="checkbox" name="web" ${sources.web && st.searx ? 'checked' : ''} ${st.searx ? '' : 'disabled'}>${icon('search')}${t('assistant.src_web')}</label>
        </fieldset>
        <div class="assistant__input">
          <label class="visually-hidden" for="as-q">${t('assistant.question')}</label>
          <textarea class="field" id="as-q" rows="2" placeholder="${t('assistant.placeholder')}" ${busy ? 'disabled' : ''}>${draft}</textarea>
          ${busy ? html`<button class="btn btn--icon btn--danger" type="button" id="as-stop" aria-label="${t('assistant.stop')}" title="${t('assistant.stop')}">${icon('stop')}</button>`
            : html`<button class="btn btn--icon btn--accent" type="submit" aria-label="${t('assistant.send')}" title="${t('assistant.send')}">${icon('send')}</button>`}
        </div>
        <p class="row__hint assistant__note">${t('assistant.note')}</p>`);
    };

    const draw = () => {
      drawBar();
      drawConvs();
      if (!st.model || !st.engine_installed) drawSetup();
      else if (showSettings) drawSettings();
      else drawChat();
    };

    const openConv = async (id) => {
      conv = id ? await get(`/assistant/conversations/${id}`).catch(() => null) : null;
      live = null;
      showSettings = false;
      draw();
      $('#as-q', root)?.focus();
    };

    const send = async (text) => {
      text = text.trim();
      if (!text || st.busy) return;
      setStatus('', '');
      try {
        const c = await post('/assistant/ask', { conversation: conv?.id ?? '', message: text, sources: { ...sources, zim: sources.zim && hasBooks, web: sources.web && Boolean(st.searx) } });
        store.set('ui.assistant.draft', '');
        conv = c;
        st.busy = c.id;
        live = { text: '' };
        phase = '';
        convs = await get('/assistant/conversations').catch(() => convs);
        draw();
      } catch (e) { fail(e); }
    };

    root.addEventListener('click', async (e) => {
      const b = e.target.closest('button');
      if (!b) return;
      const d = b.dataset;
      try {
        if (d.doc) await post('/assistant/open-doc', { path: d.doc }); // document cité : ouvert avec son application
        else if (b.id === 'as-new') openConv(null);
        else if (d.conv) openConv(d.conv);
        else if (d.del) {
          convs = await post('/assistant/conversations/delete', { id: d.del });
          if (conv?.id === d.del) conv = null;
          draw();
        } else if (b.id === 'as-clear') {
          if (await askConfirm({ title: t('assistant.clear_title'), text: t('assistant.clear_text'), ok: t('assistant.clear'), danger: true })) {
            convs = await post('/assistant/conversations/delete', { id: '*' });
            conv = null;
            draw();
          }
        } else if (b.id === 'as-settings') { showSettings = !showSettings; draw(); }
        else if (b.id === 'as-stop') post('/assistant/stop').catch(fail);
        else if (b.id === 'as-mute') post('/assistant/speech/stop').catch(fail);
        else if (d.example) send(d.example);
        else if (d.download) { st = await post('/assistant/model/download', { id: d.download }); draw(); }
        else if (b.id === 'as-dl-cancel') { st = await post('/assistant/model/cancel'); draw(); }
        else if (d.select) { st = await post('/assistant/model/select', { id: d.select }); draw(); }
        else if (d.mdel) {
          const m = st.models.find((x) => x.id === d.mdel);
          if (await askConfirm({ title: t('library.delete_confirm', { title: m.name }), text: t('assistant.delete_model_text', { size: formatSize(m.size) }), ok: t('library.delete'), danger: true })) {
            st = await post('/assistant/model/delete', { id: d.mdel });
            draw();
          }
        }
      } catch (err) { fail(err); }
    });
    root.addEventListener('submit', (e) => {
      if (e.target.id !== 'as-form') return;
      e.preventDefault();
      send($('#as-q', root).value);
    });
    root.addEventListener('keydown', (e) => {
      // Entrée envoie, Maj+Entrée va à la ligne.
      if (e.target.id === 'as-q' && e.key === 'Enter' && !e.shiftKey && !e.isComposing) { e.preventDefault(); send(e.target.value); }
      // Échap coupe la lecture à voix haute (sans fermer la fenêtre).
      if (e.key === 'Escape' && st.speech?.speaking && !e.defaultPrevented) { e.preventDefault(); e.stopPropagation(); post('/assistant/speech/stop').catch(fail); }
    });
    root.addEventListener('input', (e) => { if (e.target.id === 'as-q') store.set('ui.assistant.draft', e.target.value); });
    root.addEventListener('change', async (e) => {
      const el = e.target;
      if (el.closest('.assistant__srcs')) { sources[el.name] = el.checked; store.set('ui.assistant.sources', sources); return; }
      try {
        if (el.id === 'as-searx') { st = await post('/assistant/settings', { searx: el.value }); setStatus('ok', 'assistant.saved'); }
        if (el.id === 'as-idle') { st = await post('/assistant/settings', { idle_min: Number(el.value) }); setStatus('ok', 'assistant.saved'); }
        if (el.id === 'as-speak') { st = await post('/assistant/settings', { speak: el.checked }); setStatus('ok', 'assistant.saved'); }
      } catch (err) { fail(err); }
    });

    // ---- Événements de foxd
    const mine = (ev) => conv && ev.conversation === conv.id;
    // Pendant une réponse, seule la barre change (la bulle en cours est mise à jour à part).
    scope.on('assistant.changed', (s) => { st = s; if (live && st.busy) drawBar(); else draw(); });
    scope.on('assistant.engine', (e) => { st.engine = e; drawBar(); });
    // Le bouton « Arrêter la lecture » n'existe que pendant la lecture : s'il avait le focus, il passe au champ.
    scope.on('assistant.speech', (ev) => {
      const had = document.activeElement?.id === 'as-mute';
      st.speech = { ...st.speech, speaking: ev.speaking };
      drawBar();
      if (had && !ev.speaking) ($('#as-q', root) ?? $('#as-settings', root))?.focus();
    });
    scope.on('assistant.download', (d) => {
      st.download = d;
      const p = root.querySelector('.assistant-model progress');
      if (p) { p.value = d.got; p.max = d.size; } else draw();
    });
    scope.on('assistant.started', async (ev) => {
      // Question posée depuis le lanceur : on affiche cette conversation.
      st.busy = ev.conversation;
      if (!mine(ev)) { conv = await get(`/assistant/conversations/${ev.conversation}`).catch(() => conv); live = { text: '' }; }
      convs = await get('/assistant/conversations').catch(() => convs);
      draw();
    });
    scope.on('assistant.status', (ev) => {
      if (!mine(ev)) return;
      phase = ev.phase;
      $('#as-announce', root).textContent = t(`assistant.phase_${ev.phase}`);
      const p = root.querySelector('.assistant__phase');
      if (p) p.textContent = t(`assistant.phase_${ev.phase}`);
    });
    // Réponse en cours : le texte s'allonge à chaque mot ; il est remis en forme au plus toutes les 100 ms
    // (pas un rendu complet par mot, de plus en plus long avec la réponse).
    let paint = 0;
    const paintLive = () => {
      paint = 0;
      const bubble = root.querySelector('.msg--live .msg__bubble');
      if (!bubble || !live) return;
      bubble.innerHTML = markdown(live.text);
      const log = $('#as-log', root);
      if (log.scrollHeight - log.scrollTop - log.clientHeight < 120) log.scrollTop = log.scrollHeight;
    };
    scope.cleanup(() => clearTimeout(paint));
    scope.on('assistant.delta', (ev) => {
      if (!mine(ev)) return;
      live = live ?? { text: '' };
      live.text += ev.text;
      paint ||= setTimeout(paintLive, 100);
    });
    scope.on('assistant.done', async (ev) => {
      if (!mine(ev)) { st.busy = ''; return; }
      conv.turns.push(ev.turn);
      live = null;
      st.busy = '';
      // Lecteur d'écran : la réponse complète est annoncée une fois terminée (pas mot à mot).
      $('#as-announce', root).textContent = `${t('assistant.answer_ready')} ${ev.turn.content.replace(/[*_`#]+/g, '')}`;
      draw();
      $('#as-q', root)?.focus();
    });

    // Dernière conversation, ou celle en cours de réponse.
    if (st.busy) await openConv(st.busy);
    else draw();
  },
};
