# Logithèque et bibliothèque

> Catalogue d'applications et contenus hors ligne (ZIM). Extrait du plan de développement ([index](README.md)), numérotation des sections conservée.

## 10. Logithèque

### 10.1 Fonctionnement
1. foxd télécharge `catalog/apps.json` + sa signature (`apps.json.sig`, clé ed25519 intégrée au paquet `crazyfox-keyring`).
2. Vérification de la signature, mise en cache locale (fonctionne hors ligne avec la dernière version connue).
3. L'interface affiche les catégories, la taille, une capture et l'état (installé, mise à jour disponible).
4. L'installation passe par **foxd-helper** (polkit : mot de passe admin si l'utilisateur en a un).

### 10.2 Format du catalogue
```json
{
  "version": 3,
  "updated": "2026-10-09",
  "apps": [
    {
      "id": "libreoffice",
      "name": { "fr": "LibreOffice", "en": "LibreOffice" },
      "summary": { "fr": "Suite bureautique complète", "en": "Full office suite" },
      "category": "office",
      "icon": "icons/libreoffice.svg",
      "method": "apt",
      "packages": ["libreoffice-writer", "libreoffice-calc", "libreoffice-impress", "libreoffice-gtk3"],
      "l10n_packages": { "fr": ["libreoffice-l10n-fr", "hunspell-fr"] },
      "size_mb": 350,
      "min_ram_mb": 2048
    },
    {
      "id": "organicmaps",
      "method": "flatpak",
      "remote": "flathub",
      "ref": "app.organicmaps.desktop",
      "size_mb": 180
    },
    {
      "id": "veracrypt",
      "method": "deb-url",
      "url": "https://launchpad.net/veracrypt/…/veracrypt-<ver>-Debian-13-amd64.deb",
      "sha256": "…",
      "pgp_fingerprint": "…",
      "size_mb": 40
    }
  ]
}
```

### 10.3 Sélection initiale
| App | Catégorie | Méthode |
|---|---|---|
| Firefox | Internet | **apt, dépôt Mozilla** (préinstallé dans l'image, voir § 3.4) |
| Chromium | Internet | apt (Debian), optionnel |
| LibreOffice | Bureautique | apt |
| VLC | Multimédia | apt |
| Enregistreur d'écran (wf-recorder, pour Super+C et Super+Maj+C) | Multimédia | apt |
| Audacity | Multimédia | apt |
| GIMP | Graphisme | apt |
| KeePassXC | Sécurité | apt |
| VeraCrypt | Sécurité | .deb officiel signé |
| Organic Maps | Cartes | Flatpak (Flathub) |
| Doom, Hedgewars, Steam | Jeux | apt ; Steam : Flatpak (Flathub) - voir [jeux.md](jeux.md) |
| qBittorrent, Transmission (étiquette `torrent`, avec rsync et le client SSH pour l'utilitaire torrent) | Internet | apt |

**Suggestions pour plus tard** : Thunderbird, Inkscape, Shotwell, Evince/Papers (PDF), Calibre, Krita, OnlyOffice, Lollypop, GCompris (enfants), Tux Paint.

### 10.4 Packs
Installation en un clic de groupes d'apps : **« Essentiel »** (Firefox, LibreOffice, VLC, lecteur PDF), **« Créatif »**, **« Sécurité »**, **« École »**, **« Jeux »** (Doom, Hedgewars ; Steam à part, voir [jeux.md](jeux.md)).

### 10.5 Étiquettes
Champ facultatif `tags` d'une application : `torrent` désigne un client torrent. L'utilitaire torrent du shell (copie des torrents terminés vers un autre PC) n'apparaît dans le menu qu'avec l'un d'eux installé, et ces applications installent aussi `rsync` et `openssh-client`.

### 10.6 Garde-fous
- Avertissement si RAM ou espace disque insuffisant (`min_ram_mb`, `size_mb`).
- Flatpak installé **seulement** au premier besoin (évite ~200 Mo de runtime inutile).
- Journal d'installation consultable, annulation possible avant l'étape d'écriture.
- Désinstallation complète (0.2.28) : `apt-get purge --autoremove` (réglages système des paquets compris, données des comptes gardées) ; paquets `requires` d'une application `deb-url` absents avant elle notés dans `/var/lib/crazyfox/store-requires/<id>` et retirés avec elle, sauf si une autre application installée les a aussi apportés (apt les croit demandés par l'utilisateur) ; Flatpak : `flatpak uninstall --unused` ensuite (runtimes, pilotes GL). Restes connus hors de portée : fichiers créés par le script d'installation d'un paquet et oubliés à la purge (`/etc/kolibri/daemon.conf`), données des applications dans le dossier personnel (Epic : `~/.local/share/com.epicgames.eglv2`, Proton compris).

## 11. Contenus hors ligne (ZIM)

### 11.1 Source
- Catalogue officiel **OPDS Kiwix** : `https://library.kiwix.org/catalog/v2/entries?lang=fra&…`
- Filtres : langue, catégorie (Wikipédia, WikiHow, Wiktionnaire, Vikidia, Gutenberg, TED, Stack Exchange…), taille, avec ou sans images.
- **Sélections CrazyFox** (fichier signé `catalog/zim-selections.json`) :

| Sélection | Contenu (FR) | Taille indicative |
|---|---|---|
| **Découverte** | Wikipédia FR « top » sans images + Wiktionnaire FR | ~1-2 Go |
| **Pratique** | WikiHow FR + Wikivoyage FR | ~2-4 Go |
| **Jeunesse** | Vikidia FR | ~1 Go |
| **Encyclopédie complète** | Wikipédia FR sans images (« nopic ») | ~10-15 Go |
| **Encyclopédie complète illustrée** | Wikipédia FR « maxi » | ~35-40 Go |

*(Les tailles exactes sont lues dans le catalogue au moment du téléchargement.)*

### 11.2 Fonctionnement
- [x] Téléchargement avec reprise, vérification (somme SHA-256 du metalink), file d'attente, pause
- [x] Vérification de l'espace disque avant téléchargement
- [x] Stockage : `/var/lib/crazyfox/zim/` (partagé entre utilisateurs, groupe `users`)
- [x] `kiwix-serve` démarré **à la demande** derrière un relais local (port fixe par compte), bibliothèque générée automatiquement (`kiwix-manage`)
- [x] Lecture dans Firefox (le contenu des ZIM n'est jamais chargé dans le shell : sécurité de l'API locale)
- [x] Recherche dans le lanceur : titres et plein texte des ZIM installés
- [x] Mises à jour des ZIM signalées quand une nouvelle version existe
- [x] Import d'un fichier `.zim` depuis une clé USB (salles de classe, zones sans réseau)
