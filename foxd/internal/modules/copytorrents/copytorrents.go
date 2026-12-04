// Package copytorrents : « Utilitaire torrent ». Copie le dossier des torrents terminés vers un autre PC
// du réseau (rsync par SSH). Côté destination, la clé de ce PC est limitée à l'ajout de fichiers dans un
// seul dossier, par une commande imposée (remote.go) : ajout de fichiers (rrsync -wo -no-del), liste des
// noms et renommage sans remplacement ; ni lecture du contenu, ni suppression, ni terminal. Avant l'envoi, la liste des
// fichiers ; pendant, la progression ; après, la suppression facultative des fichiers dont la présence au
// PC de destination est vérifiée. Le guide donne les commandes à lancer sur le PC de destination, remplies
// avec les réglages choisis.
package copytorrents

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/bus"
	"crazyfox/foxd/internal/helper"
	"crazyfox/foxd/internal/osutil"
	"crazyfox/foxd/internal/xdg"
)

// Config : réglages de l'utilitaire (~/.config/crazyfox/copy-torrents.json).
type Config struct {
	Source      string   `json:"source"`       // dossier des torrents terminés, copié tel quel
	Host        string   `json:"host"`         // adresse du PC de destination
	User        string   `json:"user"`         // compte sur le PC de destination
	Dest        string   `json:"dest"`         // dossier du PC de destination (même rangement que Source)
	DeleteAfter bool     `json:"delete_after"` // supprimer ici ce qui est bien arrivé
	Auto        bool     `json:"auto"`         // copier à la fin de chaque torrent
	Rules       []Rule   `json:"rules"`        // remplacements dans les noms à l'arrivée
	Keep        []string `json:"keep"`         // étiquettes de site laissées dans les noms
	// Genre de chaque bibliothèque (dossier du premier niveau) pour vérifier les noms : movies, shows,
	// other. Absent : deviné d'après le nom.
	Kinds map[string]string `json:"kinds,omitempty"`
}

// Step : une commande du guide, à lancer sur le PC de destination (le shell en donne le titre).
type Step struct {
	ID      string `json:"id"`
	Command string `json:"command"`
}

type File struct {
	Path  string `json:"path"`
	Size  int64  `json:"size"`
	Clean string `json:"clean,omitempty"` // chemin à l'arrivée, nom nettoyé (vide : le même)
	Found string `json:"found,omitempty"` // fichier du PC de destination de la même taille (sent.go)
}

// Plan : ce que la copie enverrait (fichiers absents du PC de destination).
type Plan struct {
	Files []File   `json:"files"`
	Bytes int64    `json:"bytes"`
	Tags  []string `json:"tags"` // étiquettes de site trouvées dans les noms, gardées comprises
}

type Progress struct {
	Bytes   int64   `json:"bytes"`
	Total   int64   `json:"total"`
	Percent float64 `json:"percent"`
	Speed   string  `json:"speed"`
	ETA     string  `json:"eta"`
	File    string  `json:"file"`
	Done    int     `json:"done"`  // fichiers envoyés
	Count   int     `json:"count"` // fichiers à envoyer
}

// Result : bilan de la dernière copie.
type Result struct {
	OK        bool     `json:"ok"`
	Error     string   `json:"error,omitempty"` // clé de traduction
	Detail    string   `json:"detail,omitempty"`
	Copied    int      `json:"copied"`
	Bytes     int64    `json:"bytes"`
	Deleted   int      `json:"deleted"`
	Different []string `json:"different,omitempty"` // présents au PC de destination avec une autre taille : gardés
	Time      int64    `json:"time"`
	Auto      bool     `json:"auto,omitempty"`
}

type State struct {
	Available   bool      `json:"available"` // un client torrent est installé
	Clients     []Client  `json:"clients"`
	Tools       bool      `json:"tools"`      // rsync et le client SSH installés
	Installing  *float64  `json:"installing"` // installation des outils en cours (pourcentage)
	Config      Config    `json:"config"`
	SourceOK    bool      `json:"source_ok"`
	Folders     []string  `json:"folders"` // rangement du dossier : ses sous-dossiers
	PublicKey   string    `json:"public_key"`
	Hostname    string    `json:"hostname"`
	LocalIP     string    `json:"local_ip"`    // adresse de ce PC vue du PC de destination
	Fingerprint string    `json:"fingerprint"` // empreinte acceptée du PC de destination
	Guide       []Step    `json:"guide"`
	Running     string    `json:"running"` // "", plan, copy
	Progress    *Progress `json:"progress,omitempty"`
	Last        *Result   `json:"last,omitempty"`
}

// Client : client torrent installé, que l'utilitaire peut régler.
type Client struct {
	ID      string `json:"id"` // qbittorrent, transmission
	Name    string `json:"name"`
	Running bool   `json:"running"`
	Set     bool   `json:"set"` // déjà réglé sur le dossier choisi
}

// Paths : fichiers de l'utilitaire.
type Paths struct {
	Home       string
	ConfigHome string // ~/.config
	Config     string // copy-torrents.json
	KnownHosts string // empreinte du PC de destination, à part du known_hosts de l'utilisateur
	Key        string // ~/.ssh/crazyfox-to-pc
	Sent       string // registre des envois (sent.go) ; vide : aucun
	Hook       string // programme lancé par les clients à la fin d'un torrent
}

func DefaultPaths(home, configHome string) Paths {
	return Paths{Home: home, ConfigHome: configHome,
		Config:     filepath.Join(configHome, "crazyfox", "copy-torrents.json"),
		KnownHosts: filepath.Join(configHome, "crazyfox", "copy-torrents-known_hosts"),
		Sent:       filepath.Join(configHome, "crazyfox", "copy-torrents-sent.json"),
		Key:        filepath.Join(home, ".ssh", "crazyfox-to-pc"),
		Hook:       "/usr/libexec/crazyfox/copy-torrents-done"}
}

type Module struct {
	mu       sync.Mutex
	sentMu   sync.Mutex // registre des envois
	p        Paths
	cfg      Config
	running  string
	progress *Progress
	last     *Result
	cancel   context.CancelFunc
	pending  bool   // fin d'un torrent pendant une copie : une autre copie suivra
	scanned  string // dernière clé lue du PC de destination (ssh-keyscan), en attente de confirmation
	bus      *bus.Bus
	mock     bool
	helper   helper.Caller
	install  *float64 // installation des outils : progression
	// Watch : suivi de la tâche « copytools » du helper (remplacé en simulation).
	Watch   func(ctx context.Context, fn func(helper.Job), gone func())
	report  *Report // dernière vérification des noms (seules ses corrections peuvent être appliquées)
	listing []Entry // liste du PC de destination de cette vérification
	mockLib []Entry // simulation : dossier du PC de destination
	// Notify : bilan d'une copie (notification) ; facultatif.
	Notify func(r Result, host string)
}

func New(p Paths, h helper.Caller, mock bool) *Module {
	m := &Module{p: p, mock: mock, helper: h, Watch: helper.WatchJobs}
	m.cfg = m.load()
	return m
}

func (m *Module) Name() string { return "copy-torrents" }
func (m *Module) Start(ctx context.Context, b *bus.Bus) {
	m.bus = b
	removeStages(m.cfg.Source)
	if m.Watch == nil {
		return
	}
	go m.Watch(ctx, func(j helper.Job) {
		if j.Name != "copytools" {
			return
		}
		m.mu.Lock()
		if j.Done {
			m.install = nil
		} else {
			p := j.Percent
			m.install = &p
		}
		m.mu.Unlock()
		m.publish()
	}, func() {
		m.mu.Lock()
		m.install = nil
		m.mu.Unlock()
		m.publish()
	})
}

// tools : rsync et le client SSH présents.
func (m *Module) tools() bool {
	return m.mock || (inPath("rsync") && inPath("ssh") && inPath("ssh-keygen"))
}

// load lit les réglages ; à défaut, Téléchargements/Torrents et l'utilisateur courant.
func (m *Module) load() Config {
	c := Config{Source: filepath.Join(downloadDir(m.p.Home, m.p.ConfigHome), "Torrents"), User: os.Getenv("USER")}
	if b, err := os.ReadFile(m.p.Config); err == nil {
		_ = json.Unmarshal(b, &c)
	}
	return c
}

var (
	hostRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.:-]{0,252}$`)
	userRe = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)
)

// Validate : réglages sûrs. Source est un dossier du dossier personnel, jamais le dossier personnel
// lui-même (la suppression après copie n'y touche qu'aux fichiers bien arrivés, mais dans ce seul dossier) ;
// Dest est un chemin absolu sans guillemets ni retour à la ligne (il entre dans une ligne de clé SSH).
func (c Config) Validate(home string) error {
	bad := api.NewError(http.StatusBadRequest, "ct_bad_config")
	src := filepath.Clean(c.Source)
	if !filepath.IsAbs(c.Source) || !strings.HasPrefix(src, filepath.Clean(home)+"/") || strings.ContainsAny(c.Source, "\n\x00") {
		return api.NewError(http.StatusBadRequest, "ct_bad_source")
	}
	if c.Host != "" && !hostRe.MatchString(c.Host) {
		return bad
	}
	if c.User != "" && !userRe.MatchString(c.User) {
		return bad
	}
	if c.Dest != "" && (!filepath.IsAbs(c.Dest) || filepath.Clean(c.Dest) == "/" || strings.ContainsAny(c.Dest, "'\"\\\n\x00`$")) {
		return api.NewError(http.StatusBadRequest, "ct_bad_dest")
	}
	if len(c.Kinds) > 100 {
		return bad
	}
	for name, k := range c.Kinds {
		if name == "" || len(name) > 255 || strings.ContainsAny(name, "/\n\x00") || (k != KindMovies && k != KindShows && k != KindOther) {
			return bad
		}
	}
	return validNames(c)
}

// ready : PC de destination renseigné et son empreinte acceptée.
func (m *Module) ready(c Config) bool {
	return c.Host != "" && c.User != "" && c.Dest != "" && m.fingerprint(c.Host) != ""
}

func (m *Module) State() State {
	m.mu.Lock()
	c, running, last := m.cfg, m.running, m.last
	var prog *Progress
	if m.progress != nil {
		p := *m.progress
		prog = &p
	}
	m.mu.Unlock()
	host, _ := os.Hostname()
	st := State{Config: c, Running: running, Progress: prog, Last: last, Hostname: host, Folders: []string{}, Guide: []Step{}}
	st.Clients = m.clients(c)
	st.Available = len(st.Clients) > 0 || m.mock
	st.Tools = m.tools()
	m.mu.Lock()
	st.Installing = m.install
	m.mu.Unlock()
	if fi, err := os.Stat(c.Source); err == nil && fi.IsDir() {
		st.SourceOK = true
		st.Folders = subdirs(c.Source)
	}
	st.PublicKey = m.publicKey()
	if c.Host != "" {
		st.LocalIP = localIP(c.Host)
		st.Fingerprint = m.fingerprint(c.Host)
	}
	if st.PublicKey != "" && st.LocalIP != "" && c.User != "" && c.Dest != "" {
		st.Guide = Guide(c, st.LocalIP, st.PublicKey, host)
	}
	return st
}

func (m *Module) publish() {
	if m.bus != nil {
		m.bus.Publish("copy-torrents.state", m.State())
	}
}

func inPath(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// subdirs : sous-dossiers visibles, triés (le rangement attendu au PC de destination).
func subdirs(dir string) []string {
	out := []string{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

// localIP : adresse de ce PC sur le chemin vers host (aucun paquet envoyé), pour la ligne from= de la clé.
func localIP(host string) string {
	conn, err := net.DialTimeout("udp", net.JoinHostPort(host, "22"), 2*time.Second)
	if err != nil {
		return ""
	}
	defer conn.Close()
	if a, ok := conn.LocalAddr().(*net.UDPAddr); ok {
		return a.IP.String()
	}
	return ""
}

// downloadDir : dossier Téléchargements de l'utilisateur (user-dirs.dirs), à défaut ~/Téléchargements.
func downloadDir(home, configHome string) string {
	if d := xdg.UserDirs(configHome, home)["XDG_DOWNLOAD_DIR"]; d != "" {
		return d
	}
	return filepath.Join(home, "Téléchargements")
}

func (m *Module) save(c Config) error {
	return osutil.WriteJSON(m.p.Config, c, 0o644)
}

func (m *Module) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/copy-torrents", func(w http.ResponseWriter, r *http.Request) { api.OK(w, m.State()) })
	// Seulement « un client torrent est-il installé ? » (menu des applications, demandé par plusieurs vues à
	// l'ouverture de session) : sans lecture de fichiers ni recherche de l'adresse du PC.
	mux.HandleFunc("GET /api/copy-torrents/available", func(w http.ResponseWriter, r *http.Request) {
		available := m.mock
		for _, d := range clientDefs {
			available = available || inPath(d.exe)
		}
		api.OK(w, map[string]bool{"available": available})
	})
	mux.HandleFunc("POST /api/copy-torrents/config", func(w http.ResponseWriter, r *http.Request) {
		var c Config
		if err := api.Decode(r, &c); err != nil {
			api.Fail(w, err)
			return
		}
		if err := m.setConfig(c); err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, m.State())
	})
	// Dossier choisi créé, avec les sous-dossiers demandés (rangement du PC de destination).
	mux.HandleFunc("POST /api/copy-torrents/folders", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Names []string `json:"names"`
		}
		if err := api.Decode(r, &b); err != nil {
			api.Fail(w, err)
			return
		}
		if err := m.makeFolders(b.Names); err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, m.State())
	})
	// rsync et le client SSH (action fermée du helper, mot de passe administrateur si besoin).
	mux.HandleFunc("POST /api/copy-torrents/tools", func(w http.ResponseWriter, r *http.Request) {
		if err := m.helper.Call("InstallCopyTools", nil); err != nil {
			api.Fail(w, err)
			return
		}
		zero := 0.0
		m.mu.Lock()
		m.install = &zero
		m.mu.Unlock()
		api.OK(w, m.State())
	})
	mux.HandleFunc("POST /api/copy-torrents/scan", func(w http.ResponseWriter, r *http.Request) {
		fp, err := m.scan()
		if err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, map[string]string{"fingerprint": fp})
	})
	mux.HandleFunc("POST /api/copy-torrents/trust", func(w http.ResponseWriter, r *http.Request) {
		if err := m.trust(); err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, m.State())
	})
	mux.HandleFunc("POST /api/copy-torrents/client/{id}", func(w http.ResponseWriter, r *http.Request) {
		if err := m.setupClient(r.PathValue("id")); err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, m.State())
	})
	mux.HandleFunc("POST /api/copy-torrents/plan", func(w http.ResponseWriter, r *http.Request) {
		p, err := m.plan(r.Context(), true)
		if err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, p)
	})
	// Fichiers cochés dans la liste, avec ou sans nom nettoyé (sans liste, page d'avant la 0.2.31 restée
	// ouverte : tous, nettoyés).
	mux.HandleFunc("POST /api/copy-torrents/run", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Files []Pick `json:"files"`
		}
		if err := api.DecodeLimit(r, &b, 4<<20); err != nil {
			api.Fail(w, err)
			return
		}
		if err := m.Run(false, b.Files); err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, m.State())
	})
	// « Déjà là-bas » : fichiers inscrits au registre des envois, plus proposés.
	mux.HandleFunc("POST /api/copy-torrents/sent", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Paths []string `json:"paths"`
		}
		if err := api.DecodeLimit(r, &b, 4<<20); err != nil {
			api.Fail(w, err)
			return
		}
		if err := m.markSent(b.Paths); err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, nil)
	})
	// Fin d'un torrent (programme lancé par qBittorrent ou Transmission) : copie si l'option est cochée.
	mux.HandleFunc("POST /api/copy-torrents/auto", func(w http.ResponseWriter, r *http.Request) {
		m.Auto()
		api.OK(w, nil)
	})
	// Vérification des noms du dossier de destination pour Jellyfin (liste relue, ou la dernière si
	// seuls les genres des bibliothèques ont changé).
	mux.HandleFunc("POST /api/copy-torrents/audit", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Refresh bool `json:"refresh"`
		}
		_ = api.Decode(r, &b)
		rep, err := m.Audit(r.Context(), b.Refresh)
		if err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, rep)
	})
	// Corrections cochées, seulement parmi celles du dernier bilan ; puis nouveau bilan.
	mux.HandleFunc("POST /api/copy-torrents/rename", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Files []Rename `json:"files"`
		}
		if err := api.DecodeLimit(r, &b, 4<<20); err != nil {
			api.Fail(w, err)
			return
		}
		res, err := m.Rename(r.Context(), b.Files)
		if err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, res)
	})
	mux.HandleFunc("POST /api/copy-torrents/cancel", func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		if m.cancel != nil {
			m.cancel()
		}
		m.mu.Unlock()
		api.OK(w, nil)
	})
}

func (m *Module) setConfig(c Config) error {
	c.Source = filepath.Clean(strings.TrimSpace(c.Source))
	c.Host, c.User = strings.TrimSpace(c.Host), strings.TrimSpace(c.User)
	if c.Dest = strings.TrimSpace(c.Dest); c.Dest != "" {
		c.Dest = filepath.Clean(c.Dest)
	}
	if err := c.Validate(m.p.Home); err != nil {
		return err
	}
	m.mu.Lock()
	if m.running != "" {
		m.mu.Unlock()
		return api.NewError(http.StatusConflict, "ct_busy")
	}
	m.cfg = c
	m.mu.Unlock()
	if err := m.save(c); err != nil {
		return err
	}
	if c.Host != "" && c.User != "" && m.tools() {
		if err := m.ensureKey(); err != nil {
			return err
		}
	}
	m.publish()
	return nil
}

// makeFolders crée le dossier choisi et ses sous-dossiers (noms simples, sans « / »).
func (m *Module) makeFolders(names []string) error {
	m.mu.Lock()
	src := m.cfg.Source
	m.mu.Unlock()
	if err := os.MkdirAll(src, 0o755); err != nil {
		return err
	}
	for _, n := range names {
		n = strings.TrimSpace(n)
		if n == "" || n == "." || n == ".." || strings.ContainsAny(n, "/\n\x00") || strings.HasPrefix(n, ".") {
			return api.NewError(http.StatusBadRequest, "ct_bad_folder")
		}
		if err := os.MkdirAll(filepath.Join(src, n), 0o755); err != nil {
			return err
		}
	}
	m.publish()
	return nil
}
