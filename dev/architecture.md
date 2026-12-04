# Architecture

> Choix techniques, vue d'ensemble, composants du système de base, hôte foxshell, ressources et glossaire. Extrait du plan de développement ([index](README.md)), numérotation des sections conservée.

## 3. Choix techniques

### 3.1 Récapitulatif
| Domaine | Choix | Alternatives écartées | Raison |
|---|---|---|---|
| Base | **Debian 13 trixie** (amd64) | Alpine, Void, Arch | Stabilité, sécurité suivie jusqu'en 2028 (LTS 2030), firmwares, logithèque |
| Init | systemd | runit, OpenRC | Intégration logind (veille, capot, luminosité), standard Debian |
| Affichage | **Wayland** | X11 | Plus fluide, plus sûr, avenir des pilotes |
| Compositeur | **labwc** | Sway, Weston, Openbox (X11) | Fenêtres flottantes classiques, ~20 Mo, wlroots (rendu logiciel possible) |
| Moteur web du shell | **WebKitGTK 6 (GTK4)** | Chromium, Electron, Tauri | 2 à 3 fois moins de RAM que Chromium, accessible (AT-SPI), dans Debian |
| Ancrage du shell | **gtk4-layer-shell** | Fenêtres normales | Dock, bureau, verrouillage en surfaces « système » |
| Hôte du shell | **C** (GTK4 / WebKitGTK natif) | Rust, Python | Le plus léger, API GTK native, pas de toolchain supplémentaire |
| Démon système | **Go** | Rust, Python, Node.js | Binaire statique, faible RAM, bonnes bibliothèques D-Bus, facile à reprendre |
| Front-end | **JS vanilla + Web Components, sans build** | React, Vue, Svelte | Aucun outil, chargement instantané, modifiable par n'importe quel intégrateur |
| Gestionnaire de connexion | **greetd** + greeter web maison | LightDM, GDM, SDDM | Minimaliste, interface cohérente avec le shell |
| Chiffrement du profil | **fscrypt + pam_fscrypt** (ext4) | LUKS complet, systemd-homed | Optionnel et par utilisateur, déverrouillage au login, faible coût CPU |
| Son | **PipeWire + WirePlumber** | PulseAudio | Standard actuel, Bluetooth audio intégré |
| Terminal | **foot** | Alacritty, xfce4-terminal | Wayland natif, ~10 Mo |
| Fichiers | **Thunar** | Nautilus, PCManFM | Demandé ; léger et complet |
| Navigateur | **Firefox (dépôt APT Mozilla)** | Chromium, Firefox ESR | Moins de RAM avec plusieurs onglets, uBlock Origin complet, mises à jour rapides (voir § 3.4) |
| IA | **llama.cpp (`llama-server`)** | Ollama | Plus léger, contrôle fin, API compatible OpenAI |
| ZIM | **kiwix-serve** (kiwix-tools) | Lecture directe via libzim | Recherche plein texte prête, dans Debian |
| Construction d'image | **mmdebstrap + live-build** | debos, Cubic | Outils Debian officiels, reproductibles |

### 3.2 Pourquoi pas une « WebOS » existante ?
| Projet | Problème |
|---|---|
| ChromeOS Flex / FydeOS | Fermé ou dépendant de Google, lourd, peu personnalisable |
| webOS OSE (LG) | Pensé pour Raspberry Pi et l'embarqué, communauté réduite |
| Capyloon (héritier de Firefox OS) | Expérimental, Gecko lourd |
| Puter et autres « web desktops » | Ce sont des sites web, pas des systèmes d'exploitation |

**Conclusion** : on construit notre propre shell web sur Debian + labwc + WebKitGTK. On garde la facilité de modification d'une interface web, sans payer le prix de Chromium.

### 3.3 Option de repli front-end
Si la complexité du shell augmente, on peut ajouter **Preact + htm** (~5 ko, toujours sans build) sans réécrire l'existant : les Web Components restent compatibles.

### 3.4 Firefox plutôt que Chromium
Chromium n'est **pas plus rapide en pratique** sur un vieux PC :

| Critère | Firefox | Chromium |
|---|---|---|
| Vitesse JS pure (benchmarks) | Légèrement en dessous | Légèrement au-dessus |
| RAM avec 5-10 onglets | **Plus faible** (moins de processus) | Plus élevée (un processus par site) |
| Bloqueur de publicités | **uBlock Origin complet** | Version « Lite » seulement (Manifest V3) |
| Mises à jour sur Debian | **Dépôt Mozilla officiel, le jour même** | Paquet Debian parfois en retard sur les correctifs |
| Vie privée par défaut | Protection renforcée contre le pistage | Moins protecteur |

Sur une machine ancienne, **bloquer publicités et traqueurs** fait gagner bien plus que quelques points de benchmark : les pages chargent moins de scripts, donc moins de CPU et de RAM.

**Décision** : Firefox (dépôt Mozilla) installé par défaut, avec uBlock Origin préinstallé. Chromium reste **disponible dans la logithèque** pour ceux qui en ont besoin.

**Réglages Firefox livrés** (fichier `policies.json`) :
- uBlock Origin préinstallé ;
- protection renforcée contre le pistage en mode strict ;
- télémétrie, Pocket et contenus sponsorisés désactivés ;
- accélération matérielle vidéo (VA-API) activée si le GPU la prend en charge ;
- moteur de recherche par défaut configurable à l'accueil.

## 4. Architecture

### 4.1 Vue d'ensemble
```
┌──────────────────────────────────────────────────────────────────┐
│ SHELL WEB  (HTML / CSS / JS - /usr/share/crazyfox/shell)         │
│  bureau · dock · lanceur · centre de contrôle · réglages ·       │
│  logithèque · bibliothèque ZIM · assistant · verrouillage ·      │
│  greeter · installeur · accueil premier démarrage                │
├──────────────────────────────────────────────────────────────────┤
│ FOXSHELL  (hôte WebKitGTK 6 + gtk4-layer-shell)                  │
│  • schéma privé crazyfox://  (fichiers + API)                    │
│  • pont JS ⇄ foxd via socket Unix                                │
├──────────────────────────────────────────────────────────────────┤
│ FOXD  (démon Go - service utilisateur + helper système polkit)   │
│  net · bluetooth · audio · power · display · input · locale ·    │
│  print · users · packages · updates · catalog · zim · ai ·       │
│  apps (.desktop) · notifications · settings                      │
├──────────────────────────────────────────────────────────────────┤
│ SERVICES SYSTÈME                                                 │
│  NetworkManager · BlueZ · PipeWire · logind · UPower · CUPS ·    │
│  polkit · apt / Flatpak · kiwix-serve · llama-server · greetd    │
├──────────────────────────────────────────────────────────────────┤
│ labwc (Wayland) · systemd · noyau Linux · Debian trixie          │
└──────────────────────────────────────────────────────────────────┘
```

### 4.2 Deux processus `foxd`
| Processus | Droits | Rôle |
|---|---|---|
| `foxd` (service **utilisateur**) | Utilisateur courant | Tout ce qui ne demande pas de privilèges : son, réseau via NetworkManager (déjà géré par polkit), Bluetooth, luminosité via logind, apps, ZIM, IA, réglages |
| `foxd-helper` (service **système**, activé par D-Bus) | root, **appels autorisés par polkit** | Opérations privilégiées : apt/Flatpak, langue et clavier système, comportement du capot, utilisateurs, chiffrement, mises à jour |

Le helper n'expose **qu'une liste fermée d'actions** (pas d'exécution de commande libre).

### 4.3 Communication
```
JS (fetch / EventSource)
  → crazyfox://api/<module>/<action>        (schéma privé WebKit)
    → foxshell → socket Unix $XDG_RUNTIME_DIR/crazyfox/foxd.sock
      → foxd → D-Bus (NetworkManager, BlueZ, logind…) ou foxd-helper
```
- Requêtes : JSON.
- Événements temps réel (batterie, Wi-Fi, volume, téléchargements) : **Server-Sent Events** sur `crazyfox://api/events`.
- **Aucun port TCP local ouvert** : une page web ouverte dans Firefox ne peut pas piloter le système.

### 4.4 Surfaces affichées par foxshell
| Surface | Type layer-shell | Couche |
|---|---|---|
| Bureau (fond, widgets) | layer-shell | `background` |
| Dock / barre | layer-shell, zone exclusive | `top` |
| Lanceur, centre de contrôle, notifications | layer-shell | `overlay` |
| Écran de verrouillage | `ext-session-lock` | verrouillage |
| Réglages, logithèque, ZIM, assistant | **Fenêtres normales** (xdg-toplevel) | - |

Les surfaces de la session (bureau, barre, menu, centre de contrôle, bulles, OSD : layer-shell, ouvertes toute la session) partagent **un seul processus WebKit** (`related-view`, même `WebContext`) pour économiser la RAM. Les fenêtres d'application (Réglages, logithèque, bibliothèque…) ont chacune le leur depuis la 0.2.29 : il s'arrête à leur fermeture et rend toute sa mémoire (dans le processus partagé, elle restait prise). Coût mesuré sur le PC de test : environ 46 Mo de plus par fenêtre ouverte, ouverture en 370 ms au lieu de 105 à 185 ms.

## 5. Composants du système de base

### 5.1 Paquets inclus dans l'image
| Rôle | Paquets |
|---|---|
| Base | `systemd`, `systemd-timesyncd`, `dbus-broker`, `polkitd`, `sudo`, `zram-tools`, `systemd-oomd` (manque de mémoire, 0.2.28) |
| Matériel | `firmware-linux`, `firmware-iwlwifi`, `firmware-realtek`, `firmware-atheros`, `firmware-brcm80211`, `firmware-misc-nonfree`, `intel-microcode`, `amd64-microcode` |
| Graphique | `labwc`, `swaybg`, `xwayland`, `mesa-*`, `fonts-inter`, `fonts-noto-core`, `fonts-noto-color-emoji`, `fonts-atkinson-hyperlegible` |
| Shell | `libwebkitgtk-6.0-4`, `libgtk4-layer-shell0`, `crazyfox-*` |
| Connexion | `greetd`, `libpam-fscrypt`, `fscrypt` |
| Inactivité | `swayidle`, `wlr-randr`, `wl-clipboard` |
| Réseau | `network-manager`, `wpasupplicant`, `modemmanager` (optionnel) |
| Bluetooth | `bluez`, `bluez-obexd` |
| Son | `pipewire`, `pipewire-pulse`, `wireplumber`, `libspa-0.2-bluetooth` |
| Énergie | `upower`, `power-profiles-daemon` |
| Impression | `cups`, `cups-browsed`, `ipp-usb`, `printer-driver-all` *(à mesurer, sinon à la demande)* |
| Fichiers | `thunar`, `thunar-volman`, `gvfs`, `gvfs-backends`, `tumbler`, `udisks2`, `file-roller` |
| Terminal | `foot` |
| Hors ligne | `kiwix-tools` |
| Mises à jour | `unattended-upgrades`, `flatpak` |
| Accessibilité | `orca`, `at-spi2-core`, `speech-dispatcher`, `speech-dispatcher-espeak-ng`, `espeak-ng`, `crazyfox-piper` (voix Piper : programme et voix française et anglaise, 135 Mo, choisi par le module `crazyfox` de speech-dispatcher, 0.2.31) |

### 5.2 Volontairement **non** inclus
GNOME/KDE/Xfce complets, Chromium, Snap, PulseAudio, Calamares, LibreOffice et toutes les apps optionnelles (via la logithèque).

### 5.3 Optimisations système
- **zram** (swap compressé en RAM) activé par défaut : énorme gain sur 2-4 Go.
- `systemd-analyze` en CI : désactiver tout service inutile (`ModemManager` à la demande, `cups` en activation par socket).
- Journald limité (`SystemMaxUse=50M`).
- `fstrim.timer` actif sur SSD, `noatime` par défaut.
- Préchargement du shell au login (cache WebKit sur disque).

## 8. L'hôte `foxshell`

- Petit programme **en C** (GTK4 + WebKitGTK 6, ~500-800 lignes, compilé avec meson) :
  - crée les surfaces (layer-shell / fenêtres) avec **un seul `WebKitWebContext` partagé** ;
  - enregistre le schéma `crazyfox://` : fichiers du shell (lecture seule depuis `/usr/share/crazyfox/shell`) + relais de `/api/*` vers le socket de foxd ;
  - désactive tout ce qui est inutile (plugins, WebGL si non requis, accélération selon GPU détecté) ;
  - applique une **CSP stricte** : seul `crazyfox:` est autorisé, aucun accès réseau direct depuis le shell (sauf l'assistant qui passe par foxd).
- Démarré par labwc (`~/.config/labwc/autostart`) avec `foxd` en dépendance systemd.
- Redémarrage automatique en cas de plantage (unité systemd utilisateur, `Restart=on-failure`).

## 24. Annexes

### 24.1 Ressources
- Debian trixie - https://www.debian.org/releases/trixie/
- labwc - https://labwc.github.io/
- WebKitGTK - https://webkitgtk.org/
- gtk4-layer-shell - https://github.com/wmww/gtk4-layer-shell
- greetd - https://sr.ht/~kennylevinsen/greetd/
- fscrypt - https://github.com/google/fscrypt
- NetworkManager D-Bus API - https://networkmanager.dev/docs/api/latest/
- BlueZ D-Bus API - https://github.com/bluez/bluez/tree/master/doc
- logind D-Bus API - https://www.freedesktop.org/software/systemd/man/latest/org.freedesktop.login1.html
- Kiwix OPDS - https://wiki.kiwix.org/wiki/OPDS
- llama.cpp - https://github.com/ggml-org/llama.cpp
- RGAA 4.1 - https://accessibilite.numerique.gouv.fr/

### 24.2 Glossaire
| Terme | Définition |
|---|---|
| **Shell** | L'interface graphique principale (bureau, dock, lanceur, réglages) |
| **Compositeur** | Programme qui affiche et gère les fenêtres sous Wayland |
| **Layer-shell** | Protocole Wayland pour afficher des éléments « système » (dock, fond, verrouillage) |
| **D-Bus** | Bus de communication entre programmes Linux |
| **polkit** | Système qui autorise (ou non) une action privilégiée |
| **ZIM** | Format de fichier compressé contenant un site entier pour lecture hors ligne |
| **GGUF** | Format de fichier des modèles IA pour llama.cpp |
| **fscrypt** | Chiffrement natif de dossiers sur ext4 |
| **Preseed** | Fichier de réponses automatiques pour l'installeur Debian |
