#!/bin/sh
# Construit crazyfox-piper (Piper, voix française upmc et anglaise cori) et les voix des langues à ajouter
# (crazyfox-voice-es : davefx) → build/debs/
# Programme : version publiée de Piper (déjà compilée, avec onnxruntime et son espeak-ng) ; voix : piper-voices.
# Tout est vérifié par empreinte SHA-256 ; rien n'est recompilé.
set -eu
REPO="$(cd "$(dirname "$0")/.." && pwd)"
TAG=2023.11.14-2
VERSION=2023.11.14.2-1
VOICES=https://huggingface.co/rhasspy/piper-voices/resolve/main
SRC="$REPO/build/src/piper"
mkdir -p "$SRC" "$REPO/build/debs"

fetch() { # fetch URL FICHIER SHA256
  [ -f "$SRC/$2" ] || curl -fsSL -o "$SRC/$2" "$1"
  echo "$3  $SRC/$2" | sha256sum -c --quiet
}
fetch "https://github.com/rhasspy/piper/releases/download/$TAG/piper_linux_x86_64.tar.gz" piper_linux_x86_64.tar.gz \
  a50cb45f355b7af1f6d758c1b360717877ba0a398cc8cbe6d2a7a3a26e225992
fetch "$VOICES/fr/fr_FR/upmc/medium/fr_FR-upmc-medium.onnx" fr_FR-upmc-medium.onnx \
  9abb3800c199148897a9ed64e100d224f3de83579f100044174ad19418f1786f
fetch "$VOICES/fr/fr_FR/upmc/medium/fr_FR-upmc-medium.onnx.json" fr_FR-upmc-medium.onnx.json \
  e8636ec15dfd5d72db37a02cb5320a20f2b8d339f2a0e4337da64c58a33a5868
fetch "$VOICES/en/en_GB/cori/medium/en_GB-cori-medium.onnx" en_GB-cori-medium.onnx \
  1899f98e5fb8310154f3c2973f4b8a929ba7245e722b3d3a85680b833d95f10d
fetch "$VOICES/en/en_GB/cori/medium/en_GB-cori-medium.onnx.json" en_GB-cori-medium.onnx.json \
  e262c16d7f192f69d4edd6b4ef8a5915379e67495fcc402f1ab15eeb33da3d36
fetch "$VOICES/es/es_ES/davefx/medium/es_ES-davefx-medium.onnx" es_ES-davefx-medium.onnx \
  6658b03b1a6c316ee4c265a9896abc1393353c2d9e1bca7d66c2c442e222a917
fetch "$VOICES/es/es_ES/davefx/medium/es_ES-davefx-medium.onnx.json" es_ES-davefx-medium.onnx.json \
  0e0dda87c732f6f38771ff274a6380d9252f327dca77aa2963d5fbdf9ec54842

docker build -q -t crazyfox-build "$REPO/packaging" >/dev/null
docker run --rm -e VERSION="$VERSION" -v "$REPO:/repo:ro" -v "$REPO/build/debs:/out" crazyfox-build sh -c '
  set -e
  R=/work/crazyfox-piper; L=$R/usr/lib/crazyfox/piper; V=$R/usr/share/crazyfox/piper; D=$R/usr/share/doc/crazyfox-piper
  mkdir -p /work/x $L $V $D $R/DEBIAN
  tar xzf /repo/build/src/piper/piper_linux_x86_64.tar.gz -C /work/x
  cd /work/x/piper
  cp -a piper libonnxruntime.so.1.14.1 libpiper_phonemize.so.1 libpiper_phonemize.so.1.2.0 \
    libespeak-ng.so.1 libespeak-ng.so.1.52.0.1 $L/
  # Données de prononciation : tout sauf les dictionnaires des langues sans voix Piper (environ 17 Mo).
  cp -a espeak-ng-data $L/
  find $L/espeak-ng-data -maxdepth 1 -name "*_dict" ! -name fr_dict ! -name en_dict -delete
  cp /repo/build/src/piper/fr_FR-* /repo/build/src/piper/en_GB-* $V/
  chmod -R u=rwX,go=rX $R
  cp /repo/packaging/piper/copyright $D/
  sed -e "s/@VERSION@/$VERSION/" -e "s/@SIZE@/$(du -sk --exclude=DEBIAN $R | cut -f1)/" /repo/packaging/piper/control > $R/DEBIAN/control
  dpkg-deb --root-owner-group -Zxz --build $R /out/crazyfox-piper_${VERSION}_amd64.deb

  # Voix des langues à ajouter : modèle Piper et dictionnaire de prononciation espeak-ng de la langue.
  voice() { # voice CODE MODÈLE
    R=/work/crazyfox-voice-$1; D=$R/usr/share/doc/crazyfox-voice-$1
    mkdir -p $R/usr/lib/crazyfox/piper/espeak-ng-data $R/usr/share/crazyfox/piper $D $R/DEBIAN
    cp /work/x/piper/espeak-ng-data/$1_dict $R/usr/lib/crazyfox/piper/espeak-ng-data/
    cp /repo/build/src/piper/$2.onnx /repo/build/src/piper/$2.onnx.json $R/usr/share/crazyfox/piper/
    chmod -R u=rwX,go=rX $R
    cp /repo/packaging/piper/voice-$1.copyright $D/copyright
    sed -e "s/@VERSION@/$VERSION/" -e "s/@SIZE@/$(du -sk --exclude=DEBIAN $R | cut -f1)/" \
      /repo/packaging/piper/voice-$1.control > $R/DEBIAN/control
    dpkg-deb --root-owner-group -Zxz --build $R /out/crazyfox-voice-$1_${VERSION}_all.deb
  }
  voice es es_ES-davefx-medium
'
ls -la "$REPO"/build/debs/crazyfox-piper* "$REPO"/build/debs/crazyfox-voice-*
