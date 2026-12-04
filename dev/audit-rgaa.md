# Audit d'accessibilité RGAA - CrazyFox 0.2.10

- **Date** : 10 octobre 2026
- **Version auditée** : CrazyFox 0.2.10 (shell web, foxshell, foxd), corrections de cet audit comprises
- **Référentiel** : RGAA 4.1.2 (critères des 13 thématiques), complété par les critères WCAG 2.2 niveau AA
  absents du RGAA 4.1 (2.5.7 mouvements de glissement, 2.5.8 taille des cibles)
- **Outils de reproduction** : `tools/a11y/` (voir § 9)
- **Mise à jour** : 10 octobre 2026, CrazyFox 0.2.11 - les deux défauts bloquants avec Orca sont corrigés et
  l'écran de connexion, l'installeur et le live parlent (§ 10)
- **Mise à jour** : 10 octobre 2026, CrazyFox 0.2.12 - parcours Orca de la Logithèque, de la Bibliothèque, de
  l'Assistant et de l'accueil ; plantages de WebKit, focus perdu et sortie du clavier corrigés (§ 11)

## 1. Résumé

**0.2.10** : CrazyFox était en bonne voie, mais **pas encore conforme** : un défaut bloquant subsistait avec le
lecteur d'écran Orca sur les surfaces flottantes (menu des applications, centre de contrôle).

**0.2.11** : ce défaut est corrigé, ainsi qu'un second trouvé en poursuivant les tests (aucune zone d'annonce
n'était lue : volume, erreurs, bulles). L'écran de connexion, l'installeur et la session live parlent. Il reste
à parcourir avec Orca la Logithèque, la Bibliothèque, l'Assistant et l'accueil, et à valider sur un vrai PC
(§ 10.5).

| Indicateur | Avant l'audit | Après corrections |
|---|---|---|
| Erreurs axe-core (WCAG A/AA), 75 analyses (25 pages × 3 thèmes) | 0 erreur WCAG, 3 règles de bonnes pratiques en défaut sur 22 pages | 0 erreur WCAG, 2 bonnes pratiques non suivies, justifiées (§ 5) |
| Contrastes (texte, composants, 3 thèmes × 5 accents) | conformes | conformes |
| Éléments focalisables sans focus bien visible | 17 champs sur 8 pages (et la recherche du menu) | 0 |
| Pages qui débordent avec le texte à 200 % | 1 (Assistant) | 0 |
| Pages sans titre de niveau 1 | 19 | 0 (hors écran d'autorisation vide en simulation) |
| Lecture par Orca du contenu des pages | **aucune** : seul le nom des fenêtres était lu | fenêtres (Réglages, Logithèque…) lues entièrement ; surfaces flottantes : blocage (§ 6.3), corrigé en 0.2.11 (§ 10) |
| Annonces des zones `role="status"` / `alert` (0.2.11) | **aucune** (WebKitGTK ne les transmet pas) | toutes lues (§ 10.2) |

La découverte la plus importante de l'audit concerne le lecteur d'écran. Avant l'audit, activer Orca en cours
de session (Super+Alt+S ou Réglages) ne faisait lire **que le nom des fenêtres** : aucun bouton, aucun champ,
aucun message des pages web n'était annoncé. La cause et le correctif sont détaillés au § 6.

## 2. Périmètre

Surfaces du shell CrazyFox (HTML/CSS/JS, affichées par foxshell avec WebKitGTK) :

| Surface | Type | Pages analysées |
|---|---|---|
| Bureau | fond (layer-shell) | 1 |
| Barre des tâches | layer-shell | 1 |
| Menu des applications | layer-shell (flottant) | 1 |
| Centre de contrôle | layer-shell (flottant) | 1 |
| Bulles de notification, OSD (volume, luminosité) | layer-shell | 1 (+ revue de code de l'OSD) |
| Écran d'extinction, écran d'autorisation (mot de passe administrateur) | layer-shell plein écran | 2 |
| Écran de connexion | foxshell en mode greeter | 1 |
| Accueil du premier démarrage | fenêtre | 1 |
| Réglages (13 rubriques) | fenêtre | 13 |
| Logithèque, Bibliothèque, Assistant | fenêtres | 3 |

**Hors périmètre** : applications tierces (Firefox, Thunar, LibreOffice…), installeur Debian, écran de
verrouillage (gtklock, GTK3), écran de démarrage (Plymouth).

## 3. Méthode

1. **Analyse automatique** : axe-core 4.10.2 lancé par Playwright (Chromium) sur l'interface en mode simulation
   (`foxd --mock`), avec les règles `wcag2a`, `wcag2aa`, `wcag21a`, `wcag21aa`, `wcag22aa` et `best-practice`,
   dans les thèmes clair, sombre et contraste élevé.
2. **Analyse structurelle** (script maison) : titre et langue de chaque page, plan des titres, zones
   (landmarks), indicateur de focus de chaque élément focalisable, cibles de moins de 24 px, défilement
   horizontal avec le texte agrandi à 200 % (réglage « Taille du texte » de CrazyFox, fenêtre de 1000 px).
3. **Contrastes** : `tools/contrast-check.mjs` sur les couleurs de chaque thème et de chaque accent.
4. **Revue de code**, critère par critère, pour ce qu'un outil ne peut pas juger (pertinence des intitulés,
   messages d'erreur, zones annoncées, composants personnalisés, temporisations).
5. **Tests avec Orca 48.1** dans la VM de développement (Debian 13, labwc 0.8.3, WebKitGTK 2.54.0,
   GTK 4.18.6, gtk4-layer-shell 1.0.4, AT-SPI 2.56.2), navigation au clavier pilotée, et relevé de **tout ce
   qu'Orca prononce** grâce à son journal de débogage (lignes `SPEECH OUTPUT`).

**Limites** : axe-core tourne dans Chromium et non dans WebKitGTK (les règles analysées portent sur le DOM et
le CSS, communs aux deux) ; pas de test sur matériel réel avec synthèse vocale audible ; pas de test en braille ;
pas de test avec des utilisateurs en situation de handicap. Le mode GPU (surfaces transparentes) n'a pas été
testé avec Orca, seulement le mode léger.

## 4. Résultats par thématique RGAA

Statuts : **C** conforme, **NC** non conforme, **NA** non applicable, **C*** conforme après les corrections de
cet audit.

| # | Thématique | Statut | Constats |
|---|---|---|---|
| 1 | Images | C | Icônes SVG décoratives `aria-hidden` ; icônes d'applications `alt=""` à côté du nom écrit ; renard décoratif (`fx-fox`, toujours `aria-hidden`), boutons qui le contiennent nommés (« Dire bonjour au renard ») ; fond d'écran en CSS. Aucune image porteuse d'information sans alternative. |
| 2 | Cadres | NA | Aucun `iframe`. |
| 3 | Couleurs | C | Contrastes conformes dans les 3 thèmes et les 5 accents (texte ≥ 4,5:1, grands textes et composants ≥ 3:1). L'information n'est pas portée par la seule couleur : état des boutons épinglés (`aria-pressed`), fenêtres ouvertes (« Firefox, ouverte »), force du signal Wi-Fi (« signal 72 % » dans l'intitulé), erreurs écrites en texte. |
| 4 | Multimédia | NA | Pas de vidéo ni d'audio. Les animations du renard sont décoratives (voir thématique 13). |
| 5 | Tableaux | NA | Pas de tableau de données (les informations système sont en liste de définitions `dl`). |
| 6 | Liens | C | Liens explicites ; les liens « Lire » de la Bibliothèque sont nommés « Lire *titre* dans le navigateur ». |
| 7 | Scripts | C* (0.2.11) | Composants personnalisés correctement exposés (groupes de boutons radio avec flèches et tabindex mobile, interrupteurs `role="switch"`, menu contextuel `role="menu"` au clavier, zones `role="status"`). Non conforme en 0.2.10 : avec Orca, le menu des applications bloquait le lecteur d'écran (§ 6.3) ; corrigé en 0.2.11, ainsi que les messages d'état jamais annoncés (critère 7.5, § 10.2). Corrigé : l'OSD recréait sa zone d'annonce à chaque affichage (annonce non fiable). |
| 8 | Éléments obligatoires | C* | Langue de page et langue des noms de langues (`lang`) présentes. Corrigé : 7 surfaces avaient pour titre « CrazyFox » (critère 8.6) ; rôle `dialog` mal placé sur `<main>` (écran d'extinction, écran d'autorisation). |
| 9 | Structuration | C* | Listes balisées, zones nommées. Corrigé : 19 pages sans titre de niveau 1 (Réglages, Logithèque, Bibliothèque, Assistant, barre des tâches, bulles) ; titre « Wi-Fi » en double dans les Réglages ; menu et centre de contrôle sans zone principale. |
| 10 | Présentation | C* | Corrigé : champs de saisie et listes déroulantes dont le focus n'était signalé que par la couleur d'une bordure de 2 px (critère 10.7) ; débordement de l'Assistant et boutons insécables avec le texte à 200 % (critère 10.4). |
| 11 | Formulaires | C* | Tous les champs ont une étiquette (axe, revue). Corrigé : en cas d'erreur, le champ n'était ni marqué (`aria-invalid`) ni relié au message (critères 11.10, 11.11) dans l'accueil (compte), l'écran d'autorisation et la gestion des comptes. |
| 12 | Navigation | C* | Ordre de tabulation cohérent, flèches dans les grilles et les groupes. Corrigé : pas de lien d'évitement dans les fenêtres à menu latéral (critère 12.7). Le bureau ne prend pas le clavier (choix de conception) : ses raccourcis sont aussi accessibles par le menu des applications. |
| 13 | Consultation | C | Bulles de notification temporaires, mais conservées dans l'historique du centre de contrôle ; délai de 5 min de l'écran d'autorisation (sécurité, polkit). Animations brèves (renard, < 5 s), réglage « Réduire les animations » qui suit aussi la préférence du système. Glisser-déposer (WCAG 2.5.7) : chaque action a une alternative par clic ou par menu contextuel, sauf le déplacement des raccourcis du bureau (souris seulement, voir § 7). |

## 5. Bonnes pratiques non suivies, justifiées

- `landmark-one-main` sur la barre des tâches et les bulles de notification : ce ne sont pas des pages mais des
  éléments d'interface ; la barre est une zone de navigation (« Barre des tâches »), les bulles une zone nommée
  (« Notifications ») avec annonce `role="status"`. Un `main` y serait trompeur.
- `page-has-heading-one` sur l'écran d'autorisation : signalé uniquement parce qu'il est vide en simulation (aucune
  demande en cours) ; avec une demande, le titre « Autorisation nécessaire » est de niveau 1.
- Boutons radio de 20 × 20 px : la cible réelle est toute la ligne (l'étiquette entoure le bouton), conforme à
  WCAG 2.5.8.

## 6. Tests avec le lecteur d'écran Orca

### 6.1 Défaut bloquant trouvé et corrigé : pages web muettes

**Constat** : Orca activé, la navigation au clavier dans les Réglages déplaçait bien le focus, mais Orca n'annonçait
que « Réglages cadre », puis plus rien.

**Cause**, établie par essais successifs : WebKitGTK n'émet les événements d'accessibilité de ses pages (focus,
zones annoncées) que si, **au démarrage de ses processus web**, le drapeau `org.a11y.Status.ScreenReaderEnabled`
est vrai **et** un lecteur d'écran est déjà inscrit auprès du registre AT-SPI. foxshell démarrant avant Orca,
ses pages restaient muettes, que le lecteur soit activé au démarrage ou en cours de session.

**Correctif** :
- foxd (`internal/modules/settings/reader.go`), à l'activation du lecteur d'écran : drapeau à faux, démarrage
  d'Orca, attente de son inscription auprès du registre AT-SPI (méthode `GetRegisteredEvents`, environ 0,6 s
  dans la VM), puis drapeau à vrai ; à la désactivation : arrêt d'Orca, drapeau à faux.
- foxshell (`a11y_watch`) : quand le drapeau passe à vrai, il se relance dans un **nouveau processus**
  (une relance par `execv`, même processus, laissait les pages muettes).
- Effet : une à deux secondes de relance de l'interface au moment où l'on active le lecteur d'écran.

### 6.2 Ce qu'Orca annonce maintenant (journal réel)

Activation du lecteur, ouverture des Réglages, puis Tab :

```
'Lecteur d'écran activé.'
'Barre des tâches'
'Réglages cadre'
'Aller au contenu lien.'
'navigation Rubriques des réglages'
'Liste à 12 éléments'
'Apparence bouton.'
'Wi-Fi bouton.'
'Bluetooth bouton.'
```

Centre de contrôle (relancé avec Orca déjà actif) : `'contenu principal Centre de contrôle.'`, puis
`'La page possède 1 point de repère, 1 en-tête.'`. Barre des tâches : boutons nommés « Applications »,
« Centre de contrôle, hors ligne, volume 40 % ».

Les corrections de cet audit sont audibles : lien d'évitement, nom des zones, titres de page (« Barre des
tâches » au lieu de « Dock » ou « CrazyFox »).

### 6.3 Défaut bloquant restant : surfaces flottantes (menu des applications) - corrigé en 0.2.11 (§ 10.1)

**Constat** (reproduit deux fois) : à l'ouverture du menu des applications (touche Super), Orca annonce
« Applications. », puis se fige : il reste en attente d'une réponse D-Bus (`do_sys_poll`) et ne parle plus,
même dans les autres fenêtres. Pendant ce temps, le menu se referme de lui-même (il se ferme quand il perd le
clavier). Il faut désactiver puis réactiver le lecteur d'écran pour retrouver la parole.

**Analyse** : Orca interroge de façon synchrone l'arbre d'accessibilité d'une surface layer-shell que foxshell
masque aussitôt (fermeture automatique) ; le processus web ne répond plus pour une vue masquée. Le centre de
contrôle, de même nature (flottant, fermeture automatique), n'a pas pu être testé dans cette session : son
raccourci clavier n'est pas parvenu à l'interface avec Orca actif.

**Pistes, par ordre de préférence** :
1. Quand le lecteur d'écran est actif, ne pas fermer automatiquement le menu et le centre de contrôle sur perte
   du clavier (Échap ou un second appui les ferment) : supprime la course entre Orca et la fermeture.
2. Ouvrir ces surfaces en fenêtres classiques (et non layer-shell) quand le lecteur d'écran est actif : les
   fenêtres classiques fonctionnent parfaitement avec Orca (§ 6.2).
3. Signaler le blocage d'Orca aux projets Orca et WebKitGTK (appel synchrone sans délai sur une vue masquée).

### 6.4 Non testé avec Orca

Écran d'extinction, écran d'autorisation, écran de connexion (Orca au greeter n'est pas encore prévu),
accueil, Logithèque, Bibliothèque, Assistant, annonces de l'OSD et des bulles, mode GPU.

## 7. Non-conformités et améliorations restantes (plan d'action)

| Priorité | Sujet | Critère | Action proposée |
|---|---|---|---|
| 1 | ~~Orca se fige sur le menu des applications~~ | RGAA 7.1, 7.3 | Fait en 0.2.11 (§ 10.1) |
| 2 | Tests Orca des écrans non couverts (§ 6.4) | RGAA 7, 11 | Même protocole (journal `SPEECH OUTPUT`), y compris en mode GPU |
| 3 | ~~Lecteur d'écran à l'écran de connexion~~ | RGAA 12.11 (accès clavier) | Fait en 0.2.11 (§ 10.3) |
| 4 | Déplacement des raccourcis du bureau à la souris seulement | WCAG 2.5.7 | Ajouter « Déplacer » au menu contextuel (flèches) ou accepter l'ordre automatique |
| 5 | Délai de 5 min de l'écran d'autorisation | RGAA 13.1 | Prévenir avant l'expiration et permettre de prolonger |
| 6 | Validation sur matériel réel avec synthèse vocale audible et un afficheur braille | - | Grille de tests sur les PC de test |

## 8. Corrections apportées par cet audit

| Fichier(s) | Correction | Critère |
|---|---|---|
| `foxd/internal/modules/settings/reader.go`, `desktop.go`, `foxshell/src/foxshell.c` | Activation du lecteur d'écran : Orca prêt avant le démarrage des pages (§ 6.1) | 7.1 |
| `shell/core/boot.js`, `shell/i18n/*.json` | Titre de page pour chaque surface ; « Dock » renommé « Barre des tâches » | 8.6 |
| `shell/apps/power/power.js`, `shell/apps/auth/auth.{js,css}` | Rôle `dialog` sur la carte et non sur `<main>` | 8.2 |
| `shell/apps/{settings,store,library,assistant}/*.js`, `settings.css` | Nom de la fenêtre en titre de niveau 1 | 9.1 |
| `shell/apps/control-center/wifi.js`, `settings/sections/wifi.js` | Un seul titre « Wi-Fi », qui nomme la section | 9.1 |
| `shell/apps/launcher/launcher.js`, `control-center/control-center.js`, `dock/dock.js`, `notifications/notifications.js` | Zones principales et titres masqués des surfaces | 9.2, 12.6 |
| `shell/apps/settings/settings.css`, `control-center/control-center.css`, `launcher/launcher.css` | Contour de focus de 3 px sur les champs et la recherche | 10.7 |
| `shell/styles/components.css`, `assistant/assistant.css`, `store/store.css`, `settings/settings.css` | Boutons et badges qui passent à la ligne ; grilles qui ne débordent plus à 200 % | 10.4 |
| `shell/core/dom.js` (`markInvalid`), `welcome/welcome.js`, `auth/auth.js`, `settings/sections/users.js` | Champ en erreur marqué et relié à son message | 11.10, 11.11 |
| `shell/apps/{settings,store,library,assistant}/*.js`, `shell/core/boot.js`, `components.css` | Lien d'évitement « Aller au contenu » | 12.7 |
| `shell/apps/osd/osd.js` | Zone d'annonce permanente (annonces du volume et de la luminosité fiables) | 7.5 |

## 9. Reproduire l'audit

```sh
make dev                                   # interface simulée sur http://127.0.0.1:7777
cd tools && npm install && npm run a11y    # axe-core (3 thèmes) + structure (texte à 100 % et 200 %)
node contrast-check.mjs                    # contrastes des thèmes et des accents
```

Résultats détaillés d'axe-core : `build/a11y/axe-*.json`.

Orca dans la VM de développement, avec journal de ce qu'il prononce :

```sh
sh image/qemu/vm.sh ssh 'systemctl --user set-environment CRAZYFOX_ORCA_DEBUG=/tmp/orca.log'
sh image/qemu/vm.sh deploy
# activer le lecteur d'écran (Réglages > Accessibilité ou Super+Alt+S), naviguer, puis :
sh image/qemu/vm.sh ssh 'grep -a "SPEECH OUTPUT" /tmp/orca.log | sed "s/ {.*//"'
```

## 10. Suivi 0.2.11

Tests repris avec la même méthode (Orca 48.1 et son journal `SPEECH OUTPUT`, VM de développement), après les
corrections ci-dessous.

### 10.1 Menu des applications et centre de contrôle

**Correctif** (piste 1 du § 6.3) : quand le lecteur d'écran est actif, foxshell ne ferme plus ces panneaux
quand ils perdent le clavier ; ils se ferment par Échap, par leur touche ou à l'ouverture d'une fenêtre. Ils ne
sont plus non plus préchargés (cachés) au démarrage : Orca annonçait leur contenu alors qu'ils étaient
invisibles.

**Résultat** : Orca ne se fige plus. Menu (touche Super, recherche « fire ») : « Applications cadre »,
« Rechercher une application zone de saisie », « Catégories tableau de bord », « Toutes sélectionné bouton
radio », « Retirer Firefox ESR du dock bouton à deux états pressé ». Centre de contrôle (Super+A) : « Couper le
son bouton à deux états non pressé », « Volume curseur horizontal 40 pour cent », « Ne pas déranger Désactivé
bouton à deux états non pressé ». Orca reste réactif après plusieurs ouvertures.

Note : le raccourci du centre de contrôle « n'arrivait pas » lors de l'audit (§ 6.3) à cause du test lui-même
(touche « a » envoyée en QWERTY à une VM en AZERTY), pas d'Orca.

### 10.2 Défaut bloquant trouvé : aucune zone d'annonce n'était lue

**Constat** : en testant l'écran de connexion, le message « Mot de passe incorrect » (`role="alert"`) n'était
pas lu ; vérification faite, l'annonce du volume de l'OSD (`role="status"`) ne l'était pas non plus. Le journal
d'Orca ne contient aucun événement de texte pour ces zones : WebKitGTK ne transmet pas leurs changements par
AT-SPI. Tous les messages d'état (critère 7.5) étaient donc muets : erreurs, confirmations, progression,
bulles de notification, nombre de résultats.

**Correctif** : `shell/core/announce.js` observe toutes les zones d'annonce de chaque surface et confie chaque
changement à foxshell, qui l'annonce par GTK (`gtk_accessible_announce`, événement AT-SPI « announcement »,
priorité haute pour `role="alert"` et `aria-live="assertive"`). La sémantique ARIA est respectée : le contenu
présent quand la zone apparaît n'est pas lu, les retraits ne sont pas lus, une zone atomique (`status`,
`alert`) est lue en entier, sinon seul l'ajout. Les zones trop grandes (grille du menu, liste des appareils
Bluetooth, des imprimantes, résultats de la Bibliothèque, progression de la Logithèque avec son journal) ne
sont plus des zones d'annonce : un compte court est annoncé à la place (« 6 applications trouvées »,
« 2 appareils trouvés »), par `say()`.

**Résultat** : « volume 45 % », « 11 applications trouvées », « 1 application trouvée », « Test À l'instant
Colis livré Votre paquet est arrivé » (bulle), « Vérification… », « Mot de passe incorrect. Réessayez. ».

### 10.3 Écran de connexion

- Orca démarre avec l'écran de connexion quand un compte utilise le lecteur d'écran (indicateur système
  `/var/lib/crazyfox/screen-reader`, tenu à jour par foxd-helper depuis le réglage), sinon `Super+Alt+S` l'active
  ou le coupe, comme dans la session. Il parle dans la langue du système. À l'ouverture de session, il s'arrête
  et celui de la session prend le relais.
- Le relais vers greetd était synchrone : pendant la vérification du mot de passe (environ 2 s), l'interface ne
  répondait plus à Orca (« The process appears to be hung »). Il passe par un fil de travail.
- Le champ de mot de passe n'était pas toujours annoncé : focalisé dans la foulée de sa création, Orca recevait
  le déplacement du curseur avant le focus et ne disait rien (une fois sur deux). Le focus est donné 150 ms après
  l'affichage du formulaire : annoncé à chaque essai.

Journal : « Bienvenue point de repère », « Liste à 2 éléments », « CrazyFox bouton. », « Mot de passe champ de
mot de passe. », « Vérification… », « Mot de passe incorrect. Réessayez. ».

### 10.4 Installeur et session live

- Menu de démarrage de la clé : touche « s », installeur avec synthèse vocale (`speakup.synth=soft`, convention
  Debian ; il utilise l'initrd graphique de Debian, le seul qui contienne speakup et espeakup) ; touche « r »,
  session live avec lecteur d'écran (option `crazyfox.screen-reader`) ; bip à l'affichage du menu (UEFI).
- « Installer CrazyFox » depuis un live où le lecteur d'écran est actif démarre l'installeur avec la synthèse
  vocale.
- Une installation vocale active le lecteur d'écran du système installé : écran de connexion et nouveaux
  comptes (accueil du premier démarrage compris).

### 10.5 Reste à faire

| Priorité | Sujet | Action |
|---|---|---|
| 1 | ~~Parcours Orca de la Logithèque, de la Bibliothèque, de l'Assistant et de l'accueil~~ | Fait en 0.2.12 (§ 11) |
| 2 | Installation vocale et live avec lecteur d'écran sur un vrai PC (son audible) | PC de test |
| 3 | Mode GPU avec Orca | PC avec GPU |
| 4 | Déplacement des raccourcis du bureau à la souris seulement (WCAG 2.5.7) | voir § 7 |
| 5 | Délai de 5 min de l'écran d'autorisation (RGAA 13.1) | voir § 7 |

## 11. Suivi 0.2.12

Parcours au clavier, avec Orca et son journal, de la Logithèque, de la Bibliothèque, de l'Assistant et de
l'accueil, dans la VM de développement.

### 11.1 Défaut bloquant : WebKit planté par Orca

**Constat** : en tabulant dans la Logithèque, puis dans l'Assistant, le processus web de WebKit s'arrêtait
(SIGABRT) : écran figé sur la dernière image, Orca muet ou bloqué.

**Analyse** : pile d'appels symbolisée (paquet `libwebkitgtk-6.0-4-dbgsym` 2.54.0-1~deb13u2) :
vérification de bornes dans `WebCore::AccessibilityObjectAtspi::textAttributesWithUTF8Offset`, appelée par la
méthode AT-SPI des attributs de texte (`AccessibilityObjectTextAtspi.cpp`, ligne 142). Quand le texte d'un objet
contient un caractère hors Latin-1 (ici le caractère d'objet incorporé U+FFFC qui représente un enfant), WebKit
convertit la fin de la plage d'attributs avec une table de positions ; si cette fin, calculée sur le contenu du
DOM, dépasse le texte de l'objet, la lecture sort de la table. Deux déclencheurs trouvés : un point décoratif en
pseudo-élément CSS (`::before`) dans les boutons de catégorie de la Logithèque, et des éléments de liste ne
contenant que deux boutons (conversations de l'Assistant). Bogue de WebKitGTK, à signaler en amont.

**Corrections** : point remplacé par une icône SVG ; éléments de liste des conversations sortis de l'arbre
d'accessibilité (`role="none"`, les boutons restent annoncés). foxshell recharge désormais ses pages si le
processus web s'arrête (au lieu d'un écran figé) et l'écrit dans le journal (`journalctl --user -t foxshell`).

### 11.2 Clavier : focus perdu et sortie de la page

- Chaque mise à jour d'un écran (`render`, remplacement du contenu) détruisait l'élément qui avait le focus : le
  clavier et le lecteur d'écran repartaient du début de la page. Le focus est maintenant rendu à l'élément
  équivalent (même identifiant ou mêmes attributs), curseur de saisie compris (critère 12.8).
- Tab après le dernier élément quittait la page web pour un élément GTK invisible de la fenêtre : les Tab
  suivants s'y écrivaient comme du texte, sans moyen de revenir. Tab boucle désormais dans la page (Maj+Tab dans
  l'autre sens), dans la boîte de dialogue ouverte s'il y en a une.

### 11.3 Annonces

- `aria-current` (rubrique ou étape affichée) est transmis par WebKit mais Orca ne le lit pas : un court texte
  masqué est ajouté à l'élément courant (« À la une, page affichée »).
- Les groupes (`fieldset`) n'étaient pas nommés par leur légende : chaque groupe reçoit un rôle (`radiogroup`
  ou `group`) relié à sa légende (« Dans quelle langue préférez-vous ? »).

### 11.4 Résultats (journal d'Orca)

- Logithèque : « À la une, page affichée bouton », les 10 catégories, « Rechercher une application zone de
  saisie », « Installer le pack Essentiel bouton », « Installer Firefox bouton ».
- Bibliothèque : « Rechercher dans mes contenus zone de saisie », « Lire Changement climatique dans le
  navigateur lien », « Supprimer Changement climatique bouton ».
- Assistant : conversations et leurs boutons « Supprimer la conversation « … » », « Bibliothèque case à cocher
  cochée », « Votre question zone de saisie », « Envoyer bouton » ; tour complet sans plantage.
- Accueil : « Bienvenue dans CrazyFox ! en-tête 1 », « Français sélectionné bouton radio », « Passer l'accueil
  bouton », « Suivant bouton ».

### 11.5 Nouvelles fonctions d'accessibilité (0.2.12)

Loupe d'écran (labwc), touches rémanentes (annoncées par l'OSD : « Maj maintenue »), touches lentes,
anti-rebond et clavier visuel : voir le plan, § 14.3.

### 11.6 Reste à faire

| Priorité | Sujet | Action |
|---|---|---|
| 1 | Signaler le bogue de WebKitGTK (attributs de texte) en amont | Rapport avec le cas minimal |
| 2 | Installation vocale et live avec lecteur d'écran sur un vrai PC (son audible) | PC de test |
| 3 | Mode GPU avec Orca | PC avec GPU |

## 12. Suivi 0.2.31 : plantages de WebKit sous Orca sur un vrai PC

**Constat** (PC de test, 30 octobre 2026, première voix audible avec Piper) : avec Orca, la fenêtre des Réglages se
rechargeait sans cesse (`processus web arrêté (plantage)` dans le journal) ; la rubrique Accessibilité, où l'on
coupe le lecteur d'écran, était inaccessible.

**Méthode** : `tools/a11y/sonde-atspi.py` lit par AT-SPI les attributs de texte de chaque élément d'une fenêtre, à
chaque position, comme Orca, et note l'élément en cours quand WebKit s'arrête. Sans voix ni lecteur d'écran,
reproductible ; passée sur toutes les surfaces du shell et les 17 rubriques des Réglages.

**Déclencheurs trouvés** (même défaut que § 11.1, bug WebKit 270354) : les éléments de liste qui contiennent un
bouton ou un lien. Barre des tâches (boutons des applications), navigation des Réglages, connexions VPN,
comptes. Un rôle `group` sur l'élément plante aussi, `role="none"` non.

**Correction** : `render()` (`shell/core/dom.js`) sort de l'arbre d'accessibilité (`role="none"`) tout élément de
liste qui contient un bouton, un lien ou un champ, et sa liste s'il ne lui reste aucun élément annoncé : les
boutons et liens restent annoncés, seul « liste de N éléments » se perd. L'initiale des applications sans icône
est dessinée en image (SVG en fond) au lieu d'un texte masqué. Après correction : aucune surface ni rubrique ne
plante ; le Gestionnaire de tâches peut encore planter sous la sonde quand son tableau se retrie pendant la
lecture (texte changé entre deux appels), sans élément fautif fixe.

**Voix** : Orca place un repère SSML avant chaque mot ; le module de CrazyFox coupait le texte à chaque repère et
faisait calculer les mots un par un (voix hachée). Les phrases restent entières, les repères sont placés dans le
son au prorata de leur place dans le texte : sur une phrase de 16 mots, son continu (pauses de 30 à 180 ms
seulement), repères reçus au fil de la lecture.

