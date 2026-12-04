// « Afficher le mot de passe » sur tous les champs de mot de passe du shell (Wi-Fi a déjà sa case et en
// est exempté par data-reveal="off"). Chaque champ, dès qu'il apparaît, est placé dans un conteneur avec un
// bouton œil à bascule (aria-pressed) ; le conteneur reprend la largeur et la place du champ dans la mise
// en page. Le libellé du bouton ne change pas, son état est porté par aria-pressed (lu par Orca).
import { icon } from './dom.js';
import { t } from './i18n.js';
import { onMutations } from './observe.js';

const SELECTOR = 'input[type="password"]:not([data-reveal])';

// Propriétés de mise en page du champ reportées sur le conteneur.
const LAYOUT = ['maxInlineSize', 'flex', 'gridColumn', 'gridRow', 'gridArea', 'alignSelf', 'justifySelf', 'marginInlineStart', 'marginInlineEnd', 'marginBlockStart', 'marginBlockEnd'];

function enhance(input) {
  input.dataset.reveal = 'on';
  const cs = getComputedStyle(input);
  const wrap = document.createElement('span');
  wrap.className = 'reveal';
  for (const p of LAYOUT) wrap.style[p] = cs[p];
  input.replaceWith(wrap);
  input.style.maxInlineSize = 'none';
  input.style.margin = '0';
  const btn = document.createElement('button');
  btn.type = 'button';
  btn.className = 'reveal__btn';
  btn.setAttribute('aria-pressed', 'false');
  btn.setAttribute('aria-label', t('common.show_password'));
  btn.title = t('common.show_password');
  btn.innerHTML = String(icon('eye'));
  if (input.disabled) btn.disabled = true;
  btn.addEventListener('click', () => {
    const show = input.type === 'password';
    input.type = show ? 'text' : 'password';
    btn.setAttribute('aria-pressed', String(show));
    btn.innerHTML = String(icon(show ? 'eye-off' : 'eye'));
  });
  // Formulaire envoyé : le mot de passe est masqué de nouveau (champ réutilisé ou page qui reste affichée).
  input.form?.addEventListener('submit', () => {
    input.type = 'password';
    btn.setAttribute('aria-pressed', 'false');
    btn.innerHTML = String(icon('eye'));
  });
  wrap.append(input, btn);
}

function scan(root) {
  if (root.matches?.(SELECTOR)) enhance(root);
  root.querySelectorAll?.(SELECTOR).forEach(enhance);
}

/** Équipe les champs de mot de passe présents et à venir. */
export function revealPasswords(root = document.body) {
  scan(root);
  onMutations((records) => {
    for (const r of records) {
      for (const n of r.addedNodes) {
        if (n.nodeType === 1) scan(n);
      }
    }
  });
}
