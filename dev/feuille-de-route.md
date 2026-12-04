# Feuille de route

> Phases, état d'avancement, mesures, tests et risques. Extrait du plan de développement ([index](README.md)), numérotation des sections conservée.

## 20. Feuille de route

Durées indicatives pour **1 à 2 développeurs**.

### Phase 0 - Prototype technique (1-2 semaines)
- [x] Script de VM trixie minimale + labwc + greetd (`image/dev-vm/`)
- [x] foxshell (C) : surfaces layer-shell (bureau, dock, centre de contrôle) + fenêtre (réglages), schéma `crazyfox://`, relais API vers foxd, instance unique (`--toggle`) - *compile, à valider dans la VM*
- [x] foxd (Go) : `power` (batterie sysfs), `audio` (wpctl), `settings`, `i18n`, `system` + SSE + mode `--mock`
- [x] Shell web : bureau, dock, centre de contrôle, réglages (apparence, langue, à propos), thèmes clair/sombre/contraste, FR/EN
- [x] Planches de sprites WebP du renard (`tools/fox-sprites.mjs`), remplacées en 0.2.15 par une image fixe (`tools/fox-image.mjs`), sauf dans l'installeur
- [x] Outils : `i18n-check`, `contrast-check`, tests Go et JS, audit axe-core sans violation
- [x] VM automatique QEMU/KVM dans Docker (`image/qemu/vm.sh`) : installation, déploiement, captures, mesures
- [x] Session réelle validée : labwc + foxd + foxshell, un seul processus web partagé, événements temps réel, thème propagé à toutes les surfaces
- [x] Mesures RAM (VM 2 Go, **sans GPU**, rendu logiciel) - voir ci-dessous
- [x] Mode léger sans GPU (`foxshell --no-gpu`) : surfaces opaques (barre pleine, panneau accroché), plus de clignotement au survol
- [x] Détection automatique du mode léger : `crazyfox-gpu-probe` (EGL sans écran) lancé par `crazyfox-session` avant labwc ; réglage « Mode léger » (Auto / Activé / Désactivé)

**Mesures (2026-10-09, VM 2 Go sans accélération 3D, PSS en Mo) :**

| Configuration | labwc | foxshell | WebKit web | WebKit réseau | Session | Système (« used ») | Rendu |
|---|---|---|---|---|---|---|---|
| Tout par défaut (OpenGL logiciel llvmpipe) | 82 | 282 | 348 | 42 | 786 | 925 | OK |
| labwc pixman + WebKit sans GPU | 21 | 296 | 114 | 42 | 505 | 650 | OK |
| … + GTK cairo sans OpenGL (abandonné) | 20 | 121-153 | 113 | 42 | 328-362 | **478-512** | ✗ dock transparent mal rafraîchi |

- Démarrage : 9 s jusqu'à `graphical.target` (3 s noyau + 6 s espace utilisateur).
- Le surcoût vient de **Mesa llvmpipe (LLVM, ~50 Mo par processus)** quand il n'y a pas de GPU : sur un vrai PC avec pilote GPU, ces chiffres baissent nettement (à mesurer sur le parc de test).
- Sans accélération, WebKit ne redessine que les zones modifiées d'une vue **transparente** (clignotements, éléments qui disparaissent au survol). Résolu par le mode léger : aucune surface transparente sans GPU.
- Le processus réseau de WebKit (42 Mo) est inutile pour `crazyfox://` : piste d'économie à étudier.
- **Livrable** : démo dock + volume + batterie, rapport de mesures. **Décision go/no-go sur l'architecture.**

### Phase 1 - Socle du bureau (3-4 semaines)
- [x] Design system : jetons, thèmes clair/sombre/contraste, accents, composants CSS (boutons, interrupteurs, curseurs, tuiles, cartes, notifications)
- [x] i18n FR/EN (140 clés) + `i18n-check`
- [x] Dock : lanceur, applications épinglées, fenêtres ouvertes (protocole wlr-foreign-toplevel), indicateurs (réseau, son, batterie, ne pas déranger), horloge
- [x] Lanceur : applications `.desktop`, recherche sans accents, catégories, navigation clavier, épinglage, touche Super
- [x] Centre de contrôle : volume, luminosité, Wi-Fi (liste, connexion, mot de passe, oubli), ne pas déranger, profil d'énergie, thème, tuile Notifications (centre de notifications à droite, 0.2.18), alimentation
- [x] Notifications : serveur `org.freedesktop.Notifications` dans foxd, bulles (durée réglable, 0.2.18), actions, centre de notifications (0.2.18)
- [x] Modules foxd : `apps`, `net` (nmcli + D-Bus), `display` (logind), `power` (+ profils), `notify`, `settings` (épinglés, ne pas déranger, thème auto selon l'heure)
- [x] Thème synchronisé hors du shell : barres de titre labwc, applications GTK (thème, taille du texte, animations)
- [x] Titre des fenêtres du shell (« Réglages »)
- [x] Mode `foxd --mock` complet (applications, Wi-Fi, luminosité, notifications de test)
- [x] Validé dans la VM : vrai Wi-Fi simulé (`vm.sh fake-wifi`), `notify-send`, Thunar dans le dock
- [x] Première ouverture d'un panneau : < 0,5 s mesuré (clic, commande, redémarrage à froid) ; lenteur non reproduite depuis la session automatique, traces de délai conservées en `--dev`
- [x] Réseaux d'entreprise 802.1X (PEAP/TTLS, vérification du certificat) et réseaux masqués - validés avec de vrais points d'accès simulés (`vm.sh fake-wifi`)
- [x] Indicateur à l'écran (OSD) pour les touches de volume et de luminosité (`foxshell --key …`, pas relatifs dans foxd)
- **Livrable** : bureau utilisable au quotidien dans la VM. ✅

**Mesure fin de phase 1** (VM 2 Go sans GPU, mode léger) : session 469 Mo, système 630 Mo « used » - stable malgré 3 surfaces préchargées de plus.

### Phase 2 - Réglages et session (3-4 semaines) ✅
- [x] App Réglages complète, 12 sections chargées à la demande : Apparence, Wi-Fi, Bluetooth, Son, Écran, Énergie, Clavier et souris, Imprimantes, Langue et région, Comptes, Accessibilité, À propos
- [x] `foxd-helper` (root, activé par D-Bus) : liste fermée d'actions, autorisation polkit (administrateurs de la session active), refus vérifié depuis SSH
- [x] Bluetooth (BlueZ D-Bus) : recherche, appairage avec confirmation du code (agent), connexion, oubli - validé avec `btvirt`
- [x] Impression (CUPS, IPP Everywhere sans pilote) : détection, ajout par adresse, page de test, file d'attente - validé avec `ippeveprinter`
- [x] Son : choix des sorties/entrées (PipeWire), niveau et sourdine du micro
- [x] Écran : définition et mise à l'échelle (wlr-randr) avec confirmation et retour automatique, réappliquées à chaque session
- [x] Clavier : dispositions (AZERTY, Mac, BÉPO…), appliquées au système (`/etc/default/keyboard`) et à la session ; pavé tactile et souris (rc.xml généré par foxd)
- [x] Langue du système (génération de la locale, `update-locale`) et fuseau horaire
- [x] Inactivité : extinction de l'écran, verrouillage, veille (swayidle, délais secteur/batterie) ; verrouillage gtklock au graphisme de l'écran de connexion (0.2.28 : heure à la place de celle du bureau, carte avec photo, nom, champ et flèche, messages traduits) aux couleurs du thème et de l'accent ; capot et bouton d'alimentation (logind)
- [x] Comptes : création, suppression, administrateurs, mot de passe (vérification du mot de passe actuel), connexion automatique
- [x] Écran de connexion web (greetd + labwc + `foxshell --greeter`), vérifié avec de vraies touches clavier
- [x] Chiffrement du dossier personnel (fscrypt + pam_fscrypt), clé de récupération, réinitialisation par clé - validés en réel (déverrouillage à la connexion)
- [x] Lecteur d'écran Orca (réglage + raccourci Super+Alt+S)
- [x] Agent polkit (saisie du mot de passe administrateur pour un compte standard) : agent dans foxd (`internal/modules/auth`, vérification par polkit-agent-helper-1), écran plein écran « auth » du shell ; validé avec un compte standard (mauvais puis bon mot de passe, autorisation gardée quelques minutes)
- [ ] Verrouillage d'écran entièrement web (protocole ext-session-lock) ; aujourd'hui gtklock (GTK3, accessible à Orca via ATK)
- **Livrable** : toutes les fonctions système pilotables depuis l'interface. ✅

### Phase 3 - Image et mises à jour (2-3 semaines)
- [x] Empaquetage `.deb` de tous les composants (source native, 6 paquets + `crazyfox-llama`), construit dans Docker (`packaging/build-debs.sh`)
- [x] Dépôt APT signé (reprepro, clé ed25519, canaux `trixie` et `trixie-beta`), hébergé sur https://crazyfox.alchimiedupixel.fr/crazyfox-os/ (`packaging/publish-site.sh`)
- [x] `image/iso/build.sh` → ISO live + installable (live-build, d-i « live » + preseed) ; `image/iso/test.sh` : live, installation automatique, démarrage du système installé
- [x] Réglages → Mises à jour (Debian + CrazyFox) : recherche, installation avec progression, canal, correctifs automatiques ; mise à jour de CrazyFox par lui-même validée (0.1.2 → 0.1.3 → 0.1.4) ; recherche automatique à chaque démarrage, sans mot de passe (0.2.16)
- [x] Accueil du premier démarrage : langue, clavier, Wi-Fi, apparence, applications suggérées
- [ ] Tests sur **3 vieux PC réels** (un portable ~2010, un portable ~2014, un fixe ~2012) - 1/3 : ASUS X751LJ (2015, i3-5005U, 4 Go, Intel HD 5500) installé et mis à jour depuis le site ; Wi-Fi, Bluetooth, vidéo (Jellyfin) validés
- [x] Firefox (dépôt Mozilla) + `policies.json` (télémétrie coupée) + uBlock Origin
- Constats : `sync` bloque indéfiniment dans Docker Desktop/WSL2 (neutralisé dans l'image de construction) ; l'installeur Debian écrit `XKBVARIANT="latin9"`, variante retirée de xkb-data → labwc sans clavier : la variante est désormais validée partout. ISO : 1,97 Go → **1,39 Go** en remplaçant « tous les firmwares Debian » (835 Mo, dont cartes de serveurs, commutateurs et GPU de calcul) par une liste choisie pour les PC grand public (454 Mo : Wi-Fi Intel/Atheros/Realtek/Broadcom/Marvell, Radeon/Intel, son SOF, microcode), sans copie en double pour l'installeur. Système installé : 2,7 Go sur le disque.
- Mesure du système installé depuis l'ISO (VM 2 Go, mode léger, une minute après la connexion) : session 593 Mo, système 830 Mo « used » avec l'accueil resté en mémoire ; d'où la correction : les fenêtres du shell fermées sont détruites et la mémoire rendue (`malloc_trim`) - ouverture puis fermeture de la logithèque : +19 Mo au lieu de +53 Mo.
- Vérifié dans QEMU avec l'ISO : installation automatique (~3 min), clavier et langue de l'installeur appliqués, sources Debian/Mozilla, Firefox présent, écran de connexion, session ; mode live avec connexion automatique. Reste pour la phase 6 : délai du menu de démarrage (il est aux couleurs de CrazyFox, mais sans délai configuré dans `image/iso/` : le 31/10, l'ISO 0.2.31 est restée 6 min sur le menu jusqu'à Entrée ; à garder ainsi tant que le choix « lecteur d'écran » doit rester possible sans se presser, ou délai long à décider). ISO 0.2.31 : live vérifié jusqu'à l'écran d'accueil (31/10, QEMU sans KVM). Fait en 0.2.10 : « Installer CrazyFox » dans la session live (bureau et menu), qui démarre l'installeur par kexec ; validé jusqu'au premier démarrage du système installé.
- Premier essai sur une vraie machine (live sur clé USB) : ajout d'un éditeur de texte par défaut (Mousepad), de l'icône Bluetooth dans la barre, du firmware MediaTek ; accueil (étape Applications qui attendait le catalogue en ligne) et changement d'accent (rechargement inutile de labwc) corrigés ; Firefox saturait la mémoire en live sur 2 Go (8 processus + Fission, zram limité à 512 Mo) → zram à 60 % de la RAM (systemd-zram-generator) et Firefox réglé pour les petites mémoires : Wikipédia fluide en live sur 2 Go.
- Deuxième série de retours (0.2.2) : écran de démarrage Plymouth (renard + CrazyFox, points animés) en live et installé, menu GRUB masqué ; fond d'écran (couleurs unies, image du dossier Images, texte du bureau adapté) ; écran d'extinction en plein écran ; menu des applications fermé au clic ailleurs (clavier « à la demande ») ; liens « Lire » ouverts par foxd (`xdg-open`). Reste : bref écran noir entre Plymouth et l'écran de connexion.
- 0.2.26 : fond uni (`swaybg -c '#1c1c1c'`, lancé par `labwc -s` dans `crazyfox-session` et `crazyfox-greeter`, environ 1 Mo) affiché avant foxshell : dans la VM, l'écran noir après Plymouth passe d'environ 1,6 s à 0,9-1,4 s. Le noir restant vient de l'ouverture de session et de l'initialisation de labwc. En mode léger, le rendu logiciel de wlroots étire le pixel unique de swaybg avec un léger dégradé vers les bords.
- 0.2.16 : logo animé dans Plymouth - le renard sort de son rond au démarrage (25 images PNG en palette, 213 Ko, générées par `tools/branding.mjs`, la dernière = logo du fond) et y rentre à l'extinction ; vérifié dans QEMU sur le système installé depuis l'ISO.
- Pilotes hors noyau (0.2.3) : clés Wi-Fi AIC8800 (BrosTrend AX900/AX300, Tenda) - module compilé dans l'image pour le noyau du live (outils de compilation retirés ensuite, +3 Mo), version DKMS dans la logithèque (catégorie Pilotes, recompilée à chaque nouveau noyau) ; foxd détecte le matériel branché sans pilote (identifiants USB du catalogue signé) et notifie. Testé : compilation DKMS et chargement réels, module chargé en live, vraie clé (BrosTrend) reconnue en live. Reste : validation de clé MOK quand Secure Boot est actif.
- 0.2.4 : cause commune de plusieurs « bugs aléatoires » trouvée - le flux d'événements lu par les pages via `crazyfox://` arrivait par blocs (WebKit attend de remplir son tampon) ; foxshell relaie désormais lui-même le flux (une connexion, `window.foxEvent`). Mesuré : 9 changements d'accent sur 9 affichés en moins d'une seconde (contre ~1 sur 2 avant).
- 0.2.5 : en live, plus de verrouillage (le mot de passe du compte live, « live », n'est connu de personne : on restait bloqué sur swaylock après la veille) ; apps CrazyFox de la barre en pictogramme cerné ; logo et fonds par défaut depuis `_DEV/interface` ; `lsusb`/`lspci` inclus. Clé Wi-Fi AIC8800 confirmée sur le vrai matériel (live).
- 0.2.6 : swaylock remplacé par gtklock - swaylock n'affiche qu'un cercle sans champ (« verify », « wrong ») : on ne voyait pas où taper. Disposition CrazyFox (`image/config/gtklock/crazyfox.ui`), style généré par foxd, traduction française fournie. Bibliothèque : « Le meilleur de Wikipédia », « Voyage » et « WikiMed » deviennent des sélections séparées (avant, le meilleur de Wikipédia venait avec Wikivoyage) ; wikiHow n'est plus proposé par Kiwix. Thème sombre par défaut dès Plymouth (qui affiche le fond sombre) ; surfaces flottantes réellement transparentes en mode normal (le fond du thème débordait autour du menu) ; applications installées visibles aussitôt (foxd surveille les dossiers d'applications, événement `apps.changed`) ; raccourcis sur le bureau par glisser-déposer depuis le menu (entre deux vues WebKit), déplaçables à la souris, place mémorisée en cases de grille depuis le coin haut droit (`desktop_pos`, tient aux changements de résolution ; dépôt sur une case occupée = échange) et menu contextuel des applications. `vm.sh` : `rclick` et `drag`.
- Publication : `packaging/publish-site.sh` prépare `build/site/crazyfox-os/` (dépôt APT signé reconstruit de zéro, catalogues signés, ISO si elle ne contient pas de fichiers de test - témoin `.test-files`), à téléverser en remplaçant `crazyfox-os/` sur le serveur. Les systèmes installés reçoivent toujours la source APT CrazyFox (late.sh ; pas le live, pour que la construction de l'ISO ne dépende pas du serveur) ; tant que le dépôt ne répond pas, la recherche de mises à jour l'ignore. « Quitter » ne fonctionnait pas (XDG_SESSION_ID absent du service foxd → `loginctl terminate-session auto`).
- 0.2.7 : installeur sans réseau (`netcfg/enable false`, pas de recherche de firmware ni de miroir) - sur un ASUS X751LJ, il réclamait un firmware à l'étape « Détection du matériel réseau ». Le système installé est complet sans réseau (paquets et firmwares copiés du live, sources écrites par late.sh). `test.sh install offline` teste ce parcours (sans SSH).
- 0.2.8 : plus rien à taper dans l'installeur Debian (son clavier reste en QWERTY : l'outil de chargement des dispositions manque dans l'initrd). Compte provisoire `crazyfox` sans mot de passe (preseed), connexion automatique au premier démarrage (late.sh, témoin `/var/lib/crazyfox/first-account`), étape « Compte » de l'accueil (nom affiché + mot de passe, en AZERTY ; « Passer l'accueil » y renvoie) → `SetupFirstAccount` de foxd-helper, qui retire ensuite la connexion automatique et le témoin. Vérifié de bout en bout dans QEMU (installation hors ligne, accueil, redémarrage, connexion). Clavier `fr` par défaut quand l'installeur répond « us » en français. `test.sh installer "params"` pour essayer des paramètres de l'installeur.
- Vidéo : Firefox lit le H.264/AAC (Jellyfin) via la FFmpeg du système - absente de l'image (« aucune vidéo dont le format est géré »). Ajout de libavcodec61 et des pilotes VA-API (i965, intel-media, mesa) dans crazyfox-desktop ; vérifié dans le live (vidéo de test lue après ajout).
- 0.2.9 : aucune mise à jour CrazyFox ni Mozilla sur un PC installé (« certificate verify failed ») : live-build classait ca-certificates parmi les paquets du live (`filesystem.packages-remove`) et l'installeur le retirait. Déclaré dans la liste de paquets ; vérifié par une installation hors ligne (304 certificats, dépôts HTTPS joints). systemd-timesyncd ajouté (aucune mise à l'heure par Internet jusque-là).
- Mises à jour validées sur un vrai PC (ASUS X751LJ, i3-5005U, 4 Go) : 0.2.7 → 0.2.8 → 0.2.9 depuis le site par Réglages > Mises à jour, « redémarrage nécessaire » affiché après la 0.2.9. Site : page d'accueil fixe (`packaging/site/index.html`) qui lit `site.json`, seul fichier régénéré à chaque publication (`tools/site-index.mjs`, 0.2.31), vérification octet par octet après chaque envoi (un envoi d'ISO interrompu a été détecté ainsi).
- **Livrable** : **ISO alpha 0.1**.

### Phase 4 - Logithèque et contenus hors ligne (3 semaines)
- [x] Catalogues signés (ed25519) + outil `sign-catalog` : `apps.json`, `zim-selections.json`, `models.json` ; foxd et foxd-helper refusent un catalogue altéré ou plus ancien
- [x] Installation apt / Flatpak (installé au premier besoin) / deb-url (SHA-256 du catalogue), packs, désinstallation, journal - apt et .deb validés en réel (KeePassXC, VeraCrypt)
- [x] Bibliothèque ZIM : catalogue OPDS Kiwix (517 contenus en français), sélections, téléchargements avec reprise et SHA-256 (metalink), pause, mises à jour, import USB, dossier partagé `/var/lib/crazyfox/zim` (groupe `users`)
- [x] Lecture dans Firefox via un relais local vers `kiwix-serve` (démarré à la demande, arrêté après 15 min) : le contenu des ZIM n'est jamais chargé dans le shell (sécurité)
- [x] Recherche ZIM dans le lanceur (titres puis plein texte)
- [x] Étape « applications suggérées » de l'accueil (packs + première sélection)
- **Livrable** : **ISO bêta 0.5**.

### Phase 5 - Assistant IA (3 semaines)
- [x] Paquet `crazyfox-llama` : llama.cpp b10950, toutes les variantes CPU chargées dynamiquement (SSE4.2 → AVX-512), 9 Mo
- [x] Détection matérielle, modèle conseillé (Qwen3.5 4B / 2B / 0.8B, Apache-2.0), téléchargement vérifié, vitesse mesurée à chaque réponse
- [x] Sources : bibliothèque ZIM, Wikipédia en ligne, web (SearXNG configurable) - **recherche faite par foxd avant la génération** (voir ci-dessous)
- [x] Interface de discussion : réponses au fil de l'eau, sources citées, arrêt, historique local, réglages ; « Demander à l'assistant » depuis le lanceur
- Décision : les petits modèles n'appellent pas d'outils de façon fiable (mesuré : Qwen3.5 0.8B répond directement sans appeler `zim_search`). foxd fait donc la recherche, puis donne des extraits numérotés que le modèle cite. Les outils à la demande restent possibles plus tard pour les gros modèles.
- Mesure (VM 2 Go, 2 cœurs AVX2, Qwen3.5 0.8B) : ~30 tokens/s, moteur ~950 Mo, réponse avec 3 extraits ZIM en ~18 s. Qualité du 0.8B faible : réservé aux petites configurations, avec avertissement.
- **Livrable** : **ISO bêta 0.8**.

### Phase 6 - Finition et 1.0 (3-4 semaines + continu)
- [x] Audit RGAA complet + corrections, tests avec Orca ([audit-rgaa.md](audit-rgaa.md)) : audit 0.2.10, Orca réparé (pages, annonces, menu, écran de connexion, installeur, live) en 0.2.11, parcours de la Logithèque, de la Bibliothèque, de l'Assistant et de l'accueil en 0.2.12 (plantages de WebKit contournés, focus conservé, Tab qui boucle) ; reste : validation sur un vrai PC avec synthèse audible et en mode GPU. **Lecteur d'écran instable (0.2.13)** : WebKitGTK 2.54 s'arrête quand Orca lit les attributs d'un texte contenant un caractère hors Latin-1 dont le rendu est plus long que le texte accessible ([bug WebKit 270354](https://bugs.webkit.org/show_bug.cgi?id=270354), ouvert) ; WebKit n'est pas recompilé (paquets Debian non modifiés) : on attend la correction officielle, signalée comme instable dans les Réglages
- [ ] Optimisation (budgets § 2.2 tenus sur les 3 PC de test). **0.2.15 et 0.2.16 : performance de l'audit du 10 octobre 2026 (audit terminé en 0.2.16)** (audit interne, constats 13 à 19 : cache WebKit, rechargements en boucle, `backdrop-filter`, commandes lancées en boucle, verrou de la logithèque, recherches et streaming), mesurée avant et après avec la rubrique Performances du diagnostic (0.2.14) :
    - protocole : démarrer, ouvrir la session, 2 minutes de repos sans application, puis Réglages > À propos > rapport de diagnostic ; même chose ensuite avec Réglages, Logithèque et Firefox ouverts ;
    - « avant » = 0.2.14 sur le PC de test (i3-5005U, 12 Go) et dans la VM (2 Go) ; « après » = 0.2.15 dans les mêmes conditions ;
    - chiffres suivis : démarrage (`systemd-analyze`), mémoire de foxshell et de WebKitWebProcess (PSS), total, processeur au repos ;
    - nettoyage de l'audit (priorité 4) fait en 0.2.16 : outils communs (`internal/osutil`, `core/status.js`), code mort et doublons retirés, port de développement protégé
    - comparaison avec Linux Mint en live sur le même PC : `outils/mesure-performances.sh` du site
    - 0.2.28, audit interne du 16 octobre : foxd ne lance plus aucun programme au repos (état réseau par D-Bus, événements du noyau par netlink, inotify), processus créés au repos en 2 min 181 → 83 (PC de test) ; interface (17 octobre, PC de test i5-2467M, mode GPU, PSS foxshell + WebKit au repos) : 347 Mo avec 4 vues préchargées, 327 avec le menu seul, 305 sans préchargement, 341 avec une limite mémoire WebKit de 150 Mo, 331 sans JIT, 297 sans OpenGL (`GSK_RENDERER=cairo`, `WEBKIT_DISABLE_DMABUF_RENDERER=1`) ; vue créée à la demande prête en 85 à 112 ms. Retenu : centre de contrôle à la demande, rendu sans OpenGL en mode léger seulement (en mode GPU, la barre transparente ne se dessinait plus que sous la souris) ; réglages de mesure de foxshell : `CRAZYFOX_PRELOAD`, `CRAZYFOX_WEB_MEMORY`, temps de chargement de chaque vue dans le journal (G_MESSAGES_DEBUG=all) ; réveils de foxd au repos (18 octobre, PC de test) : 25,7 → 2,0 par seconde, 10 ms de processeur par minute (force du Wi-Fi filtrée, luminosité par événement du noyau, une seule socket netlink)
    - mémoire au repos (18 octobre, PC de test, mode GPU, 1 h 45 de session) : « utilisé » 1,7 Go (total - disponible), dont processus 1 041 Mo de PSS (WebKit 369, foxshell 166, greetd 93, labwc 58, réseau WebKit 41, journald 34, foxd 25), tampons graphiques i915 264 Mo (WebKit 195, foxshell 64, labwc 54, en partie partagés : coût du mode GPU, presque nul en mode léger), caches du noyau 256 Mo (178 récupérables). Au-dessus du budget de `dev/vision.md` (450 Mo au bureau). Ouverture puis fermeture répétées de 4 fenêtres du shell : mémoire disponible revenue à chaque fois, tampons graphiques rendus, aucune accumulation ; applications classiques : aucun groupe systemd laissé après fermeture. Pistes : `pam_fscrypt` (paquet libpam-fscrypt, écrit en Go) garde ~90 Mo dans `greetd --session-worker` toute la session même sans dossier chiffré (à ne charger que pour les comptes chiffrés) ; mémoire gardée par le processus WebKit après usage (~400 Mo, stable) ; fait en 0.2.29 : profil PAM « fscrypt » actif seulement s'il existe un compte chiffré (greetd sous mlockall : pile PAM 119 → 24 Mo, 7 → 1 thread ; foxd-helper l'active à la création d'un compte chiffré, le désactive à la suppression du dernier ; choix gardé par pam-auth-update aux mises à jour) ; fenêtres d'application dans leur propre processus web (deux cycles d'ouverture de 4 fenêtres : interface 402 → 349 Mo après fermeture, mais 567 au lieu de 381 Mo avec les 4 ouvertes, ouverture 370 ms au lieu de 105 à 185) ; limite mémoire de WebKit écartée (scrutation toutes les 5 s : 12 ticks de processeur par minute au lieu de 2, 5 réveils par seconde)
    - résultat 0.2.15 (11 octobre 2026, i3-5005U, SSD) : démarrage 25,1 → 22,5 s, mémoire stable (session au repos ~1,1 Go « used »), processeur avec Firefox ouvert 82 → 97-99 % inactif ; points annexes de l'audit corrigés en 0.2.16 (stockage, catalogue de la Bibliothèque, catalogues signés) ; initramfs encore à 39 Mo sur un système mis à jour (paquets du live, retirés par la mise à jour vers la 0.2.16) ; à refaire : repos mesuré 10 min après le démarrage, PC avec disque dur ; Linux Mint 22.3 Xfce en live, Firefox ouvert : environ 900 Mo hors Firefox des deux côtés, interface de CrazyFox 473 Mo contre environ 400 Mo pour Xfce (à refaire au repos et sur la même page)
- [ ] Troisième langue
- [x] Installeur web (v2), étape 1 (0.2.13) : « Installer CrazyFox » dans la session live, quatre étapes (présentation, disque, confirmation, installation), GPT (ESP 512 Mo ou BIOS boot 1 Mo, puis ext4 `encrypt`), copie du squashfs, GRUB et shim pris sur la clé, compte provisoire puis étape « Compte » de l'accueil ; installeur Debian gardé en secours. Validé dans QEMU en BIOS et en UEFI jusqu'à l'accueil du système installé
- [ ] Installeur web, étape 2 : retirer l'installeur Debian de l'ISO (~350 Mo) après validation sur les PC de test
- [ ] Btrfs + snapper (option)
- [ ] Documentation utilisateur et contributeur, site web - commencé : page d'accueil du site générée à chaque publication (présentation, téléchargement, nouveautés, catalogues)
- **Livrable** : **CrazyFox 1.0**.

**Total estimé : ~5 à 6 mois jusqu'à la 1.0.**

## 21. Tests et qualité

| Niveau | Outil | Fréquence |
|---|---|---|
| Unitaires JS (store, i18n, composants) | `node --test` + happy-dom | Chaque commit |
| Unitaires Go (modules avec D-Bus simulé) | `go test` | Chaque commit |
| Accessibilité | axe-core via Playwright (WebKit) sur `foxd --mock` | Chaque commit |
| Traductions | `tools/i18n-check` | Chaque commit |
| Budgets de taille JS/CSS | `tools/perf-budget` | Chaque commit |
| Image | `image/build.sh` en CI | Chaque nuit |
| Bout en bout | VM QEMU : démarrage, login, Wi-Fi simulé, install d'une app, mesure RAM et temps de boot | Chaque nuit |
| Matériel réel | Grille de tests manuelle sur le parc de vieux PC | Chaque version |

**Parc de test recommandé** : récupérer 3 à 5 machines variées (Intel/AMD, GPU Intel/AMD/NVIDIA ancien, Wi-Fi Broadcom/Realtek/Intel, BIOS et UEFI).

## 22. Risques et parades

| Risque | Probabilité | Impact | Parade |
|---|---|---|---|
| WebKitGTK trop gourmand sur 2 Go | Moyenne | Élevé | Mesure dès la phase 0 ; un processus web partagé par les surfaces de la session, un par fenêtre d'application (rendu à la fermeture) ; désactiver l'accélération si nécessaire |
| GPU anciens mal gérés par Wayland | Moyenne | Élevé | Rendu logiciel pixman de wlroots ; en dernier recours session X11 + Openbox |
| Wi-Fi Broadcom anciens (pilote `wl` propriétaire) | Moyenne | Moyen | Paquet `broadcom-sta-dkms` proposé automatiquement après détection |
| Assistant trop lent sur vieux CPU | Élevée | Moyen | Modèle adapté au matériel, test de performance, assistant optionnel |
| fscrypt : perte de mot de passe = perte des données | Moyenne | Élevé | Clé de récupération obligatoire à l'activation, avertissements clairs |
| Mise à jour cassée | Faible | Élevé | Canal bêta, tests VM nocturnes, option Btrfs + snapper |
| Liens externes changeants (VeraCrypt, ZIM, modèles) | Élevée | Faible | Catalogue mis à jour à distance, sans mise à jour de l'OS |
| Dérive de la taille de l'image | Moyenne | Moyen | Budgets contrôlés en CI |
| Maintenance à long terme | Moyenne | Élevé | Base Debian standard, peu de code propre, documentation |
