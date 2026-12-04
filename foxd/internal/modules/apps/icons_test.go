package apps

import (
	"os"
	"path/filepath"
	"testing"
)

// Le thème CrazyFox passe avant celui de l'application (Thunar : dossier jaune plutôt que sa souris).
func TestFindIconCrazyFoxFirst(t *testing.T) {
	share := t.TempDir()
	for _, p := range []string{"icons/hicolor/scalable/apps/org.xfce.thunar.svg", "icons/CrazyFox/scalable/apps/org.xfce.thunar.svg",
		"icons/hicolor/48x48/apps/firefox.png"} {
		os.MkdirAll(filepath.Dir(filepath.Join(share, p)), 0o755)
		os.WriteFile(filepath.Join(share, p), []byte("x"), 0o644)
	}
	if got := findIcon("org.xfce.thunar", iconThemes, []string{share}); got != filepath.Join(share, "icons/CrazyFox/scalable/apps/org.xfce.thunar.svg") {
		t.Errorf("thunar : %s", got)
	}
	if got := findIcon("firefox", iconThemes, []string{share}); got != filepath.Join(share, "icons/hicolor/48x48/apps/firefox.png") {
		t.Errorf("firefox : %s", got)
	}
}
