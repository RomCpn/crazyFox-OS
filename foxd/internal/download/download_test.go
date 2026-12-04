package download

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenPartRefusesSymlinks(t *testing.T) {
	d := t.TempDir()
	victim := filepath.Join(d, "victime.txt")
	_ = os.WriteFile(victim, []byte("à garder"), 0o644)
	part := filepath.Join(d, ".partial")
	_ = os.Mkdir(part, 0o755)
	_ = os.Symlink(victim, filepath.Join(part, "livre.zim.part"))
	if f, err := OpenPart(filepath.Join(part, "livre.zim.part"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC); err == nil {
		f.Close()
		t.Fatal("lien symbolique suivi")
	}
	// Dossier .partial remplacé par un lien : refusé aussi.
	_ = os.Symlink(d, filepath.Join(d, "lien"))
	if f, err := OpenPart(filepath.Join(d, "lien", "x.part"), os.O_CREATE|os.O_WRONLY); err == nil {
		f.Close()
		t.Fatal("dossier lien suivi")
	}
	if b, _ := os.ReadFile(victim); string(b) != "à garder" {
		t.Fatal("fichier de la victime modifié")
	}
	f, err := OpenPart(filepath.Join(part, "vrai.part"), os.O_CREATE|os.O_WRONLY)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
}

func TestCopyTooBig(t *testing.T) {
	var out bytes.Buffer
	err := Copy(context.Background(), &out, strings.NewReader(strings.Repeat("x", 2000)), 0, 1000, func(int64, int64, bool) {})
	if err != errTooBig || out.Len() > 1000 {
		t.Fatalf("flux plus long que prévu : %v, %d octets écrits", err, out.Len())
	}
}
