// Package library : contenus hors ligne (fichiers ZIM de Kiwix) partagés entre les comptes.
//
// Catalogue OPDS de Kiwix + sélections CrazyFox signées ; téléchargements avec reprise et
// vérification ; kiwix-serve démarré à la demande derrière un relais local (lecture dans Firefox).
package library

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/bus"
	"crazyfox/foxd/internal/catalog"
	"crazyfox/foxd/internal/osutil"
	"crazyfox/foxd/internal/sysinfo"
	"crazyfox/foxd/internal/textutil"
)

type Config struct {
	Dir       string   // bibliothèque partagée : /var/lib/crazyfox/zim
	Cache     string   // ~/.cache/crazyfox/library
	State     string   // ~/.config/crazyfox/downloads.json
	Catalogs  []string // dossiers des sélections signées (cache puis paquet)
	OPDS      OPDS
	Kiwix     Kiwix
	Fetch     Fetcher
	USBRoots  []string // /media/<user>, /run/media/<user>
	Lang      func() string
	ProxyPort int // port du relais local (0 : au hasard)
}

type State struct {
	Dir       string     `json:"dir"`
	Writable  bool       `json:"writable"`
	FreeMB    int64      `json:"free_mb"`
	Books     []Book     `json:"books"`
	Downloads []Download `json:"downloads"`
	Server    string     `json:"server"` // http://127.0.0.1:port (lecture dans le navigateur)
}

type SelectionView struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Summary string  `json:"summary"`
	Books   []Entry `json:"books"`
	Size    int64   `json:"size"` // reste à télécharger
	Missing int     `json:"missing"`
	Queued  int     `json:"queued"` // dans la file des téléchargements
}

type CatalogView struct {
	Entries    []Entry         `json:"entries"`
	Selections []SelectionView `json:"selections"`
	Offline    bool            `json:"offline"`
	Error      string          `json:"error,omitempty"`
}

type Module struct {
	cfg Config
	bus *bus.Bus

	mu        sync.Mutex
	books     []Book
	downloads []*Download
	cancel    context.CancelFunc // téléchargement en cours
	cancelled string             // raison de l'arrêt : pause, cancel
	wake      chan struct{}
	entries   map[string][]Entry // catalogue OPDS par langue
	offline   map[string]bool
	server    string
}

func New(cfg Config) *Module {
	return &Module{cfg: cfg, wake: make(chan struct{}, 1), entries: map[string][]Entry{}, offline: map[string]bool{}}
}

func (m *Module) Name() string { return "library" }

func (m *Module) State() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := State{Dir: m.cfg.Dir, Writable: osutil.Writable(m.cfg.Dir), FreeMB: sysinfo.FreeBytes(m.cfg.Dir) >> 20,
		Books: append([]Book{}, m.books...), Downloads: []Download{}, Server: m.server}
	for _, d := range m.downloads {
		st.Downloads = append(st.Downloads, *d)
	}
	return st
}

// sync relit la bibliothèque et marque les contenus pour lesquels une version plus récente existe.
func (m *Module) sync() {
	books, err := m.cfg.Kiwix.Sync(m.cfg.Dir)
	if err != nil {
		log.Printf("bibliothèque : %v", err)
		return
	}
	m.mu.Lock()
	all := []Entry{}
	for _, e := range m.entries {
		all = append(all, e...)
	}
	for i := range books {
		for _, e := range all {
			if e.Name == books[i].Name && e.Flavour == books[i].Flavour && e.Date > books[i].Date {
				books[i].Update, books[i].UpdateSize = e.ID, e.Size
			}
		}
	}
	sort.Slice(books, func(i, j int) bool { return strings.ToLower(books[i].Title) < strings.ToLower(books[j].Title) })
	m.books = books
	m.mu.Unlock()
}

func (m *Module) changed() {
	if m.bus != nil {
		m.bus.Publish("library.changed", m.State())
	}
}

// catalog renvoie le catalogue OPDS de la langue de l'interface, avec l'état de chaque contenu.
func (m *Module) catalog(force bool) CatalogView {
	lang3 := Lang3(m.cfg.Lang())
	m.mu.Lock()
	entries, cached := m.entries[lang3]
	offline := m.offline[lang3]
	m.mu.Unlock()
	view := CatalogView{}
	if !cached || force {
		e, off, err := m.cfg.OPDS.Entries(lang3, force)
		if err != nil {
			view.Error = "library_offline"
		} else {
			entries, offline = e, off
			m.mu.Lock()
			m.entries[lang3], m.offline[lang3] = e, off
			m.mu.Unlock()
			m.sync() // mises à jour disponibles
		}
	}
	view.Offline = offline
	m.mu.Lock()
	state := map[string]string{} // name|flavour → état
	for _, b := range m.books {
		s := "installed"
		if b.Update != "" {
			s = "update"
		}
		state[b.Name+"|"+b.Flavour] = s
	}
	queued := map[string]bool{}
	for _, d := range m.downloads {
		queued[d.ID] = true
	}
	m.mu.Unlock()
	view.Entries = make([]Entry, 0, len(entries))
	latest := map[string]Entry{}
	for _, e := range entries {
		e.State = state[e.Name+"|"+e.Flavour]
		if queued[e.ID] {
			e.State = "queued"
		}
		view.Entries = append(view.Entries, e)
		if k := e.Name + "|" + e.Flavour; e.Date >= latest[k].Date {
			latest[k] = e
		}
	}
	lang := m.cfg.Lang()
	if sels := m.selections(); sels != nil {
		for _, s := range sels.Selections {
			if s.Lang != lang3 {
				continue
			}
			sv := SelectionView{ID: s.ID, Name: s.Name.In(lang), Summary: s.Summary.In(lang), Books: []Entry{}}
			for _, b := range s.Books {
				e, ok := latest[b.Name+"|"+b.Flavour]
				if !ok {
					continue // absent du catalogue actuel
				}
				sv.Books = append(sv.Books, e)
				switch e.State {
				case "", "update":
					sv.Size += e.Size
					sv.Missing++
				case "queued":
					sv.Queued++
				}
			}
			if len(sv.Books) > 0 {
				view.Selections = append(view.Selections, sv)
			}
		}
	}
	return view
}

// selections : sélections signées, la version la plus récente entre le cache et le paquet.
func (m *Module) selections() *catalog.Selections {
	var best *catalog.Selections
	for _, dir := range m.cfg.Catalogs {
		data, err := catalog.ReadVerified(filepath.Join(dir, "zim-selections.json"))
		if err != nil {
			continue
		}
		if s, err := catalog.ParseSelections(data); err == nil && (best == nil || s.Version > best.Version) {
			best = s
		}
	}
	return best
}

func (m *Module) findEntry(id string) (Entry, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, list := range m.entries {
		for _, e := range list {
			if e.ID == id {
				return e, true
			}
		}
	}
	return Entry{}, false
}

// enqueue ajoute un contenu du catalogue à la file (une mise à jour remplace l'ancien fichier).
func (m *Module) enqueue(e Entry) {
	m.mu.Lock()
	for _, d := range m.downloads {
		if d.ID == e.ID {
			m.mu.Unlock()
			return
		}
	}
	d := &Download{ID: e.ID, Title: e.Title, Name: e.Name, Flavour: e.Flavour, Size: e.Size, State: "queued", Source: "opds", URL: e.URL}
	for _, b := range m.books {
		if b.Name == e.Name && b.Flavour == e.Flavour {
			if b.Date >= e.Date {
				m.mu.Unlock()
				return // déjà à jour
			}
			d.Replaces = b.File
		}
	}
	m.downloads = append(m.downloads, d)
	m.mu.Unlock()
	m.save()
	m.kick()
}

func (m *Module) kick() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

// worker : un téléchargement à la fois, dans l'ordre de la file.
func (m *Module) worker(ctx context.Context) {
	for {
		m.mu.Lock()
		var d *Download
		for _, x := range m.downloads {
			if x.State == "queued" || x.State == "downloading" || x.State == "verifying" {
				d = x
				break
			}
		}
		if d != nil {
			d.State, d.Error = "downloading", ""
		}
		m.mu.Unlock()
		if d == nil {
			select {
			case <-ctx.Done():
				return
			case <-m.wake:
				continue
			}
		}
		m.run(ctx, d)
	}
}

func (m *Module) run(parent context.Context, d *Download) {
	ctx, cancel := context.WithCancel(parent)
	m.mu.Lock()
	m.cancel, m.cancelled = cancel, ""
	job := *d
	m.mu.Unlock()
	m.changed()
	lastGot, lastAt := int64(-1), time.Now()
	file, err := m.cfg.Fetch(ctx, &job, m.cfg.Dir, func(got, total int64, verifying bool) {
		m.mu.Lock()
		d.Got, d.Size = got, total
		if verifying {
			d.State = "verifying"
		}
		if lastGot >= 0 {
			if dt := time.Since(lastAt).Seconds(); dt > 0 {
				d.Speed = int64(float64(got-lastGot) / dt)
			}
		}
		lastGot, lastAt = got, time.Now()
		snap := *d
		m.mu.Unlock()
		if m.bus != nil {
			m.bus.Publish("library.progress", snap)
		}
	})
	cancel()
	m.mu.Lock()
	reason := m.cancelled
	m.cancel = nil
	switch {
	case err == nil:
		m.removeLocked(d.ID)
		if d.Replaces != "" && d.Replaces != file && validFile(d.Replaces) {
			_ = os.Remove(filepath.Join(m.cfg.Dir, d.Replaces))
		}
	case reason == "pause":
		d.State, d.Speed = "paused", 0
	case reason == "cancel":
		m.removeLocked(d.ID)
	case parent.Err() != nil:
		d.State = "queued" // arrêt de foxd : reprise au prochain démarrage
	default:
		d.State, d.Speed = "error", 0
		d.Error = errorCode(err)
		log.Printf("bibliothèque : %s : %v", d.Title, err)
	}
	m.mu.Unlock()
	m.save()
	if err == nil {
		m.sync()
		if m.bus != nil {
			m.bus.Publish("library.finished", map[string]any{"id": d.ID, "title": d.Title, "ok": true})
		}
	} else if reason == "" && parent.Err() == nil && m.bus != nil {
		m.bus.Publish("library.finished", map[string]any{"id": d.ID, "title": d.Title, "ok": false, "error": errorCode(err)})
	}
	m.changed()
}

func errorCode(err error) string {
	switch {
	case errors.Is(err, ErrNoSpace):
		return "library_no_space"
	case errors.Is(err, ErrChecksum):
		return "library_checksum"
	case errors.Is(err, ErrNotZIM):
		return "library_not_zim"
	case errors.Is(err, os.ErrPermission):
		return "library_not_writable"
	}
	return "library_download_failed"
}

func (m *Module) removeLocked(id string) {
	for i, d := range m.downloads {
		if d.ID == id {
			m.downloads = append(m.downloads[:i], m.downloads[i+1:]...)
			return
		}
	}
}

// control : pause, reprise, annulation d'un téléchargement.
func (m *Module) control(action, id string) error {
	m.mu.Lock()
	var d *Download
	for _, x := range m.downloads {
		if x.ID == id {
			d = x
		}
	}
	if d == nil {
		m.mu.Unlock()
		return api.NewError(http.StatusNotFound, "not_found")
	}
	active := d.State == "downloading" || d.State == "verifying"
	switch action {
	case "pause":
		if active && m.cancel != nil {
			m.cancelled = "pause"
			m.cancel()
		} else if d.State == "queued" {
			d.State = "paused"
		}
	case "resume":
		if d.State == "paused" || d.State == "error" {
			d.State, d.Error = "queued", ""
		}
	case "cancel":
		if active && m.cancel != nil {
			m.cancelled = "cancel"
			m.cancel()
		} else {
			m.removeLocked(id)
		}
		if d.Source == "opds" {
			// Fichier partiel abandonné : la place est rendue tout de suite.
			_ = filepath.WalkDir(filepath.Join(m.cfg.Dir, ".partial"), func(p string, e os.DirEntry, err error) error {
				if err == nil && !e.IsDir() && strings.HasPrefix(e.Name(), partPrefix(d)) && strings.HasSuffix(e.Name(), ".part") {
					if !active {
						os.Remove(p)
					} else {
						go func() { time.Sleep(time.Second); os.Remove(p) }()
					}
				}
				return nil
			})
		}
	}
	m.mu.Unlock()
	m.save()
	m.kick()
	m.changed()
	return nil
}

// partPrefix : début du nom du fichier partiel d'un téléchargement (nom_variante_date.zim.part).
func partPrefix(d *Download) string {
	if d.Flavour == "" {
		return d.Name + "_"
	}
	return d.Name + "_" + d.Flavour + "_"
}

func (m *Module) save() {
	m.mu.Lock()
	list := make([]Download, 0, len(m.downloads))
	for _, d := range m.downloads {
		list = append(list, *d)
	}
	m.mu.Unlock()
	_ = osutil.WriteJSON(m.cfg.State, list, 0o600)
}

func (m *Module) restore() {
	data, err := os.ReadFile(m.cfg.State)
	if err != nil {
		return
	}
	var list []Download
	if json.Unmarshal(data, &list) != nil {
		return
	}
	for i := range list {
		d := list[i]
		if d.State == "downloading" || d.State == "verifying" {
			d.State = "queued"
		}
		d.Speed = 0
		m.downloads = append(m.downloads, &d)
	}
}

// USBFile : un .zim trouvé sur un support amovible.
type USBFile struct {
	Path  string `json:"path"`
	Name  string `json:"name"`
	Size  int64  `json:"size"`
	Media string `json:"media"`
}

// usb cherche les .zim (3 niveaux de dossiers au plus) sur les supports montés.
func (m *Module) usb() []USBFile {
	out := []USBFile{}
	for _, root := range m.cfg.USBRoots {
		media, _ := os.ReadDir(root)
		for _, md := range media {
			base := filepath.Join(root, md.Name())
			_ = filepath.WalkDir(base, func(p string, e os.DirEntry, err error) error {
				if err != nil {
					return filepath.SkipDir
				}
				depth := strings.Count(strings.TrimPrefix(p, base), string(filepath.Separator))
				if e.IsDir() {
					if depth > 3 || strings.HasPrefix(e.Name(), ".") && p != base {
						return filepath.SkipDir
					}
					return nil
				}
				if strings.HasSuffix(strings.ToLower(e.Name()), ".zim") {
					if info, err := e.Info(); err == nil {
						out = append(out, USBFile{Path: p, Name: e.Name(), Size: info.Size(), Media: md.Name()})
					}
				}
				return nil
			})
		}
	}
	return out
}

func (m *Module) importUSB(path string) error {
	for _, f := range m.usb() { // seuls les fichiers réellement trouvés sur un support
		if f.Path == path {
			if !validFile(f.Name) {
				return api.NewError(http.StatusBadRequest, "library_not_zim")
			}
			m.mu.Lock()
			for _, d := range m.downloads {
				if d.ID == "usb:"+f.Name { // déjà dans la file : un second clic ne le copie pas deux fois
					m.mu.Unlock()
					return nil
				}
			}
			m.downloads = append(m.downloads, &Download{ID: "usb:" + f.Name, Title: strings.TrimSuffix(f.Name, ".zim"),
				Size: f.Size, State: "queued", Source: "usb", URL: f.Path})
			m.mu.Unlock()
			m.save()
			m.kick()
			m.changed()
			return nil
		}
	}
	return api.NewError(http.StatusNotFound, "not_found")
}

func (m *Module) delete(id string) error {
	m.mu.Lock()
	file := ""
	for _, b := range m.books {
		if b.ID == id {
			file = b.File
		}
	}
	m.mu.Unlock()
	if file == "" || !validFile(file) {
		return api.NewError(http.StatusNotFound, "not_found")
	}
	if err := os.Remove(filepath.Join(m.cfg.Dir, file)); err != nil {
		if errors.Is(err, os.ErrPermission) {
			return api.NotMineError(filepath.Join(m.cfg.Dir, file), api.NewError(http.StatusForbidden, "library_not_writable"))
		}
		return err
	}
	m.sync()
	m.changed()
	return nil
}

// Result : un résultat de recherche dans les contenus installés.
type Result struct {
	Book    string `json:"book"`
	Title   string `json:"title"`
	URL     string `json:"url"`
	Snippet string `json:"snippet,omitempty"`
}

type searchRSS struct {
	Items []struct {
		Title       string `xml:"title"`
		Link        string `xml:"link"`
		Description string `xml:"description"`
	} `xml:"channel>item"`
}

// Search : titres (suggestions) puis plein texte, dans au plus 6 contenus.
func (m *Module) Search(ctx context.Context, q string, limit int) []Result {
	m.mu.Lock()
	books := append([]Book{}, m.books...)
	server := m.server
	m.mu.Unlock()
	if len(books) > 6 {
		books = books[:6]
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	type part struct {
		titles, full []Result
	}
	parts := make([]part, len(books))
	var wg sync.WaitGroup
	for i, b := range books {
		wg.Add(1)
		go func(i int, b Book) {
			defer wg.Done()
			content := url.QueryEscape(b.Content)
			if data, err := m.cfg.Kiwix.Get(ctx, "/suggest?content="+content+"&count=3&term="+url.QueryEscape(q)); err == nil {
				var sug []struct {
					Value, Kind, Path string
				}
				if json.Unmarshal(data, &sug) == nil {
					for _, s := range sug {
						if s.Kind == "path" && s.Path != "" {
							parts[i].titles = append(parts[i].titles, Result{Book: b.Title, Title: s.Value,
								URL: server + "/content/" + url.PathEscape(b.Content) + "/" + escapePath(s.Path)})
						}
					}
				}
			}
			if data, err := m.cfg.Kiwix.Get(ctx, "/search?books.name="+content+"&format=xml&pageLength=3&pattern="+url.QueryEscape(q)); err == nil {
				var rss searchRSS
				if xml.Unmarshal(data, &rss) == nil {
					for _, it := range rss.Items {
						parts[i].full = append(parts[i].full, Result{Book: b.Title, Title: it.Title, URL: server + it.Link,
							Snippet: trimSnippet(it.Description)})
					}
				}
			}
		}(i, b)
	}
	wg.Wait()
	out := []Result{}
	seen := map[string]bool{}
	add := func(r Result) {
		if !seen[r.URL] && len(out) < limit {
			seen[r.URL] = true
			out = append(out, r)
		}
	}
	for _, p := range parts {
		for _, r := range p.titles {
			add(r)
		}
	}
	for _, p := range parts {
		for _, r := range p.full {
			add(r)
		}
	}
	return out
}

// Article renvoie le titre et le texte d'un article trouvé par Search (adresse du relais local).
func (m *Module) Article(ctx context.Context, u string) (title, text string, err error) {
	m.mu.Lock()
	server := m.server
	m.mu.Unlock()
	path := strings.TrimPrefix(u, server)
	if !strings.HasPrefix(path, "/content/") || strings.Contains(path, "..") {
		return "", "", api.ErrBadRequest
	}
	data, err := m.cfg.Kiwix.Get(ctx, path)
	if err != nil {
		return "", "", err
	}
	return textutil.Title(string(data)), textutil.Text(string(data), 1500), nil
}

func escapePath(p string) string {
	segs := strings.Split(p, "/")
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}
	return strings.Join(segs, "/")
}

func trimSnippet(s string) string {
	s = strings.TrimSpace(strings.Trim(strings.TrimSpace(s), "."))
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200]) + "…"
	}
	return s
}

func (m *Module) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/library", func(w http.ResponseWriter, r *http.Request) { api.OK(w, m.State()) })
	mux.HandleFunc("GET /api/library/catalog", func(w http.ResponseWriter, r *http.Request) {
		api.OK(w, m.catalog(r.URL.Query().Get("refresh") == "1"))
	})
	mux.HandleFunc("GET /api/library/icon/{id}", func(w http.ResponseWriter, r *http.Request) {
		m.icon(w, r, r.PathValue("id"))
	})
	mux.HandleFunc("GET /api/library/search", func(w http.ResponseWriter, r *http.Request) {
		q := strings.TrimSpace(r.URL.Query().Get("q"))
		if len([]rune(q)) < 2 {
			api.OK(w, []Result{})
			return
		}
		api.OK(w, m.Search(r.Context(), q, 8))
	})
	mux.HandleFunc("GET /api/library/usb", func(w http.ResponseWriter, r *http.Request) { api.OK(w, m.usb()) })
	mux.HandleFunc("POST /api/library/download", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			ID        string `json:"id"`
			Selection string `json:"selection"`
		}
		if err := api.Decode(r, &b); err != nil {
			api.Fail(w, err)
			return
		}
		if !osutil.Writable(m.cfg.Dir) {
			api.Fail(w, api.NewError(http.StatusForbidden, "library_not_writable"))
			return
		}
		if b.Selection != "" {
			found := false
			for _, s := range m.catalog(false).Selections {
				if s.ID == b.Selection {
					found = true
					for _, e := range s.Books {
						if e.State == "" || e.State == "update" {
							m.enqueue(e)
						}
					}
				}
			}
			if !found {
				api.Fail(w, api.NewError(http.StatusNotFound, "not_found"))
				return
			}
		} else {
			e, ok := m.findEntry(b.ID)
			if !ok {
				api.Fail(w, api.NewError(http.StatusNotFound, "not_found"))
				return
			}
			m.enqueue(e)
		}
		m.changed()
		api.OK(w, m.State())
	})
	for _, action := range []string{"pause", "resume", "cancel"} {
		mux.HandleFunc("POST /api/library/"+action, func(w http.ResponseWriter, r *http.Request) {
			var b struct {
				ID string `json:"id"`
			}
			if err := api.Decode(r, &b); err != nil {
				api.Fail(w, err)
				return
			}
			if err := m.control(action, b.ID); err != nil {
				api.Fail(w, err)
				return
			}
			api.OK(w, m.State())
		})
	}
	mux.HandleFunc("POST /api/library/delete", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			ID string `json:"id"`
		}
		if err := api.Decode(r, &b); err != nil {
			api.Fail(w, err)
			return
		}
		if err := m.delete(b.ID); err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, m.State())
	})
	mux.HandleFunc("POST /api/library/import", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Path string `json:"path"`
		}
		if err := api.Decode(r, &b); err != nil {
			api.Fail(w, err)
			return
		}
		if err := m.importUSB(b.Path); err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, m.State())
	})
}

// icon : vignette d'un contenu du catalogue, gardée en cache.
func (m *Module) icon(w http.ResponseWriter, r *http.Request, id string) {
	if len(id) != 36 || strings.ContainsAny(id, "/.") {
		http.NotFound(w, r)
		return
	}
	path := filepath.Join(m.cfg.Cache, "icons", id+".png")
	if _, err := os.Stat(path); err != nil {
		e, ok := m.findEntry(id)
		if !ok || e.Icon == "" {
			http.NotFound(w, r)
			return
		}
		resp, err := m.cfg.OPDS.Client.Get(e.Icon)
		if err != nil || resp.StatusCode != http.StatusOK {
			if resp != nil {
				resp.Body.Close()
			}
			http.NotFound(w, r)
			return
		}
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
		resp.Body.Close()
		_ = osutil.WriteFile(path, data, 0o644)
	}
	w.Header().Set("Cache-Control", "max-age=604800")
	w.Header().Set("Content-Type", "image/png")
	http.ServeFile(w, r, path)
}

func (m *Module) Start(ctx context.Context, b *bus.Bus) {
	m.bus = b
	m.restore()
	// Relais local vers kiwix-serve : adresse stable pour les marque-pages du navigateur.
	if m.cfg.Kiwix != nil {
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", m.cfg.ProxyPort))
		if err != nil {
			ln, err = net.Listen("tcp", "127.0.0.1:0")
		}
		if err == nil {
			m.server = "http://" + ln.Addr().String()
			srv := &http.Server{Handler: m.cfg.Kiwix.Handler(), ReadHeaderTimeout: 10 * time.Second}
			go func() { _ = srv.Serve(ln) }()
			go func() { <-ctx.Done(); _ = srv.Close() }()
		}
		if r, ok := m.cfg.Kiwix.(interface{ Reap(context.Context) }); ok {
			go r.Reap(ctx)
		}
	}
	go m.worker(ctx)
	// Lecture des contenus (library.xml, kiwix-manage pour un nouveau ZIM) hors du démarrage de foxd : les
	// autres modules et le socket n'attendent pas le disque ; les vues reçoivent « library.changed » ensuite.
	// Puis un livre ajouté ou retiré du dossier partagé (par un autre compte, ou à la main) : relu aussitôt
	// (inotify, sans scrutation).
	go func() {
		m.sync()
		m.changed()
		resync := make(chan struct{}, 1)
		go func() {
			for range resync {
				time.Sleep(time.Second) // un renommage et ses suites : une seule relecture
				m.sync()
				m.changed()
			}
		}()
		err := osutil.WatchDir(ctx, m.cfg.Dir, func(n string) bool { return strings.HasSuffix(n, ".zim") }, func() {
			select {
			case resync <- struct{}{}:
			default:
			}
		})
		close(resync)
		if err != nil {
			log.Printf("bibliothèque : surveillance du dossier impossible : %v", err)
		}
	}()
}
