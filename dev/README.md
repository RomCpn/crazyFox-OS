# CrazyFox - Développement

> Plan de développement, choix techniques et état d'avancement. Pour utiliser CrazyFox, voir plutôt
> la [documentation](../docs/README.md) et le [site officiel](https://crazyfox.alchimiedupixel.fr/crazyfox-os/).

- **Commencer** : [contribuer.md](contribuer.md) (développer l'interface, VM de test, paquets, ISO, publication)
- **Statut** : décisions principales validées ([decisions.md](decisions.md))
- **Version et changelog** : première entrée de [`debian/changelog`](../debian/changelog)

## Plan de développement

Les sections gardent leur numéro : un renvoi « § 9.4 » se trouve dans le fichier de la ligne 9.

| § | Sujet | Fichier |
|---|---|---|
| 1-2 | Vision, matériel cible, budgets de performance | [vision.md](vision.md) |
| 3-5, 8, 24 | Choix techniques, architecture, système de base, hôte foxshell, ressources, glossaire | [architecture.md](architecture.md) |
| 6, 13, 15 | Interface web (shell), i18n, thèmes et mascotte | [shell.md](shell.md) |
| 7 | Démon foxd | [foxd.md](foxd.md) |
| 9 | Fonctionnalités détaillées (cases à cocher) | [fonctionnalites.md](fonctionnalites.md) |
| 10-11 | Logithèque et contenus hors ligne (ZIM) | [logitheque-et-bibliotheque.md](logitheque-et-bibliotheque.md) |
| - | Jeux du catalogue (Doom, Hedgewars, Steam) | [jeux.md](jeux.md) |
| 12 | Assistant IA local | [assistant.md](assistant.md) |
| 14 | Accessibilité (RGAA) ; audit : [audit-rgaa.md](audit-rgaa.md) | [accessibilite.md](accessibilite.md) |
| 16-17 | Sécurité, vie privée, mises à jour, hébergement | [securite-et-mises-a-jour.md](securite-et-mises-a-jour.md) |
| 18 | Construction de l'image et installation | [image-et-installation.md](image-et-installation.md) |
| 19 | Organisation du dépôt | ci-dessous |
| 20-22 | Feuille de route, tests et qualité, risques | [feuille-de-route.md](feuille-de-route.md) |
| 23 | Décisions | [decisions.md](decisions.md) |

## 19. Organisation du dépôt

| Dossier | Contenu |
|---|---|
| `shell/` | Interface web (bureau, barre des tâches, Réglages, logithèque, bibliothèque, assistant…), sans étape de build ; `shell/i18n/` : traductions |
| `foxd/` | Démon de session en Go (`cmd/foxd`), actions système root (`cmd/foxd-helper`), signature des catalogues (`cmd/sign-catalog`) |
| `foxshell/` | Hôte natif en C (GTK 4, WebKitGTK 6, gtk4-layer-shell) |
| `catalog/` | Catalogues signés : applications, sélections de contenus hors ligne, modèles de l'assistant |
| `ai/prompts/` | Consignes de l'assistant, une par langue |
| `image/` | Configuration de session (labwc, greetd, systemd), VM de test (`image/qemu/`), ISO (`image/iso/`) |
| `debian/` | Empaquetage Debian ; `debian/changelog` porte la version |
| `packaging/` | Construction des paquets `.deb`, du dépôt APT et du dossier du site |
| `tools/` | Outils de dev : image du renard, identité visuelle, page du site, contrôle des traductions et des contrastes |
| `tests/` | Tests unitaires du shell |
| `third_party/` | Composants tiers embarqués (thème adw-gtk3) |
| `docs/` | Documentation pour les utilisateurs |
| `dev/` | Ce dossier : plan, décisions, feuille de route, audit |

Hors Git :

- `_DEV/` : sources privées (mascotte `.ai`/PNG, logos, audits, rapports de diagnostic) ;
- `keys/` : clés privées de signature (dépôt APT et catalogues) ; `.vm/` : disques et captures des VM de test ;
- `build/` : paquets, ISO et dossier du site construits.

`CLAUDE.md` et `.claude/` contiennent les consignes de développement pour Claude Code (règles par dossier, hooks).

**Gestion de version** : Git, branche `main`, version et changelog dans `debian/changelog`.
