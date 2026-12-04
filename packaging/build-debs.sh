#!/bin/sh
# Construit les paquets .deb dans le conteneur crazyfox-build, depuis une copie propre du dépôt.
# Résultat : build/debs/*.deb
set -eu
REPO="$(cd "$(dirname "$0")/.." && pwd)"
mkdir -p "$REPO/build/debs"
# Logo de démarrage et fonds par défaut régénérés depuis _DEV/interface (s'il existe).
node "$REPO/tools/branding.mjs" || [ $? = 3 ]
docker build -q --build-arg REFRESH="$(date +%G-%V)" -t crazyfox-build "$REPO/packaging" >/dev/null # dépendances de construction à jour (chaque semaine)
docker run --rm -v "$REPO:/repo:ro" -v "$REPO/build/debs:/out" crazyfox-build sh -c '
  set -e
  rsync_copy() { mkdir -p /work/crazyfox; cd /repo; tar --exclude=./_DEV --exclude=./.vm --exclude=./build --exclude=./.idea --exclude=./keys \
    --exclude=./tools/node_modules --exclude=./foxd/bin --exclude=./foxshell/build -cf - . | tar -C /work/crazyfox -xf -; }
  rsync_copy
  cd /work/crazyfox
  dpkg-buildpackage -us -uc -b >/work/build.log 2>&1 || { tail -40 /work/build.log; exit 1; }
  cp /work/*.deb /out/
  tail -3 /work/build.log
'
# Voix du lecteur d'écran (dépendance de crazyfox-desktop) : construite une fois, version propre.
ls "$REPO"/build/debs/crazyfox-piper_*.deb "$REPO"/build/debs/crazyfox-voice-es_*.deb >/dev/null 2>&1 || sh "$REPO/packaging/build-piper.sh"
ls -la "$REPO/build/debs"
