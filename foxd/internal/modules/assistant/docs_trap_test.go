package assistant

import (
	"context"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Pièges déposés par un autre compte dans un dossier fouillé (Partagé) : la recherche ne bloque pas, ne lit
// pas sans fin, et rien d'autre qu'un document ordinaire ne s'ouvre.
func TestDocumentsTraps(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "Recette.txt"), []byte("gâteau au yaourt"), 0o644)
	os.Symlink("/dev/zero", filepath.Join(root, "zero.txt"))
	syscall.Mkfifo(filepath.Join(root, "tube.txt"), 0o644)
	os.WriteFile(filepath.Join(root, "piège.desktop"), []byte("[Desktop Entry]\nExec=sh -c id\n"), 0o644)
	os.Symlink("/etc", filepath.Join(root, "etc"))
	d := Documents{Dirs: []string{root}}

	done := make(chan []Source, 1)
	go func() { done <- d.Search(context.Background(), "gâteau", 5) }()
	select {
	case got := <-done:
		if len(got) != 1 || got[0].Title != "Recette.txt" {
			t.Fatalf("résultats : %+v", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("recherche bloquée par un piège")
	}

	for path, want := range map[string]bool{
		filepath.Join(root, "Recette.txt"):   true,
		filepath.Join(root, "zero.txt"):      false,
		filepath.Join(root, "tube.txt"):      false,
		filepath.Join(root, "piège.desktop"): false,
		filepath.Join(root, "etc", "hosts"):  false,
		filepath.Join(root, "..", "x.txt"):   false,
		"/etc/hostname":                      false,
	} {
		if d.Allowed(path) != want {
			t.Errorf("Allowed(%s) = %v", path, !want)
		}
	}
}

func TestPublicIP(t *testing.T) {
	for a, want := range map[string]bool{
		"93.184.216.34": true, "2606:2800:220:1::1": true,
		"127.0.0.1": false, "192.168.1.1": false, "10.0.0.8": false, "172.16.3.4": false, "169.254.1.1": false,
		"100.101.102.103": false, "::1": false, "fe80::1": false, "fd00::1": false, "0.0.0.0": false,
		"::ffff:192.168.1.1": false, "224.0.0.1": false,
	} {
		if publicIP(netip.MustParseAddr(a)) != want {
			t.Errorf("%s : %v", a, !want)
		}
	}
	// Bout en bout : une page « trouvée » sur 127.0.0.1 n'est pas lue.
	if _, err := publicClient.Get("http://127.0.0.1:9/"); err == nil || !strings.Contains(err.Error(), "refusée") {
		t.Fatalf("127.0.0.1 : %v", err)
	}
}
