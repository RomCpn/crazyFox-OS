package diag

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"crazyfox/foxd/internal/helper"
)

// Standard : masque les comptes, le nom de l'ordinateur et les réseaux enregistrés.
func Standard() *Anonymizer {
	a := &Anonymizer{}
	for i, u := range helper.Accounts() {
		a.Add(u.FullName, fmt.Sprintf("Utilisateur %d", i+1))
		a.Add(u.Name, fmt.Sprintf("utilisateur%d", i+1))
	}
	if h, err := os.Hostname(); err == nil {
		a.Add(h, "ordinateur")
	}
	if out, err := run(context.Background(), "nmcli", "-t", "-f", "NAME", "connection", "show"); err == nil {
		for i, name := range strings.Split(strings.TrimSpace(out), "\n") {
			if name != "lo" {
				a.Add(name, fmt.Sprintf("réseau%d", i+1))
			}
		}
	}
	return a
}

func run(ctx context.Context, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	return string(out), err
}

// section : sortie d'une commande (absente ou en échec : signalé, sans arrêter le rapport).
func section(b *strings.Builder, title string, cmd ...string) {
	fmt.Fprintf(b, "\n== %s ==\n$ %s\n", title, strings.Join(cmd, " "))
	if _, err := exec.LookPath(cmd[0]); err != nil {
		b.WriteString("(commande absente)\n")
		return
	}
	out, err := run(context.Background(), cmd[0], cmd[1:]...)
	b.WriteString(strings.TrimRight(out, "\n") + "\n")
	if err != nil && out == "" {
		fmt.Fprintf(b, "(échec : %v)\n", err)
	}
}

// Mémoire par programme (même nom additionné) : PSS (part réelle des pages partagées) pour les programmes
// de la session, RSS pour ceux du système (illisibles sans droits). Commande reprise telle quelle pour
// comparer avec une autre distribution.
const memByProgram = `for p in /proc/[0-9]*; do n=$(cat $p/comm 2>/dev/null) || continue; ` +
	`k=$(awk '/^Pss:/{print $2}' $p/smaps_rollup 2>/dev/null); t=PSS; ` +
	`[ -z "$k" ] && { k=$(awk '/^VmRSS:/{print $2}' $p/status 2>/dev/null); t=RSS; }; ` +
	`[ -n "$k" ] && [ "$k" -gt 0 ] && echo "$k $t $n"; done | ` +
	`awk '{m[$3" ("$2")"]+=$1; c[$3" ("$2")"]++; s+=$1} END {for (n in m) printf "%7.1f Mo  %2d × %s\n", m[n]/1024, c[n], n; printf "%7.1f Mo  total\n", s/1024}' | sort -rn | head -25`

// Report : rapport complet, anonymisé. systemJournal : erreurs du journal système (par foxd-helper).
func Report(version string, systemJournal string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Rapport de diagnostic CrazyFox\nCréé le %s\nVersion : %s\n", time.Now().Format("2006-01-02 15:04"), version)
	b.WriteString("Les noms des comptes, de l'ordinateur et des réseaux, les adresses IP et MAC et les courriels sont masqués.\n")
	section(&b, "Paquets CrazyFox", "dpkg-query", "-W", "-f", "${Package} ${Version}\n", "crazyfox*")
	section(&b, "Système", "uname", "-srvmo")
	section(&b, "Debian", "cat", "/etc/debian_version")
	section(&b, "Allumé depuis", "uptime", "-p")
	section(&b, "Processeur", "lscpu")
	section(&b, "Mémoire", "free", "-m")
	section(&b, "Performances : démarrage", "systemd-analyze")
	section(&b, "Performances : services les plus lents au démarrage", "sh", "-c", "systemd-analyze blame --no-pager | head -12")
	section(&b, "Performances : chaîne critique du démarrage", "systemd-analyze", "critical-chain", "--no-pager")
	section(&b, "Performances : disques (ROTA 1 = disque dur, 0 = SSD)", "lsblk", "-d", "-o", "NAME,ROTA,TRAN,SIZE,MODEL")
	section(&b, "Performances : initramfs", "sh", "-c", "ls -la /boot/initrd.img-$(uname -r); grep -h '^MODULES\\|^COMPRESS' /etc/initramfs-tools/initramfs.conf /etc/initramfs-tools/conf.d/* 2>/dev/null; echo \"Paquets du live : $(dpkg-query -W -f '${db:Status-Abbrev}|${Package}\\n' 'live-*' 2>/dev/null | awk -F'|' '/^ii/ { printf \"%s \", $2 }')\"")
	section(&b, "Performances : mémoire par programme", "sh", "-c", memByProgram)
	section(&b, "Performances : processeur sur 5 secondes (pendant la création du rapport)", "sh", "-c",
		"cat /proc/loadavg; LC_ALL=C top -b -d 5 -n 2 -w 120 | awk '/^top -/{n++} n==2' | sed -n '3p;7,18p'")
	section(&b, "Disques", "df", "-h", "-x", "tmpfs", "-x", "devtmpfs", "-x", "efivarfs")
	section(&b, "Périphériques PCI", "lspci", "-nnk")
	section(&b, "Périphériques USB", "lsusb")
	section(&b, "Écrans", "wlr-randr")
	section(&b, "Réseau", "nmcli", "general")
	section(&b, "Cartes réseau", "nmcli", "device")
	section(&b, "Pare-feu et connexion à distance (SSH)", "sh", "-c", `echo "pare-feu : $(systemctl is-active crazyfox-firewall.service 2>&1)"; if [ -x /usr/sbin/sshd ]; then echo "SSH : démarrage $(systemctl is-enabled ssh.service 2>&1), état $(systemctl is-active ssh.service 2>&1)"; else echo "SSH : serveur non installé (désactivé)"; fi`)
	section(&b, "Radios (Wi-Fi, Bluetooth)", "sh", "-c", `for d in /sys/class/rfkill/rfkill*; do [ -e "$d" ] && echo "$(cat $d/type) $(cat $d/name) coupé=$(cat $d/soft) coupé-matériel=$(cat $d/hard)"; done; true`)
	section(&b, "Son", "wpctl", "status")
	section(&b, "Batterie", "sh", "-c", "cat /sys/class/power_supply/*/uevent 2>/dev/null")
	section(&b, "Journal de la session (avertissements et erreurs)", "journalctl", "--user", "-b", "-p", "warning", "-n", "300", "--no-pager")
	b.WriteString("\n== Journal du système (erreurs) ==\n" + strings.TrimRight(systemJournal, "\n") + "\n")
	return Standard().Clean(b.String())
}
