package notes

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newTest(t *testing.T) (*Module, string) {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", filepath.Join(t.TempDir(), "data"))
	dir := filepath.Join(t.TempDir(), "Notes")
	return New(dir), dir
}

func TestBaseName(t *testing.T) {
	m := New(t.TempDir())
	for in, want := range map[string]string{
		"\n  Liste de courses \nlait": "Liste de courses",
		"a/b:c*d?":                    "a b c d",
		"...caché":                    "caché",
		"":                            "Note",
		"   \n\t":                     "Note",
		strings.Repeat("é", 80):       strings.Repeat("é", 60),
	} {
		if got := m.baseName(in); got != want {
			t.Errorf("baseName(%q) = %q, attendu %q", in, got, want)
		}
	}
}

func TestFits(t *testing.T) {
	for _, c := range []struct {
		name, base string
		want       bool
	}{
		{"Courses.txt", "Courses", true},
		{"Courses (2).txt", "Courses", true},
		{"Courses (2).md", "Courses", true},
		{"Courses (x).txt", "Courses", false},
		{"Courses du jour.txt", "Courses", false},
	} {
		if got := fits(c.name, c.base); got != c.want {
			t.Errorf("fits(%q, %q) = %v", c.name, c.base, got)
		}
	}
}

func TestCreateSaveRename(t *testing.T) {
	m, dir := newTest(t)
	a, err := m.Create("Courses\nlait")
	if err != nil || a.ID != "Courses.txt" {
		t.Fatalf("Create : %+v %v", a, err)
	}
	b, _ := m.Create("Courses\npain")
	if b.ID != "Courses (2).txt" {
		t.Fatalf("deuxième note du même titre : %q", b.ID)
	}
	// Même titre : même fichier.
	a2, err := m.Save(a.ID, "Courses\nlait, œufs", a.Modified)
	if err != nil || a2.ID != a.ID || a2.Conflict {
		t.Fatalf("Save : %+v %v", a2, err)
	}
	// Titre changé : fichier renommé, l'ancien disparaît.
	a3, err := m.Save(a2.ID, "Marché\nlait", a2.Modified)
	if err != nil || a3.ID != "Marché.txt" {
		t.Fatalf("renommage : %+v %v", a3, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "Courses.txt")); !os.IsNotExist(err) {
		t.Fatal("l'ancien fichier est resté")
	}
	list, _ := m.List()
	if len(list) != 2 {
		t.Fatalf("List : %d notes", len(list))
	}
}

func TestConflict(t *testing.T) {
	m, dir := newTest(t)
	a, _ := m.Create("Idées")
	// Modifiée ailleurs (Mousepad) : sa date change.
	os.WriteFile(filepath.Join(dir, a.ID), []byte("Idées\nde Mousepad"), 0o644)
	os.Chtimes(filepath.Join(dir, a.ID), timeOf(a.Modified+5000), timeOf(a.Modified+5000))
	n, err := m.Save(a.ID, "Idées\nde Notes", a.Modified)
	if err != nil || !n.Conflict || n.ID == a.ID {
		t.Fatalf("conflit : %+v %v", n, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, a.ID)); string(b) != "Idées\nde Mousepad" {
		t.Fatalf("le fichier modifié ailleurs a été écrasé : %q", b)
	}
}

func TestMissingRecreated(t *testing.T) {
	m, dir := newTest(t)
	a, _ := m.Create("Liste")
	os.Remove(filepath.Join(dir, a.ID))
	n, err := m.Save(a.ID, "Liste\nencore", a.Modified)
	if err != nil || n.ID != "Liste.txt" {
		t.Fatalf("note disparue : %+v %v", n, err)
	}
}

func TestPathRefused(t *testing.T) {
	m, dir := newTest(t)
	os.MkdirAll(dir, 0o755)
	os.Symlink("/etc/passwd", filepath.Join(dir, "lien.txt"))
	for _, id := range []string{"", "../x.txt", "a/b.txt", ".cache.txt", "x.sh", "lien.txt"} {
		if _, err := m.Save(id, "x", 0); err == nil {
			t.Errorf("Save(%q) accepté", id)
		}
	}
	if list, _ := m.List(); len(list) != 0 {
		t.Fatalf("lien listé : %+v", list)
	}
}

func TestTrash(t *testing.T) {
	m, dir := newTest(t)
	a, _ := m.Create("À jeter")
	b, _ := m.Create("À jeter")
	if err := m.Trash(a.ID); err != nil {
		t.Fatal(err)
	}
	// Deux notes du même nom à la corbeille : la deuxième y prend un autre nom.
	os.Rename(filepath.Join(dir, b.ID), filepath.Join(dir, a.ID))
	if err := m.Trash(a.ID); err != nil {
		t.Fatal(err)
	}
	trash := filepath.Join(os.Getenv("XDG_DATA_HOME"), "Trash")
	files, _ := os.ReadDir(filepath.Join(trash, "files"))
	infos, _ := os.ReadDir(filepath.Join(trash, "info"))
	if len(files) != 2 || len(infos) != 2 {
		t.Fatalf("corbeille : %d fichiers, %d infos", len(files), len(infos))
	}
	info, _ := os.ReadFile(filepath.Join(trash, "info", "À jeter.txt.trashinfo"))
	if !strings.Contains(string(info), "Path="+filepath.ToSlash(dir)) || !strings.Contains(string(info), "%C3%80%20jeter.txt") {
		t.Fatalf("trashinfo : %s", info)
	}
	if err := m.Trash(a.ID); err == nil {
		t.Fatal("note absente : pas d'erreur")
	}
}

func TestImport(t *testing.T) {
	m, _ := newTest(t)
	list, err := m.Import([]Legacy{{Text: "Ancienne\nnote", Modified: 1700000000000}, {Text: "  "}, {Text: "Autre"}})
	if err != nil || len(list) != 2 {
		t.Fatalf("Import : %+v %v", list, err)
	}
	if list[0].Modified != 1700000000000 {
		t.Fatalf("date gardée : %d", list[0].Modified)
	}
}

func timeOf(ms int64) time.Time { return time.UnixMilli(ms) }
