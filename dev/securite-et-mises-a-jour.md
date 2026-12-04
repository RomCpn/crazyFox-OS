# Sécurité et mises à jour

> Sécurité, vie privée, paquets, dépôt APT et hébergement. Extrait du plan de développement ([index](README.md)), numérotation des sections conservée.

## 16. Sécurité et vie privée

| Sujet | Mesure |
|---|---|
| Accès au démon | Socket Unix privé, aucun port TCP local, shell isolé par CSP |
| Privilèges | `foxd-helper` avec liste fermée d'actions, chaque action protégée par polkit |
| Paquets et catalogue | Dépôt APT signé GPG, catalogues signés ed25519, téléchargements vérifiés SHA-256 |
| Données utilisateur | Chiffrement fscrypt optionnel, historique de l'assistant dans le dossier perso |
| Réseau | Pare-feu `nftables` depuis la 0.2.22 (`crazyfox-firewall.service`, table `inet crazyfox`, chargé avant le réseau, aussi en live) : tout ce qui entre est bloqué, sauf les réponses aux connexions de l'ordinateur, le trafic local, ICMP (IPv6), les réponses DHCP, mDNS (imprimantes réseau, Avahi), le port 22 quand SSH est activé, et le port des pairs des clients torrent de la logithèque (51413 TCP/UDP et 6771 UDP, seulement si Transmission ou qBittorrent est installé ; foxd règle qBittorrent sur 51413 avant son premier lancement, sinon il tire un port au hasard) ; foxd-helper recharge les règles d'un bloc (`reload`) après un changement de SSH et après chaque opération de la logithèque. Ce qui sort n'est pas filtré : les VPN (OpenVPN, WireGuard, ouverts depuis l'ordinateur) passent par leurs réponses. Exception depuis la 0.2.24 : tant qu'un VPN OpenVPN dont l'option « Empêcher les fuites » est cochée (marquée par `ipv6.method=disabled` sur la connexion) est actif, le script NetworkManager `/usr/lib/NetworkManager/dispatcher.d/90-crazyfox-vpn` charge la table `inet crazyfox_vpn` : IPv6 rejeté en sortie, sauf boucle locale, lien local et multidiffusion (rejet immédiat, les applications repassent en IPv4) ; la table disparaît à la déconnexion. Le VPN a aussi la priorité DNS -1 (seuls ses serveurs DNS). Vérifié avec CyberGhost (VPN sans IPv6) : sans l'option, l'adresse IPv6 réelle sortait en clair et le DNS IPv6 de la box restait utilisé. Avant la 0.2.22, cette ligne décrivait un projet : aucun pare-feu n'était en place. Vérifié dans la VM (« extérieur » simulé par un espace réseau séparé) : service de test injoignable (joignable sans pare-feu), SSH joignable seulement activé, réseau, DNS et apt normaux après redémarrage ; WireGuard importé dans NetworkManager : tunnel et trafic dans les deux sens (un tunnel muet plus de 2 min ne reçoit plus le premier paquet du serveur : sans effet avec PersistentKeepalive) ; qBittorrent écoute sur 51413 et y est joignable, port fermé après le retrait des clients. OpenVPN : fichier .ovpn (certificats inclus) importé et connecté par foxd comme depuis les Réglages, serveur de test en UDP et en TCP : données dans le tunnel avec le pare-feu actif (en TCP, après la reconnexion d'OpenVPN) |
| Mises à jour de sécurité | `unattended-upgrades` actif pour `trixie-security` |
| Accès à distance | SSH désactivé par défaut, serveur absent tant qu'on ne l'active pas (Réglages > Comptes, 0.2.22) ; installé à la première activation ; administrateurs (groupe `sudo`) avec mot de passe seulement, ni root ni mot de passe vide, 3 essais par connexion (`/etc/ssh/sshd_config.d/crazyfox.conf`, livré avant le serveur) ; jamais en live. Vérifié dans la VM : administrateur accepté ; compte standard, administrateur sans mot de passe et root refusés ; activation, désactivation et réactivation |
| Télémétrie | **Aucune**. Accès réseau uniquement pour : mises à jour, catalogues, téléchargements demandés, recherches demandées |
| Navigateur | Firefox avec réglages de confidentialité par défaut (bloqueur de pistage strict) |
| Démarrage | Secure Boot pris en charge via le shim signé de Debian (v2 si problème sur vieux UEFI) |

## 17. Mises à jour

### 17.1 Debian
- `unattended-upgrades` : correctifs de sécurité installés automatiquement en arrière-plan (interrupteur de Réglages > Mises à jour). Seulement ceux de Debian (origines `Debian-Security`, `/etc/apt/apt.conf.d/51crazyfox-unattended-upgrades`, depuis la 0.2.20) : la configuration de Debian y ajoutait les mises à jour de version mineure ; celles-ci, Firefox (Mozilla) et CrazyFox attendent « Tout installer ».
- Recherche : par foxd à chaque démarrage (3 min après la fin du démarrage du système, 10 min d'attente au plus, dès qu'une connexion est disponible, jamais en live), puis toutes les 6 heures si l'ordinateur reste allumé, en plus d'`apt-daily` ; même avec les correctifs automatiques coupés (l'interrupteur ne règle que leur installation, depuis la 0.2.20). Date de la dernière recherche réussie : `/var/lib/crazyfox/updates-checked` (foxd-helper) ou `/var/lib/apt/periodic/update-stamp` (apt-daily), jamais `pkgcache.bin`, que toute lecture d'apt en root réécrit. Chaque étape est notée dans `journalctl --user -t foxd`. Action polkit « session » : sans mot de passe, même pour un compte standard (comme PackageKit) ; installer reste sous l'action « système ».
- Autres mises à jour : notification (dès la fin de la recherche) + bouton « Mettre à jour » dans Réglages → Mises à jour, avec journal détaillé et estimation de taille.
- Option : « installer à l'extinction » (aucune attente pendant l'utilisation).

### 17.2 CrazyFox
- Tout CrazyFox est **empaqueté en .deb** :

| Paquet | Contenu |
|---|---|
| `crazyfox-shell` | Interface web |
| `crazyfox-daemon` | foxd + foxd-helper + règles polkit |
| `crazyfox-host` | foxshell |
| `crazyfox-theme` | Fonds d'écran, icônes, thème GTK, police |
| `crazyfox-defaults` | Configs par défaut (labwc, greetd, logind, zram, nftables…) |
| `crazyfox-keyring` | Clés de signature (APT et catalogues) |
| `crazyfox-mascot` | Image du renard (licence propre, § 23.2) |
| `crazyfox-desktop` | Méta-paquet qui tire tout le reste |

- **Dépôt APT CrazyFox** signé, généré avec **aptly** puis publié sur l'hébergement statique (§ 17.5).
- Canaux : `stable`, `beta` (opt-in dans les réglages).
- Une seule mise à jour (`apt`) met à jour Debian **et** CrazyFox.
- Changements de version majeure (ex. passage à Debian 14) : assistant dédié, avec sauvegarde préalable.

### 17.3 Images
- ISO complète publiée à chaque version (installation neuve, réparation), avec sommes SHA-256 signées.

### 17.4 Retour arrière : Btrfs + instantanés (option, phase 6)
- Racine en **Btrfs + snapper** : instantané automatique avant chaque mise à jour, entrée « restaurer » dans GRUB (`grub-btrfs`).
- Dossier perso sur partition **ext4 séparée** (compatible fscrypt).

**Bilan :**

| Avantages | Inconvénients |
|---|---|
| Retour arrière en un clic après une mise à jour ratée | Incompatible avec fscrypt → oblige à séparer `/home` en ext4 |
| Compression zstd transparente : ~30-40 % d'espace gagné, et lecture **plus rapide** sur un vieux disque dur | Légèrement plus de CPU et d'écritures |
| Instantanés quasi gratuits en espace disque | Moins familier en cas de réparation manuelle |
| | Les instantanés s'accumulent : il faut un nettoyage automatique |

**Décision** : utile, mais **pas indispensable pour la v1** - le dépôt APT + l'ISO de réparation suffisent au départ. On l'ajoute en phase 6, **activé par défaut si le disque fait 32 Go ou plus**, ext4 simple sinon. On garde au maximum 5 instantanés.

### 17.5 Hébergement
Tout ce que CrazyFox publie est **statique** : un hébergement web classique suffit, sans logiciel serveur particulier.

URL de base : `https://crazyfox.alchimiedupixel.fr/crazyfox-os/`

```
crazyfox-os/
├── apt/                      # dépôt APT (généré par aptly, publié par rsync)
│   ├── dists/stable/ …
│   ├── dists/beta/ …
│   ├── pool/ …
│   └── crazyfox-archive-keyring.gpg
├── catalog/
│   ├── apps.json             + apps.json.sig
│   ├── zim-selections.json   + zim-selections.json.sig
│   └── icons/
├── iso/
│   ├── crazyfox-1.0-amd64.iso
│   ├── SHA256SUMS            + SHA256SUMS.sig
│   └── latest.json           # version courante, lue par le site et l'OS
├── site.json                 # données de la page (version, ISO, nouveautés, catalogues, langues, accessibilité),
│                             #   régénéré à chaque publication par tools/site-index.mjs ; repris par le futur site
├── index.html                # page fixe (packaging/site/index.html) qui lit site.json, envoyée une fois
└── logo.png, logo@2x.png
```

Points d'attention :
- **Chemins en minuscules** (`crazyfox-os` plutôt que `crazyFoxOS`) : les URL d'APT sont sensibles à la casse, on évite les erreurs de saisie.
- **HTTPS obligatoire** + signature GPG/ed25519 de tout ce qui est téléchargé : même si l'hébergement était compromis, un fichier modifié serait refusé.
- **Bande passante** : l'ISO (~700 Mo) est le seul fichier lourd. Vérifier le quota de l'hébergement ; si besoin, ajouter un miroir (SourceForge, GitHub Releases ou un CDN) déclaré dans `latest.json`.
- Les ZIM (Kiwix) et les modèles IA (Hugging Face) sont téléchargés **directement chez leurs éditeurs** : ils ne passent pas par notre hébergement.
- Publication par un script `tools/publish.sh` (rsync/SFTP), lancé à la main ou par la CI.
