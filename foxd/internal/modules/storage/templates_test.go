package storage

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestEnsureTemplates(t *testing.T) {
	home := t.TempDir()
	conf := filepath.Join(home, ".config")
	apps := filepath.Join(home, "applications")
	_ = os.MkdirAll(conf, 0o755)
	_ = os.MkdirAll(apps, 0o755)
	_ = os.WriteFile(filepath.Join(conf, "user-dirs.dirs"), []byte("XDG_TEMPLATES_DIR=\"$HOME/Modèles\"\n"), 0o644)
	tdir := filepath.Join(home, "Modèles")
	exists := func(n string) bool { _, err := os.Stat(filepath.Join(tdir, n)); return err == nil }

	// Sans LibreOffice : le fichier texte seul.
	if err := EnsureTemplates(conf, home, "fr", []string{apps}); err != nil {
		t.Fatal(err)
	}
	if !exists("Fichier texte.txt") || exists("Document texte.odt") {
		t.Fatal("modèles sans LibreOffice")
	}
	// LibreOffice installé : ses trois modèles, des documents OpenDocument valides.
	for _, d := range []string{"libreoffice-writer", "libreoffice-calc", "libreoffice-impress"} {
		_ = os.WriteFile(filepath.Join(apps, d+".desktop"), nil, 0o644)
	}
	_ = EnsureTemplates(conf, home, "fr", []string{apps})
	b, err := os.ReadFile(filepath.Join(tdir, "Classeur.ods"))
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	// mimetype en premier, non compressé et sans descripteur de données (bit 3) : sinon LibreOffice refuse.
	if err != nil || z.File[0].Name != "mimetype" || z.File[0].Method != zip.Store || z.File[0].Flags&0x8 != 0 {
		t.Fatalf("ODF : %v", err)
	}
	// Modèle supprimé par l'utilisateur : ne revient pas.
	_ = os.Remove(filepath.Join(tdir, "Fichier texte.txt"))
	_ = EnsureTemplates(conf, home, "fr", []string{apps})
	if exists("Fichier texte.txt") {
		t.Fatal("modèle supprimé remis")
	}
	// LibreOffice retiré : ses modèles intacts partent, un document modifié reste.
	_ = os.WriteFile(filepath.Join(tdir, "Présentation.odp"), []byte("modifié"), 0o644)
	for _, d := range []string{"libreoffice-writer", "libreoffice-calc", "libreoffice-impress"} {
		_ = os.Remove(filepath.Join(apps, d+".desktop"))
	}
	_ = EnsureTemplates(conf, home, "fr", []string{apps})
	if exists("Document texte.odt") || exists("Classeur.ods") || !exists("Présentation.odp") {
		t.Fatal("modèles après désinstallation")
	}
}
