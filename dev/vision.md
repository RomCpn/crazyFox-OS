# Vision et budgets

> Objectifs du projet, matériel visé et budgets de performance. Extrait du plan de développement ([index](README.md)), numérotation des sections conservée.

## 1. Vision et objectifs

### 1.1 Vision
Un système d'exploitation **prêt à l'emploi**, **très léger** et **beau**, qui permet à n'importe qui de réutiliser un vieil ordinateur pour :
- naviguer sur le web, faire de la bureautique, écouter et voir des médias ;
- accéder à **beaucoup de contenu hors ligne** (Wikipédia, WikiHow, dictionnaires…) ;
- poser des questions à un **assistant IA local**, sans cloud.

### 1.2 Principes directeurs
| Principe | Traduction concrète |
|---|---|
| **Léger** | RAM au bureau < 450 Mo, ISO < 800 Mo, rien qui tourne sans raison |
| **Simple** | Tout se règle depuis une seule interface, sans terminal |
| **Beau** | Interface aérée, cohérente, animations sobres, thèmes clair/sombre |
| **Modifiable** | Toute l'interface est en HTML/CSS/JS, sans étape de compilation |
| **Accessible** | Conformité RGAA 4.1 / WCAG 2.2 AA visée |
| **Multilingue** | Ajouter une langue = ajouter un fichier JSON |
| **Respectueux** | Aucune télémétrie, tout est local par défaut, accès réseau sur demande |
| **Durable** | Base Debian stable, mises à jour simples et sûres |

### 1.3 Hors périmètre (v1)
- Prise en charge des processeurs 32 bits et ARM.
- Jeux, environnement de développement, serveur.
- Synchronisation cloud et comptes en ligne.
- Multi-écran avancé (pris en charge simplement, sans réglages fins).

## 2. Matériel cible et budgets de performance

### 2.1 Configurations cibles
| Profil | CPU | RAM | Stockage | Assistant IA |
|---|---|---|---|---|
| **Minimum** | x86_64 (≈ 2008+) | 2 Go | 16 Go (HDD accepté) | Non |
| **Recommandé** | x86_64 avec SSE4.2 | 4 Go | 32 Go SSD | Petit modèle (0.8B-2B) |
| **Confort** | x86_64 avec AVX2 (≈ 2013+) | 8 Go+ | 64 Go SSD | Qwen3.5-4B Q4_K_M |

> ⚠️ Debian trixie ne fournit plus d'installation 32 bits (i386). Les machines 32 bits uniquement sont hors cible.

### 2.2 Budgets à respecter (mesurés en intégration continue sur la VM de référence)
| Mesure | Objectif | Limite à ne pas dépasser |
|---|---|---|
| RAM utilisée au bureau, aucune app ouverte | 350 Mo | 450 Mo |
| Démarrage (GRUB → bureau, SSD) | 12 s | 20 s |
| Démarrage (GRUB → bureau, HDD) | 30 s | 45 s |
| Ouverture du panneau Réglages | < 150 ms | 300 ms |
| Ouverture du lanceur d'applications | < 80 ms | 150 ms |
| Taille de l'ISO | 650 Mo | 800 Mo |
| Système installé (sans apps optionnelles) | 2 Go | 2,5 Go |
| Poids total JS du shell (non compressé) | < 150 ko | 250 ko |
| Poids total CSS du shell | < 40 ko | 60 ko |

### 2.3 Répartition prévue de la RAM au repos
| Élément | Estimation |
|---|---|
| Noyau + systemd + journald + udev | ~80 Mo |
| NetworkManager, BlueZ, PipeWire/WirePlumber, CUPS (à la demande) | ~50 Mo |
| labwc (compositeur) | ~20 Mo |
| foxshell (WebKitGTK : dock + bureau) | ~120-160 Mo |
| foxd | ~15 Mo |
| **Total** | **~300-330 Mo** |
