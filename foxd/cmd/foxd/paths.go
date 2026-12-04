package main

// Chemins par défaut de foxd (XDG) et passerelle entre la Bibliothèque et l'assistant.

import (
	"context"
	"os"
	"path/filepath"

	"crazyfox/foxd/internal/modules/assistant"
	"crazyfox/foxd/internal/modules/library"
	"crazyfox/foxd/internal/xdg"
)

func defaultSocket() string {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "crazyfox-"+os.Getenv("USER"))
	}
	return filepath.Join(dir, "crazyfox", "foxd.sock")
}

func dataDir() string       { return filepath.Join(xdg.DataHome(), "crazyfox") }
func cacheDir() string      { return filepath.Join(xdg.CacheHome(), "crazyfox") }
func defaultConfig() string { return filepath.Join(xdg.ConfigHome(), "crazyfox") }

// libSearch : la bibliothèque vue par l'assistant (recherche et lecture d'articles).
type libSearch struct{ m *library.Module }

func (l libSearch) SearchResults(ctx context.Context, q string, n int) []assistant.LibraryHit {
	var hits []assistant.LibraryHit
	for _, r := range l.m.Search(ctx, q, n) {
		hits = append(hits, assistant.LibraryHit{Book: r.Book, Title: r.Title, URL: r.URL})
	}
	return hits
}

func (l libSearch) Article(ctx context.Context, url string) (string, string, error) {
	return l.m.Article(ctx, url)
}
