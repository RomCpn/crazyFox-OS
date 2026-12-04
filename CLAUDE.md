# CrazyFox

OS léger pour redonner vie aux vieux PC : Debian 13 trixie, labwc, interface web (HTML/CSS/JS) affichée
par WebKitGTK. Cible minimale : x86_64, 2 Go de RAM, disque dur (HDD). Plan et décisions : `dev/README.md` (index de `dev/`) ; documentation utilisateur : `docs/`.

## Carte du dépôt

- `shell/` : interface web, modules ES sans build ; `shell/i18n/` : traductions fr et en
- `foxd/` : démon Go (`cmd/foxd`), actions root (`cmd/foxd-helper`), `internal/modules/<module>/`
- `foxshell/` : hôte natif en C (GTK 4, WebKitGTK 6, gtk4-layer-shell, meson)
- `catalog/` : catalogues signés (ed25519) ; `ai/prompts/` : consignes de l'assistant
- `image/` : configuration de session, VM de test (`image/qemu/`), ISO (`image/iso/`)
- `debian/`, `packaging/` : paquets .deb, dépôt APT, site ; `tools/` : outils de dev (Node)
- `dev/` : plan, décisions, feuille de route, audit, guide du contributeur (`dev/contribuer.md`) ; `docs/` : guide utilisateur
- `_DEV/` (privé, hors Git) : mascotte, audits, rapports de diagnostic ; `keys/` : clés, jamais dans Git ; `EN-COURS.md` : hors Git

## Commandes

- `make dev` : shell + foxd simulé sur http://127.0.0.1:7777 (`/?surface=settings`, `dock`, `store`…)
- `make test` : i18n, contrastes, tests JS, `go vet` et `go test` (environ 3 s, lancé par un hook en fin de tâche)
- `sh image/qemu/vm.sh up|deploy|shot|ssh` : VM de test (vrai système, Orca, matériel simulé)
- `sh packaging/build-debs.sh`, `sh image/iso/build.sh`, `sh image/iso/test.sh live|install|boot` : paquets et ISO

## Règles pour tout le projet

- Répondre en français. Dans tout texte produit (interface, docs, changelog, site), tiret simple « - », jamais de tiret long.
- Commits : une seule ligne courte en français, sans `Co-Authored-By` ni autre attribution.
  Ne commiter que sur demande.
- Tout changement visible par l'utilisateur : entrée dans `debian/changelog`, version en cours, phrases
  destinées aux utilisateurs (voir les entrées existantes).
- Un lot de travail qui avance : cocher ou compléter `dev/fonctionnalites.md` ou `dev/feuille-de-route.md`.
- Fonction visible ajoutée ou changée : mettre à jour la page concernée de `docs/` (guide utilisateur).
- Légèreté d'abord : pas de scrutation périodique quand un événement existe (D-Bus, udev, `pactl subscribe`),
  pas de travail au repos, pas de dépendance nouvelle sans accord. Penser au disque dur lent.
- Accessibilité RGAA 4.1 / WCAG 2.2 AA non négociable : clavier, focus visible, Orca, contrastes.
- Ne jamais recompiler ni patcher un paquet Debian (WebKitGTK compris) : décision 10 de `dev/decisions.md`.
- Les décisions de `dev/decisions.md` sont tranchées : ne pas les remettre en cause sans demande.
- Mascotte : les sources de `_DEV/fox/` sont tous droits réservés, hors licence libre ; ne jamais les copier
  dans le dépôt (seules les images générées par `tools/` sont livrées).
- Publication (`packaging/publish-site.sh`, envoi sur le serveur) et signature des catalogues : seulement sur demande.

## Documentation à lire selon la tâche

Ne lire que le fichier utile (pas tout `dev/`) :

- shell, i18n, thèmes : `dev/shell.md` ; accessibilité : `dev/accessibilite.md`, `dev/audit-rgaa.md`
- foxd et API : `dev/foxd.md` ; architecture, foxshell, paquets du système : `dev/architecture.md`
- logithèque, ZIM : `dev/logitheque-et-bibliotheque.md` ; jeux du catalogue : `dev/jeux.md` ; assistant : `dev/assistant.md`
- ISO, installeur : `dev/image-et-installation.md` ; sécurité, mises à jour, site : `dev/securite-et-mises-a-jour.md`
- état d'avancement, mesures, risques : `dev/feuille-de-route.md` ; budgets : `dev/vision.md`

Des règles propres à chaque dossier sont dans `.claude/rules/` (chargées automatiquement).
