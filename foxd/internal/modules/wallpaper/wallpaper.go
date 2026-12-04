// Package wallpaper : image de fond choisie parmi les images de l'utilisateur.
package wallpaper

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/bus"
	"crazyfox/foxd/internal/xdg"
)

// Setter : enregistre le réglage « wallpaper » (module settings).
type Setter func(value string) error

type Module struct {
	dirs    func() []string // dossiers où chercher des images
	current string          // copie de l'image choisie (~/.config/crazyfox/wallpaper)
	set     Setter
}

func New(configDir string, set Setter) *Module {
	return &Module{dirs: cached(userDirs, time.Minute), current: filepath.Join(configDir, "wallpaper"), set: set}
}

// cached : dossiers relus au plus une fois par période (chaque vignette de la grille, jusqu'à 300, vérifie
// son dossier).
func cached(dirs func() []string, every time.Duration) func() []string {
	var mu sync.Mutex
	var list []string
	var at time.Time
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		if list == nil || time.Since(at) > every {
			list, at = dirs(), time.Now()
		}
		return list
	}
}

func (m *Module) Name() string                          { return "wallpaper" }
func (m *Module) Start(ctx context.Context, b *bus.Bus) {}

// userDirs : Images et Téléchargements de l'utilisateur, puis les fonds fournis par le système.
func userDirs() []string {
	home, _ := os.UserHomeDir()
	dirs := []string{xdg.Pictures(), xdg.Downloads()}
	dirs = append(dirs, filepath.Join(home, "Images"), filepath.Join(home, "Pictures"),
		filepath.Join(home, "Téléchargements"), filepath.Join(home, "Downloads"), "/usr/share/backgrounds")
	return dirs
}

func isImage(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg", ".png", ".webp":
		return true
	}
	return false
}

type Image struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

// list : images trouvées (deux niveaux de dossiers), les plus récentes d'abord.
func (m *Module) list() []Image {
	type found struct {
		Image
		mod int64
	}
	var all []found
	seen := map[string]bool{}
	for _, dir := range m.dirs() {
		base := filepath.Clean(dir)
		_ = filepath.WalkDir(base, func(p string, e os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if e.IsDir() {
				if p != base && (strings.HasPrefix(e.Name(), ".") || strings.Count(strings.TrimPrefix(p, base), "/") > 2) {
					return filepath.SkipDir
				}
				return nil
			}
			if !isImage(e.Name()) || seen[p] || len(all) >= 300 {
				return nil
			}
			if info, err := e.Info(); err == nil && info.Size() > 0 && info.Size() < 40<<20 {
				seen[p] = true
				all = append(all, found{Image{Path: p, Name: e.Name()}, info.ModTime().Unix()})
			}
			return nil
		})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].mod > all[j].mod })
	out := make([]Image, 0, len(all))
	for _, f := range all {
		out = append(out, f.Image)
	}
	return out
}

// allowed : seule une image d'un des dossiers listés peut être lue (pas de chemin arbitraire).
func (m *Module) allowed(p string) bool {
	if !isImage(p) {
		return false
	}
	real, err := filepath.EvalSymlinks(filepath.Clean(p))
	if err != nil {
		return false
	}
	for _, dir := range m.dirs() {
		d, err := filepath.EvalSymlinks(filepath.Clean(dir))
		if err == nil && strings.HasPrefix(real, d+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func (m *Module) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/wallpaper/images", func(w http.ResponseWriter, r *http.Request) { api.OK(w, m.list()) })
	mux.HandleFunc("GET /api/wallpaper/image", func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Query().Get("path")
		if !m.allowed(p) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "max-age=3600")
		http.ServeFile(w, r, p)
	})
	// Image actuelle (copie : elle reste même si l'original est déplacé ou supprimé).
	mux.HandleFunc("GET /api/wallpaper/current", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, m.current)
	})
	mux.HandleFunc("POST /api/wallpaper/use", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Path string `json:"path"`
		}
		if err := api.Decode(r, &b); err != nil {
			api.Fail(w, err)
			return
		}
		if !m.allowed(b.Path) {
			api.Fail(w, api.NewError(http.StatusNotFound, "not_found"))
			return
		}
		if err := copyFile(b.Path, m.current); err != nil {
			api.Fail(w, err)
			return
		}
		// La version change à chaque image : les surfaces rechargent le fond, et seulement dans ce cas.
		if err := m.set(fmt.Sprintf("image:%d", time.Now().Unix())); err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, nil)
	})
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	out, err := os.Create(dst + ".tmp")
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(dst+".tmp", dst)
}
