#!/bin/sh
# Fin d'installation de CrazyFox (appelé par l'installeur, dans le système installé).
#   late.sh [disposition xkb, ex. « fr » ou « fr(bepo) »] [locale, ex. « fr_FR.UTF-8 »]
KEYMAP="${1:-}"
LOCALE="${2:-}"

# Clavier choisi dans l'installeur (le système « live » copié garde sinon la disposition américaine).
# L'installeur Debian de l'ISO ne propose pas de clavier et répond « us » : pour une installation en
# français, AZERTY (l'accueil permet d'en changer).
case "$KEYMAP:$LOCALE" in :fr_*|us:fr_*) KEYMAP=fr ;; esac
if [ -n "$KEYMAP" ]; then
  layout="${KEYMAP%%(*}"
  variant=""
  case "$KEYMAP" in *"("*) variant="${KEYMAP#*(}"; variant="${variant%)}" ;; esac
  sed -i "s/^XKBLAYOUT=.*/XKBLAYOUT=\"$layout\"/; s/^XKBVARIANT=.*/XKBVARIANT=\"$variant\"/" /etc/default/keyboard
fi

# Installation avec synthèse vocale (entrée « s » du menu de démarrage) : le système installé parle dès
# l'écran de connexion, et les nouveaux comptes démarrent avec le lecteur d'écran (foxd).
if grep -q "speakup.synth=" /proc/cmdline 2>/dev/null; then
  mkdir -p /var/lib/crazyfox && touch /var/lib/crazyfox/screen-reader
fi

# Langue du système : générée si besoin, puis par défaut.
if [ -n "$LOCALE" ] && [ "$LOCALE" != "C" ]; then
  if ! locale -a 2>/dev/null | grep -qi "^$(echo "${LOCALE%%.*}" | sed 's/[.]/\\./g')\.utf-\?8$"; then
    sed -i "s/^# *\($LOCALE\)/\1/" /etc/locale.gen
    grep -q "^$LOCALE" /etc/locale.gen || echo "$LOCALE UTF-8" >> /etc/locale.gen
    locale-gen >/dev/null 2>&1 || true
  fi
  update-locale LANG="$LOCALE"
fi

# Dépôt de la clé USB (live-build l'écrit dans sources.list du live, recopié ici) : il n'existe plus après
# l'installation, et apt échouait alors à chaque rafraîchissement (logithèque comprise).
sed -i -E 's|^(deb .*file:/run/live/medium.*)$|# \1|' /etc/apt/sources.list 2>/dev/null || true

# Sources Debian : jamais le seul CD (sinon aucune mise à jour possible).
if ! grep -rqsE "^(deb|URIs:) +https?://(deb|security)\.debian\.org" /etc/apt/sources.list /etc/apt/sources.list.d/; then
  sed -i 's/^deb cdrom:/# deb cdrom:/' /etc/apt/sources.list 2>/dev/null || true
  cat > /etc/apt/sources.list.d/debian.sources <<SRC
Types: deb
URIs: http://deb.debian.org/debian
Suites: trixie trixie-updates
Components: main contrib non-free non-free-firmware
Signed-By: /usr/share/keyrings/debian-archive-keyring.gpg

Types: deb
URIs: http://security.debian.org/debian-security
Suites: trixie-security
Components: main contrib non-free non-free-firmware
Signed-By: /usr/share/keyrings/debian-archive-keyring.gpg
SRC
fi

# Écran de connexion : jamais de connexion automatique héritée du live.
# Exception : le compte provisoire de l'installeur (sans mot de passe) s'ouvre seul au premier démarrage,
# le temps que l'accueil fasse choisir le nom et le mot de passe (foxd-helper retire ensuite cette section).
CONF=/etc/greetd/config.toml
cp /usr/share/crazyfox/greetd/config.toml "$CONF" 2>/dev/null || true
FIRST=$(getent passwd | awk -F: '$3 >= 1000 && $3 < 60000 {print $1; exit}')
if [ -n "$FIRST" ] && passwd -S "$FIRST" 2>/dev/null | awk '{exit !($2 == "L" || $2 == "NP")}'; then
  mkdir -p /var/lib/crazyfox
  echo "$FIRST" > /var/lib/crazyfox/first-account
  /usr/libexec/crazyfox/foxd-helper autologin "$FIRST"
fi
systemctl enable greetd.service 2>/dev/null || true

# Clavier : l'installeur écrit XKBVARIANT="latin9" pour le français, variante retirée de xkb-data.
. /etc/default/keyboard 2>/dev/null
if [ -n "$XKBVARIANT" ] && ! grep -qs "xkb_symbols \"$XKBVARIANT\"" "/usr/share/X11/xkb/symbols/${XKBLAYOUT:-fr}"; then
  sed -i 's/^XKBVARIANT=.*/XKBVARIANT=""/' /etc/default/keyboard
fi

# Comptes créés : groupes de chaque compte ; gestion des imprimantes (lpadmin) pour les administrateurs
# (le premier compte l'est par l'installeur via sudo).
for u in $(getent passwd | awk -F: '$3 >= 1000 && $3 < 60000 {print $1}'); do
  usermod -aG audio,video,plugdev,users "$u" 2>/dev/null || true
  if id -nG "$u" | tr ' ' '\n' | grep -qx sudo; then usermod -aG lpadmin "$u" 2>/dev/null || true; fi
done

# Dépôt CrazyFox, toujours ajouté (même s'il n'est pas encore en ligne : la recherche de mises à jour
# l'ignore alors, et les mises à jour de CrazyFox arrivent dès qu'il est publié).
install -Dm644 /usr/share/crazyfox/install/crazyfox.sources /etc/apt/sources.list.d/crazyfox.sources

# Démarrage : écran CrazyFox (Plymouth) et menu GRUB masqué (Maj ou Échap pour l'afficher).
if [ -f /etc/default/grub ]; then
  sed -i 's/^GRUB_CMDLINE_LINUX_DEFAULT=.*/GRUB_CMDLINE_LINUX_DEFAULT="quiet splash"/' /etc/default/grub
  sed -i 's/^GRUB_TIMEOUT=.*/GRUB_TIMEOUT=1/' /etc/default/grub
  grep -q '^GRUB_TIMEOUT_STYLE=' /etc/default/grub || echo 'GRUB_TIMEOUT_STYLE=hidden' >> /etc/default/grub
  grep -q '^GRUB_DISTRIBUTOR=' /etc/default/grub && sed -i 's/^GRUB_DISTRIBUTOR=.*/GRUB_DISTRIBUTOR="CrazyFox"/' /etc/default/grub
  update-grub >/dev/null 2>&1 || true
fi
# Initramfs réduit aux pilotes de cet ordinateur (MODULES=dep) : 100 Mo avec « most », environ 15 Mo ;
# GRUB le lit bien plus vite, surtout sur un disque dur. Écrit ici et pas dans un paquet : le live,
# lui, doit démarrer sur n'importe quel ordinateur. Régénéré juste après (thème Plymouth, -R).
# Paquets du live retirés (comme foxd-helper le fait pour l'installeur de la session live) : live-build
# les met dans la liste commune, l'installeur Debian les laissait donc ; leur crochet ajoutait à
# l'initramfs tous les pilotes réseau et leurs micrologiciels (37 Mo au lieu d'environ 15).
LIVE=$(dpkg-query -W -f '${db:Status-Abbrev} ${Package}\n' live-boot live-boot-initramfs-tools live-config live-config-systemd live-tools 2>/dev/null | awk '/^ii/ { print $2 }')
[ -z "$LIVE" ] || dpkg --purge --force-depends $LIVE >/dev/null 2>&1 || true
mkdir -p /etc/initramfs-tools/conf.d
printf '# CrazyFox : pilotes de cet ordinateur seulement (démarrage plus rapide).\nMODULES=dep\n' > /etc/initramfs-tools/conf.d/crazyfox.conf
if command -v plymouth-set-default-theme >/dev/null; then
  plymouth-set-default-theme -R crazyfox >/dev/null 2>&1 || update-initramfs -u -k all >/dev/null 2>&1 || true
else
  update-initramfs -u -k all >/dev/null 2>&1 || true
fi

# Correctifs de sécurité automatiques par défaut.
cat > /etc/apt/apt.conf.d/20auto-upgrades <<AUTO
APT::Periodic::Update-Package-Lists "1";
APT::Periodic::Unattended-Upgrade "1";
AUTO
exit 0
