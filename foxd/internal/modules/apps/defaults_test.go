package apps

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func defaultsModule(t *testing.T) (*Module, string, string) {
	share, home, sys := t.TempDir(), t.TempDir(), t.TempDir()
	apps := filepath.Join(share, "applications")
	os.MkdirAll(apps, 0o755)
	write := func(name, body string) { os.WriteFile(filepath.Join(apps, name), []byte(body), 0o644) }
	write("firefox.desktop", "[Desktop Entry]\nType=Application\nName=Firefox\nExec=firefox %u\nMimeType=text/html;x-scheme-handler/http;x-scheme-handler/https;application/pdf;\n")
	write("vlc.desktop", "[Desktop Entry]\nType=Application\nName=VLC\nExec=vlc %U\nMimeType=video/mp4;audio/mpeg;\n")
	write("mpv.desktop", "[Desktop Entry]\nType=Application\nName=mpv\nExec=mpv %U\nMimeType=video/mp4;video/webm;\n")
	write("mousepad.desktop", "[Desktop Entry]\nType=Application\nName=Mousepad\nExec=mousepad %F\nMimeType=text/plain;\n")
	os.WriteFile(filepath.Join(apps, "mimeinfo.cache"), []byte("[MIME Cache]\naudio/mpeg=absent.desktop;vlc.desktop;\n"), 0o644)
	os.WriteFile(filepath.Join(sys, "crazyfox-mimeapps.list"), []byte("[Default Applications]\nvideo/mp4=absent.desktop;vlc.desktop;\ntext/plain=mousepad.desktop\n"), 0o644)
	m := &Module{locale: func() string { return "fr" }, desktop: "CrazyFox", dirs: []string{share}, ConfigHome: home, configDirs: []string{sys}}
	return m, home, sys
}

func find(ds []Default, role string) Default {
	for _, d := range ds {
		if d.Role == role {
			return d
		}
	}
	return Default{}
}

func TestDefaults(t *testing.T) {
	m, home, _ := defaultsModule(t)
	ds := m.Defaults()
	if v := find(ds, "video"); v.Current != "vlc" || len(v.Candidates) != 2 {
		t.Fatalf("vidéo : %+v (attendu VLC, première application installée de la liste, et 2 candidates)", v)
	}
	if b := find(ds, "browser"); b.Current != "" || len(b.Candidates) != 1 {
		t.Fatalf("navigateur : %+v", b)
	}
	if mu := find(ds, "music"); mu.Current != "vlc" {
		t.Fatalf("musique (cache des types) : %+v", mu)
	}
	os.WriteFile(filepath.Join(home, "mimeapps.list"), []byte("[Added Associations]\nimage/png=gimp.desktop;\n"), 0o644)
	if err := m.SetDefault("video", "mpv"); err != nil {
		t.Fatal(err)
	}
	if v := find(m.Defaults(), "video"); v.Current != "mpv" {
		t.Fatalf("choix de l'utilisateur ignoré : %+v", v)
	}
	b, _ := os.ReadFile(filepath.Join(home, "mimeapps.list"))
	s := string(b)
	if !strings.Contains(s, "[Added Associations]\nimage/png=gimp.desktop;") || !strings.Contains(s, "video/webm=mpv.desktop;") {
		t.Fatalf("mimeapps.list :\n%s", s)
	}
	if err := m.SetDefault("video", "mpv"); err != nil { // deuxième fois : pas de doublon
		t.Fatal(err)
	}
	b, _ = os.ReadFile(filepath.Join(home, "mimeapps.list"))
	if strings.Count(string(b), "video/mp4=") != 1 || strings.Count(string(b), "[Default Applications]") != 1 {
		t.Fatalf("doublons :\n%s", b)
	}
	if err := m.SetDefault("video", "mousepad"); err == nil {
		t.Fatal("Mousepad accepté pour la vidéo")
	}
	if err := m.SetDefault("inconnu", "vlc"); err == nil {
		t.Fatal("catégorie inconnue acceptée")
	}
}

// Le fichier propre au bureau, dans le dossier de l'utilisateur, passe avant mimeapps.list : le choix l'emporte quand même.
func TestDefaultsOverDesktopFile(t *testing.T) {
	m, home, _ := defaultsModule(t)
	os.WriteFile(filepath.Join(home, "crazyfox-mimeapps.list"), []byte("[Default Applications]\nvideo/mp4=vlc.desktop\nx-other=y.desktop\n"), 0o644)
	if err := m.SetDefault("video", "mpv"); err != nil {
		t.Fatal(err)
	}
	if v := find(m.Defaults(), "video"); v.Current != "mpv" {
		t.Fatalf("%+v", v)
	}
	b, _ := os.ReadFile(filepath.Join(home, "crazyfox-mimeapps.list"))
	if strings.Contains(string(b), "video/mp4") || !strings.Contains(string(b), "x-other=y.desktop") {
		t.Fatalf("crazyfox-mimeapps.list :\n%s", b)
	}
}
