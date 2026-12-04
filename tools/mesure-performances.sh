#!/bin/sh
# Mêmes mesures que la rubrique « Performances » du rapport de diagnostic de CrazyFox (foxd/internal/diag),
# pour comparer sur le même ordinateur avec une autre distribution (Linux Mint en live, par exemple).
# Usage : sh mesure-performances.sh > mesures.txt   (après 2 minutes de repos, sans application ouverte)
echo "== Distribution =="; . /etc/os-release; echo "$PRETTY_NAME"; uname -r
echo; echo "== Mémoire =="; free -m
echo; echo "== Démarrage =="; systemd-analyze
echo; echo "== Services les plus lents au démarrage =="; systemd-analyze blame --no-pager | head -12
echo; echo "== Chaîne critique du démarrage =="; systemd-analyze critical-chain --no-pager
echo; echo "== Disques (ROTA 1 = disque dur, 0 = SSD) =="; lsblk -d -o NAME,ROTA,TRAN,SIZE,MODEL
echo; echo "== Mémoire par programme =="
for p in /proc/[0-9]*; do n=$(cat $p/comm 2>/dev/null) || continue
  k=$(awk '/^Pss:/{print $2}' $p/smaps_rollup 2>/dev/null); t=PSS
  [ -z "$k" ] && { k=$(awk '/^VmRSS:/{print $2}' $p/status 2>/dev/null); t=RSS; }
  [ -n "$k" ] && [ "$k" -gt 0 ] && echo "$k $t $n"
done | awk '{m[$3" ("$2")"]+=$1; c[$3" ("$2")"]++; s+=$1} END {for (n in m) printf "%7.1f Mo  %2d × %s\n", m[n]/1024, c[n], n; printf "%7.1f Mo  total\n", s/1024}' | sort -rn | head -25
echo; echo "== Processeur sur 5 secondes =="
cat /proc/loadavg; LC_ALL=C top -b -d 5 -n 2 -w 120 | awk '/^top -/{n++} n==2' | sed -n '3p;7,18p'
echo; echo "== Disque =="; df -h /
