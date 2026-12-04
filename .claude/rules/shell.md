---
paths:
  - "shell/**"
  - "tests/shell/**"
---
# Shell web (HTML/CSS/JS)

Avant un écran nouveau ou un changement de structure : lire `dev/shell.md` ; pour l'accessibilité,
`dev/accessibilite.md`.

- Aucune étape de build, aucune dépendance externe : modules ES natifs, Web Components préfixés `fx-`.
- Jamais de texte en dur : `t('clé')`, clé ajoutée dans `shell/i18n/fr.json` **et** `en.json`
  (`node tools/i18n-check.mjs`). Pas de HTML dans les traductions.
- CSS : valeurs dans `styles/tokens.css`, couleurs sémantiques des thèmes, propriétés logiques
  (`margin-inline-start`) pour le RTL. Animations ≤ 200 ms, sur `transform` et `opacity` seulement ;
  pas de `backdrop-filter` (retiré en 0.2.15 pour la performance).
- Contrastes vérifiés dans tous les thèmes et accents : `node tools/contrast-check.mjs`.
- Accessibilité sous WebKitGTK + Orca :
  - les zones `aria-live`/`role="status"` ne sont pas transmises : annoncer avec `shell/core/announce.js` ;
  - focus donné par programme sur un champ tout juste affiché : attendre environ 150 ms ;
  - pas d'appel synchrone qui bloque le fil principal (la page devient muette pour Orca).
- Outils communs, à réutiliser plutôt que recopier :
  - zone de message `core/status.js` (`statusBox(id)`, `statusOf`) ; confirmation `apps/shared/confirm.js`
    (`askConfirm`) ; focus différé pour Orca `focusSoon(el, scope)` dans `core/dom.js` ;
  - formats dans `core/i18n.js` : `formatSize`, `formatMiB`, `formatProgress`, `formatNumber`, `formatAgo`,
    `formatDateTime`, `formatTime`, `formatDate` (toujours la langue de l'interface) ;
  - `isLive()` dans `core/api.js` ; `launchTracker`, `letterIcon` dans `apps/shared/applications.js` ;
    recherche `core/search.js` ;
  - styles communs dans `styles/components.css` : `.field` et `.form-field`, `.section-status`, `.choice-list`,
    `.card__head`, `.app-page` (page plein écran), `.data-table`, `.confirm` ; `settings.css` ne sert qu'aux
    Réglages, à la logithèque, à la bibliothèque, à l'assistant et à l'accueil.
- Cibles ≥ 44×44 px, focus toujours visible, tout au clavier, rien porté seulement par la couleur ou la mascotte.
- Budgets : JS du shell < 250 ko, CSS < 60 ko (non compressés). Chaque app se charge par `import()`.
- Vérifier dans le navigateur avec `make dev` (`/?surface=…`). Audit axe : `make dev`, puis
  `cd tools && npm run a11y`. Orca et vrai rendu : VM (`sh image/qemu/vm.sh deploy`).
