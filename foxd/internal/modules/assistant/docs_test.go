package assistant

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeZip(t *testing.T, path, name, content string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	w, _ := z.Create(name)
	_, _ = w.Write([]byte(content))
	_ = z.Close()
	_ = f.Close()
}

func TestDocumentsSearch(t *testing.T) {
	dir := t.TempDir()
	docs := filepath.Join(dir, "Documents")
	_ = os.MkdirAll(filepath.Join(docs, "Travail"), 0o755)
	_ = os.WriteFile(filepath.Join(docs, "courses.txt"), []byte("Lait, pain, œufs."), 0o644)
	_ = os.WriteFile(filepath.Join(docs, ".cache.txt"), []byte("réunion cachée"), 0o644)
	writeZip(t, filepath.Join(docs, "Travail", "compte-rendu.odt"), "content.xml",
		`<office:document-content><office:body><office:text><text:p>Compte rendu de la Réunion</text:p><text:p>du conseil : budget voté.</text:p></office:text></office:body></office:document-content>`)
	writeZip(t, filepath.Join(docs, "lettre.docx"), "word/document.xml", `<w:document><w:body><w:p><w:r><w:t>Objet : réunion de quartier</w:t></w:r></w:p></w:body></w:document>`)
	d := Documents{Dirs: []string{docs}}
	got := d.Search(context.Background(), "reunion budget", 3)
	if len(got) != 2 || got[0].Title != "compte-rendu.odt" || got[1].Title != "lettre.docx" {
		t.Fatalf("résultats : %+v", got)
	}
	if got[0].From != "Documents/Travail" || !strings.Contains(got[0].Text, "budget voté") || !strings.Contains(got[0].Text, "Réunion du conseil") {
		t.Fatalf("source : %+v", got[0])
	}
	if !d.Allowed(filepath.Join(docs, "lettre.docx")) || d.Allowed("/etc/passwd") || d.Allowed(filepath.Join(docs, "..", "x")) {
		t.Fatal("ouverture des fichiers")
	}
}
