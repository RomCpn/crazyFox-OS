package main

import (
	"testing"

	"crazyfox/foxd/internal/modules/backup"
	"crazyfox/foxd/internal/modules/copytorrents"
	"crazyfox/foxd/internal/modules/i18n"
	netmod "crazyfox/foxd/internal/modules/net"
)

// Textes des notifications tirés des vraies traductions (shell/i18n).
func TestNotices(t *testing.T) {
	texts = i18n.New("../../../shell/i18n")
	for _, c := range []struct{ got, want string }{
		{updatesNotice(1, "fr").Body, "1 mise à jour prête à être installée : Réglages > Mises à jour."},
		{updatesNotice(3, "fr").Body, "3 mises à jour prêtes à être installées : Réglages > Mises à jour."},
		{updatesNotice(1, "en").Body, "1 update ready to install: Settings > Updates."},
		{batteryNotice(5, 4, "fr").Summary, "Batterie presque vide"},
		{batteryNotice(15, 14, "fr").Body, "Plus que 14 % : pensez à brancher l'ordinateur."},
		{copyTorrentsNotice(copytorrents.Result{OK: true, Copied: 2, Bytes: 1_500_000_000, Deleted: 1}, "salon", "fr").Body,
			"2 fichiers, 1,5 Go. 1 fichier supprimé de cet ordinateur après vérification."},
		{copyTorrentsNotice(copytorrents.Result{OK: true, Copied: 1, Bytes: 2_500_000_000}, "salon", "en").Body, "1 file, 2.5 GB."},
		{backupNotice(backup.Result{Error: "backup_no_space", Need: 3_200_000_000, Free: 1_100_000_000}, "Clé", "fr").Body,
			"Il faut 3,2 Go, il en reste 1,1 Go. Videz les anciennes versions dans Réglages > Sauvegarde, ou libérez de la place."},
		{backupNotice(backup.Result{OK: true}, "Clé", "fr").Summary, "Sauvegarde terminée sur « Clé »"},
		{vpnNotice(netmod.VPNEvent{Name: "Maison", Event: "failed", Reason: "auth"}, nil, "fr").Body,
			"Maison : Identifiant ou mot de passe refusé par le service VPN : vérifiez-les dans Réglages > VPN."},
		{vpnNotice(netmod.VPNEvent{Name: "Maison", Event: "lost"}, []string{"qBittorrent"}, "fr").Body,
			"La connexion « Maison » s'est interrompue : le trafic ne passe plus par le VPN. Fermé pour que les téléchargements ne continuent pas hors du VPN : qBittorrent."},
		{oomNotice("firefox", "Firefox", "fr").Actions[0].Label, "Gestionnaire de tâches"},
		{torrentNotice("qBittorrent", false, "en").Actions[0].Label, "VPN settings"},
	} {
		if c.got != c.want {
			t.Errorf("\n reçu   : %q\n attendu : %q", c.got, c.want)
		}
	}
}
