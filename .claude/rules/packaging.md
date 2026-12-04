---
paths:
  - "debian/**"
  - "packaging/**"
  - "image/**"
---
# Paquets, image et VM

Avant un changement : lire `dev/image-et-installation.md` et, pour le dépôt APT ou le site,
`dev/securite-et-mises-a-jour.md`.

- Paquets construits dans Docker depuis une copie propre : `sh packaging/build-debs.sh` (résultat `build/debs/`).
- Scripts `postinst` idempotents : ils tournent à chaque mise à jour d'un système installé.
- Distinguer le live et le système installé (pas de verrouillage en live, initramfs `MODULES=dep` jamais
  en live, paquets du live retirés à l'installation).
- Taille : chaque paquet ou firmware ajouté à l'ISO se justifie (budget ISO dans `dev/vision.md`).
- Sous WSL2/Docker Desktop, `sync` bloque : déjà neutralisé dans l'image de construction.
- Vérifier : ISO avec `sh image/iso/test.sh install` (ou `install offline`) puis `boot` ; session avec
  `sh image/qemu/vm.sh deploy`. En UEFI : `UEFI=1`.
- La VM est en AZERTY, mais `sendkey` envoie des touches QWERTY physiques (`a`→q, `z`→w, `m`→,) ;
  `image/iso/keys.py fr` fait la conversion.
- `packaging/publish-site.sh` et tout envoi sur le serveur : seulement sur demande.
