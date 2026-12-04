---
paths:
  - "foxd/**"
---
# foxd (Go)

Avant un changement d'architecture ou d'API : lire `dev/foxd.md`.

- Ne jamais modifier `foxd/vendor/` à la main ; une dépendance nouvelle (`go mod vendor`) seulement avec accord.
- Un module = un paquet `internal/modules/<module>/` qui implémente `api.Module` (`Name`, `Routes`, `Start`).
- Toute fonction exposée au shell a son équivalent simulé (`mock.go`) : `make dev` doit rester complet.
- Erreurs de l'API : `api.Error` avec une clé de traduction, jamais un texte ; ajouter la clé dans
  `shell/i18n/fr.json` et `en.json`.
- Événements plutôt que boucles : signaux D-Bus, udev, `pactl subscribe`, surveillance de fichiers.
  Une scrutation périodique doit être justifiée et espacée.
- `foxd-helper` tourne en root : liste fermée d'actions, chaque action vérifiée par polkit, aucune commande
  libre ; mots de passe et secrets par D-Bus ou stdin, jamais en argument de commande, sans saut de ligne.
- Outils communs, à réutiliser plutôt que recopier :
  - `internal/osutil` : commandes avec délai (`Output`, `Combined`, `Run`), `WriteFile` atomique (crée le dossier)
    et `WriteJSON`, `Writable`, `FreePort`, surveillance inotify `WatchFile` et `WatchDir` ;
  - `internal/xdg` : dossiers de l'utilisateur (`DataHome`, `ConfigHome`, `CacheHome`, `Downloads`, `Documents`,
    `Pictures`, `Videos`, `UserDirs`), sans lancer `xdg-user-dir` ;
  - `internal/sysinfo` : mémoire (`MemMB`, `MemTotalMB`), processeur lu une fois (`CPUModel`, `CPUFlag`),
    place sur un disque (`DiskOf`, `FreeBytes`) ;
  - `internal/events` : `Uevents` (une seule socket netlink pour tout foxd), `Follow`, `Restart`, `Settle` ;
  - `internal/appscope.Launch` pour toute application de l'utilisateur (son propre groupe systemd, jamais dans
    celui de foxd), `appscope.Open` pour ouvrir un fichier ou un dossier ;
  - `internal/helper` : chemins partagés avec foxd-helper (`paths.go`), erreurs D-Bus, `HumanUID`, comptes et
    groupes (`Accounts`, `GroupMembers`, `Admins`, `IsAdmin`), `IsLive` ;
  - `catalog.ReadVerified` pour lire un catalogue signé ; méthode `T` du module i18n pour un texte traduit côté Go (clés de
    `shell/i18n`).
- Catalogues : toujours vérifier la signature ed25519 et refuser une version plus ancienne.
- Tests : `cd foxd && go test ./internal/modules/<module>/` pendant le travail ; un test pour toute logique
  d'analyse (sortie de commande, fichiers de config). Le comportement réel se vérifie dans la VM
  (`sh image/qemu/vm.sh deploy`).
