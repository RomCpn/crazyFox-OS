package settings

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "régénérer image/config/labwc/rc.xml")

// Le rc.xml livré avec l'image doit être exactement celui que foxd génère par défaut.
func TestLabwcRCMatchesImage(t *testing.T) {
	const path = "../../../../image/config/labwc/rc.xml"
	want := LabwcRC(Defaults().Input, Defaults().Magnifier)
	if *update {
		if err := os.WriteFile(path, want, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatal("image/config/labwc/rc.xml est différent du modèle : go test ./internal/modules/settings -run LabwcRC -update")
	}
}

// Une section <mouse> sans <default/> retire à labwc tous ses clics par défaut : plus de boutons ni de
// déplacement par la barre de titre (régression de la 0.2.12, la loupe ayant ajouté Super+molette).
func TestLabwcRCKeepsDefaultMouse(t *testing.T) {
	rc := string(LabwcRC(Defaults().Input, Defaults().Magnifier))
	if strings.Contains(rc, "<mouse>") && !strings.Contains(rc, "<mouse>\n    <default/>") {
		t.Fatal("section <mouse> sans <default/>")
	}
}

// settings.ini de GTK : clés du thème remplacées ou ajoutées dans [Settings], le reste conservé.
func TestSetINI(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gtk-3.0", "settings.ini")
	keys := map[string]string{"gtk-theme-name": "adw-gtk3-dark", "gtk-application-prefer-dark-theme": "true"}
	setINI(path, keys)
	if b, _ := os.ReadFile(path); string(b) != "[Settings]\ngtk-theme-name=adw-gtk3-dark\ngtk-application-prefer-dark-theme=true\n" {
		t.Fatalf("création :\n%s", b)
	}
	os.WriteFile(path, []byte("[Settings]\ngtk-font-name=Inter 11\ngtk-theme-name = Adwaita\n[Autre]\nx=1\n"), 0o644)
	setINI(path, keys)
	if b, _ := os.ReadFile(path); string(b) != "[Settings]\ngtk-font-name=Inter 11\ngtk-theme-name=adw-gtk3-dark\ngtk-application-prefer-dark-theme=true\n[Autre]\nx=1\n" {
		t.Fatalf("mise à jour :\n%s", b)
	}
}

// foot.ini : écrit à la taille du texte, réécrit quand elle change ; celui de l'utilisateur reste intact.
func TestSetFoot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "foot", "foot.ini")
	setFoot(path, 1)
	if b, _ := os.ReadFile(path); !strings.HasSuffix(string(b), "\n[main]\nfont=monospace:size=11\n") {
		t.Fatalf("création :\n%s", b)
	}
	setFoot(path, 1.75)
	if b, _ := os.ReadFile(path); !strings.HasSuffix(string(b), "font=monospace:size=19.5\n") {
		t.Fatalf("taille du texte :\n%s", b)
	}
	os.WriteFile(path, []byte("[main]\nfont=Hack:size=9\n"), 0o644)
	setFoot(path, 2)
	if b, _ := os.ReadFile(path); string(b) != "[main]\nfont=Hack:size=9\n" {
		t.Fatalf("fichier de l'utilisateur modifié :\n%s", b)
	}
}
