package osutil

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWatchFile(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "crazyfox", "etat.json") // dossier pas encore créé
	got := make(chan struct{}, 8)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = WatchFile(ctx, path, func() { got <- struct{}{} }); close(done) }()
	time.Sleep(50 * time.Millisecond)
	os.MkdirAll(filepath.Dir(path), 0o755)
	time.Sleep(50 * time.Millisecond)
	if err := WriteFile(path, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	select {
	case <-got:
	case <-time.After(2 * time.Second):
		t.Fatal("écriture non signalée")
	}
	os.WriteFile(filepath.Join(filepath.Dir(path), "autre.json"), nil, 0o644)
	select {
	case <-got:
		t.Fatal("autre fichier signalé")
	case <-time.After(200 * time.Millisecond):
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("pas d'arrêt à l'annulation")
	}
}
