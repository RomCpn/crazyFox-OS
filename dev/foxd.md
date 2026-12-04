# Démon foxd

> Modules, format de l'API et structure Go. Extrait du plan de développement ([index](README.md)), numérotation des sections conservée.

## 7. Le démon système `foxd`

### 7.1 Modules et dépendances
| Module | Rôle | Interface utilisée |
|---|---|---|
| `net` | Wi-Fi, filaire, mode avion, points d'accès, VPN ; état relu à chaque événement de NetworkManager, force du signal lue dans ses signaux (relecture seulement pour le point d'accès utilisé, si l'arrondi change) | NetworkManager (D-Bus) |
| `bluetooth` | Recherche, appairage, connexion, agent de code PIN | BlueZ (D-Bus) |
| `audio` | Volume, muet, sorties/entrées, volume par app (v2) | PipeWire (`wpctl` / libpipewire) |
| `power` | Batterie, profil d'énergie, veille, extinction, capot | UPower, power-profiles-daemon, logind |
| `display` | Luminosité (suivie par l'événement « backlight » du noyau, émis à chaque changement), résolution, échelle, veilleuse (v2) | logind `SetBrightness`, `wlr-randr`, netlink |
| `input` | Disposition clavier, pavé tactile, souris | config labwc + `localectl` (helper) |
| `locale` | Langue système, fuseau horaire, format | `localectl`, `timedatectl` (helper) |
| `print` | Imprimantes, ajout, file d'attente | CUPS (IPP) |
| `users` | Comptes, mot de passe, avatar, chiffrement | helper + `fscrypt` |
| `packages` | Installation / suppression d'apps | helper → apt, Flatpak |
| `updates` | Recherche et application des mises à jour | helper → apt |
| `ssh` | Connexion à distance : état, activation (installation à la demande), empreinte, adresses | helper → apt, systemctl |
| `capture` | Enregistrement de l'écran (Super+C, Super+Maj+C) : état (`capture.state`), zone tracée par slurp, wf-recorder lancé et arrêté (SIGINT), notification avec le fichier ; le module idle suspend extinction et veille pendant l'enregistrement | wf-recorder, slurp, pactl |
| `copy-torrents` | Utilitaire torrent : copie du dossier des torrents terminés vers un autre PC (rsync par SSH, clé `~/.ssh/crazyfox-to-pc` limitée côté destination à la commande `crazyfox-to-pc` : envoi par `rrsync -wo -no-del`, liste des noms, renommage sans remplacement), vérification des noms pour Jellyfin (`POST /audit` `{refresh}`, `POST /rename` `{files: [{path, name}]}`, seules les corrections du dernier bilan), guide des commandes du PC de destination, empreinte lue (`ssh-keyscan`) puis acceptée dans `~/.config/crazyfox/copy-torrents-known_hosts`, essai à blanc, copie avec progression (`copy-torrents.state`) et annulation (fichier interrompu jamais visible là-bas : ni `--partial`, qui le laisserait tronqué sous son nom, ni `--partial-dir`, sans effet derrière rrsync), noms nettoyés à l'arrivée (étiquettes de site retirées, remplacements de l'utilisateur ; envoi depuis un dossier caché de liens physiques `.crazyfox-envoi-*`, originaux intacts), fichiers cochés envoyés (`POST /run` `{files: [{path, clean}]}`, chemins inconnus de la liste ignorés), registre des envois (`~/.config/crazyfox/copy-torrents-sent.json` : un fichier envoyé puis renommé là-bas n'est plus proposé ; fichier de même taille là-bas signalé `found`, inscrit par `POST /sent` `{paths}`), suppression des seuls fichiers vérifiés (même taille au PC de destination, sous le nom d'origine ou nettoyé), réglage de qBittorrent et Transmission (dossier, téléchargements en cours à part, programme de fin de torrent `foxd --copy-torrents-done`) ; outils (rsync, client SSH) installables par le helper (`InstallCopyTools`) | rsync, ssh, helper → apt |
| `calendar` | Agenda personnel : `Documents/Agenda/agenda.ics` (iCalendar, propriétés inconnues gardées), occurrences d'une période (`GET /api/calendar?from&to`, répétitions RRULE, EXDATE, RECURRENCE-ID), jours fériés calculés, enregistrement, suppression d'une date ou d'une série, import et export .ics (`calendar.changed`) ; rappels en notification par un seul minuteur, recalculé au changement du fichier (inotify) et à la sortie de veille | fichier .ics, logind (D-Bus) |
| `storage` | Réglages > Stockage : place par catégorie, nettoyages sans risque ; clés et disques branchés (liste suivie par les signaux d'UDisks, `storage.drives`) et formatage (exFAT, FAT32, ext4) | UDisks2 (D-Bus) |
| `backup` | Sauvegarde du dossier personnel sur un disque USB : volume reconnu par son UUID, un seul dossier choisi sur le disque, rsync avec `--backup-dir` (versions datées), place vérifiée par un essai à blanc, progression (`backup.state`), automatique au branchement (au plus une fois par heure, notifications) | rsync, module `storage` (UDisks2) |
| `tasks` | Gestionnaire de tâches : processus de l'utilisateur lus dans `/proc` à la demande (`GET /api/tasks`, aucune lecture au repos), regroupés par application (lancements de foxd, programmes des `.desktop` : `apps.Matcher`), mémoire PSS + SwapPss, part du processeur, pression mémoire (PSI) ; arrêt d'une ligne (`POST /api/tasks/end`, SIGTERM puis SIGKILL après 3 s), jamais du bureau ni du système | `/proc` |
| `catalog` | Catalogue d'apps et sélections ZIM signés | HTTPS + vérification de signature |
| `zim` | Gestion des ZIM, téléchargements, kiwix-serve | OPDS Kiwix, `kiwix-serve` |
| `ai` | Cycle de vie du modèle, outils, historique | `llama-server` |
| `apps` | Liste des apps installées, lancement (chacune dans son groupe systemd `app-crazyfox-<id>-<pid>.scope`, `internal/appscope` : un redémarrage de foxd ne les ferme plus ; raccourcis de labwc par `foxd --launch <id> <commande de secours>`), épinglage | fichiers `.desktop` (XDG), systemd (D-Bus) |
| `notify` | Serveur de notifications | `org.freedesktop.Notifications` |
| `settings` | Préférences utilisateur (thème, langue, dock…) | `~/.config/crazyfox/settings.json` |
| `downloads` | Téléchargements avec reprise et vérification | HTTP Range + SHA-256 |

### 7.2 Format de l'API (exemples)
```
GET  crazyfox://api/net/wifi/networks
POST crazyfox://api/net/wifi/connect        {"ssid":"Maison","password":"…"}
GET  crazyfox://api/audio/sinks
POST crazyfox://api/audio/volume            {"sink":"default","value":0.6}
POST crazyfox://api/power/suspend
POST crazyfox://api/packages/install        {"id":"gimp"}
GET  crazyfox://api/events                  (SSE : net.changed, battery.changed,
                                             audio.changed, download.progress, …)
```
Réponse type :
```json
{ "ok": true, "data": { … } }
{ "ok": false, "error": { "code": "auth_required", "message_key": "errors.auth_required" } }
```
Les erreurs renvoient une **clé de traduction**, jamais un texte : c'est le shell qui traduit.

### 7.3 Structure Go
```
foxd/
├── cmd/foxd/          # main.go (assemblage), server.go, client.go, paths.go, notices.go (notifications)
├── cmd/foxd-helper/   # actions root, une par fichier (users, system, updates, store, crypt…)
├── cmd/crazyfox-accessx/  # touches rémanentes et lentes (service à part, sans D-Bus)
├── cmd/sign-catalog/  # signature des catalogues
├── internal/
│   ├── api/          # routeur, SSE, erreurs traduites
│   ├── bus/          # bus d'événements interne
│   ├── modules/      # net/, bluetooth/, audio/, power/ … (un paquet par module, avec son mock.go)
│   ├── helper/       # client D-Bus vers foxd-helper, chemins partagés, comptes et groupes, live
│   ├── osutil/       # commandes avec délai, écriture atomique, inotify, port libre
│   ├── events/       # événements du noyau (une socket netlink partagée), suivi de commandes, relances
│   ├── xdg/          # dossiers de l'utilisateur (user-dirs.dirs lu directement)
│   ├── sysinfo/      # mémoire, processeur, place sur les disques
│   ├── appscope/     # lancement des applications dans leur groupe systemd, ouverture de fichiers
│   └── catalog/, download/, installer/, diag/, proc/, sound/, accessx/, aptlist/, textutil/
└── go.mod            # dépendances : godbus/dbus (minimum strict, vendor/)
```
Chaque module implémente une même interface (`Name()`, `Routes()`, `Start(ctx)`), ce qui permet le mode `--mock`.
