---
paths:
  - "foxshell/**"
---
# foxshell (C, GTK 4, WebKitGTK 6)

Avant un changement : lire les § 4 et 8 de `dev/architecture.md`.

- Un seul `WebKitWebContext` partagé par toutes les surfaces (RAM) ; fenêtres fermées détruites et mémoire rendue.
- Schéma privé `crazyfox://` : fichiers du shell en lecture seule + relais `/api/*` vers le socket de foxd.
  Aucun port TCP, CSP stricte : le shell n'accède pas directement au réseau.
- Flux d'événements relayé par foxshell lui-même (`window.foxEvent`), pas par un `fetch` en flux.
- Annonces pour Orca : `gtk_accessible_announce` (appelé par `shell/core/announce.js`).
- Mode léger sans GPU (`--no-gpu`) : aucune surface transparente.
- WebKitGTK n'est jamais patché ni recompilé : contourner ici si c'est simple et sûr, sinon le signaler.
- meson n'est pas installé sur le poste de dev : compiler et tester dans la VM (`sh image/qemu/vm.sh deploy`).
