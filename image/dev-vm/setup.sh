#!/bin/sh
# Prépare une VM Debian 13 « trixie » minimale (netinst, sans environnement de bureau)
# pour tester CrazyFox. À lancer en root depuis la racine du dépôt :
#   sudo sh image/dev-vm/setup.sh <utilisateur>
# Le mode léger (machines sans accélération 3D) est détecté à chaque ouverture de session
# par crazyfox-session (sonde crazyfox-gpu-probe).
set -eu
# cloud-init lance ce script sans HOME : Go en a besoin pour son cache.
export HOME="${HOME:-/root}"

USER_NAME="${1:?Usage : setup.sh <utilisateur>}"
REPO="$(cd "$(dirname "$0")/../.." && pwd)"
id "$USER_NAME" >/dev/null

echo "==> Paquets"
apt-get update
apt-get install -y --no-install-recommends \
  labwc xwayland greetd foot thunar brightnessctl swayidle gtklock gettext wlopm wlr-randr locales xkb-data \
  libgl1-mesa-dri libegl-mesa0 libgles2 \
  pipewire pipewire-pulse wireplumber \
  fscrypt libpam-fscrypt network-manager wpasupplicant bluez cups cups-browsed ipp-usb upower power-profiles-daemon polkitd \
  dbus-user-session libpam-systemd zram-tools \
  at-spi2-core fonts-inter fonts-noto-core fonts-noto-color-emoji adwaita-icon-theme \
  libwebkitgtk-6.0-4 libgtk4-layer-shell0 \
  libglib2.0-bin gsettings-desktop-schemas dconf-gsettings-backend \
  build-essential meson ninja-build pkg-config golang-go libwayland-dev libwayland-bin libegl-dev libgles-dev \
  libgtk-4-dev libwebkitgtk-6.0-dev libgtk4-layer-shell-dev libsoup-3.0-dev

echo "==> Compilation et installation"
make -C "$REPO" install

echo "==> Groupes : imprimantes (lpadmin)"
usermod -aG lpadmin "$USER_NAME"

echo "==> Écran de connexion"
# La configuration de labwc est copiée dans ~/.config/labwc par crazyfox-session à la première session.
install -m644 "$REPO/image/config/greetd/config.toml" /etc/greetd/config.toml
systemctl enable greetd

echo "==> zram (swap compressé en mémoire)"
printf 'ALGO=zstd\nPERCENT=50\n' > /etc/default/zramswap
systemctl enable zramswap

echo "Terminé. Redémarrez la VM : la session CrazyFox s'ouvre automatiquement."
echo "Mesure de la mémoire : sh image/dev-vm/measure-ram.sh"
