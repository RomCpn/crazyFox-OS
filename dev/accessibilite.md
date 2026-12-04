# Accessibilité

> Exigences RGAA et fonctions d'accessibilité ; audit détaillé dans [audit-rgaa.md](audit-rgaa.md). Extrait du plan de développement ([index](README.md)), numérotation des sections conservée.

## 14. Accessibilité (RGAA)

### 14.1 Objectif
Conformité **RGAA 4.1 / WCAG 2.2 niveau AA** pour toute l'interface CrazyFox.

### 14.2 Exigences
| Thème | Exigence |
|---|---|
| Structure | HTML sémantique (`nav`, `main`, `button`, `dialog`…), titres hiérarchisés, repères ARIA |
| Clavier | 100 % utilisable au clavier, ordre logique, **focus toujours visible**, pas de piège |
| Raccourcis | `Super` = lanceur, `Super+A` = centre de contrôle, `Super+L` = verrouiller, `Super+,` = réglages ; personnalisables |
| Contrastes | Texte ≥ 4.5:1, éléments d'interface ≥ 3:1 dans **tous** les thèmes |
| Texte | Taille réglable jusqu'à 200 % sans perte de contenu ; police lisible (Atkinson Hyperlegible proposée) |
| Mouvement | `prefers-reduced-motion` respecté + réglage manuel « réduire les animations » |
| Lecteur d'écran | Orca fonctionnel dans le shell (WebKitGTK → AT-SPI), annonces `aria-live` pour les changements d'état |
| Cibles | Zones cliquables ≥ 44×44 px |
| Formulaires | Libellés explicites, erreurs annoncées et décrites |
| Dates | Grille du mois (calendrier, Agenda) au modèle APG : `role="grid"`, une seule case dans la tabulation, flèches, Page préc./suiv. (mois), Début/Fin (semaine) ; nom complet de chaque jour (date, jour férié, nombre de rendez-vous), mois changé annoncé (`say`) ; champs de date et d'heure natifs |
| Médias | Pas d'information transmise uniquement par la couleur ou le son |

### 14.3 Fonctions d'accessibilité système
- [x] Lecteur d'écran Orca : session (réglage et `Super+Alt+S`), menu des applications et centre de contrôle sans blocage, écran de connexion (démarre avec Orca si un compte l'utilise, `Super+Alt+S` sinon), installeur avec synthèse vocale (touche « s » du menu de démarrage, ou « Installer CrazyFox » depuis un live où le lecteur est actif) et live avec lecteur d'écran (touche « r ») ; bip à l'affichage du menu de démarrage (UEFI) (0.2.11)
- [x] Voix d'Orca (0.2.31) : module `crazyfox` de speech-dispatcher (`sd_crazyfox`, `foxd/cmd/sd-crazyfox`, paquet crazyfox-daemon), choisi par défaut par `/etc/speech-dispatcher/clients/crazyfox.conf` (`DefaultModule`, sans toucher à `speechd.conf`). Voix Piper (paquet `crazyfox-piper`, `packaging/build-piper.sh`) : `fr_FR-upmc-medium` (Jessica ou Pierre, réglage `reader_voice` lu à chaque phrase dans `settings.json`) et `en_GB-cori-medium` ; espeak-ng pour les autres langues ou si Piper manque. Piper reste ouvert (une ligne JSON par phrase, 0,3 s pour une phrase courte sur un i5 de 2011, 115 Mo) et s'arrête après 5 minutes sans parole ; le son passe par speech-dispatcher (sortie « server »), qui le coupe quand Orca interrompt. Avant : `speech-dispatcher-espeak-ng` manquait (recommandé seulement, installé sans les recommandés), speech-dispatcher n'avait que `sd_dummy`, qui répète un message enregistré en anglais (« … ~/.cache/speech-dispatcher/log ») : les journaux d'Orca étaient justes, mais rien n'était dit. Vérifier une voix avec `spd-say` et le module chargé (`ps … sd_crazyfox`), pas seulement le journal d'Orca.
- [x] Loupe d'écran (labwc) : Super+Alt+8, Super+Alt+= / -, Super+molette ; plein écran ou fenêtre qui suit le pointeur, grossissement de départ réglable (0.2.12)
- [x] Contraste élevé, grand texte (jusqu'à 200 %), grand curseur (48 px, applications GTK tout de suite, labwc à la prochaine ouverture de session) (0.2.11)
- [x] Touches rémanentes (Maj, Ctrl, Alt, AltGr ; deux appuis pour verrouiller ; indiquées et annoncées par l'OSD), touches lentes et anti-rebond : service crazyfox-accessx (evdev/uinput, labwc et wlroots n'ayant pas d'AccessX) - validé dans la VM (0.2.12)
- [x] Écran de verrouillage (gtklock, GTK3) : champ de mot de passe nommé pour Orca (nom accessible ATK, le libellé n'est pas affiché comme sur l'écran de connexion), bouton à flèche nommé « Déverrouiller », contours de focus de 3 px dessinés à l'intérieur (un contour extérieur était rogné par gtklock), sans animation ; tailles suivant la taille du texte et la densité (0.2.28) ; bouton « Afficher le mot de passe » atteint au clavier et nommé (0.2.31)
- [x] Clavier visuel (`wvkbd`) pour les écrans tactiles : réglage d'accessibilité et tuile du centre de contrôle, couleurs du thème (rangées QWERTY, mais les caractères tapés suivent les étiquettes quelle que soit la disposition) (0.2.12)

### 14.4 Vérification
- axe-core en CI sur chaque écran (via le mode `--mock`).
- Audit manuel RGAA par écran (grille de critères) avant chaque version majeure.
- Tests avec des utilisateurs d'Orca.
