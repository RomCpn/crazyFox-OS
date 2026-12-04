# VM de test

## Option 1 - VM automatique dans Docker (recommandé)

Prérequis : Docker (Docker Desktop sous Windows/WSL convient) avec accès à `/dev/kvm`.

```sh
sh image/qemu/vm.sh up       # 1er lancement : téléchargement + installation (~10 min)
sh image/qemu/vm.sh status   # avancement
```

- Écran de la VM dans le navigateur : <http://localhost:6080/vnc.html?autoconnect=1&resize=scale>
- Compte : `crazyfox` / `crazyfox` (connexion automatique dans la session ; mot de passe demandé par l'écran de verrouillage après 10 min d'inactivité)
- 2 Go de RAM et 2 cœurs par défaut, comme la machine minimale visée
  (`VM_RAM=4096 sh image/qemu/vm.sh up` pour changer)

### Relancer la prévisualisation

L'écran de la VM est servi par noVNC sur <http://localhost:6080/vnc.html?autoconnect=1&resize=scale>.

- Page qui ne répond plus ou VM arrêtée, et **toujours après un redémarrage du PC ou de Docker Desktop**
  (le conteneur relancé automatiquement perd l'accès à `.vm/` et repart d'une VM vierge) : `sh image/qemu/vm.sh up`
  (le disque est conservé dans `.vm/`, la VM redémarre en ~1 min).
- Page ouverte mais écran figé ou « Disconnected » : recharger la page (F5) ; la VM tourne toujours.
- Écran noir ou session plantée : `sh image/qemu/vm.sh deploy` (relance la session).
- Vérifier l'état : `sh image/qemu/vm.sh status` ou `docker ps --filter name=crazyfox-vm`.

Au quotidien :

```sh
sh image/qemu/vm.sh deploy   # recopie le code, recompile, relance la session
sh image/qemu/vm.sh shot     # capture d'écran dans .vm/shots/
sh image/qemu/vm.sh ram      # mémoire utilisée par la session
sh image/qemu/vm.sh ssh      # terminal dans la VM
sh image/qemu/vm.sh session 'foxshell --open store'   # ouvre une fenêtre dans la session
sh image/qemu/vm.sh click 640 400                      # clic souris (move X Y : survol, rclick X Y : clic droit)
sh image/qemu/vm.sh drag 100 700 900 300               # glisser-déposer de (x1, y1) à (x2, y2)
sh image/qemu/vm.sh fake-wifi                          # réseaux Wi-Fi simulés
sh image/qemu/vm.sh down     # arrêt (le disque est conservé dans .vm/)
sh image/qemu/vm.sh reset    # repartir d'une installation neuve
```

Le dépôt est partagé en lecture seule avec la VM (9p) ; `deploy` le recopie dans `~/crazyfox`
(sans `build/`, `.vm/` ni `keys/`).
La VM n'a ni batterie ni Wi-Fi : le dock masque la batterie, le son passe par une carte HDA virtuelle.

## Option 2 - VM classique (VirtualBox, virt-manager…)

1. Créer une VM : 2 Go de RAM, 2 cœurs, 20 Go de disque.
2. Installer Debian 13 « trixie » avec l'ISO netinst : décocher tous les environnements de bureau,
   garder seulement « utilitaires usuels du système ».
3. Copier le dépôt dans la VM (git clone, dossier partagé ou scp), puis :

   ```sh
   sudo sh image/dev-vm/setup.sh <utilisateur>
   sudo reboot
   ```

4. La session CrazyFox s'ouvre automatiquement (bureau + dock).
5. Mesurer la mémoire après une minute d'inactivité : `sh image/dev-vm/measure-ram.sh`

## Tester l'ISO plutôt que la VM de développement

Voir « Paquets, dépôt APT et ISO » dans le [README principal](../../README.md) : `image/iso/test.sh`
utilise le même conteneur, mais sur le port 6081 (<http://localhost:6081/vnc.html?autoconnect=1&resize=scale>).
Les deux VM peuvent tourner en même temps.

## Raccourcis de la session

`Super` : lanceur - `Super+A` : centre de contrôle - `Super+,` : réglages - `Super+Entrée` : terminal -
`Super+E` : fichiers - `Super+Alt+S` : lecteur d'écran

## En cas d'écran noir

Sur un vieux GPU : ajouter `--no-gpu` à la ligne `foxshell` de `~/.config/labwc/autostart`,
et `WLR_RENDERER=pixman` dans `~/.config/labwc/environment`.
