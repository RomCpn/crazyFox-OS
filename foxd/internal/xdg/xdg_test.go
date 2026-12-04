package xdg

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUserDirs(t *testing.T) {
	home := t.TempDir()
	conf := filepath.Join(home, ".config")
	os.MkdirAll(conf, 0o755)
	os.WriteFile(filepath.Join(conf, "user-dirs.dirs"), []byte("# commentaire\nXDG_DOWNLOAD_DIR=\"$HOME/Téléchargements\"\nXDG_PUBLICSHARE_DIR=\"$HOME/\"\nXDG_VIDEOS_DIR=\"$HOME/Mes vidéos\"\n"), 0o644)
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", conf)
	if Downloads() != filepath.Join(home, "Téléchargements") || Videos() != filepath.Join(home, "Mes vidéos") {
		t.Fatalf("%s, %s", Downloads(), Videos())
	}
	if _, ok := UserDirs(conf, home)["XDG_PUBLICSHARE_DIR"]; ok {
		t.Fatal("dossier personnel lui-même gardé")
	}
	if Documents() != filepath.Join(home, "Documents") { // absent : repli
		t.Fatal(Documents())
	}
	t.Setenv("XDG_DATA_HOME", "relatif")
	if DataHome() != filepath.Join(home, ".local/share") {
		t.Fatal("XDG_DATA_HOME relatif accepté")
	}
}
