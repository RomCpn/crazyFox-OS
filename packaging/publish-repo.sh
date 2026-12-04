#!/bin/sh
# Publie les paquets de build/debs dans le dépôt APT signé build/apt (statique, à envoyer sur le serveur).
#   sh packaging/publish-repo.sh [stable|beta]
# La clé de signature est créée au premier lancement dans keys/ (jamais versionnée) ;
# la clé publique est exportée dans image/config/keys/crazyfox-archive-keyring.gpg.
# Phrase de passe de la clé : demandée ici (jamais écrite sur le disque), donnée à l'agent gpg du conteneur
# le temps de signer. Pour la poser ou la changer :
#   gpg --homedir keys --pinentry-mode loopback --passwd paquets@crazyfox.invalid
# build/iso/SHA256SUMS, s'il existe (publish-site.sh), est signé au passage : SHA256SUMS.gpg.
set -eu
REPO="$(cd "$(dirname "$0")/.." && pwd)"
CHANNEL="${1:-stable}"
CODENAME=trixie; [ "$CHANNEL" = beta ] && CODENAME=trixie-beta
mkdir -p "$REPO/keys" "$REPO/build/apt"
PASS=""
if [ -t 0 ]; then
  printf 'Phrase de passe de la clé du dépôt (Entrée si elle n'"'"'en a pas) : '
  stty -echo; read -r PASS || true; stty echo; echo
fi
printf '%s\n' "$PASS" | docker run --rm -i -u "$(id -u):$(id -g)" -e GNUPGHOME=/keys -e CODENAME="$CODENAME" \
  -v "$REPO/keys:/keys" -v "$REPO/build:/build" -v "$REPO/packaging/repo/conf:/conf:ro" \
  -v "$REPO/image/config/keys:/pub" crazyfox-build sh -c '
  set -e
  IFS= read -r PASS || PASS=""
  chmod 700 /keys
  if ! gpg --list-secret-keys 2>/dev/null | grep -q "CrazyFox"; then
    gpg --batch --passphrase "" --quick-gen-key "Dépôt CrazyFox <paquets@crazyfox.invalid>" ed25519 sign never
  fi
  # Agent de ce conteneur : phrase de passe confiée en mémoire, oubliée à la fin (agent arrêté).
  gpgconf --kill gpg-agent 2>/dev/null || true
  gpg-agent --daemon --allow-preset-passphrase --default-cache-ttl 600 >/dev/null 2>&1
  trap "gpgconf --kill gpg-agent" EXIT
  for grip in $(gpg --with-keygrip --with-colons --list-secret-keys | awk -F: "/^grp/{print \$10}"); do
    printf "%s" "$PASS" | /usr/lib/gnupg/gpg-preset-passphrase --preset "$grip"
  done
  unset PASS
  if [ -f /build/iso/SHA256SUMS ]; then
    rm -f /build/iso/SHA256SUMS.gpg
    gpg --batch --yes --detach-sign -o /build/iso/SHA256SUMS.gpg /build/iso/SHA256SUMS
  fi
  gpg --export > /pub/crazyfox-archive-keyring.gpg
  mkdir -p /build/apt/conf && cp /conf/distributions /build/apt/conf/
  for deb in /build/debs/*.deb; do
    case "$deb" in *dbgsym*) continue ;; esac
    # Même version déjà publiée (reconstruite avant sa mise en ligne) : remplacée, reprepro garderait sinon la précédente.
    pkg=$(dpkg-deb -f "$deb" Package) ver=$(dpkg-deb -f "$deb" Version)
    if [ "$(reprepro -b /build/apt list "$CODENAME" "$pkg" 2>/dev/null | awk "{print \$3}")" = "$ver" ]; then
      reprepro -b /build/apt remove "$CODENAME" "$pkg" >/dev/null
    fi
    reprepro -b /build/apt --ignore=wrongdistribution includedeb "$CODENAME" "$deb" >/dev/null
  done
  cp /pub/crazyfox-archive-keyring.gpg /build/apt/
  reprepro -b /build/apt list "$CODENAME"
'
