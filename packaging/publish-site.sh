#!/bin/sh
# Prépare build/site/crazyfox-os/, à téléverser tel quel dans https://crazyfox.alchimiedupixel.fr/crazyfox-os/ :
#   apt/      dépôt APT signé (mises à jour de CrazyFox), généré par packaging/publish-repo.sh
#   catalog/  catalogues signés : logithèque, sélections de la bibliothèque, modèles de l'assistant
#   outils/   script de mesure des performances (comparaison avec une autre distribution)
#   iso/      dernière ISO et son SHA256SUMS (seulement si elle ne contient pas de fichiers de test)
#   site.json   données de la page : version, ISO, nouveautés (changelog), catalogues, langues, accessibilité
#               (tools/site-index.mjs) ; seul fichier de la page qui change d'une version à l'autre
#   index.html, logo.png, logo@2x.png   page fixe (packaging/site/index.html, qui lit site.json) : à n'envoyer
#               qu'une fois, ou quand la page elle-même change
# Usage : sh packaging/publish-site.sh [stable|beta]   (après packaging/build-debs.sh)
# Remplacer le dossier entier sur le serveur : les fichiers d'un ancien dépôt mélangés au nouveau
# casseraient les signatures.
set -eu
REPO="$(cd "$(dirname "$0")/.." && pwd)"
OUT="$REPO/build/site/crazyfox-os"
VERSION=$(head -1 "$REPO/debian/changelog" | cut -d'(' -f2 | cut -d')' -f1)

ISO="$REPO/build/iso/crazyfox-$VERSION-amd64.iso"
# Sommes de contrôle de l'ISO, signées avec la clé du dépôt par publish-repo.sh (SHA256SUMS.gpg) : une
# seule demande de phrase de passe pour tout.
rm -f "$REPO/build/iso/SHA256SUMS" "$REPO/build/iso/SHA256SUMS.gpg"
if [ -f "$ISO" ] && [ ! -e "$ISO.test-files" ]; then
  (cd "$REPO/build/iso" && sha256sum "$(basename "$ISO")" > SHA256SUMS)
fi

# Le dépôt est reconstruit de zéro : seule la version courante des paquets y figure.
docker run --rm -v "$REPO/build:/b" debian:trixie-slim rm -rf /b/apt /b/site
sh "$REPO/packaging/publish-repo.sh" "${1:-stable}"

mkdir -p "$OUT/catalog"
cp -r "$REPO/build/apt" "$OUT/apt"
rm -rf "$OUT/apt/conf" "$OUT/apt/db" # internes à reprepro, inutiles (et à ne pas publier)
for f in apps.json zim-selections.json models.json; do
  cp "$REPO/catalog/$f" "$REPO/catalog/$f.sig" "$OUT/catalog/"
done

if [ -f "$ISO" ]; then
  if [ -e "$ISO.test-files" ]; then
    echo "ISO $VERSION non copiée : construite avec CRAZYFOX_TEST_FILES=1 (fichiers personnels)."
  else
    mkdir -p "$OUT/iso"
    # Lien physique plutôt que copie : 1,7 Go de moins sur le disque. L'ISO appartient à root (construite
    # dans Docker) et protected_hardlinks interdit le lien à un autre utilisateur : il est donc fait dans Docker.
    docker run --rm -v "$REPO/build:/b" debian:trixie-slim ln -f "/b/iso/$(basename "$ISO")" /b/site/crazyfox-os/iso/ \
      || cp "$ISO" "$OUT/iso/"
    cp "$REPO/build/iso/SHA256SUMS" "$OUT/iso/"
    cp "$REPO/build/iso/SHA256SUMS.gpg" "$OUT/iso/"
  fi
fi
mkdir -p "$OUT/outils"
cp "$REPO/tools/mesure-performances.sh" "$OUT/outils/"
node "$REPO/tools/site-index.mjs" "$OUT"
echo "Prêt à téléverser : $OUT"
find "$OUT" -maxdepth 3 -type d | sed "s#$REPO/##"
