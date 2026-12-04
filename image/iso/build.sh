#!/bin/sh
# Construit l'ISO CrazyFox (live + installeur) avec live-build, dans un conteneur privilégié.
# Prérequis : paquets construits (packaging/build-debs.sh). Résultat : build/iso/crazyfox-<version>-amd64.iso
# CRAZYFOX_TEST_FILES=1 : ajoute _DEV/fd_ecran.jpg (Images) et _DEV/wifi.txt (Téléchargements) — tests seulement.
set -eu
REPO="$(cd "$(dirname "$0")/../.." && pwd)"
VERSION=$(head -1 "$REPO/debian/changelog" | cut -d'(' -f2 | cut -d')' -f1)
mkdir -p "$REPO/build/iso" "$REPO/build/iso-cache" "$REPO/build/src"
# Logo ou fonds modifiés dans _DEV/interface : les paquets sont reconstruits avant l'ISO.
node "$REPO/tools/branding.mjs" || { [ $? = 3 ] && sh "$REPO/packaging/build-debs.sh"; }
# Paquets de la version du changelog absents (nouvelle version) : les construire, sinon l'ISO prendrait les précédents.
[ -f "$REPO/build/debs/crazyfox-shell_${VERSION}_all.deb" ] || sh "$REPO/packaging/build-debs.sh"
# Pilote Wi-Fi AIC8800 (GPL-2), compilé dans l'image par un hook : version vérifiée par SHA-256.
AIC="$REPO/build/src/aic8800-dkms.deb"
AIC_SHA=5abe730ee9edec292a894f5cdf407c205491b8c57fd39b87886aae3785cd5fac
[ -f "$AIC" ] || curl -fsSL -o "$AIC" https://linux.brostrend.com/aic8800-dkms.deb
echo "$AIC_SHA  $AIC" | sha256sum -c --quiet
docker build -q -t crazyfox-iso "$REPO/image/iso" >/dev/null
# build/iso-cache : paquets déjà téléchargés, réutilisés d'une construction à l'autre.
docker run --rm --privileged -e VERSION="$VERSION" -e TEST_FILES="${CRAZYFOX_TEST_FILES:-0}" -v "$REPO:/repo:ro" -v "$REPO/build/iso:/out" \
  -v "$REPO/build/iso-cache:/build/crazyfox/cache" crazyfox-iso sh -c '
  set -e
  mkdir -p /build/crazyfox && cd /build/crazyfox
  lb config \
    --mode debian --distribution trixie --architectures amd64 \
    --archive-areas "main contrib non-free non-free-firmware" \
    --apt-recommends false \
    --debian-installer live --debian-installer-gui true \
    --linux-packages linux-image --linux-flavours amd64 \
    --bootappend-live "boot=live components quiet splash loglevel=3 rd.udev.log_level=3 initcall_blacklist=crb_acpi_driver_init,init_tis locales=fr_FR.UTF-8 keyboard-layouts=fr timezone=Europe/Paris username=crazyfox user-fullname=CrazyFox" \
    --bootappend-install "locale=fr_FR.UTF-8 keymap=fr" \
    --iso-application "CrazyFox $VERSION" --iso-volume "CRAZYFOX" --iso-publisher "CrazyFox" \
    --binary-images iso-hybrid --bootloaders "syslinux,grub-efi" \
    --firmware-binary false --firmware-chroot false \
    --memtest none --security true --updates true \
    --mirror-bootstrap http://deb.debian.org/debian/ --mirror-binary http://deb.debian.org/debian/ \
    >/dev/null
  cp -r /repo/image/iso/config/. config/
  mkdir -p config/includes.chroot/root && cp /repo/build/src/aic8800-dkms.deb config/includes.chroot/root/
  # Fichiers de test (image de fond, identifiants Wi-Fi) : seulement sur demande, jamais dans une ISO publiée.
  if [ "${TEST_FILES:-0}" = 1 ]; then
    mkdir -p "config/includes.chroot/etc/skel/Images" "config/includes.chroot/etc/skel/Téléchargements"
    cp /repo/_DEV/fd_ecran.jpg "config/includes.chroot/etc/skel/Images/" 2>/dev/null || true
    cp /repo/_DEV/wifi.txt "config/includes.chroot/etc/skel/Téléchargements/" 2>/dev/null || true
    echo "ATTENTION : fichiers de test personnels inclus (ne pas publier cette ISO)"
  fi
  mkdir -p config/packages.chroot
  for d in /repo/build/debs/*.deb; do case "$d" in *dbgsym*) ;; *) cp "$d" config/packages.chroot/ ;; esac; done
  lb build > /out/build.log 2>&1 || { tail -40 /out/build.log; exit 1; }
  rm -f /out/*.iso; cp *.iso "/out/crazyfox-$VERSION-amd64.iso"
  ls -la /out
'
# Témoin : cette ISO contient des fichiers personnels (packaging/publish-site.sh refuse alors de la publier).
if [ "${CRAZYFOX_TEST_FILES:-0}" = 1 ]; then touch "$REPO/build/iso/crazyfox-$VERSION-amd64.iso.test-files"
else rm -f "$REPO/build/iso/crazyfox-$VERSION-amd64.iso.test-files"; fi
