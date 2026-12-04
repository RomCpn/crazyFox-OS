package storage

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEnsureBookmarks(t *testing.T) {
	home := t.TempDir()
	SharedDir = filepath.Join(home, "absent") // dossier commun absent : pas de signet
	conf := filepath.Join(home, ".config")
	_ = os.MkdirAll(filepath.Join(conf, "gtk-3.0"), 0o755)
	_ = os.WriteFile(filepath.Join(conf, "user-dirs.dirs"), []byte(`# commentaire
XDG_DESKTOP_DIR="$HOME/Bureau"
XDG_DOCUMENTS_DIR="$HOME/Documents"
XDG_DOWNLOAD_DIR="$HOME/Téléchargements"
XDG_PUBLICSHARE_DIR="$HOME/Public"
XDG_TEMPLATES_DIR="$HOME/"
`), 0o644)
	// Signet déjà présent (Documents) et signet de l'utilisateur, gardés.
	_ = os.WriteFile(filepath.Join(conf, "gtk-3.0", "bookmarks"), []byte("file://"+home+"/Documents\nsftp://serveur/ Serveur"), 0o644)
	if err := EnsureBookmarks(conf, home, "fr"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(conf, "gtk-3.0", "bookmarks"))
	want := "file://" + home + "/Documents\nsftp://serveur/ Serveur\nfile://" + home + "/T%C3%A9l%C3%A9chargements\n"
	if string(got) != want {
		t.Errorf("signets :\n%s\nattendu :\n%s", got, want)
	}
	if _, err := os.Stat(filepath.Join(home, "Téléchargements")); err != nil {
		t.Error("dossier non créé")
	}
	// Une seule fois : un signet retiré ensuite ne revient pas.
	_ = os.WriteFile(filepath.Join(conf, "gtk-3.0", "bookmarks"), nil, 0o644)
	_ = EnsureBookmarks(conf, home, "fr")
	if got, _ := os.ReadFile(filepath.Join(conf, "gtk-3.0", "bookmarks")); len(got) != 0 {
		t.Errorf("signets remis : %s", got)
	}
}

func TestEnsureBookmarksWithoutUserDirs(t *testing.T) {
	home := t.TempDir()
	conf := filepath.Join(home, ".config")
	if err := EnsureBookmarks(conf, home, "fr"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(conf, "crazyfox", "bookmarks-added")); err == nil {
		t.Error("marqué fait sans dossiers : jamais réessayé")
	}
}

// Compte d'avant la 0.2.28 : Public retiré, Téléchargements avant Documents ; une seule fois.
func TestMigrateBookmarks(t *testing.T) {
	home := t.TempDir()
	SharedDir = filepath.Join(home, "absent")
	conf := filepath.Join(home, ".config")
	_ = os.MkdirAll(filepath.Join(conf, "gtk-3.0"), 0o755)
	_ = os.MkdirAll(filepath.Join(conf, "crazyfox"), 0o755)
	_ = os.WriteFile(filepath.Join(conf, "user-dirs.dirs"), []byte("XDG_DOCUMENTS_DIR=\"$HOME/Documents\"\nXDG_DOWNLOAD_DIR=\"$HOME/Téléchargements\"\nXDG_PUBLICSHARE_DIR=\"$HOME/Public\"\n"), 0o644)
	old := "file://" + home + "/Documents\nfile://" + home + "/Public\nfile://" + home + "/T%C3%A9l%C3%A9chargements\n"
	_ = os.WriteFile(filepath.Join(conf, "gtk-3.0", "bookmarks"), []byte(old), 0o644)
	_ = os.WriteFile(filepath.Join(conf, "crazyfox", "bookmarks-added"), nil, 0o644) // marque d'avant (vide)
	if err := EnsureBookmarks(conf, home, "fr"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(conf, "gtk-3.0", "bookmarks"))
	if want := "file://" + home + "/T%C3%A9l%C3%A9chargements\nfile://" + home + "/Documents\n"; string(got) != want {
		t.Fatalf("signets :\n%s", got)
	}
	// Signets de l'utilisateur : seul Public part, l'ordre reste le sien.
	mine := "file://" + home + "/Documents\nfile://" + home + "/Public\nsftp://nas/ NAS\nfile://" + home + "/T%C3%A9l%C3%A9chargements\n"
	_ = os.WriteFile(filepath.Join(conf, "gtk-3.0", "bookmarks"), []byte(mine), 0o644)
	_ = os.WriteFile(filepath.Join(conf, "crazyfox", "bookmarks-added"), nil, 0o644)
	_ = EnsureBookmarks(conf, home, "fr")
	got, _ = os.ReadFile(filepath.Join(conf, "gtk-3.0", "bookmarks"))
	if want := "file://" + home + "/Documents\nsftp://nas/ NAS\nfile://" + home + "/T%C3%A9l%C3%A9chargements\n"; string(got) != want {
		t.Fatalf("signets de l'utilisateur :\n%s", got)
	}
}

// Dossier commun présent : signet « Partagé » ajouté une fois, aussi aux comptes déjà marqués (version 2).
func TestSharedBookmark(t *testing.T) {
	home := t.TempDir()
	conf := filepath.Join(home, ".config")
	SharedDir = filepath.Join(home, "Partage")
	_ = os.MkdirAll(SharedDir, 0o755)
	_ = os.MkdirAll(filepath.Join(conf, "gtk-3.0"), 0o755)
	_ = os.MkdirAll(filepath.Join(conf, "crazyfox"), 0o755)
	_ = os.WriteFile(filepath.Join(conf, "user-dirs.dirs"), []byte("XDG_DOCUMENTS_DIR=\"$HOME/Documents\"\n"), 0o644)
	_ = os.WriteFile(filepath.Join(conf, "gtk-3.0", "bookmarks"), []byte("file://"+home+"/Documents\n"), 0o644)
	_ = os.WriteFile(filepath.Join(conf, "crazyfox", "bookmarks-added"), []byte("2\n"), 0o644)
	_ = EnsureBookmarks(conf, home, "en")
	_ = EnsureBookmarks(conf, home, "en")
	got, _ := os.ReadFile(filepath.Join(conf, "gtk-3.0", "bookmarks"))
	if want := "file://" + home + "/Documents\nfile://" + SharedDir + " Shared\n"; string(got) != want {
		t.Fatalf("signets :\n%s", got)
	}
}
