# Décisions

> Décisions validées : ne pas les remettre en cause sans demande explicite. Extrait du plan de développement ([index](README.md)), numérotation des sections conservée.

## 23. Décisions

### 23.1 Validées
| # | Sujet | Décision |
|---|---|---|
| 1 | Matériel minimum | x86_64, 2 Go de RAM, pas de 32 bits |
| 2 | Navigateur | **Firefox** depuis le dépôt Mozilla, uBlock Origin préinstallé ; Chromium en option dans la logithèque (§ 3.4) |
| 3 | Recherche web de l'assistant | Instance **SearXNG** configurable (une par défaut, modifiable) |
| 4 | Installeur | v1 : debian-installer + preseed ; v2 : installeur web CrazyFox |
| 5 | Btrfs + instantanés | Phase 6, activé si disque ≥ 32 Go (§ 17.4) |
| 6 | Langage de foxshell | **C** (pas de Rust) |
| 7 | Hébergement | Site statique : `https://crazyfox.alchimiedupixel.fr/crazyfox-os/` (§ 17.5) |
| 8 | Licences | **GPL-3.0** pour le code, **CC BY-SA 4.0** pour la documentation et les visuels génériques - **sauf la mascotte** (§ 23.2) |
| 9 | Identité visuelle | Mascotte renard existante (§ 15.4), logo à dériver de la tête |
| 10 | Dépendances Debian | Jamais recompilées ni patchées, WebKitGTK compris : contournement côté CrazyFox s'il est simple et sûr, sinon on attend le correctif officiel et la fonction est signalée « instable » (2026-10-10, bug WebKit 270354) |
| 11 | Sources de l'assistant | Recherche faite par foxd avant la génération, extraits numérotés cités : les petits modèles n'appellent pas d'outils de façon fiable (§ 20, phase 5) |
| 12 | Mascotte au quotidien | Image fixe depuis la 0.2.15 (animation permanente trop coûteuse au repos) ; seul l'installeur garde le renard animé (§ 15.4) |

### 23.2 Licence de la mascotte
Les illustrations du renard sont la **propriété de leur auteur** : elles ne passent **pas** sous CC BY-SA.
- Paquet dédié `crazyfox-mascot`, avec son propre fichier de licence : **tous droits réservés**, redistribution autorisée uniquement au sein de CrazyFox, sans modification.
- Les sources (`.ai`, PNG pleine résolution) restent **hors du dépôt public** (dossier `_DEV/` exclu par `.gitignore`) ; seules les planches WebP générées sont livrées.
- Les forks du projet devront remplacer la mascotte (à préciser dans `dev/contribuer.md`).
- Le nom « CrazyFox » et le logo peuvent faire l'objet d'une politique de marque simple (usage libre pour parler du projet, pas pour une distribution dérivée).

### 23.3 Restant à définir
| Sujet | Proposition |
|---|---|
| Instance SearXNG par défaut | Choisir une instance publique fiable, ou en héberger une plus tard |
| Quota de bande passante de l'hébergement | À vérifier avant la publication de la première ISO |
