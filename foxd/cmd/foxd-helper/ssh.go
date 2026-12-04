package main

import (
	"errors"
	"log"
	"os"

	"github.com/godbus/dbus/v5"

	"crazyfox/foxd/internal/helper"
)

// Connexion à distance (SSH), Réglages > Comptes : réservée aux administrateurs (groupe sudo), avec leur
// mot de passe ; règles dans sshdConfig, livré par crazyfox-session avant le serveur. Le serveur
// (openssh-server, quelques Mo) s'installe à la première activation : Internet nécessaire. Jamais en live.
const (
	sshdConfig = "/etc/ssh/sshd_config.d/crazyfox.conf"
	sshdBinary = "/usr/sbin/sshd"
)

// SetSSH active (installation au besoin : tâche « ssh », progression par signaux) ou coupe le serveur SSH.
func (h *Helper) SetSSH(sender dbus.Sender, enabled bool) *dbus.Error {
	if helper.IsLive() {
		return invalid("live")
	}
	if !enabled {
		done, derr := h.begin(sender, actionSystem)
		if derr != nil {
			return derr
		}
		defer done()
		aptJob.Lock()
		busy := aptJob.running == "ssh" // installation en cours : la couper laisserait le paquet à moitié configuré
		aptJob.Unlock()
		if busy {
			return invalid("busy")
		}
		if _, err := os.Stat(sshdBinary); err != nil {
			return nil // jamais installé : rien n'écoute
		}
		_ = run("systemctl", "disable", "--now", "ssh.socket") // activation par socket : absente par défaut
		if err := run("systemctl", "disable", "--now", "ssh.service"); err != nil {
			return failed(err)
		}
		if err := reloadFirewall(); err != nil { // port 22 refermé (le serveur est déjà arrêté)
			log.Print(err)
		}
		return nil
	}
	// Garde-fou : sans les règles de CrazyFox, le serveur accepterait tous les comptes.
	if _, err := os.Stat(sshdConfig); err != nil {
		return failed(errors.New("SSH : " + sshdConfig + " absent"))
	}
	// Activer demande le mot de passe (action « packages ») : installer un serveur et ouvrir le port 22 sur
	// le réseau local ne doit pas être possible à un programme lancé dans la session (l'action « system »
	// est accordée d'office aux administrateurs). La coupure, elle, reste sans mot de passe.
	return h.startJobAs(sender, actionPackages, "ssh", func(progress func(float64, string)) error {
		progress(0, "")
		if _, err := os.Stat(sshdBinary); err != nil {
			if err := runApt(progress, 0, 90, "install", "--no-install-recommends", "openssh-server"); err != nil {
				return err
			}
		}
		// Le service vérifie lui-même la configuration avant de démarrer (ExecStartPre=sshd -t) : la vérifier
		// ici échouait une fois le service arrêté (/run/sshd n'existe que pendant qu'il tourne). Redémarrage :
		// la configuration de CrazyFox est relue même si le serveur tournait déjà.
		if err := run("systemctl", "enable", "ssh.service"); err != nil {
			return err
		}
		if err := run("systemctl", "restart", "ssh.service"); err != nil {
			return err
		}
		if err := reloadFirewall(); err != nil { // port 22 ouvert dans le pare-feu une fois le serveur prêt
			return err
		}
		progress(100, "")
		return nil
	})
}

// reloadFirewall : le pare-feu relit l'état de SSH (port 22 ouvert seulement s'il est activé). « reload »
// remplace les règles d'un bloc ; « restart » passerait par un instant sans table, donc sans filtrage.
func reloadFirewall() error {
	if err := run("systemctl", "reload", "crazyfox-firewall.service"); err != nil {
		return run("systemctl", "start", "crazyfox-firewall.service") // pas encore démarré
	}
	return nil
}

// InstallCopyTools : client SSH et rsync, pour l'utilitaire torrent (copie vers un autre PC). Installés
// avec les clients torrent par la logithèque ; cette action sert à ceux qui les avaient déjà. Liste fermée.
func (h *Helper) InstallCopyTools(sender dbus.Sender) *dbus.Error {
	return h.startJobAs(sender, actionPackages, "copytools", func(progress func(float64, string)) error {
		progress(0, "")
		if err := runApt(progress, 0, 100, "install", "--no-install-recommends", "openssh-client", "rsync"); err != nil {
			return err
		}
		progress(100, "")
		return nil
	})
}
