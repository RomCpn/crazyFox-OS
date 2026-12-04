package library

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// MockKiwix : contenus déduits des noms de fichiers, recherche fictive.
type MockKiwix struct{}

var fileRe = regexp.MustCompile(`^(.+?)_(mini|nopic|maxi)_(\d{4}-\d{2})\.zim$`)

func (MockKiwix) Sync(dir string) ([]Book, error) {
	files, _ := filepath.Glob(filepath.Join(dir, "*.zim"))
	books := []Book{}
	for _, f := range files {
		file := filepath.Base(f)
		m := fileRe.FindStringSubmatch(file)
		if m == nil {
			continue
		}
		st, _ := os.Stat(f)
		title := map[string]string{"wikipedia_fr_top": "Le meilleur de Wikipédia", "vikidia_fr_all": "Vikidia",
			"wikivoyage_fr_all": "Wikivoyage"}[m[1]]
		if title == "" {
			title = m[1]
		}
		books = append(books, Book{ID: fmt.Sprintf("00000000-0000-0000-0000-%012x", len(file)*7919+int(file[0])), Name: m[1],
			Flavour: m[2], Title: title, Summary: "Contenu de démonstration", Lang: "fra", Category: categoryOf(m[1]),
			Date: m[3] + "-01", Size: st.Size() * 1000, Articles: 12000, File: file, Content: strings.TrimSuffix(file, ".zim")})
	}
	return books, nil
}

func (MockKiwix) Get(ctx context.Context, path string) ([]byte, error) {
	if strings.HasPrefix(path, "/content/") {
		return []byte(`<html><head><title>Renard roux</title></head><body><p>Le renard roux (Vulpes vulpes) est un mammifère
			carnivore de la famille des Canidés, le plus répandu des renards.</p><p>Il vit en Europe, en Asie, en Amérique du Nord
			et en Afrique du Nord ; il a été introduit en Australie au XIXe siècle.</p></body></html>`), nil
	}
	if strings.HasPrefix(path, "/suggest") {
		return []byte(`[{"value":"Renard roux","label":"<b>Renard</b> roux","kind":"path","path":"Renard_roux"},
			{"value":"Renard polaire","label":"<b>Renard</b> polaire","kind":"path","path":"Renard_polaire"}]`), nil
	}
	return []byte(`<rss><channel><item><title>Canidae</title><link>/content/x/Canidae</link>
		<description>...famille de mammifères carnivores, dont le renard, le loup et le chien...</description></item></channel></rss>`), nil
}

func (MockKiwix) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, "<!doctype html><title>Kiwix (simulation)</title><p>Contenu simulé : %s</p>", r.URL.Path)
	})
}

// MockFetcher simule un téléchargement (8 s) et dépose un petit fichier dans la bibliothèque.
func MockFetcher() Fetcher {
	var mu sync.Mutex
	return func(ctx context.Context, d *Download, dir string, progress func(got, total int64, verifying bool)) (string, error) {
		total := d.Size
		if total <= 0 {
			total = 100 << 20
		}
		for i := 1; i <= 16; i++ {
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(500 * time.Millisecond):
			}
			progress(total*int64(i)/16, total, i == 16)
		}
		if d.Name == "wiktionary_fr_all" {
			return "", ErrChecksum // échec simulé, pour l'interface
		}
		mu.Lock()
		defer mu.Unlock()
		flavour := d.Flavour
		if flavour == "" {
			flavour = "maxi"
		}
		file := fmt.Sprintf("%s_%s_%s.zim", d.Name, flavour, time.Now().Format("2006-01"))
		if d.Source == "usb" {
			file = filepath.Base(d.URL)
		}
		return file, os.WriteFile(filepath.Join(dir, file), make([]byte, total/1000), 0o664)
	}
}

// MockDir prépare une bibliothèque de démonstration (dont un contenu à mettre à jour).
func MockDir(dir string) {
	_ = os.MkdirAll(dir, 0o755)
	for _, f := range []string{"wikipedia_fr_top_mini_2025-01.zim", "vikidia_fr_all_nopic_2030-01.zim"} {
		p := filepath.Join(dir, f)
		if _, err := os.Stat(p); err != nil {
			_ = os.WriteFile(p, make([]byte, 150000), 0o644)
		}
	}
}
