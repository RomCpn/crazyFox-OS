// Package storage : espace disque (Réglages > Stockage) - occupation par catégorie et nettoyages sans risque
// (corbeille, caches des applications, paquets de mise à jour déjà installés).
package storage

import (
	"context"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/appscope"
	"crazyfox/foxd/internal/bus"
	"crazyfox/foxd/internal/helper"
	"crazyfox/foxd/internal/sysinfo"
	"crazyfox/foxd/internal/xdg"
)

// Paths : emplacements mesurés.
type Paths struct {
	Root      string // système de fichiers mesuré (/)
	Home      string
	Downloads string
	Trash     string // ~/.local/share/Trash
	Cache     string // ~/.cache (caches des applications, miniatures comprises)
	AptCache  string // /var/cache/apt/archives
	Library   string // /var/lib/crazyfox/zim
	Models    string // /var/lib/crazyfox/models
}

// SystemPaths : emplacements réels de l'utilisateur courant.
func SystemPaths() Paths {
	home, _ := os.UserHomeDir()
	return Paths{Root: "/", Home: home, Downloads: xdg.Downloads(), Trash: filepath.Join(xdg.DataHome(), "Trash"),
		Cache: xdg.CacheHome(), AptCache: "/var/cache/apt/archives",
		Library: helper.ZimDir, Models: helper.ModelsDir}
}

// Part : une catégorie et sa taille en octets.
type Part struct {
	ID    string `json:"id"`
	Bytes int64  `json:"bytes"`
}

type Report struct {
	Total    int64  `json:"total"`
	Free     int64  `json:"free"`
	Parts    []Part `json:"parts"`   // découpage de l'espace utilisé (système compris)
	Details  []Part `json:"details"` // dans le dossier personnel, ce qui peut se libérer
	Scanning bool   `json:"scanning"`
	Ready    bool   `json:"ready"` // au moins une mesure complète
}

type Module struct {
	paths  Paths
	helper helper.Caller
	open   func(path string) error
	bus    *bus.Bus

	drives     *drivesState
	formatting string // disque en cours de formatage (un seul à la fois)

	// Desktop : préparation de Thunar et des modèles de documents (nil en simulation).
	Desktop *Desktop

	mu       sync.Mutex
	report   Report
	scanned  time.Time
	scanning bool
}

func New(p Paths, h helper.Caller) *Module {
	return &Module{paths: p, helper: h, open: xdgOpen, drives: &drivesState{backend: UDisks{}}}
}

// UseDrives remplace UDisks (simulation).
func (m *Module) UseDrives(b DriveBackend) { m.drives.backend = b }

// OnDrives : fn est appelée avec la liste des disques après chaque branchement ou retrait.
func (m *Module) OnDrives(fn func([]Drive)) {
	m.drives.mu.Lock()
	m.drives.onChange = append(m.drives.onChange, fn)
	m.drives.mu.Unlock()
}

// Drives : clés et disques branchés.
func (m *Module) Drives() ([]Drive, error) { return m.drives.get() }

// MountVolume : point de montage d'un volume (monté au besoin).
func (m *Module) MountVolume(id string) (string, error) { return m.drives.backend.Mount(id) }

func (m *Module) Name() string { return "storage" }
func (m *Module) Start(ctx context.Context, b *bus.Bus) {
	m.bus = b
	if err := m.drives.backend.Watch(ctx, func() { m.drives.refresh(b) }); err != nil {
		log.Printf("stockage : branchements des disques non suivis : %v", err)
	}
	if m.Desktop != nil {
		go m.Desktop.run(ctx, b)
	}
}

// Current : dernière mesure ; une nouvelle mesure part en arrière-plan si elle date de plus d'une minute
// (le dossier personnel peut être long à parcourir) et « storage.changed » est publié à la fin.
func (m *Module) Current() Report { return m.current(time.Minute) }

// current : nouvelle mesure si la dernière a plus de maxAge.
func (m *Module) current(maxAge time.Duration) Report {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.scanning && time.Since(m.scanned) > maxAge {
		m.scanning = true
		go m.scan()
	}
	r := m.report
	r.Scanning = m.scanning
	r.Total, r.Free, _ = usage(m.paths.Root)
	return r
}

func (m *Module) rescan() {
	m.mu.Lock()
	m.scanned = time.Time{}
	m.mu.Unlock()
	m.Current()
}

func (m *Module) scan() {
	p := m.paths
	total, free, reserved := usage(p.Root)
	files, appData, sub := duHome(p.Home, p.Downloads, p.Trash, p.Cache)
	parts := []Part{
		{"files", files},
		{"app_data", appData},
		{"library", du(p.Library)},
		{"models", du(p.Models)},
		{"apt_cache", du(p.AptCache)},
	}
	other := total - free - reserved
	for _, x := range parts {
		other -= x.Bytes
	}
	parts = append([]Part{{"system", max(0, other)}}, parts...)
	parts = append(parts, Part{"reserved", reserved})
	details := []Part{{"downloads", sub[0]}, {"trash", sub[1]}, {"cache", sub[2]}, {"apt_cache", parts[5].Bytes}}
	m.mu.Lock()
	m.report = Report{Total: total, Free: free, Parts: parts, Details: details, Ready: true}
	m.scanned, m.scanning = time.Now(), false
	m.mu.Unlock()
	if m.bus != nil {
		m.bus.Publish("storage.changed", nil)
	}
}

// usage : taille du disque, place libre pour l'utilisateur, et réserve du système de fichiers (ext4 garde
// 5 % du disque pour root : ni libre pour l'utilisateur, ni occupée ; comptée avant dans « Système »,
// elle y ajoutait ~25 Go sur un disque de 500 Go).
func usage(root string) (total, free, reserved int64) {
	d, _ := sysinfo.DiskOf(root)
	return d.Total, d.Free, d.Reserved
}

// duHome : le dossier personnel en un seul parcours, coupé en deux : les fichiers de l'utilisateur (ce que
// montre le gestionnaire de fichiers) et les données des applications, rangées dans les dossiers cachés
// (.cache, .config, .local…) ; au passage, la taille de chaque dossier de dirs (Téléchargements, corbeille,
// caches). Un dossier de dirs hors du dossier personnel est mesuré à part.
func duHome(home string, dirs ...string) (files, appData int64, sizes []int64) {
	sizes = make([]int64, len(dirs))
	prefix := make(map[int]string) // dossiers de dirs dans le dossier personnel
	for i, d := range dirs {
		if rel, err := filepath.Rel(home, d); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			prefix[i] = filepath.Clean(d) + "/"
		} else {
			sizes[i] = du(d)
		}
	}
	hidden := filepath.Clean(home) + "/."
	walk(home, func(path string, n int64) {
		if strings.HasPrefix(path, hidden) {
			appData += n
		} else {
			files += n
		}
		for i, p := range prefix {
			if strings.HasPrefix(path, p) {
				sizes[i] += n
			}
		}
	})
	return files, appData, sizes
}

// du : place occupée sur le disque (blocs), sans suivre les liens ; dossier illisible ou absent : ce qui a pu être lu.
func du(dir string) int64 {
	var n int64
	walk(dir, func(_ string, b int64) { n += b })
	return n
}

// walk appelle fn pour chaque fichier de dir avec sa place sur le disque (blocs), sans suivre les liens.
func walk(dir string, fn func(path string, n int64)) {
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil // dossiers : quelques Ko, qui faisaient croire à une corbeille pleine
		}
		if info, err := d.Info(); err == nil {
			if st, ok := info.Sys().(*syscall.Stat_t); ok {
				fn(path, st.Blocks*512)
			}
		}
		return nil
	})
}

// Caches gardés : ceux de l'interface de CrazyFox, en service pendant toute la session.
var keepCache = map[string]bool{"foxshell": true, "crazyfox": true}

// Clean : vide la corbeille, les caches des applications ou le cache des mises à jour (déjà installées).
func (m *Module) Clean(target string) error {
	var err error
	switch target {
	case "trash":
		for _, sub := range []string{"files", "info", "expunged"} {
			err = errors.Join(err, emptyDir(filepath.Join(m.paths.Trash, sub)))
		}
	case "cache":
		err = emptyDir(m.paths.Cache, keepCache)
	case "apt_cache":
		err = m.helper.Call("CleanPackageCache", nil)
	default:
		return api.ErrBadRequest
	}
	m.rescan()
	return err
}

// emptyDir vide dir sans le supprimer ; les entrées de keep (noms) restent.
func emptyDir(dir string, keep ...map[string]bool) error {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if len(keep) > 0 && keep[0][e.Name()] {
			continue
		}
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

// xdgOpen : dossier ouvert dans le gestionnaire de fichiers (appscope.Open).
var xdgOpen = appscope.Open

func (m *Module) Routes(mux *http.ServeMux) {
	// ?fresh=1 (ouverture de la section) : mesure relancée si elle a plus de quelques secondes.
	mux.HandleFunc("GET /api/storage", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("fresh") == "1" {
			api.OK(w, m.current(5*time.Second))
			return
		}
		api.OK(w, m.Current())
	})
	mux.HandleFunc("POST /api/storage/clean", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Target string `json:"target"`
		}
		if err := api.Decode(r, &b); err != nil {
			api.Fail(w, err)
			return
		}
		if err := m.Clean(b.Target); err != nil {
			log.Printf("stockage : nettoyage %s : %v", b.Target, err)
			api.Fail(w, err)
			return
		}
		api.OK(w, m.Current())
	})
	mux.HandleFunc("GET /api/storage/drives", func(w http.ResponseWriter, r *http.Request) {
		list, err := m.Drives()
		if err != nil {
			log.Printf("stockage : disques : %v", err)
			api.Fail(w, api.ErrUnavailable)
			return
		}
		api.OK(w, map[string]any{"drives": list, "formatting": m.formattingID()})
	})
	// Formatage d'une clé ou d'un disque externe : tout son contenu est effacé (confirmé dans le shell).
	mux.HandleFunc("POST /api/storage/format", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			ID    string `json:"id"`
			FS    string `json:"fs"`
			Label string `json:"label"`
		}
		if err := api.Decode(r, &b); err != nil {
			api.Fail(w, err)
			return
		}
		v, err := m.Format(b.ID, b.FS, b.Label)
		if err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, v)
	})
	// Ouvre le dossier Téléchargements dans le gestionnaire de fichiers (à trier soi-même : jamais vidé d'office).
	mux.HandleFunc("POST /api/storage/open", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Target string `json:"target"`
		}
		if err := api.Decode(r, &b); err != nil {
			api.Fail(w, err)
			return
		}
		dirs := map[string]string{"downloads": m.paths.Downloads, "home": m.paths.Home}
		dir, ok := dirs[b.Target]
		if !ok {
			api.Fail(w, api.ErrBadRequest)
			return
		}
		if err := m.open(dir); err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, nil)
	})
}

func (m *Module) formattingID() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.formatting
}

// Format : un seul formatage à la fois ; la liste est relue et publiée à la fin (« storage.drives »).
func (m *Module) Format(id, fs, label string) (Volume, error) {
	m.mu.Lock()
	if m.formatting != "" {
		m.mu.Unlock()
		return Volume{}, api.NewError(http.StatusConflict, "drive_busy")
	}
	m.formatting = id
	m.mu.Unlock()
	if m.bus != nil {
		m.bus.Publish("storage.drives", nil)
	}
	defer func() {
		m.mu.Lock()
		m.formatting = ""
		m.mu.Unlock()
		m.drives.refresh(m.bus)
	}()
	log.Printf("stockage : formatage de %s en %s", id, fs)
	return m.drives.backend.Format(id, fs, label)
}
