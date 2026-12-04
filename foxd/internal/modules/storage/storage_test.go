package storage

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"crazyfox/foxd/internal/modules/sysconf"
)

func TestScanAndClean(t *testing.T) {
	d := t.TempDir()
	p := Paths{Root: d, Home: filepath.Join(d, "home"), Downloads: filepath.Join(d, "home/dl"),
		Trash: filepath.Join(d, "home/.local/share/Trash"), Cache: filepath.Join(d, "home/.cache"),
		AptCache: filepath.Join(d, "apt"), Library: filepath.Join(d, "zim"), Models: filepath.Join(d, "models")}
	write := func(path string, n int) {
		os.MkdirAll(filepath.Dir(path), 0o755)
		os.WriteFile(path, make([]byte, n), 0o644)
	}
	write(filepath.Join(p.Trash, "files/vieux.txt"), 64<<10)
	write(filepath.Join(p.Trash, "info/vieux.txt.trashinfo"), 100)
	write(filepath.Join(p.Cache, "thumbnails/large/a.png"), 8<<10)
	write(filepath.Join(p.Cache, "mozilla/cache2/entry"), 32<<10)
	write(filepath.Join(p.Cache, "foxshell/WebKitCache/x"), 4<<10)
	write(filepath.Join(p.Home, "Images/photo.jpg"), 256<<10)
	write(filepath.Join(p.Downloads, "notice.pdf"), 16<<10)
	write(filepath.Join(p.Library, "wiki.zim"), 128<<10)
	h := &sysconf.MockHelper{}
	m := New(p, h)
	m.Current()
	deadline := time.Now().Add(5 * time.Second)
	for !m.Current().Ready && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	r := m.Current()
	size := func(list []Part, id string) int64 {
		for _, x := range list {
			if x.ID == id {
				return x.Bytes
			}
		}
		return -1
	}
	if size(r.Parts, "library") < 128<<10 || size(r.Details, "trash") < 64<<10 ||
		size(r.Parts, "files") < 256<<10 || size(r.Parts, "files") >= 300<<10 || size(r.Parts, "app_data") < 108<<10 ||
		size(r.Details, "cache") < 44<<10 || size(r.Details, "cache") >= 60<<10 ||
		size(r.Details, "downloads") < 16<<10 || size(r.Details, "downloads") >= 30<<10 {
		t.Fatalf("mesure : %+v", r)
	}
	if err := m.Clean("trash"); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(filepath.Join(p.Trash, "files")); len(left) != 0 {
		t.Fatalf("corbeille non vidée : %v", left)
	}
	if _, err := os.Stat(filepath.Join(p.Trash, "files")); err != nil {
		t.Fatal("dossier de la corbeille supprimé (doit rester)")
	}
	if err := m.Clean("cache"); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(p.Cache); len(left) != 1 || left[0].Name() != "foxshell" {
		t.Fatalf("caches : il ne doit rester que celui de l'interface : %v", left)
	}
	if _, err := os.Stat(filepath.Join(p.Home, "Images/photo.jpg")); err != nil {
		t.Fatal("fichier de l'utilisateur touché")
	}
	if err := m.Clean("apt_cache"); err != nil || len(h.Calls) != 1 || h.Calls[0] != "CleanPackageCache" {
		t.Fatalf("cache des mises à jour : %v %v", err, h.Calls)
	}
	if err := m.Clean("downloads"); err == nil {
		t.Fatal("Téléchargements vidés : jamais d'office")
	}
	if _, err := os.Stat(filepath.Join(p.Library, "wiki.zim")); err != nil {
		t.Fatal("bibliothèque touchée")
	}
}
