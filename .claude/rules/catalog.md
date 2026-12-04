---
paths:
  - "catalog/**"
---
# Catalogues signés

Lire `dev/logitheque-et-bibliotheque.md` avant de changer le format.

- Chaque `*.json` a sa signature `*.json.sig` : un catalogue modifié sans être signé est refusé par foxd.
- Après modification, il faut le signer, ce qui demande la clé privée de `keys/` (jamais dans Git).
  Ne signer que si l'utilisateur le demande :
  `cd foxd && go run ./cmd/sign-catalog -key ../keys/catalog-ed25519.key ../catalog/<fichier>.json`.
- Augmenter `version` à chaque changement (foxd refuse un catalogue plus ancien que celui en cache).
- Textes en fr et en ; `size_mb` et `min_ram_mb` exacts (garde-fous de la logithèque).
