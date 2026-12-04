#!/bin/sh
# Mémoire réellement utilisée par la session CrazyFox (PSS : pages partagées réparties).
# Usage : sh image/dev-vm/measure-ram.sh   (dans la session, après 1 minute d'inactivité)
set -eu

pss() { # somme des PSS (ko) des processus dont le nom correspond au motif
  total=0
  for pid in $(pgrep -f "$1" || true); do
    kb=$(awk '/^Pss:/ {print $2}' "/proc/$pid/smaps_rollup" 2>/dev/null || echo 0)
    total=$((total + ${kb:-0}))
  done
  echo "$total"
}

printf '%-28s %8s\n' "Composant" "Mo (PSS)"
grand=0
for entry in "labwc:labwc" "foxshell:foxshell" "WebKit (processus web):WebKitWebProcess" \
             "WebKit (réseau):WebKitNetworkProcess" "foxd:/usr/bin/foxd" \
             "PipeWire + WirePlumber:pipewire|wireplumber" "NetworkManager:NetworkManager"; do
  label="${entry%%:*}"; pattern="${entry#*:}"
  kb=$(pss "$pattern")
  grand=$((grand + kb))
  printf '%-28s %8s\n' "$label" "$((kb / 1024))"
done
printf '%-28s %8s\n' "Total session" "$((grand / 1024))"
echo
free -m | awk 'NR<=2'
echo "Objectif phase 0 : système complet < 450 Mo utilisés (colonne « used »)."
