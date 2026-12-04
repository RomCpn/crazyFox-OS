package library

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"crazyfox/foxd/internal/osutil"
)

// Book : un contenu installé (fichier .zim de la bibliothèque partagée).
type Book struct {
	ID         string `json:"id"` // uuid du ZIM
	Name       string `json:"name"`
	Flavour    string `json:"flavour"`
	Title      string `json:"title"`
	Summary    string `json:"summary"`
	Lang       string `json:"lang"`
	Category   string `json:"category"`
	Date       string `json:"date"`
	Size       int64  `json:"size"` // octets
	Articles   int    `json:"articles"`
	File       string `json:"file"`             // nom du fichier dans la bibliothèque
	Content    string `json:"content"`          // nom dans les adresses de kiwix-serve (/content/<content>/…)
	Update     string `json:"update,omitempty"` // identifiant OPDS d'une version plus récente
	UpdateSize int64  `json:"update_size,omitempty"`
}

type libraryXML struct {
	Books []struct {
		ID          string `xml:"id,attr"`
		Path        string `xml:"path,attr"`
		Title       string `xml:"title,attr"`
		Description string `xml:"description,attr"`
		Language    string `xml:"language,attr"`
		Name        string `xml:"name,attr"`
		Flavour     string `xml:"flavour,attr"`
		Tags        string `xml:"tags,attr"`
		Date        string `xml:"date,attr"`
		Articles    int    `xml:"articleCount,attr"`
		Size        int64  `xml:"size,attr"` // Kio
	} `xml:"book"`
}

// ParseLibrary lit le fichier library.xml de kiwix-manage.
func ParseLibrary(data []byte, libPath string) ([]Book, map[string]string, error) {
	var l libraryXML
	if err := xml.Unmarshal(data, &l); err != nil {
		return nil, nil, err
	}
	books := []Book{}
	paths := map[string]string{} // chemin absolu → id
	for _, b := range l.Books {
		p := b.Path
		if !filepath.IsAbs(p) {
			p = filepath.Join(filepath.Dir(libPath), p)
		}
		p = filepath.Clean(p)
		paths[p] = b.ID
		file := filepath.Base(p)
		cat := categoryOf(b.Name)
		for _, t := range strings.Split(b.Tags, ";") {
			if c, ok := strings.CutPrefix(t, "_category:"); ok && c != "" {
				cat = c
			}
		}
		books = append(books, Book{ID: b.ID, Name: b.Name, Flavour: b.Flavour, Title: b.Title, Summary: b.Description,
			Lang: b.Language, Category: cat, Date: b.Date, Size: b.Size * 1024, Articles: b.Articles,
			File: file, Content: strings.TrimSuffix(file, ".zim")})
	}
	return books, paths, nil
}

// Kiwix : bibliothèque locale (kiwix-manage) et serveur de contenus (kiwix-serve).
type Kiwix interface {
	// Sync met library.xml en accord avec les fichiers du dossier et renvoie les contenus.
	Sync(dir string) ([]Book, error)
	Get(ctx context.Context, path string) ([]byte, error) // requête vers kiwix-serve (démarré au besoin)
	Handler() http.Handler                                // relais HTTP local vers kiwix-serve
}

// Manager : kiwix-manage + kiwix-serve démarré à la demande, arrêté après Idle sans requête.
type Manager struct {
	Lib  string
	Idle time.Duration

	mu      sync.Mutex
	cmd     *exec.Cmd
	backend string // http://127.0.0.1:port
	last    time.Time
	proxy   *httputil.ReverseProxy
	proxyTo string
	started chan struct{} // fermé à chaque lancement (puis remplacé) : Reap dort tant que kiwix-serve est arrêté
}

func (k *Manager) Sync(dir string) ([]Book, error) {
	files, _ := filepath.Glob(filepath.Join(dir, "*.zim"))
	if err := os.MkdirAll(filepath.Dir(k.Lib), 0o755); err != nil {
		return nil, err
	}
	read := func() ([]Book, map[string]string) {
		data, err := os.ReadFile(k.Lib)
		if err != nil {
			return []Book{}, map[string]string{}
		}
		b, p, err := ParseLibrary(data, k.Lib)
		if err != nil {
			return []Book{}, map[string]string{}
		}
		return b, p
	}
	_, paths := read()
	present := map[string]bool{}
	changed := false
	for _, f := range files {
		f = filepath.Clean(f)
		present[f] = true
		if _, ok := paths[f]; !ok {
			if out, err := osutil.Combined("kiwix-manage", k.Lib, "add", f); err != nil {
				log.Printf("bibliothèque : %s ignoré : %v %s", filepath.Base(f), err, strings.TrimSpace(string(out)))
			}
			changed = true
		}
	}
	var gone []string
	for p, id := range paths {
		if !present[p] {
			gone = append(gone, id)
		}
	}
	if len(gone) > 0 {
		_ = osutil.Run("kiwix-manage", append([]string{k.Lib, "remove"}, gone...)...)
		changed = true
	}
	books, _ := read()
	if changed {
		log.Printf("bibliothèque : %d contenu(s)", len(books))
	}
	return books, nil
}

// ensure démarre kiwix-serve si besoin et renvoie son adresse.
func (k *Manager) ensure() (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.last = time.Now()
	if k.cmd != nil {
		return k.backend, nil
	}
	if _, err := os.Stat(k.Lib); err != nil {
		return "", errors.New("bibliothèque vide")
	}
	port, err := osutil.FreePort()
	if err != nil {
		return "", err
	}
	cmd := exec.Command("kiwix-serve", "--monitorLibrary", "--nodatealiases", "--skipInvalid", "--blockexternal",
		"--address", "127.0.0.1", "--port", strconv.Itoa(port), "--attachToProcess", strconv.Itoa(os.Getpid()),
		"--library", k.Lib)
	if err := cmd.Start(); err != nil {
		return "", err
	}
	k.cmd, k.backend = cmd, fmt.Sprintf("http://127.0.0.1:%d", port)
	if k.started != nil {
		close(k.started)
	}
	k.started = make(chan struct{})
	go func(c *exec.Cmd) {
		_ = c.Wait()
		k.mu.Lock()
		if k.cmd == c {
			k.cmd = nil
		}
		k.mu.Unlock()
	}(cmd)
	// Attente du port (au plus 5 s).
	for i := 0; i < 50; i++ {
		if c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 100*time.Millisecond); err == nil {
			c.Close()
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	log.Printf("bibliothèque : kiwix-serve démarré (%s)", k.backend)
	return k.backend, nil
}

// reap arrête kiwix-serve après une période sans requête (libère la mémoire).
// kiwix-serve arrêté : attend le prochain lancement, sans aucun réveil.
func (k *Manager) Reap(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		k.mu.Lock()
		if k.started == nil {
			k.started = make(chan struct{})
		}
		started, running := k.started, k.cmd != nil
		k.mu.Unlock()
		if !running {
			select {
			case <-ctx.Done():
				return
			case <-started:
			}
		}
		select {
		case <-ctx.Done():
			k.stop()
			return
		case <-t.C:
			k.mu.Lock()
			idle := k.cmd != nil && time.Since(k.last) > k.Idle
			k.mu.Unlock()
			if idle {
				log.Print("bibliothèque : kiwix-serve arrêté (inactif)")
				k.stop()
			}
		}
	}
}

func (k *Manager) stop() {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.cmd != nil && k.cmd.Process != nil {
		_ = k.cmd.Process.Kill()
	}
	k.cmd = nil
}

// kiwixClient : kiwix-serve local ; un serveur figé ne bloque pas la recherche (et l'assistant) sans fin,
// même quand l'appelant n'a pas mis de délai.
var kiwixClient = &http.Client{Timeout: 20 * time.Second}

func (k *Manager) Get(ctx context.Context, path string) ([]byte, error) {
	base, err := k.ensure()
	if err != nil {
		return nil, err
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
	resp, err := kiwixClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("kiwix-serve : %s", resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
}

func (k *Manager) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base, err := k.ensure()
		if err != nil {
			http.Error(w, "Bibliothèque vide / Empty library", http.StatusServiceUnavailable)
			return
		}
		target, _ := url.Parse(base)
		k.mu.Lock()
		if k.proxy == nil || k.proxyTo != base { // kiwix-serve relancé sur un autre port
			k.proxy, k.proxyTo = httputil.NewSingleHostReverseProxy(target), base
		}
		p := k.proxy
		k.mu.Unlock()
		p.ServeHTTP(w, r)
	})
}
