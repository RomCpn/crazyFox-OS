package aptlist

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestUpgradableCache(t *testing.T) {
	status := filepath.Join(t.TempDir(), "status")
	_ = os.WriteFile(status, []byte("a"), 0o644)
	Paths = []string{status}
	runs := 0
	Command = func() string { runs++; return "vlc/trixie 2 amd64 [upgradable from: 1]\n" }
	Upgradable()
	Upgradable()
	if runs != 1 {
		t.Fatalf("relancée sans changement : %d", runs)
	}
	later := time.Now().Add(time.Second)
	_ = os.Chtimes(status, later, later)
	if Upgradable() == "" || runs != 2 {
		t.Fatalf("pas relancée après un changement de dpkg : %d", runs)
	}
}
