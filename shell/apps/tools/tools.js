// Petits outils (surface « tools ») : calculatrice, chronomètre, minuteur, chiffrement, morse, mots de passe,
// notes, QR code. Une seule fenêtre légère pour tous ; chaque outil a sa propre entrée dans le menu
// (applications.js : surface « tools#<outil> ») et son module apps/tools/<outil>.js, chargé à l'ouverture.
// L'ancre change quand on ouvre un autre outil alors que la fenêtre l'est déjà (foxshell : hashchange).
import { html, render, icon, $ } from '../../core/dom.js';
import { t } from '../../core/i18n.js';
import { createScope } from '../../core/apps.js';

/** Outils, dans l'ordre du menu : identifiant (module et ancre), icône du sprite. */
export const TOOLS = [
  { id: 'calculator', icon: 'calculator' },
  { id: 'stopwatch', icon: 'stopwatch' },
  { id: 'timer', icon: 'timer' },
  { id: 'encryption', icon: 'lock' },
  { id: 'morse', icon: 'morse' },
  { id: 'password', icon: 'key' },
  { id: 'notes', icon: 'notes' },
  { id: 'qrcode', icon: 'qrcode' },
];

const toolOf = () => TOOLS.find((x) => x.id === location.hash.slice(1)) ?? TOOLS[0];

export default {
  async mount(root, scope) {
    let inner = null; // contexte de l'outil affiché (minuteries, abonnements), libéré au changement

    const show = async () => {
      const tool = toolOf();
      inner?.dispose();
      inner = createScope();
      const name = t(`tools.${tool.id}.name`);
      document.title = name;
      render(root, html`
        <div class="tools app-page">
          <a class="skip-link" href="#tools-main">${t('common.skip_to_content')}</a>
          <main class="app-page__main" id="tools-main" tabindex="-1">
            <h1 class="app-page__title">${icon(tool.icon)}${name}</h1>
            <div id="tools-body"></div>
          </main>
        </div>`);
      const mod = (await import(`./${tool.id}.js`)).default;
      if (inner.disposed || toolOf() !== tool) return;
      await mod.mount($('#tools-body', root), inner);
    };

    addEventListener('hashchange', show);
    scope.cleanup(() => { removeEventListener('hashchange', show); inner?.dispose(); });
    await show();
  },
};
