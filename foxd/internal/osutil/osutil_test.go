package osutil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.json")
	if err := WriteFile(p, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != "{}" {
		t.Fatalf("contenu : %q", b)
	}
	if _, err := os.Stat(p + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("fichier temporaire resté")
	}
	// Dossier absent : créé, privé pour un fichier privé.
	d := filepath.Join(t.TempDir(), "absent")
	if err := WriteJSON(filepath.Join(d, "a.json"), map[string]int{"n": 1}, 0o600); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(d); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("dossier : %v %v", fi, err)
	}
	if b, _ := os.ReadFile(filepath.Join(d, "a.json")); string(b) != "{\n  \"n\": 1\n}\n" {
		t.Fatalf("JSON : %q", b)
	}
	if WriteFile("/proc/absent/a", nil, 0o600) == nil {
		t.Fatal("dossier impossible accepté")
	}
}

func TestCommands(t *testing.T) {
	if out, err := Output("echo", "ok"); err != nil || string(out) != "ok\n" {
		t.Fatalf("Output : %q %v", out, err)
	}
	if Run("false") == nil {
		t.Fatal("Run : échec non signalé")
	}
	if !Writable(t.TempDir()) || Writable("/proc") {
		t.Fatal("Writable")
	}
	if p, err := FreePort(); err != nil || p == 0 {
		t.Fatal("FreePort", err)
	}
}
