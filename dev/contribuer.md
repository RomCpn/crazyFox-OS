# Contribuer à CrazyFox

> Développer, tester, construire et publier. Plan et décisions : [README.md](README.md).

## Développer l'interface dans un navigateur

Prérequis : Go ≥ 1.23, Node ≥ 20.

```sh
make dev
```

Ouvrir ensuite <http://127.0.0.1:7777/>. Le matériel est simulé (`foxd --mock`) : la batterie
se décharge et se recharge, le volume est fictif. Chaque surface peut aussi s'ouvrir seule :
`/?surface=dock`, `/?surface=settings`, `/?surface=store`, `/?surface=library`, `/?surface=assistant`,
`/?surface=welcome`, `/?surface=launcher`, `/?surface=control-center`, `/?surface=desktop`.
La logithèque, la bibliothèque et l'assistant sont simulés aussi (installations, téléchargements et réponses fictifs).

## Vérifications

```sh
make test   # traductions, contrastes RGAA, tests JS, go vet et go test
```

Accessibilité : audit RGAA, méthode et plan d'action dans [audit-rgaa.md](audit-rgaa.md) ;
`cd tools && npm run a11y` relance les analyses automatiques (avec `make dev` lancé).

## Tester sur une vraie session CrazyFox

VM Debian trixie dans Docker (QEMU, KVM), avec Orca et du matériel simulé :

```sh
sh image/qemu/vm.sh up       # 1er lancement : téléchargement et installation (environ 10 min)
sh image/qemu/vm.sh deploy   # recopie le code dans la VM, recompile, relance la session
sh image/qemu/vm.sh shot     # capture d'écran → .vm/shots/
sh image/qemu/vm.sh ssh      # shell dans la VM
```

Toutes les commandes sont en tête de `image/qemu/vm.sh` ; autres options dans
[image/dev-vm/README.md](../image/dev-vm/README.md).

## Paquets et ISO

Tout se construit dans Docker (aucun outil à installer sur la machine) :

```sh
./packaging/build-debs.sh          # paquets CrazyFox → build/debs/
./packaging/build-llama.sh         # crazyfox-llama (llama.cpp) → build/debs/
./image/iso/build.sh               # ISO live et installeur → build/iso/ (reconstruit les paquets si le logo ou les fonds ont changé)
```

La version vient de la première ligne de `debian/changelog` : ajouter une entrée avant de construire une nouvelle version.

`CRAZYFOX_TEST_FILES=1 ./image/iso/build.sh` ajoute des fichiers personnels de test (`_DEV/fd_ecran.jpg` dans Images,
`_DEV/wifi.txt` dans Téléchargements). Une telle ISO porte le témoin `*.iso.test-files` et **ne doit jamais être publiée**.

Tester l'ISO dans QEMU (écran : <http://localhost:6081/vnc.html?autoconnect=1&resize=scale>) :

```sh
sh image/iso/test.sh live              # session live (connexion automatique, mot de passe « live »)
sh image/iso/test.sh install           # installation automatique avec réseau et SSH (compte crazyfox / crazyfox)
sh image/iso/test.sh install offline   # installation telle qu'un utilisateur la fait : sans réseau, compte choisi dans l'accueil
sh image/iso/test.sh installer "…"     # installeur interactif, avec des paramètres de démarrage à essayer
sh image/iso/test.sh boot              # démarre le système installé
sh image/iso/test.sh ssh 'commande'    # commande dans le système installé (installation avec SSH seulement)
sh image/iso/test.sh shot              # capture d'écran → .vm/iso/
sh image/iso/test.sh click 640 400     # clic souris (move X Y : survol)
sh image/iso/test.sh down              # arrête la VM (le disque reste pour un autre « boot »)
sh image/iso/test.sh clean             # arrête la VM et supprime le disque de test (à la fin des essais)
python3 image/iso/keys.py fr 'texte\n' # taper au clavier dans la VM (fr, us ou raw)
```

En UEFI : `UEFI=1`. La VM est en AZERTY, mais `sendkey` envoie des touches QWERTY physiques ;
`image/iso/keys.py fr` fait la conversion.

Dans le live, « Installer CrazyFox » (bureau, menu) démarre l'installeur de la clé sans repasser par le BIOS (kexec,
foxd-helper `StartInstaller`). L'installeur ne pose aucune question à part le disque : le compte provisoire `crazyfox`
s'ouvre au premier démarrage et l'accueil fait choisir le nom et le mot de passe (l'installeur Debian ne sait taper
qu'en QWERTY).

## Catalogues signés

Après toute modification de `catalog/*.json` :

```sh
cd foxd && go run ./cmd/sign-catalog -key ../keys/catalog-ed25519.key ../catalog/*.json
```

## Publier sur le site

```sh
./packaging/build-debs.sh
./image/iso/build.sh                 # ISO propre, sans fichiers de test
./packaging/publish-site.sh          # → build/site/crazyfox-os/
```

`build/site/crazyfox-os/` contient le dépôt APT signé (`apt/`, reconstruit de zéro), les catalogues signés (`catalog/`),
l'ISO et son `SHA256SUMS` (`iso/`, jamais une ISO de test) et la page d'accueil (`index.html`, générée par
`tools/site-index.mjs` : présentation, téléchargement, nouveautés du changelog, contenu des catalogues). Remplacer **tout**
le dossier `crazyfox-os/` sur <https://crazyfox.alchimiedupixel.fr/> (des fichiers d'un ancien dépôt casseraient la
signature), puis vérifier les fichiers en ligne octet par octet, ISO comprise (un envoi interrompu ne se voit qu'ainsi).

Les ordinateurs installés lisent ce dépôt (`/etc/apt/sources.list.d/crazyfox.sources`, posé à l'installation) :
Réglages > Mises à jour propose la nouvelle version, puis un redémarrage.

La clé de signature du dépôt (GPG) et celle des catalogues (`keys/catalog-ed25519.key`) sont hors Git, dans `keys/` :
à sauvegarder hors de cette machine.

## Publier le code source (dépôt public)

L'historique de `main` reste privé (adresses et noms de machines personnels) : les dépôts publics (GitHub, Codeberg)
ne reçoivent que la branche locale `public`, où chaque publication est **un** commit, signé `RomCpn` avec l'adresse
noreply de GitHub. Chaque remote est déclaré une fois dans la config Git locale :

```sh
git config --add crazyfox.public-remote github           # dépôt public de référence (le premier déclaré)
git config --add crazyfox.public-remote codeberg-public  # autre dépôt public, même branche
git config --add crazyfox.private-remote codeberg        # dépôt privé : main et tout son historique
```

```sh
sh packaging/release-public.sh --dry-run   # vérifie l'arbre de HEAD, ne crée rien
sh packaging/release-public.sh             # pose le commit sur la branche public, sans pousser
sh packaging/release-public.sh --push      # puis pousse public vers chaque dépôt public
```

Le script part du dernier commit (pas des modifications en cours), lit `main` du premier dépôt public pour en faire
le parent, et refuse d'écraser une publication pas encore poussée (`--push` la pousse telle quelle). Il refuse aussi
un arbre qui contient des fichiers privés (`_DEV/`, `keys/`, `EN-COURS.md`…) ou une information de la liste privée
`_DEV/depot-public-interdits.txt` (une expression par ligne ; hors Git, car elle les révélerait). Il active
`packaging/git-hooks/pre-push` : vers un dépôt public, seule la branche `public` part, avec l'identité publique ;
un remote GitHub ou Codeberg déclaré ni public ni privé est refusé.

## Identité visuelle

Sources (privées) dans `_DEV/interface/` : `default-light.jpg`, `default-dark.jpg` (fonds par défaut, 1280×800),
`logo.png` et `logo@2x.png` (page du site). `tools/branding.mjs` en tire les fonds WebP du shell et le fond de l'écran
de démarrage Plymouth ; il est lancé par `build-debs.sh` et `build.sh`. Remplacer une image suffit : la prochaine
construction la reprend.

## Ajouter une langue

Copier `shell/i18n/en.json` en `shell/i18n/<code>.json`, traduire les valeurs et le bloc `meta`.
La langue apparaît automatiquement dans les réglages. `node tools/i18n-check.mjs` signale les clés manquantes.
Pour la proposer comme un logiciel (locale et voix), voir le pilote espagnol dans [fonctionnalites.md](fonctionnalites.md) (§ 9.9).

## Règles du projet

- Textes en français, tiret simple « - », jamais de tiret long.
- Tout changement visible par l'utilisateur : une entrée dans `debian/changelog` (version en cours).
- Légèreté d'abord : pas de scrutation périodique quand un événement existe, rien qui tourne au repos,
  pas de dépendance nouvelle sans accord. Penser au disque dur lent.
- Accessibilité RGAA 4.1 / WCAG 2.2 AA : clavier, focus visible, Orca, contrastes.
- Ne jamais recompiler ni patcher un paquet Debian (décision 10 de [decisions.md](decisions.md)).
- **Mascotte** : le renard est sous tous droits réservés (`shell/assets/fox/LICENSE`). Un fork doit le remplacer ;
  ses sources (`_DEV/fox/`) ne font pas partie du dépôt.
