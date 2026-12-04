package copytorrents

import (
	"regexp"
	"strings"
)

// Fichiers créés sur le PC de destination par le guide.
const (
	targetConf = "/etc/ssh/sshd_config.d/10-crazyfox-to-pc.conf"
	targetKeys = "/etc/ssh/authorized_keys" // un fichier par compte
	rrsync     = "/usr/bin/rrsync"          // paquet rsync de Debian et d'Ubuntu (3.2.4 et suivants)
)

// shQuote entoure s d'apostrophes pour un shell POSIX.
func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

var plainPath = regexp.MustCompile(`^[A-Za-z0-9/._-]+$`)

// KeyLine : ligne de la clé de ce PC sur le PC de destination. La clé ne marche que depuis ip, et
// seulement pour la commande crazyfox-to-pc (remote.go) : ajouter des fichiers dans dest (rrsync -wo
// -no-del), en lister les noms, les renommer sans rien remplacer ; restrict (ni terminal, ni redirection). Le commentaire de la clé (crazyfox-to-pc@<nom du PC>) permet de
// remplacer l'ancienne ligne de ce PC quand la clé change (réinstallation).
func KeyLine(ip, dest, publicKey string) string {
	d := dest
	if !plainPath.MatchString(d) {
		d = "'" + d + "'" // Validate refuse les apostrophes dans dest
	}
	return `from="` + ip + `",restrict,command="` + remoteCmd + ` ` + d + `" ` + publicKey
}

// sedLiteral : commentaire de clé (crazyfox-to-pc@<nom>, lettres, chiffres, « . », « - », « _ ») dans une
// expression de sed.
func sedLiteral(s string) string {
	return strings.ReplaceAll(regexp.MustCompile(`[^A-Za-z0-9@._-]`).ReplaceAllString(s, ""), ".", `\.`)
}

// Guide : commandes à lancer, dans l'ordre, sur le PC de destination (Debian, Ubuntu, Linux Mint…).
// Chacune tient sur une ligne : le bouton Copier du shell la copie telle quelle.
func Guide(c Config, ip, publicKey, hostname string) []Step {
	keys := targetKeys + "/" + c.User
	comment := "crazyfox-to-pc@" + hostname
	if f := strings.Fields(publicKey); len(f) >= 3 {
		comment = f[2]
	}
	essai := shQuote(c.Dest + "/.crazyfox-essai")
	return []Step{
		// Serveur SSH et rsync (rrsync en fait partie).
		{ID: "install", Command: "sudo apt install -y openssh-server rsync python3"},
		// rrsync et Python présents, et droit d'écrire dans le dossier de destination.
		{ID: "check", Command: "test -x " + rrsync + " && test -x /usr/bin/python3 && touch " + essai + " && rm " + essai + " && echo OK"},
		// Empreinte du PC de destination, à comparer avec celle que l'utilitaire a lue.
		{ID: "fingerprint", Command: "ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub"},
		// Clés seulement, lues dans /etc/ssh/authorized_keys/<compte> (les anciennes clés de ~/.ssh ne
		// servent plus), pas de mot de passe, pas de root. Tailscale SSH n'est pas concerné.
		{ID: "config", Command: "printf '%s\\n' 'PasswordAuthentication no' 'KbdInteractiveAuthentication no' 'PermitRootLogin no' " +
			"'AuthorizedKeysFile " + targetKeys + "/%u' | sudo tee " + targetConf},
		// Commande permise à la clé (envoi, liste des noms, renommage).
		{ID: "script", Command: scriptCommand()},
		// Clé de ce PC, à la place de son ancienne ligne s'il y en avait une.
		{ID: "key", Command: "sudo mkdir -p " + targetKeys + " && sudo touch " + keys +
			" && sudo sed -i '/ " + sedLiteral(comment) + "$/d' " + keys +
			" && echo " + shQuote(KeyLine(ip, c.Dest, publicKey)) + " | sudo tee -a " + keys},
		{ID: "restart", Command: "sudo sshd -t && sudo systemctl restart ssh && echo OK"},
	}
}
