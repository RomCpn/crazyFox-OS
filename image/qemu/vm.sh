#!/bin/sh
# VM de test CrazyFox dans Docker (QEMU + KVM).
#   sh image/qemu/vm.sh up       construit et démarre (1er démarrage : ~10 min d'installation)
#   sh image/qemu/vm.sh status   avancement de l'installation
#   sh image/qemu/vm.sh deploy   recopie le code dans la VM, recompile, relance la session
#   sh image/qemu/vm.sh shot     capture d'écran → .vm/shots/
#   sh image/qemu/vm.sh click X Y   clic souris (pixels écran) ; « move X Y » pour un survol
#   sh image/qemu/vm.sh fake-wifi   Wi-Fi simulé : réseaux personnel, entreprise et masqué (voir plus bas)
#   sh image/qemu/vm.sh notify TITRE [TEXTE]   envoie une notification de test
#   sh image/qemu/vm.sh ram      mesure de la mémoire de la session
#   sh image/qemu/vm.sh ssh      shell dans la VM
#   sh image/qemu/vm.sh session CMD   lance CMD dans la session graphique (ex. foxshell --toggle control-center)
#   sh image/qemu/vm.sh down     arrête la VM (le disque est conservé)
#   sh image/qemu/vm.sh reset    supprime le disque (réinstallation complète au prochain « up »)
set -eu

REPO="$(cd "$(dirname "$0")/../.." && pwd)"
VM="$REPO/.vm"
NAME=crazyfox-vm
KEY="$VM/id_ed25519"
SSH="ssh -i $KEY -p 2222 -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR crazyfox@127.0.0.1"

mkdir -p "$VM/shots"
[ -f "$KEY" ] || ssh-keygen -q -t ed25519 -N "" -C crazyfox-vm -f "$KEY"

case "${1:-}" in
  up)
    docker build -q -t crazyfox-vm "$REPO/image/qemu" >/dev/null
    docker rm -f "$NAME" >/dev/null 2>&1 || true
    docker run -d --name "$NAME" --device /dev/kvm \
      -e VM_RAM="${VM_RAM:-2048}" -e VM_CPUS="${VM_CPUS:-2}" \
      -v "$REPO:/repo:ro" -v "$VM:/vm" \
      -p 127.0.0.1:6080:6080 -p 127.0.0.1:2222:2222 crazyfox-vm >/dev/null
    echo "VM démarrée. Écran : http://localhost:6080/vnc.html?autoconnect=1&resize=scale"
    echo "Suivi : sh image/qemu/vm.sh status"
    ;;
  status)
    docker logs --tail 5 "$NAME" 2>&1 || true
    echo "--- console (fin) ---"
    tail -n 5 "$VM/console.log" 2>/dev/null || true
    echo "--- installation ---"
    $SSH 'test -f /var/lib/crazyfox-ready && echo "CrazyFox installé" || (cloud-init status 2>/dev/null; sudo tail -n 3 /var/log/crazyfox-setup.log 2>/dev/null)' 2>/dev/null \
      || echo "SSH pas encore disponible"
    ;;
  deploy)
    $SSH 'set -e
      mountpoint -q /mnt/crazyfox || sudo mount -t 9p -o trans=virtio,version=9p2000.L,ro crazyfox /mnt/crazyfox
      rsync -a --delete --exclude _DEV --exclude .vm --exclude .idea --exclude node_modules --exclude /build --exclude /keys \
        --exclude foxd/bin --exclude foxshell/build /mnt/crazyfox/ ~/crazyfox/
      sudo make -s -C ~/crazyfox install
      sudo systemctl daemon-reload
      sudo systemctl stop crazyfox-helper 2>/dev/null || true # le prochain appel lance le nouveau binaire
      for f in rc.xml autostart environment; do install -m644 ~/crazyfox/image/config/labwc/$f ~/.config/labwc/$f; done
      sudo install -m644 ~/crazyfox/image/config/greetd/config.toml /etc/greetd/config.toml
      sudo /usr/libexec/crazyfox/foxd-helper autologin "$USER"
      systemctl --user daemon-reload
      systemctl --user restart foxd
      sudo rm -f /run/greetd.run   # sinon greetd ne relance pas la connexion automatique
      sudo systemctl reset-failed greetd
      sudo systemctl restart greetd'
    echo "Déployé, session relancée."
    ;;
  shot)
    out="shot-$(date +%H%M%S).png"
    docker exec "$NAME" sh -c "echo 'screendump /vm/shot.ppm' | socat - UNIX-CONNECT:/vm/monitor.sock >/dev/null && sleep 1 && pnmtopng /vm/shot.ppm > /vm/shots/$out 2>/dev/null"
    echo "$VM/shots/$out"
    ;;
  session)
    shift
    # labwc publie WAYLAND_DISPLAY dans l'environnement systemd de l'utilisateur (autostart).
    $SSH 'export $(systemctl --user show-environment | grep -E "^WAYLAND_DISPLAY=");'" $*"
    ;;
  click|rclick|move)
    # Pointeur absolu (tablette USB) : coordonnées converties en 0..32767 pour un écran 1280×800.
    x=$(( $2 * 32767 / 1280 )); y=$(( $3 * 32767 / 800 ))
    ev='{"type":"abs","data":{"axis":"x","value":'$x'}},{"type":"abs","data":{"axis":"y","value":'$y'}}'
    cmds='{"execute":"qmp_capabilities"}
{"execute":"input-send-event","arguments":{"events":['$ev']}}'
    btn=left; [ "$1" = rclick ] && btn=right
    if [ "$1" != move ]; then
      cmds="$cmds"'
{"execute":"input-send-event","arguments":{"events":[{"type":"btn","data":{"down":true,"button":"'$btn'"}}]}}
{"execute":"input-send-event","arguments":{"events":[{"type":"btn","data":{"down":false,"button":"'$btn'"}}]}}'
    fi
    printf '%s\n' "$cmds" | docker exec -i "$NAME" socat - UNIX-CONNECT:/vm/qmp.sock >/dev/null
    ;;
  drag)
    # Glisser-déposer : vm.sh drag x1 y1 x2 y2 (bouton gauche maintenu, déplacement en 10 étapes).
    abs() { echo '{"execute":"input-send-event","arguments":{"events":[{"type":"abs","data":{"axis":"x","value":'$(( $1 * 32767 / 1280 ))'}},{"type":"abs","data":{"axis":"y","value":'$(( $2 * 32767 / 800 ))'}}]}}'; }
    btn() { echo '{"execute":"input-send-event","arguments":{"events":[{"type":"btn","data":{"down":'$1',"button":"left"}}]}}'; }
    { echo '{"execute":"qmp_capabilities"}'; abs "$2" "$3"; sleep .2; btn true; sleep .3
      for i in 1 2 3 4 5 6 7 8 9 10; do abs $(( $2 + ($4 - $2) * i / 10 )) $(( $3 + ($5 - $3) * i / 10 )); sleep .1; done
      sleep .3; btn false; sleep .2; } | docker exec -i "$NAME" socat - UNIX-CONNECT:/vm/qmp.sock >/dev/null
    ;;
  fake-wifi)
    # Cartes Wi-Fi virtuelles (mac80211_hwsim) : wlan0 reste gérée par NetworkManager,
    # wlan1–3 servent de points d'accès (mot de passe renard123 partout) :
    #   CrazyFox-Test        WPA2 personnel
    #   CrazyFox-Entreprise  WPA2-Enterprise PEAP/TTLS, identifiant « renard » (certificat auto-signé)
    #   CrazyFox-Cache       WPA2 personnel, réseau masqué
    $SSH 'set -e
      command -v hostapd >/dev/null || sudo apt-get install -y -qq --no-install-recommends hostapd dnsmasq-base openssl >/dev/null 2>&1
      sudo pkill -x hostapd || true
      sleep 1 # laisse les interfaces se libérer
      [ -f /run/dnsmasq-crazyfox-test.pid ] && sudo kill "$(cat /run/dnsmasq-crazyfox-test.pid)" 2>/dev/null || true
      # NetworkManager (et wpa_supplicant) ne doivent jamais prendre les cartes des points d accès.
      if [ ! -f /etc/NetworkManager/conf.d/crazyfox-test.conf ]; then
        printf "[keyfile]\nunmanaged-devices=interface-name:wlan1;interface-name:wlan2;interface-name:wlan3\n" \
          | sudo tee /etc/NetworkManager/conf.d/crazyfox-test.conf >/dev/null
        sudo systemctl restart NetworkManager
        sudo modprobe -r mac80211_hwsim 2>/dev/null || true
      fi
      if [ "$(ls /sys/class/net | grep -c ^wlan)" -lt 4 ]; then
        sudo modprobe -r mac80211_hwsim 2>/dev/null || true
        sudo modprobe mac80211_hwsim radios=4
        sleep 3
      fi
      H=/etc/hostapd
      if [ ! -f $H/crazyfox-server.pem ]; then
        sudo openssl req -x509 -newkey rsa:2048 -nodes -days 3650 -subj "/CN=radius.crazyfox.test" \
          -keyout $H/crazyfox-server.key -out $H/crazyfox-server.pem 2>/dev/null
      fi
      printf "* PEAP,TTLS\n\"renard\" MSCHAPV2,TTLS-MSCHAPV2,TTLS-PAP \"renard123\" [2]\n" | sudo tee $H/crazyfox-eap.users >/dev/null
      ap() { # interface ssid canal extra
        printf "interface=%s\ndriver=nl80211\nssid=%s\nhw_mode=g\nchannel=%s\nwpa=2\nrsn_pairwise=CCMP\n%b" "$1" "$2" "$3" "$4" \
          | sudo tee $H/crazyfox-$1.conf >/dev/null
        sudo hostapd -B $H/crazyfox-$1.conf >/tmp/hostapd-$1.log 2>&1 || { echo "Échec du point d accès $2 :"; tail -5 /tmp/hostapd-$1.log; }
      }
      ap wlan1 CrazyFox-Test 6 "wpa_key_mgmt=WPA-PSK\nwpa_passphrase=renard123\n"
      ap wlan2 CrazyFox-Entreprise 1 "wpa_key_mgmt=WPA-EAP\nieee8021x=1\neap_server=1\neap_user_file=$H/crazyfox-eap.users\nca_cert=$H/crazyfox-server.pem\nserver_cert=$H/crazyfox-server.pem\nprivate_key=$H/crazyfox-server.key\n"
      ap wlan3 CrazyFox-Cache 11 "wpa_key_mgmt=WPA-PSK\nwpa_passphrase=renard123\nignore_broadcast_ssid=1\n"
      i=99
      for dev in wlan1 wlan2 wlan3; do sudo ip addr add 10.42.$i.1/24 dev $dev 2>/dev/null || true; i=$((i-1)); done
      sudo dnsmasq --conf-file=/dev/null --interface=wlan1 --interface=wlan2 --interface=wlan3 --bind-interfaces \
        --except-interface=lo --dhcp-range=10.42.99.10,10.42.99.50,12h --dhcp-range=10.42.98.10,10.42.98.50,12h \
        --dhcp-range=10.42.97.10,10.42.97.50,12h --pid-file=/run/dnsmasq-crazyfox-test.pid
      echo "Points d accès actifs : CrazyFox-Test, CrazyFox-Entreprise, CrazyFox-Cache (masqué)"'
    ;;
  notify)
    shift
    # ssh recolle les arguments en une ligne de commande : titre et texte sont donc protégés ici (guillemets simples).
    q() { printf "'%s'" "$(printf %s "$1" | sed "s/'/'\\\\''/g")"; }
    $SSH "command -v notify-send >/dev/null || sudo apt-get install -y -qq --no-install-recommends libnotify-bin >/dev/null 2>&1; notify-send -a Test $(q "$1") $(q "${2:-}")"
    ;;
  ram)    $SSH 'sh ~/crazyfox/image/dev-vm/measure-ram.sh' ;;
  ssh)    shift; $SSH "$@" ;;
  down)   docker rm -f "$NAME" >/dev/null && echo "VM arrêtée." ;;
  reset)  docker rm -f "$NAME" >/dev/null 2>&1 || true; rm -f "$VM/crazyfox.qcow2" "$VM/seed.iso"; echo "Disque supprimé." ;;
  *)      sed -n '2,15p' "$0" | sed 's/^# \{0,1\}//' ;;
esac
