#!/bin/sh
# Démarre la VM : télécharge l'image Debian au premier lancement, prépare cloud-init, lance QEMU.
#   /repo : dépôt CrazyFox (lecture seule)   /vm : disques et cache (persistant)
set -eu

IMAGE_URL="https://cloud.debian.org/images/cloud/trixie/latest/debian-13-generic-amd64.qcow2"
BASE=/vm/debian-13-generic-amd64.qcow2
DISK=/vm/crazyfox.qcow2
RAM="${VM_RAM:-2048}"
CPUS="${VM_CPUS:-2}"

if [ ! -f "$BASE" ]; then
  echo "==> Téléchargement de l'image Debian 13 (une seule fois)"
  curl -fL --progress-bar -o "$BASE.part" "$IMAGE_URL"
  mv "$BASE.part" "$BASE"
fi

if [ ! -f "$DISK" ]; then
  echo "==> Création du disque de la VM (20 Go, copie sur écriture)"
  qemu-img create -q -f qcow2 -F qcow2 -b "$BASE" "$DISK" 20G
  # cloud-init : utilisateur, clé SSH, installation automatique de CrazyFox
  mkdir -p /tmp/seed
  sed "s|@SSH_KEY@|$(cat /vm/id_ed25519.pub)|" /opt/crazyfox-vm/user-data > /tmp/seed/user-data
  printf 'instance-id: crazyfox-vm\nlocal-hostname: crazyfox-vm\n' > /tmp/seed/meta-data
  genisoimage -quiet -output /vm/seed.iso -volid cidata -joliet -rock /tmp/seed/user-data /tmp/seed/meta-data
fi

KVM=""
if [ -w /dev/kvm ]; then KVM="-enable-kvm -cpu host"; else echo "⚠ /dev/kvm absent : VM très lente"; fi

echo "==> Écran : http://localhost:6080/vnc.html?autoconnect=1&resize=scale"
websockify --web /usr/share/novnc 6080 localhost:5900 >/dev/null 2>&1 &

# shellcheck disable=SC2086
exec qemu-system-x86_64 $KVM -m "$RAM" -smp "$CPUS" -machine q35 \
  -drive file="$DISK",if=virtio,discard=unmap \
  -drive file=/vm/seed.iso,media=cdrom,readonly=on \
  -netdev user,id=net0,hostfwd=tcp::2222-:22 -device virtio-net-pci,netdev=net0 \
  -device virtio-vga -display none -vnc :0 \
  -device qemu-xhci -device usb-tablet \
  -audiodev none,id=snd -device intel-hda -device hda-duplex,audiodev=snd \
  -virtfs local,path=/repo,mount_tag=crazyfox,security_model=none,readonly=on \
  -monitor unix:/vm/monitor.sock,server,nowait \
  -qmp unix:/vm/qmp.sock,server,nowait \
  -serial file:/vm/console.log
