package diag

import (
	"strings"
	"testing"
)

func TestClean(t *testing.T) {
	var a Anonymizer
	a.Add("jean", "utilisateur1")
	a.Add("Jean Dupont", "Utilisateur 1")
	a.Add("pc-de-jean", "ordinateur")
	a.Add("Livebox-1234", "réseau1")
	a.Add("a", "court") // trop court : ignoré
	in := strings.Join([]string{
		"/home/jean/Documents ouvert par Jean Dupont sur pc-de-jean",
		"wlp2s0: connecté à Livebox-1234 (aa:BB:cc:11:22:33) adresse 192.168.1.42 passerelle fe80::1c2d:3e4f:5a6b:7c8d",
		"écrire à jean.dupont@exemple.fr ; boucle 127.0.0.1 ; 12:34:56 heure ; erreur glib::Error",
	}, "\n")
	out := a.Clean(in)
	for _, leak := range []string{"jean", "Jean", "Dupont", "Livebox", "aa:BB", "192.168", "fe80::1c2d", "exemple.fr"} {
		if strings.Contains(out, leak) {
			t.Errorf("%q encore présent :\n%s", leak, out)
		}
	}
	for _, keep := range []string{"/home/utilisateur1/Documents", "Utilisateur 1", "ordinateur", "réseau1", "127.0.0.1", "12:34:56", "Documents", "passerelle", "glib::Error"} {
		if !strings.Contains(out, keep) {
			t.Errorf("%q perdu :\n%s", keep, out)
		}
	}
}

// Le compte par défaut s'appelle comme le produit : seul son dossier personnel est masqué.
func TestProductName(t *testing.T) {
	var a Anonymizer
	a.Add("crazyfox", "utilisateur1")
	a.Add("CrazyFox", "Utilisateur 1")
	a.Add("lea", "utilisateur2")
	out := a.Clean("Rapport CrazyFox\ncrazyfox-daemon 0.2.11\n/usr/share/crazyfox/shell\n/home/crazyfox/Documents\nsession de lea, fichier lea.txt, compte leanne")
	for _, keep := range []string{"Rapport CrazyFox", "crazyfox-daemon 0.2.11", "/usr/share/crazyfox/shell", "/home/utilisateur1/Documents", "session de utilisateur2", "lea.txt", "leanne"} {
		if !strings.Contains(out, keep) {
			t.Errorf("%q absent :\n%s", keep, out)
		}
	}
}

func TestCleanKeepsSystemdUnits(t *testing.T) {
	a := &Anonymizer{}
	out := a.Clean("146ms user@1000.service\ngetty@tty1.service\nécrire à jean.dupont@exemple.fr")
	if !strings.Contains(out, "user@1000.service") || !strings.Contains(out, "getty@tty1.service") || strings.Contains(out, "exemple.fr") {
		t.Fatalf("anonymisation : %q", out)
	}
}
