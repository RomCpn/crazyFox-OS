#!/bin/sh
# Construit crazyfox-llama (llama.cpp, toutes les variantes CPU) → build/debs/
set -eu
REPO="$(cd "$(dirname "$0")/.." && pwd)"
TAG=b10950
SHA=d8ca39347117a8958978082f7a9c7f3adb66fd616147cd7d09bb4a26a18a2f2d
TAR="$REPO/build/src/llama.cpp-$TAG.tar.gz"
mkdir -p "$REPO/build/src" "$REPO/build/debs"
[ -f "$TAR" ] || curl -fsSL -o "$TAR" "https://github.com/ggml-org/llama.cpp/archive/refs/tags/$TAG.tar.gz"
echo "$SHA  $TAR" | sha256sum -c --quiet
docker build -q -t crazyfox-build "$REPO/packaging" >/dev/null
docker run --rm -e TAG="$TAG" -v "$REPO:/repo:ro" -v "$REPO/build/debs:/out" crazyfox-build sh -c '
  set -e
  mkdir -p /work && cd /work
  cp /repo/build/src/llama.cpp-$TAG.tar.gz crazyfox-llama_0.0.$TAG.orig.tar.gz
  tar xzf crazyfox-llama_0.0.$TAG.orig.tar.gz && mv llama.cpp-$TAG crazyfox-llama-0.0.$TAG
  cp -r /repo/packaging/llama/debian crazyfox-llama-0.0.$TAG/
  cd crazyfox-llama-0.0.$TAG
  dpkg-buildpackage -us -uc -b -j$(nproc) >/work/build.log 2>&1 || { tail -40 /work/build.log; exit 1; }
  cp /work/*.deb /out/
  tail -2 /work/build.log
'
ls -la "$REPO"/build/debs/crazyfox-llama*
