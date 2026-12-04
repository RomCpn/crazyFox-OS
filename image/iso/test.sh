#!/bin/sh
# Teste l'ISO CrazyFox dans QEMU (conteneur crazyfox-vm, écran : http://localhost:6081/vnc.html).
#   sh image/iso/test.sh live      démarre le live (connexion automatique dans la session)
#   sh image/iso/test.sh install   installation automatique sur un disque neuf, avec réseau et SSH (~3 min)
#   sh image/iso/test.sh install offline   idem, telle qu'un utilisateur la fait (sans réseau ni SSH, compte choisi dans l'accueil)
#   sh image/iso/test.sh installer "params"   installeur interactif avec des paramètres de démarrage
#   sh image/iso/test.sh boot      démarre le système installé (SSH sur le port 2223, crazyfox/crazyfox)
#   sh image/iso/test.sh shot      capture d'écran → .vm/iso/
#   sh image/iso/test.sh ssh CMD   commande dans le système installé
#   sh image/iso/test.sh click X Y clic souris (move X Y : survol)
#   UEFI=1 sh image/iso/test.sh live|boot   même chose en UEFI (OVMF) au lieu du BIOS
#   sh image/iso/test.sh down      arrête la VM (le disque installé est gardé pour un autre « boot »)
#   sh image/iso/test.sh clean     arrête la VM et supprime le disque (4 Go et plus) et les fichiers de démarrage
set -eu
REPO="$(cd "$(dirname "$0")/../.." && pwd)"
ISO=$(ls -t "$REPO"/build/iso/crazyfox-*-amd64.iso | head -1)
W="$REPO/.vm/iso"; NAME=crazyfox-iso-vm
mkdir -p "$W"
run() { # $@ : arguments QEMU en plus de la base
  docker rm -f "$NAME" >/dev/null 2>&1 || true
  docker run -d --name "$NAME" --device /dev/kvm -e UEFI="${UEFI:-0}" -v "$ISO:/iso/crazyfox.iso:ro" -v "$W:/w" \
    -p 127.0.0.1:6081:6080 -p 127.0.0.1:2223:2222 --entrypoint sh crazyfox-vm -c '
    websockify --web /usr/share/novnc 6080 localhost:5900 >/dev/null 2>&1 &
    # UEFI=1 : micrologiciel OVMF (installé au premier usage) ; ses variables (entrées de démarrage) restent dans /w.
    FW=""
    if [ "$UEFI" = 1 ]; then
      [ -f /usr/share/OVMF/OVMF_CODE_4M.fd ] || { apt-get update -qq && apt-get install -y -qq ovmf; } >/dev/null 2>&1
      [ -f /w/OVMF_VARS.fd ] || cp /usr/share/OVMF/OVMF_VARS_4M.fd /w/OVMF_VARS.fd
      FW="-drive if=pflash,format=raw,readonly=on,file=/usr/share/OVMF/OVMF_CODE_4M.fd -drive if=pflash,format=raw,file=/w/OVMF_VARS.fd"
    fi
    exec qemu-system-x86_64 $FW -enable-kvm -cpu host -m 2048 -smp 2 -machine q35 \
      -drive file=/w/disk.qcow2,if=virtio \
      -netdev user,id=net0,hostfwd=tcp::2222-:22 -device virtio-net-pci,netdev=net0 \
      -device virtio-vga -display none -vnc :0 -device qemu-xhci -device usb-tablet \
      -audiodev none,id=snd -device intel-hda -device hda-duplex,audiodev=snd \
      -monitor unix:/w/monitor.sock,server,nowait -qmp unix:/w/qmp.sock,server,nowait -serial file:/w/console.log "$@"' qemu "$@" >/dev/null
}
case "${1:-}" in
  live)
    [ -f "$W/disk.qcow2" ] || docker run --rm -v "$W:/w" --entrypoint qemu-img crazyfox-vm create -q -f qcow2 /w/disk.qcow2 20G
    run -cdrom /iso/crazyfox.iso -boot d
    echo "Live démarré : http://localhost:6081/vnc.html?autoconnect=1&resize=scale" ;;
  install)
    # install offline : le preseed de l'ISO tel quel (sans réseau, sans SSH, compte à choisir dans l'accueil) ;
    # sinon réseau + SSH, compte crazyfox / crazyfox.
    OFFLINE=0; [ "${2:-}" = offline ] && OFFLINE=1
    rm -f "$W/disk.qcow2" "$W/console.log"
    docker run --rm -v "$W:/w" --entrypoint qemu-img crazyfox-vm create -q -f qcow2 /w/disk.qcow2 20G
    # Test uniquement : le preseed de l'ISO, plus un serveur SSH pour piloter le système installé
    # (archive cpio ajoutée à la fin de l'initrd : son preseed.cfg remplace celui de l'image).
    docker run --rm -e OFFLINE=$OFFLINE -v "$ISO:/iso.iso:ro" -v "$W:/w" -v "$REPO/image/iso/config/includes.installer:/p:ro" crazyfox-iso sh -c '
      rm -f /w/vmlinuz /w/initrd.gz
      xorriso -osirrox on -indev /iso.iso -extract /install/vmlinuz /w/vmlinuz -extract /install/initrd.gz /w/initrd.gz >/dev/null 2>&1
      chmod u+w /w/initrd.gz /w/vmlinuz
      mkdir -p /tmp/t && cd /tmp/t
      # (réseau réactivé pour ce test seulement : il installe openssh-server ; compte crazyfox / crazyfox au lieu
      # du compte provisoire sans mot de passe, sinon SSH refuse la connexion)
      if [ "$OFFLINE" = 1 ]; then cp /p/preseed.cfg preseed.cfg; else sed -e "s|^d-i netcfg/enable boolean false|d-i netcfg/enable boolean true|" \
        -e "/^d-i passwd\/user-password-crypted/d" \
        -e "s|^d-i preseed/late_command string .*|& ; in-target sh -c \"apt-get update -q \&\& apt-get install -y -q openssh-server\"|" /p/preseed.cfg > preseed.cfg; fi
      echo preseed.cfg | cpio -o -H newc 2>/dev/null | gzip >> /w/initrd.gz'
    run -cdrom /iso/crazyfox.iso -no-reboot -kernel /w/vmlinuz -initrd /w/initrd.gz -append "auto=true priority=critical \
locale=fr_FR.UTF-8 keymap=fr passwd/user-fullname=CrazyFox passwd/username=crazyfox \
passwd/user-password=crazyfox passwd/user-password-again=crazyfox user-setup/allow-password-weak=true \
partman-auto/disk=/dev/vda partman-partitioning/confirm_write_new_label=true partman/confirm=true \
partman/confirm_nooverwrite=true grub-installer/bootdev=/dev/vda $([ $OFFLINE = 1 ] || echo pkgsel/include=openssh-server)"
    echo "Installation en cours (écran : http://localhost:6081/vnc.html?autoconnect=1&resize=scale)"
    docker wait "$NAME" >/dev/null; echo "Installation terminée."; tail -3 "$W/console.log" ;;
  installer)
    # Installeur interactif de l'ISO, avec des paramètres de démarrage à essayer :
    #   sh image/iso/test.sh installer "locale=fr_FR.UTF-8 keymap=fr"
    rm -f "$W/disk.qcow2"
    docker run --rm -v "$W:/w" --entrypoint qemu-img crazyfox-vm create -q -f qcow2 /w/disk.qcow2 20G
    docker run --rm -v "$ISO:/iso.iso:ro" -v "$W:/w" crazyfox-iso sh -c '
      rm -f /w/vmlinuz /w/initrd.gz
      xorriso -osirrox on -indev /iso.iso -extract /install/vmlinuz /w/vmlinuz -extract /install/initrd.gz /w/initrd.gz >/dev/null 2>&1
      chmod u+w /w/initrd.gz /w/vmlinuz'
    run -cdrom /iso/crazyfox.iso -kernel /w/vmlinuz -initrd /w/initrd.gz -append "vga=788 ${2:-} --- quiet"
    echo "Installeur : http://localhost:6081/vnc.html?autoconnect=1&resize=scale" ;;
  boot)
    run
    echo "Système installé : http://localhost:6081/vnc.html?autoconnect=1&resize=scale" ;;
  shot)
    out="$W/shot-$(date +%H%M%S).png"
    docker exec "$NAME" sh -c "echo 'screendump /w/shot.ppm' | socat - UNIX-CONNECT:/w/monitor.sock >/dev/null && sleep 1 && pnmtopng /w/shot.ppm > /w/$(basename "$out")"
    echo "$out" ;;
  click|move)
    # Pointeur absolu (tablette USB), écran 1280×800 ; le premier clic d'une page veut souvent un survol avant.
    x=$(( $2 * 32767 / 1280 )); y=$(( $3 * 32767 / 800 ))
    ev='{"type":"abs","data":{"axis":"x","value":'$x'}},{"type":"abs","data":{"axis":"y","value":'$y'}}'
    cmds='{"execute":"qmp_capabilities"}
{"execute":"input-send-event","arguments":{"events":['$ev']}}'
    if [ "$1" = click ]; then
      cmds="$cmds"'
{"execute":"input-send-event","arguments":{"events":[{"type":"btn","data":{"down":true,"button":"left"}}]}}
{"execute":"input-send-event","arguments":{"events":[{"type":"btn","data":{"down":false,"button":"left"}}]}}'
    fi
    printf '%s\n' "$cmds" | docker exec -i "$NAME" socat - UNIX-CONNECT:/w/qmp.sock >/dev/null ;;
  ssh)
    shift
    printf '#!/bin/sh\necho crazyfox\n' > "$W/askpass"; chmod +x "$W/askpass"
    SSH_ASKPASS="$W/askpass" SSH_ASKPASS_REQUIRE=force ssh -p 2223 -o StrictHostKeyChecking=no \
      -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o PubkeyAuthentication=no crazyfox@127.0.0.1 "$@" ;;
  down) docker rm -f "$NAME" >/dev/null 2>&1 || true ;;
  clean)
    # Fichiers créés par root dans le conteneur : supprimés de la même façon. Les captures sont gardées.
    docker rm -f "$NAME" >/dev/null 2>&1 || true
    docker run --rm -v "$W:/w" --entrypoint rm crazyfox-vm -f /w/disk.qcow2 /w/OVMF_VARS.fd /w/vmlinuz /w/initrd.gz \
      /w/console.log /w/shot.ppm
    echo "Disque de test supprimé." ;;
  *) sed -n '2,13p' "$0" ;;
esac
