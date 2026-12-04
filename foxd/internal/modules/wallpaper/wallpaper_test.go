package wallpaper

import (
	"os"
	"path/filepath"
	"testing"
)

func TestListAndAllowed(t *testing.T) {
	dir := t.TempDir()
	pics := filepath.Join(dir, "Images")
	_ = os.MkdirAll(filepath.Join(pics, "Vacances"), 0o755)
	_ = os.WriteFile(filepath.Join(pics, "plage.jpg"), []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(pics, "Vacances", "montagne.PNG"), []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(pics, "notes.txt"), []byte("x"), 0o644)
	secret := filepath.Join(dir, "secret.jpg")
	_ = os.WriteFile(secret, []byte("x"), 0o644)
	_ = os.Symlink(secret, filepath.Join(pics, "lien.jpg"))
	m := &Module{dirs: func() []string { return []string{pics} }, current: filepath.Join(dir, "cfg", "wallpaper")}
	if n := len(m.list()); n != 3 { // plage, montagne, lien (le lien est listé mais pas lisible)
		t.Fatalf("%d images", n)
	}
	if !m.allowed(filepath.Join(pics, "Vacances", "montagne.PNG")) {
		t.Fatal("image du dossier refusée")
	}
	for _, p := range []string{secret, filepath.Join(pics, "lien.jpg"), filepath.Join(pics, "notes.txt"), filepath.Join(pics, "..", "secret.jpg")} {
		if m.allowed(p) {
			t.Fatalf("accès accepté : %s", p)
		}
	}
}
