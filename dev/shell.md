# Interface web (shell)

> Shell, internationalisation, thèmes et mascotte. Extrait du plan de développement ([index](README.md)), numérotation des sections conservée.

## 6. L'interface web (shell)

### 6.1 Principes
- **Aucune étape de build** : modules ES natifs (`<script type="module">`), CSS natif (variables, `@layer`, `:has()`, nesting).
- **Web Components** préfixés `fx-` pour les briques réutilisables.
- **Store réactif** maison (~1 ko) : `state` + abonnements, alimenté par les événements SSE de foxd.
- **Chargement à la demande** : chaque app (Réglages, Logithèque…) est un module chargé par `import()` à l'ouverture.
- **Icônes** : sprite SVG unique (base Lucide, licence ISC), `currentColor` pour suivre le thème.

### 6.2 Écrans et apps du shell
| App | Contenu |
|---|---|
| **Bureau** | Fond d'écran, horloge, raccourcis d'applications (glissés du menu) et raccourcis personnels (adresse, dossier ou fichier : Réglages > Raccourcis) |
| **Dock / barre** | Apps épinglées, apps ouvertes (protocole `wlr-foreign-toplevel`), zone d'état (Wi-Fi, son, batterie, BT : ouvre le centre de contrôle), heure (bouton à part : ouvre le calendrier) |
| **Lanceur** | Recherche instantanée (apps, réglages, fichiers récents, articles ZIM, question à l'assistant), grille d'apps par catégories |
| **Centre de contrôle** | Raccourcis : Wi-Fi, Bluetooth, mode avion, volume, luminosité, thème, ne pas déranger, profil d'énergie, verrouiller / veille / redémarrer / éteindre |
| **Notifications** | Serveur `org.freedesktop.Notifications` implémenté dans foxd ; bulles en haut à droite (durée réglable dans Accessibilité, 10 s par défaut, critiques jusqu'à fermeture) ; centre de notifications (surface `notification-center`, toute la hauteur à droite) ouvert par la tuile du centre de contrôle : fermeture une par une ou tout effacer |
| **Calendrier** | Surface `calendar`, au clic sur l'heure : date du jour, mois (grille `role="grid"`, `apps/shared/month.js`), rendez-vous du jour choisi, ouverture de l'Agenda sur ce jour (`agenda#day-AAAAMMJJ`, `agenda#new-AAAAMMJJ`) |
| **Agenda** | Surface `agenda` (menu) : vues mois et semaine, liste du jour, formulaire du rendez-vous (anniversaire, journée entière, répétition, rappel), options (jours fériés, import et export .ics, dossier) |
| **Réglages** | Voir § 9 |
| **Logithèque** | Voir § 10 |
| **Bibliothèque** | ZIM : catalogue, téléchargés, lecteur, recherche (§ 11) |
| **Assistant** | Discussion, choix des sources, citations (§ 12) |
| **Utilitaire torrent** | Copie des torrents terminés vers un autre PC (surface `copy-torrents`, dans le menu avec un client torrent installé) : réglage (dossier et clients torrent, PC de destination, guide des commandes à copier, empreinte, options, test de la connexion), puis vue d'usage ouverte sur la liste (réglages dans une fenêtre Paramètres, options repliées, cases « envoyer » et « nettoyer le nom », fenêtre des remplacements), envoi avec progression |
| **Gestionnaire de tâches** | Surface `tasks` (menu, Ctrl+Maj+Échap, Ctrl+Alt+Suppr) : mémoire, processeur, mémoire compressée, alerte de manque de mémoire ; tableau des applications et programmes (mémoire, processeur, tri par colonne), bouton Arrêter avec confirmation. Relu toutes les 2 s fenêtre ouverte, lignes mises à jour sur place sans déplacer le focus |
| **Petits outils** | Surface `tools` (une fenêtre, un module chargé par outil selon l'ancre : `tools#calculator`, `stopwatch`, `timer`, `encryption`, `morse`, `password`, `qrcode`), une entrée chacun dans le menu ; repris de lastOS (sans la partie survie), `apps/tools/shared.js` pour le commun ; fichiers enregistrés par un lien `download` (blob) que foxshell range dans Téléchargements |
| **Verrouillage** | gtklock au graphisme de l'écran de connexion : heure à la place de celle du bureau, photo et nom, mot de passe, « Changer d'utilisateur » |
| **Greeter** | Choix utilisateur, mot de passe, éteindre, redémarrer ; heure à la place de celle du bureau, lecteur d'écran si un compte l'utilise |
| **Accueil (1er démarrage)** | Langue → clavier → Wi-Fi → compte (mot de passe facultatif, chiffrement) → thème → apps suggérées → contenus hors ligne |
| **Installeur** | Disque → partitionnement auto → installation → redémarrage (§ 18) |

### 6.3 Arborescence du shell
```
shell/
├── index.html              # point d'entrée unique, la surface choisit l'app via ?surface=
├── core/
│   ├── boot.js             # démarrage d'une surface, relais des événements vers le store
│   ├── api.js              # client de l'API foxd (fetch + SSE), isLive() mémorisé
│   ├── apps.js             # chargement des apps (import() + CSS), portées (scope) et nettoyage
│   ├── store.js            # état réactif partagé
│   ├── dom.js              # html``, render, icônes, useStyle, focusSoon, markInvalid
│   ├── i18n.js             # t(), pluriels, formats (tailles, Mio, dates, durées, avancement)
│   ├── status.js           # zones de message (statusBox, statusOf)
│   ├── announce.js         # annonces pour Orca (say), zones aria-live relayées
│   ├── observe.js          # un seul MutationObserver pour tout le shell
│   ├── reveal.js           # bouton « Afficher le mot de passe »
│   ├── search.js, markdown.js, settings.js, shell.js (pont foxshell), theme.js
├── apps/
│   ├── desktop/  dock/  launcher/  control-center/  notifications/  notification-center/  osd/  calendar/
│   ├── settings/ store/  library/  assistant/  tasks/  tools/  copy-torrents/  capture/  agenda/
│   ├── greeter/  welcome/  installer/  power/  auth/  session/
│   └── shared/             # applications (lancement, launchTracker), confirm (askConfirm), menu…
├── components/fx-fox.js    # mascotte animée (seul Web Component)
├── styles/
│   ├── tokens.css          # variables de design (couleurs, espacements, rayons, densité)
│   ├── base.css            # reset, typographie, focus
│   ├── components.css      # boutons, champs (.field, .form-field), cartes, messages, .app-page, .data-table
│   └── themes/             # light.css, dark.css, contrast.css
├── i18n/                   # fr.json, en.json (aussi lus par foxd pour ses notifications)
├── icons/sprite.svg
└── assets/fox/             # mascotte et fonds d'écran (images générées par tools/)
```
L'écran de verrouillage n'est pas une page du shell : c'est gtklock (GTK3), avec la disposition
`image/config/gtklock/crazyfox.ui` et un style généré par foxd (module idle) au graphisme de l'écran de
connexion (`apps/greeter`).

### 6.4 Conventions de code
- JS : modules ES2022 sans build, pas de dépendance externe sans validation, JSDoc pour les types.
- CSS : `@layer reset, tokens, base, components, apps;`, aucune valeur « en dur » hors `tokens.css`.
- Texte : **jamais de chaîne en dur** dans le HTML/JS, toujours `t('clé')`.
- Vérifications (`make test`) : traductions complètes (`tools/i18n-check.mjs`), contrastes de tous les thèmes et accents (`tools/contrast-check.mjs`), tests JS (`node --test tests/shell`) ; audit axe par `cd tools && npm run a11y`. Pas de linter : la cohérence passe par les outils communs (voir `.claude/rules/shell.md`).

### 6.5 Mode « développement »
`foxshell --dev /chemin/vers/shell` : charge le shell depuis un dossier, active l'inspecteur WebKit et le rechargement à chaud. Le shell peut aussi s'ouvrir **dans un navigateur classique** avec un **foxd simulé** (`foxd --mock`) pour développer sur n'importe quelle machine.

## 13. Internationalisation (i18n)

### 13.1 Format d'un fichier de langue
```json
{
  "meta": {
    "code": "fr",
    "name": "Français",
    "english_name": "French",
    "dir": "ltr",
    "fallback": "en",
    "system_locale": "fr_FR.UTF-8",
    "keyboard_default": "fr"
  },
  "common.ok": "OK",
  "common.cancel": "Annuler",
  "wifi.title": "Wi-Fi",
  "wifi.networks_found": {
    "one": "{count} réseau trouvé",
    "other": "{count} réseaux trouvés"
  },
  "errors.auth_required": "Un mot de passe administrateur est nécessaire."
}
```

### 13.2 Règles
- **Langues de base** (fr, en) : toujours proposées. **Langues à ajouter** (es, pilote de la 0.2.31) : `xx.json` livré avec le shell (donc dans l'ISO), avec `meta.pack` (application du catalogue, ex. `lang-es` → paquet `crazyfox-l10n-xx` : locale du système) et `meta.voice` (voix Piper facultative, `voice-xx` → `crazyfox-voice-xx`, construite par `packaging/build-piper.sh`). L'accueil propose toutes les langues et fait installer le pack de celle choisie ; Réglages > Langue ne liste que les langues ajoutées (`installed` de `/api/i18n/languages` : paquet présent) et propose les autres (« Ajouter », case « Avec la voix »). Nouvelle langue : traduire `xx.json` (mêmes clés que `en.json`, pluriels `many` compris si la langue en a), ajouter le paquet dans `debian/control` (sur le modèle de `crazyfox-l10n-es` et son postinst), la voix dans `build-piper.sh`, les deux applications et les `l10n_packages` dans `catalog/apps.json` (signature à refaire).
- Repli : langue choisie → `fallback` → anglais → clé brute (signalée dans la console en mode dev).
- Pluriels : `Intl.PluralRules` ; dates et nombres : `Intl.DateTimeFormat`, `Intl.NumberFormat`.
- Interpolation : `{nom}`, sans HTML dans les traductions (sécurité).
- Prise en charge **RTL** (`dir: "rtl"`) dès la v1 : CSS en propriétés logiques (`margin-inline-start`…).
- Les textes du catalogue d'apps, des sélections ZIM et des prompts IA suivent la même logique.

### 13.3 Outils
- Script `tools/i18n-check` : liste les clés manquantes ou en trop par rapport à `en.json`, utilisé en CI.
- Langues : **français** et **anglais** de base ; **espagnol** à ajouter (0.2.31, traduction automatique à faire relire par un locuteur). Suivantes envisagées : allemand, italien, portugais, arabe (valide le sens droite-gauche).

## 15. Thèmes et design system

### 15.1 Jetons de design (`tokens.css`)
```css
:root {
  /* Espacements (grille de 4/8 px) */
  --space-1: 4px; --space-2: 8px; --space-3: 12px; --space-4: 16px;
  --space-6: 24px; --space-8: 32px; --space-12: 48px;
  /* Rayons */
  --radius-s: 8px; --radius-m: 14px; --radius-l: 22px; --radius-full: 999px;
  /* Typographie */
  --font-ui: "Inter", "Noto Sans", system-ui, sans-serif;
  --text-s: .875rem; --text-m: 1rem; --text-l: 1.25rem; --text-xl: 1.75rem;
  /* Animations */
  --ease: cubic-bezier(.2, .8, .2, 1); --dur-fast: 120ms; --dur: 200ms;
  /* Couleurs : définies par thème */
}
```

### 15.2 Thèmes
- `light.css`, `dark.css`, `high-contrast.css` redéfinissent uniquement les **couleurs sémantiques** : `--bg`, `--surface`, `--surface-2`, `--text`, `--text-muted`, `--accent`, `--accent-text`, `--border`, `--success`, `--warning`, `--danger`, `--focus`.
- Bascule instantanée par attribut `data-theme` sur `<html>`.
- Le même réglage pilote GTK (`color-scheme`) pour que Thunar, LibreOffice, etc. suivent.

### 15.3 Identité visuelle
- Interface **aérée** : beaucoup d'espace, peu de bordures, surfaces légèrement contrastées.
- Effet « verre » (flou) **uniquement si le GPU le permet** ; sinon aplats (détection au démarrage).
- Fonds d'écran maison (SVG ou WebP légers).
- Logo de démarrage et fonds par défaut (clair, sombre) : sources dans `_DEV/interface` (`logo.png`, `logo@2x.png`, `default-light.jpg`, `default-dark.jpg`), converties par `tools/branding.mjs` (WebP pour les fonds, couleur de fond de Plymouth reprise du fond clair) ; lancé par `packaging/build-debs.sh` et `image/iso/build.sh`, qui reconstruit les paquets si une image a changé. L'écran de démarrage place le logo exactement comme le fond clair (mise à l'échelle « cover » depuis 1280×800) : le bureau prend le relais sans saut. Logo animé de Plymouth : images de `_DEV/animation-400x352/` (`NN.png`, même toile, rond au même endroit ; la première = rond vide, la dernière = logo du fond sombre), réduites au double de la taille du logo dans le fond (@2x, 252 × 222) en `logo-NN.png` (PNG en palette) ; l'outil retrouve la taille et la place du logo dans le fond, l'efface du fond de Plymouth et écrit la position dans `crazyfox.script`. L'animation (1,7 s : sortie du rond à 17 images par seconde, clignement et langue à 12,5) joue à l'endroit au démarrage, à l'envers à l'extinction et au redémarrage (`Plymouth.GetMode()`). Messages (`Image.Text`, sous les points) : il faut `plymouth-label` (dépendance de `crazyfox-mascot`), dont le hook de Debian copie `label-pango.so` et ses bibliothèques dans l'initramfs (+5 Mo compressé, 21,1 → 26,3 Mo sur le PC de test) ; sans lui, rien n'est dessiné et `update-initramfs` avertit « plugin label-pango.so is missing ».
- Animations courtes (≤ 200 ms), uniquement sur `transform` et `opacity`.

### 15.4 La mascotte : le renard CrazyFox
Les illustrations existent déjà (`_DEV/fox/`) : un renard orange en style cartoon, casquette verte et blanche avec un smiley, gros yeux. Sources en `.ai` (découpées par membre) et animations en PNG 1000×1000 :

| Animation | Images | Utilisation prévue dans l'OS |
|---|---|---|
| `fox_idle`, `fox_idle2` | 8 + 20 | Accueil, greeter, assistant en attente, page « À propos » |
| `fox_idle2` « open mouth » | 3 | **Assistant en train de répondre** |
| `fox_idle2` « see right » | 6 | Assistant qui « regarde » le champ de saisie, astuces |
| `fox_run` | 9 | **Téléchargements, installations, mises à jour** en cours |
| `fox_jump` | 3 | Succès : installation terminée, mise à jour réussie |
| `fox_hurt` | 3 | Erreur récupérable (réseau perdu, téléchargement échoué) |
| `fox_dead`, `fox_dead2` | 8 + 16 | Erreur grave / plantage du shell (écran « Oups » humoristique) |
| `fox_crouch`, `fox_crouch_walk` | 3 + 6 | Mise en veille, mode économie d'énergie, recherche |

**Intégration technique (légère) :**
- **Image fixe** depuis la 0.2.15 (`shell/assets/fox/fox.webp`, 512 px, 28 ko), régénérée par `tools/fox-image.mjs` depuis le dessin source : les planches animées (0.1 à 0.2.14) faisaient redessiner l'interface en permanence (environ 13 % d'un cœur au repos sur le PC de test) ; le renard du bureau et l'option « Afficher le renard » sont retirés. Seul l'installeur garde le renard animé (`<fx-fox>`, planches idle, run, jump et hurt de `tools/fox-sprites.mjs`) : il court pendant la copie, saute à la fin, tombe en cas d'échec.
- **Accessibilité** : la mascotte est décorative (`alt=""`), le message est toujours écrit en texte ; aucune information portée uniquement par la mascotte.

**Logo et icône** : à dériver de la tête (`tete.ai`) : une version simplifiée en SVG, lisible à 16, 32, 64 et 256 px (icône du dock, GRUB, écran de démarrage Plymouth, favicon du site).

**Palette tirée de la mascotte :**

| Rôle | Teinte | Usage |
|---|---|---|
| Accent principal | Orange renard (~`#E8780A`) | Boutons, sélection, éléments actifs |
| Accent secondaire | Vert casquette (~`#1F6B3D`) | Succès, liens secondaires |
| Neutre chaud | Brun pattes (~`#6B4428`) | Détails, illustrations |

⚠️ L'orange sur fond blanc n'atteint pas le contraste RGAA de 4.5:1 pour du texte : on utilise un **orange foncé pour le texte** (~`#B35400`) et l'orange vif pour les surfaces et les grands éléments. Les valeurs exactes seront vérifiées dans les deux thèmes.
