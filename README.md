# CrazyFox

[![Site officiel](https://img.shields.io/badge/site-crazyfox--os-B8400A)](https://crazyfox.alchimiedupixel.fr/crazyfox-os/)
[![Basé sur Debian 13 trixie](https://img.shields.io/badge/Debian-13%20trixie-A81D33?logo=debian&logoColor=white)](https://www.debian.org/releases/trixie/)
[![Licence GPL-3.0 ou ultérieure](https://img.shields.io/badge/licence-GPL--3.0--or--later-blue)](LICENSE)
[![Accessibilité : RGAA 4.1 et WCAG 2.2, niveau AA visé, audit publié](https://img.shields.io/badge/RGAA%204.1%20%2F%20WCAG%202.2-AA%20vis%C3%A9-2E7D32)](dev/audit-rgaa.md)
[![Langues : français, anglais, espagnol](https://img.shields.io/badge/langues-fran%C3%A7ais%20%7C%20anglais%20%7C%20espagnol-555)](docs/reglages.md)
[![Écrit en Go, JavaScript et C](https://img.shields.io/badge/code-Go%20%7C%20JavaScript%20%7C%20C-007D9C)](dev/architecture.md)

**Un système léger, simple et beau pour redonner vie aux vieux ordinateurs.**

CrazyFox est basé sur Debian 13 « trixie ». Il fonctionne avec 2 Go de mémoire et un disque dur classique,
se règle entièrement sans terminal et garde tout sur l'ordinateur : pas de télémétrie, pas de compte en ligne.

**Site officiel et téléchargement : <https://crazyfox.alchimiedupixel.fr/crazyfox-os/>**

## Ce qu'il propose

- **Prêt à l'emploi** : Firefox, gestionnaire de fichiers, visionneuse d'images, notes, agenda, calculatrice et petits outils.
- **Logithèque** : des applications vérifiées installables en un clic (LibreOffice, VLC, GIMP, Steam…), en packs ou une par une.
- **Bibliothèque hors ligne** : Wikipédia, Wiktionnaire, WikiHow, Vikidia et des cours (Kolibri), lisibles sans Internet.
- **Assistant IA local** : il répond sans envoyer vos questions sur Internet et cite ses sources (bibliothèque, vos documents, Wikipédia).
- **Accessible** : lecteur d'écran Orca dès le menu de démarrage, voix naturelles, loupe, contraste élevé, texte jusqu'à 200 %, tout au clavier.
- **Tranquille** : mises à jour de Debian et de CrazyFox en un clic, correctifs de sécurité automatiques, sauvegarde sur clé USB,
  dossier personnel chiffré en option, pare-feu actif.
- **Pensé pour les vieux PC** : rien ne tourne sans raison, protection contre la mémoire saturée, bilan de l'ordinateur avec conseils.

## Essayer et installer

1. Téléchargez l'image sur le [site officiel](https://crazyfox.alchimiedupixel.fr/crazyfox-os/).
2. Copiez-la sur une clé USB de 4 Go ou plus avec balenaEtcher, ou Rufus en mode DD.
3. Démarrez sur la clé : CrazyFox s'essaie sans rien installer.
4. « Installer CrazyFox » sur le bureau : seul le choix du disque est demandé ; le nom et le mot de passe se choisissent au premier démarrage.

Minimum : processeur 64 bits (x86_64), 2 Go de mémoire, 16 Go de disque. Détails dans [Installer CrazyFox](docs/installer.md).

## Documentation

| | |
|---|---|
| [docs/](docs/README.md) | **Guide utilisateur** : installation, premiers pas, réglages, applications, accessibilité, sécurité, aide |
| [dev/](dev/README.md) | **Développement** : plan, architecture, décisions, feuille de route, [comment contribuer](dev/contribuer.md) |

## Développer

Prérequis : Go ≥ 1.23, Node ≥ 20.

```sh
make dev    # interface et démon simulé sur http://127.0.0.1:7777
make test   # traductions, contrastes, tests JS et Go
```

VM de test, paquets, ISO et publication : [dev/contribuer.md](dev/contribuer.md).

| Dossier | Contenu |
|---|---|
| `shell/` | Interface web (HTML, CSS, JS, sans étape de build) et traductions |
| `foxd/` | Démon de session en Go et actions système |
| `foxshell/` | Hôte natif en C (GTK 4, WebKitGTK 6) |
| `catalog/` | Catalogues signés : applications, contenus hors ligne, modèles de l'assistant |
| `image/` | Configuration de session, VM de test, ISO |
| `debian/`, `packaging/` | Paquets Debian, dépôt APT, site |
| `tools/`, `tests/` | Outils de dev et tests |

## Licences

- Code : GPL-3.0-or-later (voir [LICENSE](LICENSE)).
- Documentation et visuels génériques : CC BY-SA 4.0.
- **Mascotte (le renard)** : tous droits réservés, voir `shell/assets/fox/LICENSE`. Un fork doit la remplacer.
