# Jeux

> Jeux proposés par la logithèque (catégorie « Jeux » du catalogue `catalog/apps.json`). Rien n'est ajouté à l'image : chaque jeu s'installe à la demande, depuis les dépôts Debian 13 ou Flathub.

## Principes

- **`/usr/games` dans le PATH** : Debian y installe les jeux. La session l'ajoute (`/usr/lib/environment.d/60-crazyfox-games.conf` pour foxd et ce qu'il lance, `crazyfox-session` pour labwc) ; sans cela, le menu masque les jeux (`TryExec` introuvable) et foxd ne peut pas les lancer (corrigé en 0.2.20, effectif à la session suivante).

- **Paquets Debian d'abord** (signés, mis à jour avec le système) ; Flatpak seulement quand Debian ne convient pas.
- **Tailles et mémoire mesurées** sur un système CrazyFox installé (`apt-get install --assume-no`, VM 2 Go) : `size_mb` et `min_ram_mb` du catalogue servent de garde-fous.
- **Une entrée par moteur partagé** : la logithèque désinstalle avec `apt remove --autoremove` ; deux entrées qui partagent un paquet se retireraient l'une l'autre.
- Données non libres acceptées quand Debian les distribue (section non-free, activée sur le système installé), jamais dans l'image.

## Catalogue (version 7, 12 octobre 2026)

| Jeu | Paquets | Taille | Mémoire | Notes |
|---|---|---|---|---|
| **Doom** | `chocolate-doom`, `doom-wad-shareware` (non-free), `freedoom` | 83 Mo | - | Moteur fidèle à l'original, léger (320×200 agrandi). Épisode 1 d'origine (shareware) et Freedoom (deux campagnes complètes, BSD). Trois lanceurs : Chocolate Doom, Freedoom 1, Freedoom 2 (Heretic, Hexen, Strife et Setup, livrés par le même paquet, sont masqués par foxd). Vérifié dans la VM : lancé par foxd (menu), plein écran sous labwc. |
| **Hedgewars** | `hedgewars` | 259 Mo | 1 Go | Clone libre de Worms (tour par tour, équipes de hérissons), traduit en français, jeu en réseau. OpenGL : lent en mode léger (sans GPU). Vérifié dans la VM : le menu s'ouvre, partie non testée. |
| **Steam** | Flatpak `com.valvesoftware.Steam` (Flathub) | ~2,1 Go | 4 Go | Client propriétaire. Le paquet Debian `steam-installer` (contrib) exige l'architecture i386 (multiarch), que la logithèque ne gère pas : le Flatpak embarque ses bibliothèques 32 bits (runtime freedesktop 26.08, Compat.i386, GL et GL32). Téléchargement d'environ 770 Mo, puis Steam se met à jour au premier lancement (~500 Mo de plus dans le dossier personnel). |
| **Epic Games Launcher** | `.deb` d'Epic (`deb-url`, version 0.96.1, préversion du 14 octobre 2026), avec `mesa-vulkan-drivers` | ~450 Mo | 4 Go | Client propriétaire en préversion (« Early Preview »), application Tauri : Debian 12 ou plus officiellement pris en charge. Paquet de 82 Mo sans script d'installation ni dépôt APT ; dépendances de trixie : `libwebkit2gtk-4.1-0` (une seconde version de WebKit, ~135 Mo avec JavaScriptCore), GTK 3, `libayatana-appindicator3-1`. Les jeux Windows passent par GE-Proton, téléchargé par le lanceur dans le dossier personnel ; Proton traduit Direct3D en Vulkan (DXVK, VKD3D) avec les pilotes du système, d'où `mesa-vulkan-drivers` (81 Mo, absent de CrazyFox jusque-là) dans `requires` : sans lui, un jeu Unity plantait à la création de l'affichage (« d3d12: could not create a DXGI factory », vu sur le PC de test). Ce paquet apporte aussi lavapipe (Vulkan calculé par le processeur) pour les puces sans Vulkan (Intel jusqu'à Sandy Bridge, HD 3000 du PC de test) : très lent, petits jeux seulement. Jeux 32 bits non pris en charge (pas de multiarch i386). Adresse fixe de la version (`content-download-egs.distro.on.epicgames.com/Builds/EGLv2/<version>/Linux/`), trouvée par `launcher-public-service-prod06.ol.epicgames.com/launcher/api/installer/download/EpicGamesLauncher-x86_64.deb` (redirection) ; chaque nouvelle version demande une nouvelle somme SHA-256 et un catalogue signé. Catalogue version 15. |

Pack « Jeux » (catalogue version 7) : Doom et Hedgewars. Steam n'y est pas : 2,1 Go, 4 Go de mémoire, client propriétaire ; il s'installe à part.

## Pourquoi Doom et pas Worms

Un jeu, c'est un moteur (le code) et des données (niveaux, images, sons) ; leurs licences peuvent différer.

- **Doom** (id Software, 1993) : le moteur est publié depuis 1997, sous GPL depuis 1999, d'où Chocolate Doom et les autres moteurs libres. Les données restent propriétaires, mais id autorise la redistribution gratuite de l'**épisode 1 shareware** : Debian le distribue (`doom-wad-shareware`, section non-free). Doom complet et Doom II restent payants ; Freedoom en remplace les données par des créations libres.
- **Worms** (Team17, 1995) et **Worms Armageddon** (1999) : code jamais publié, aucune version gratuite redistribuable (les démos d'époque n'ont pas de licence qui le permette), rien dans Debian, même en non-free. Worms Armageddon est toujours vendu (Steam, GOG) ; la communauté publie encore des mises à jour gratuites, réservées aux possesseurs du jeu. Sous CrazyFox, il se joue donc par Steam (Proton) ; Hedgewars, clone libre créé pour cela, est la version installable par apt.

## Écartés

- **Warmux** (`warmux`, 139 Mo) : autre clone de Worms, toujours dans Debian 13 mais plus développé depuis 2011 ; Hedgewars le remplace.
- **Worms Armageddon** (le vrai) : jeu commercial, sur Steam (version Windows, via Proton), voir plus haut.
- Autres moteurs Doom (`crispy-doom`, `dsda-doom`, `prboom-plus`) : plus de fonctions, mais Chocolate Doom suffit et reste le plus léger. Avec un `doom.wad` ou `doom2.wad` acheté, `game-data-packager` en fait un paquet Debian que Chocolate Doom trouve tout seul.

## À faire

- [x] Catalogue version 6 signé et publié avec la 0.2.19 (12 octobre 2026).
- [ ] Catalogue version 7 (pack « Jeux ») : à signer et publier.
- [ ] Tester une partie de Hedgewars et l'installation Flatpak de Steam sur le PC de test (GPU Intel HD 5500).
- [ ] Epic Games Launcher : installation par la logithèque, connexion, lancement d'un jeu gratuit sous labwc ; suivre les nouvelles versions de la préversion.
