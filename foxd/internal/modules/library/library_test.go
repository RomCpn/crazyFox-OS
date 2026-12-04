package library

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"crazyfox/foxd/internal/bus"
)

func TestParseOPDS(t *testing.T) {
	data, err := os.ReadFile("../../../testdata/library/opds-fra.xml")
	if err != nil {
		t.Fatal(err)
	}
	entries, err := ParseOPDS(data, "https://opds.library.kiwix.org")
	if err != nil || len(entries) < 10 {
		t.Fatalf("%v %d", err, len(entries))
	}
	for _, e := range entries {
		if e.ID == "" || e.URL == "" || e.Size <= 0 || e.Category == "" || len(e.Date) != 10 {
			t.Fatalf("entrée incomplète : %+v", e)
		}
	}
}

func TestParseMeta4(t *testing.T) {
	m, err := ParseMeta4([]byte(`<metalink xmlns="urn:ietf:params:xml:ns:metalink"><file name="a_fr_all_nopic_2026-04.zim">
		<size>170873883</size><hash type="md5">x</hash>
		<hash type="sha-256">f878bfd8d6d7d761026746e5d06f3a0abd20b3159834515f300bd3c2d2d54201</hash>
		<url priority="1">https://mirror.example/zim/a.zim</url><url priority="2">ftp://old/a.zim</url></file></metalink>`))
	if err != nil || m.Size != 170873883 || len(m.URLs) != 1 || m.Name != "a_fr_all_nopic_2026-04.zim" {
		t.Fatalf("%+v %v", m, err)
	}
	if _, err := ParseMeta4([]byte(`<metalink><file name="../../etc/passwd"><size>1</size><hash type="sha-256">` +
		"f878bfd8d6d7d761026746e5d06f3a0abd20b3159834515f300bd3c2d2d54201" + `</hash></file></metalink>`)); err == nil {
		t.Fatal("chemin accepté dans un metalink")
	}
}

func TestParseLibrary(t *testing.T) {
	books, paths, err := ParseLibrary([]byte(`<library version="20110515">
  <book id="034b" path="../z/cc.zim" title="Changement climatique" description="d" language="fra" name="wikipedia_fr_climate-change"
    flavour="maxi" tags="wikipedia;_category:wikipedia;_pictures:yes" date="2026-07-17" articleCount="4133" size="77206" />
</library>`), "/home/a/.cache/lib/library.xml")
	if err != nil || len(books) != 1 || books[0].Content != "cc" || books[0].Size != 77206*1024 || paths["/home/a/.cache/z/cc.zim"] != "034b" {
		t.Fatalf("%+v %v %v", books, paths, err)
	}
}

func newMock(t *testing.T) *Module {
	dir := t.TempDir()
	MockDir(dir)
	return New(Config{Dir: dir, Cache: t.TempDir(), State: filepath.Join(t.TempDir(), "downloads.json"),
		Catalogs: []string{"../../../../catalog"},
		OPDS:     OPDS{Cache: "../../../testdata/library", MaxAge: 1 << 62, Client: http.DefaultClient},
		Kiwix:    MockKiwix{}, Fetch: MockFetcher(), Lang: func() string { return "fr" }})
}

func TestCatalogAndUpdates(t *testing.T) {
	m := newMock(t)
	m.sync()
	view := m.catalog(false)
	if len(view.Entries) == 0 || len(view.Selections) == 0 {
		t.Fatalf("catalogue vide : %+v", view.Error)
	}
	var top *Book
	for i, b := range m.State().Books {
		if b.Name == "wikipedia_fr_top" {
			top = &m.State().Books[i]
		}
	}
	if top == nil || top.Update == "" {
		t.Fatal("la version 2025-01 aurait dû être signalée comme à mettre à jour")
	}
	for _, s := range view.Selections {
		if s.ID == "jeunesse" && s.Missing != 0 {
			t.Fatal("Vikidia est déjà installé")
		}
	}
}

func TestDownloadQueue(t *testing.T) {
	m := newMock(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.Start(ctx, bus.New())
	view := m.catalog(false)
	var target Entry
	for _, e := range view.Entries {
		if e.Name == "wikivoyage_fr_all" && e.Flavour == "nopic" {
			target = e
		}
	}
	m.enqueue(target)
	m.enqueue(target) // doublon ignoré
	if n := len(m.State().Downloads); n != 1 {
		t.Fatalf("%d téléchargements", n)
	}
	time.Sleep(700 * time.Millisecond)
	_ = m.control("pause", target.ID)
	time.Sleep(200 * time.Millisecond)
	if st := m.State().Downloads[0].State; st != "paused" {
		t.Fatalf("état %s", st)
	}
	_ = m.control("resume", target.ID)
	for i := 0; i < 100 && len(m.State().Downloads) > 0; i++ {
		time.Sleep(100 * time.Millisecond)
	}
	found := false
	for _, b := range m.State().Books {
		found = found || b.Name == "wikivoyage_fr_all"
	}
	if !found {
		t.Fatal("contenu absent après téléchargement")
	}
	if err := m.delete(m.State().Books[0].ID); err != nil {
		t.Fatal(err)
	}
}

func TestUSBImportOnlyFoundFiles(t *testing.T) {
	m := newMock(t)
	root := t.TempDir()
	_ = os.MkdirAll(filepath.Join(root, "CLE", "contenus"), 0o755)
	zim := filepath.Join(root, "CLE", "contenus", "cours_fr_all_maxi_2026-01.zim")
	_ = os.WriteFile(zim, []byte{0x5A, 0x49, 0x4D, 0x04, 0, 0}, 0o644)
	m.cfg.USBRoots = []string{root}
	if files := m.usb(); len(files) != 1 || files[0].Media != "CLE" {
		t.Fatalf("%+v", files)
	}
	if err := m.importUSB("/etc/passwd"); err == nil {
		t.Fatal("import d'un fichier hors des supports amovibles")
	}
	if err := m.importUSB(zim); err != nil {
		t.Fatal(err)
	}
	if !IsZIM(zim) {
		t.Fatal("nombre magique")
	}
}
