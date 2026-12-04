// Package store : la logithèque (catalogue signé, installation par foxd-helper).
package store

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/aptlist"
	"crazyfox/foxd/internal/bus"
	"crazyfox/foxd/internal/catalog"
	"crazyfox/foxd/internal/events"
	"crazyfox/foxd/internal/helper"
	"crazyfox/foxd/internal/osutil"
	"crazyfox/foxd/internal/sysinfo"
)

// DefaultURL : dossier publié des catalogues (apps.json et apps.json.sig).
const DefaultURL = "https://crazyfox.alchimiedupixel.fr/crazyfox-os/catalog/"

// Backend : état réel du système (paquets installés, place libre…).
type Backend interface {
	// Installed renvoie, pour chaque application installée, "installed" ou "update".
	Installed(apps []catalog.App) map[string]string
	FreeMB() int
	RAMMB() int
}

type AppView struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Summary      string   `json:"summary"`
	Category     string   `json:"category"`
	Method       string   `json:"method"`
	SizeMB       int      `json:"size_mb"`
	MinRAMMB     int      `json:"min_ram_mb"`
	Website      string   `json:"website,omitempty"`
	License      string   `json:"license,omitempty"`
	Desktop      string   `json:"desktop,omitempty"`
	State        string   `json:"state"` // "", installed, update
	Preinstalled bool     `json:"preinstalled"`
	LowRAM       bool     `json:"low_ram"`
	Packs        []string `json:"packs,omitempty"`
	Detected     bool     `json:"detected,omitempty"` // matériel concerné branché (pilote)
	Needed       bool     `json:"needed,omitempty"`   // branché, mais pas de pilote pour le noyau en service
}

type PackView struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Summary string   `json:"summary"`
	Apps    []string `json:"apps"`
	SizeMB  int      `json:"size_mb"` // applications restant à installer
}

type Job struct {
	Action  string   `json:"action"` // install, remove
	IDs     []string `json:"ids"`
	Percent float64  `json:"percent"`
	Message string   `json:"message"`
	lang    string   // langue des traductions installées avec les applications
}

type State struct {
	Version int        `json:"version"`
	Updated string     `json:"updated"`
	Source  string     `json:"source"` // online, cache, bundled
	Apps    []AppView  `json:"apps"`
	Packs   []PackView `json:"packs"`
	Job     *Job       `json:"job"`
	Queue   []Job      `json:"queue"` // tâches en attente, dans l'ordre
	FreeMB  int        `json:"free_mb"`
	RAMMB   int        `json:"ram_mb"`
	Log     []string   `json:"log"`
	Error   string     `json:"error,omitempty"` // dernière tâche échouée
	// Secure Boot actif : un pilote compilé ici doit être signé par une clé validée au démarrage.
	SecureBoot bool `json:"secure_boot"`
}

type Module struct {
	backend Backend
	helper  helper.Caller
	lang    func() string
	url     string
	cache   string // dossier du catalogue téléchargé
	bundled string // catalogue fourni avec le paquet
	client  *http.Client
	bus     *bus.Bus

	mu      sync.Mutex
	data    []byte
	sig     []byte
	cat     *catalog.Apps
	source  string
	job     *Job
	queue   []*Job
	log     []string
	lastErr string
	hw      Detector
	// Paquets installés : « apt list --upgradable » prend plusieurs secondes sur une clé USB ;
	// l'état est gardé et rafraîchi en arrière-plan.
	instMu      sync.Mutex
	instCache   map[string]string
	instAt      time.Time
	instRunning bool
	modMu       sync.Mutex
	modules     map[string]bool // modinfo, gardé 5 min ou jusqu'à la prochaine installation (clé AIC8800 branchée : toutes les 10 s)
	modulesAt   time.Time
	notify      func(app catalog.App) // matériel branché sans pilote
	notified    map[string]bool
	// Watch : suivi des tâches du helper (remplacé en simulation).
	Watch func(ctx context.Context, fn func(helper.Job), gone func())
}

func New(b Backend, h helper.Caller, lang func() string, cacheDir, bundledDir string) *Module {
	url := os.Getenv("CRAZYFOX_CATALOG_URL")
	if url == "" {
		url = DefaultURL
	}
	return &Module{backend: b, helper: h, lang: lang, url: url, cache: cacheDir, bundled: bundledDir,
		client: &http.Client{Timeout: 30 * time.Second}, Watch: helper.WatchJobs, log: []string{},
		hw: SystemDetector(), notified: map[string]bool{}}
}

func (m *Module) Name() string { return "store" }

// load choisit le catalogue valide le plus récent entre le cache et celui du paquet.
func (m *Module) load() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, c := range []struct{ dir, source string }{{m.cache, "cache"}, {m.bundled, "bundled"}} {
		data, err1 := os.ReadFile(filepath.Join(c.dir, "apps.json"))
		sig, err2 := os.ReadFile(filepath.Join(c.dir, "apps.json.sig"))
		if err1 != nil || err2 != nil {
			continue
		}
		cat, err := verified(data, sig)
		if err != nil {
			log.Printf("logithèque : catalogue %s ignoré : %v", c.source, err)
			continue
		}
		if m.cat == nil || cat.Version > m.cat.Version {
			m.data, m.sig, m.cat, m.source = data, sig, cat, c.source
		}
	}
}

func verified(data, sig []byte) (*catalog.Apps, error) {
	if err := catalog.Verify(data, sig); err != nil {
		return nil, err
	}
	return catalog.ParseApps(data)
}

// fetch télécharge le catalogue en ligne ; il n'est retenu que signé et plus récent.
func (m *Module) fetch() error {
	get := func(name string) ([]byte, error) {
		resp, err := m.client.Get(m.url + name)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("%s : %s", name, resp.Status)
		}
		return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	}
	data, err := get("apps.json")
	if err != nil {
		return err
	}
	sig, err := get("apps.json.sig")
	if err != nil {
		return err
	}
	cat, err := verified(data, sig)
	if err != nil {
		return err
	}
	// Sélections de contenus hors ligne, publiées au même endroit (lues par le module library) : téléchargées
	// avant de prendre le verrou, que l'état de la logithèque n'attende jamais le réseau.
	sd, err1 := get("zim-selections.json")
	ss, err2 := get("zim-selections.json.sig")
	selections := err1 == nil && err2 == nil && catalog.Verify(sd, ss) == nil
	m.mu.Lock()
	if m.cat != nil && cat.Version < m.cat.Version {
		m.mu.Unlock()
		return nil
	}
	m.data, m.sig, m.cat, m.source = data, sig, cat, "online"
	m.mu.Unlock()
	if err := os.MkdirAll(m.cache, 0o755); err == nil {
		_ = osutil.WriteFile(filepath.Join(m.cache, "apps.json"), data, 0o644)
		_ = osutil.WriteFile(filepath.Join(m.cache, "apps.json.sig"), sig, 0o644)
		if selections {
			_ = osutil.WriteFile(filepath.Join(m.cache, "zim-selections.json"), sd, 0o644)
			_ = osutil.WriteFile(filepath.Join(m.cache, "zim-selections.json.sig"), ss, 0o644)
		}
	}
	return nil
}

func (m *Module) State() State {
	m.mu.Lock()
	cat, source := m.cat, m.source
	logLines, lastErr := append([]string{}, m.log...), m.lastErr
	var job *Job
	if m.job != nil { // copiée sous verrou : la progression l'écrit pendant la tâche
		j := *m.job
		job = &j
	}
	queue := make([]Job, 0, len(m.queue))
	for _, q := range m.queue {
		queue = append(queue, *q)
	}
	m.mu.Unlock()
	st := State{Source: source, Apps: []AppView{}, Packs: []PackView{}, Queue: queue, Log: logLines, Error: lastErr,
		FreeMB: m.backend.FreeMB(), RAMMB: m.backend.RAMMB()}
	st.Job = job
	if cat == nil {
		return st
	}
	lang := m.lang()
	st.Version, st.Updated = cat.Version, cat.Updated
	installed := m.installed(cat.Apps, false)
	devices := m.hw.usbDevices()
	st.SecureBoot = secureBoot()
	packsOf := map[string][]string{}
	for _, p := range cat.Packs {
		for _, id := range p.Apps {
			packsOf[id] = append(packsOf[id], p.ID)
		}
	}
	for _, a := range cat.Apps {
		st.Apps = append(st.Apps, AppView{ID: a.ID, Name: a.Name.In(lang), Summary: a.Summary.In(lang), Category: a.Category,
			Method: a.Method, SizeMB: a.SizeMB, MinRAMMB: a.MinRAMMB, Website: a.Website, License: a.License, Desktop: a.Desktop,
			State: installed[a.ID], Preinstalled: a.Preinstalled, LowRAM: a.MinRAMMB > 0 && st.RAMMB > 0 && st.RAMMB < a.MinRAMMB,
			Packs: packsOf[a.ID]})
		if a.Hardware != nil && present(a.Hardware, devices) {
			v := &st.Apps[len(st.Apps)-1]
			v.Detected, v.Needed = true, !m.hasModule(a.Hardware.Module)
		}
	}
	for _, p := range cat.Packs {
		size := 0
		for _, id := range p.Apps {
			if installed[id] == "" {
				size += cat.Find(id).SizeMB
			}
		}
		st.Packs = append(st.Packs, PackView{ID: p.ID, Name: p.Name.In(lang), Summary: p.Summary.In(lang), Apps: p.Apps, SizeMB: size})
	}
	return st
}

var errNoSpace = api.NewError(http.StatusBadRequest, "store_no_space")

func (m *Module) start(action string, ids []string) error { return m.startLang(action, ids, m.lang()) }

// startLang : lang = langue des paquets de traduction installés avec les applications.
// Une tâche déjà en cours : la demande est mise en file d'attente et lancée ensuite.
func (m *Module) startLang(action string, ids []string, lang string) error {
	m.mu.Lock()
	cat := m.cat
	m.mu.Unlock()
	if cat == nil {
		return api.ErrUnavailable
	}
	if len(ids) == 0 {
		return api.ErrBadRequest
	}
	need := 0
	for _, id := range ids {
		a := cat.Find(id)
		if a == nil {
			return api.NewError(http.StatusNotFound, "not_found")
		}
		need += a.SizeMB
	}
	m.mu.Lock()
	// Applications déjà en cours ou en attente pour la même action : pas de doublon.
	pending := map[string]bool{}
	for _, j := range append([]*Job{m.job}, m.queue...) {
		if j == nil {
			continue
		}
		for _, id := range j.IDs {
			if j.Action == action {
				pending[id] = true
			}
			if a := cat.Find(id); a != nil && j.Action == "install" && action == "install" {
				need += a.SizeMB // place réservée par les installations déjà prévues
			}
		}
	}
	var todo []string
	for _, id := range ids {
		if !pending[id] {
			todo = append(todo, id)
		}
	}
	m.mu.Unlock()
	if len(todo) == 0 {
		return nil
	}
	// Marge de 500 Mo : le système doit rester utilisable après l'installation.
	if action == "install" && m.backend.FreeMB() > 0 && m.backend.FreeMB() < need+500 {
		return errNoSpace
	}
	return m.launch(&Job{Action: action, IDs: todo, lang: lang})
}

// launch démarre une tâche dans foxd-helper, ou la met en file d'attente si une autre est en cours.
func (m *Module) launch(j *Job) error {
	m.mu.Lock()
	if m.job != nil {
		m.queue = append(m.queue, j)
		m.mu.Unlock()
		return nil
	}
	data, sig := m.data, m.sig
	// La tâche est enregistrée avant l'appel : les premiers signaux de progression ne sont pas perdus.
	m.job = j
	m.log = []string{}
	m.lastErr = ""
	m.mu.Unlock()
	var err error
	if j.Action == "install" {
		err = m.helper.Call("InstallApps", nil, data, sig, j.IDs, j.lang)
	} else {
		err = m.helper.Call("RemoveApps", nil, data, sig, j.IDs)
	}
	if err != nil {
		m.mu.Lock()
		if m.job == j {
			m.job = nil
		}
		m.mu.Unlock()
		return err
	}
	return nil
}

// next lance la tâche suivante de la file d'attente (celles qui ne démarrent pas sont signalées en échec).
func (m *Module) next() {
	for {
		m.mu.Lock()
		if m.job != nil || len(m.queue) == 0 {
			m.mu.Unlock()
			return
		}
		j := m.queue[0]
		m.queue = m.queue[1:]
		m.mu.Unlock()
		err := m.launch(j)
		if err == nil {
			return
		}
		log.Printf("logithèque : %v", err)
		if m.bus != nil {
			m.bus.Publish("store.finished", map[string]any{"action": j.Action, "ids": j.IDs, "ok": false, "message": err.Error()})
		}
	}
}

// advance lance la tâche suivante hors du suivi D-Bus (l'appel au helper ne bloque pas la réception des signaux).
func (m *Module) advance() {
	m.mu.Lock()
	waiting := m.job == nil && len(m.queue) > 0
	m.mu.Unlock()
	if !waiting {
		return
	}
	m.next()
	if m.bus != nil {
		m.bus.Publish("store.changed", m.State())
	}
}

// dequeue retire des applications de la file d'attente (pas la tâche en cours).
func (m *Module) dequeue(ids []string) {
	drop := map[string]bool{}
	for _, id := range ids {
		drop[id] = true
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	queue := m.queue[:0]
	for _, j := range m.queue {
		var keep []string
		for _, id := range j.IDs {
			if !drop[id] {
				keep = append(keep, id)
			}
		}
		if len(keep) > 0 {
			j.IDs = keep
			queue = append(queue, j)
		}
	}
	m.queue = queue
}

func (m *Module) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/store", func(w http.ResponseWriter, r *http.Request) { api.OK(w, m.State()) })
	mux.HandleFunc("POST /api/store/refresh", func(w http.ResponseWriter, r *http.Request) {
		if err := m.fetch(); err != nil {
			log.Printf("logithèque : %v", err)
			if errors.Is(err, catalog.ErrSignature) {
				api.Fail(w, api.NewError(http.StatusBadGateway, "bad_catalog"))
				return
			}
			api.Fail(w, api.NewError(http.StatusBadGateway, "store_offline"))
			return
		}
		api.OK(w, m.State())
	})
	for _, action := range []string{"install", "remove"} {
		mux.HandleFunc("POST /api/store/"+action, func(w http.ResponseWriter, r *http.Request) {
			var b struct {
				IDs []string `json:"ids"`
			}
			if err := api.Decode(r, &b); err != nil {
				api.Fail(w, err)
				return
			}
			if err := m.start(action, b.IDs); err != nil {
				api.Fail(w, err)
				return
			}
			st := m.State()
			m.bus.Publish("store.changed", st)
			api.OK(w, st)
		})
	}
	mux.HandleFunc("POST /api/store/dequeue", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			IDs []string `json:"ids"`
		}
		if err := api.Decode(r, &b); err != nil {
			api.Fail(w, err)
			return
		}
		m.dequeue(b.IDs)
		st := m.State()
		m.bus.Publish("store.changed", st)
		api.OK(w, st)
	})
}

// installed : état des applications (cache d'une minute ; force : relecture immédiate).
func (m *Module) installed(apps []catalog.App, force bool) map[string]string {
	m.instMu.Lock()
	cache, at, running := m.instCache, m.instAt, m.instRunning
	m.instMu.Unlock()
	if cache != nil && !force {
		if time.Since(at) > time.Minute && !running {
			m.instMu.Lock()
			m.instRunning = true
			m.instMu.Unlock()
			go func() {
				fresh := m.backend.Installed(apps)
				m.instMu.Lock()
				m.instCache, m.instAt, m.instRunning = fresh, time.Now(), false
				m.instMu.Unlock()
			}()
		}
		return cache
	}
	fresh := m.backend.Installed(apps)
	m.instMu.Lock()
	m.instCache, m.instAt = fresh, time.Now()
	m.instMu.Unlock()
	return fresh
}

// SetNotifier : appelé quand un matériel est branché sans son pilote.
func (m *Module) SetNotifier(f func(app catalog.App)) { m.notify = f }

// SetDetector : remplace la détection du matériel (tests, simulation).
func (m *Module) SetDetector(d Detector) { m.hw = d }

// watchHardware : toutes les 10 s, matériel branché dont le pilote manque → une notification
// (une seule tant que le périphérique reste branché).
func (m *Module) watchHardware(ctx context.Context) {
	// Branchement ou retrait d'un périphérique USB : événement du noyau (netlink), rien au repos. Sans lui
	// (simulation, socket refusée) : vérification toutes les 10 s.
	var tick <-chan time.Time
	usb := events.Uevents(ctx, "usb")
	if usb == nil || m.hw.SysUSB != "/sys/bus/usb/devices" {
		t := time.NewTicker(10 * time.Second)
		defer t.Stop()
		tick = t.C
	}
	for {
		m.mu.Lock()
		cat := m.cat
		m.mu.Unlock()
		if cat != nil {
			devices := m.hw.usbDevices()
			changed := false
			for _, a := range cat.Apps {
				if a.Hardware == nil {
					continue
				}
				needed := present(a.Hardware, devices) && !m.hasModule(a.Hardware.Module)
				if needed != m.notified[a.ID] {
					changed = true
				}
				if needed && !m.notified[a.ID] && m.notify != nil {
					m.notify(a)
				}
				m.notified[a.ID] = needed
			}
			if changed && m.bus != nil {
				m.bus.Publish("store.changed", m.State())
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick:
		case <-usb:
			events.Settle(usb, 500*time.Millisecond, 3*time.Second) // un périphérique : plusieurs événements
		}
	}
}

// hasModule : le pilote existe-t-il pour le noyau en service ? Résultat gardé 5 minutes (pilote installé
// à la main) ou jusqu'à la fin de la prochaine tâche de la logithèque, qui a pu en installer un.
func (m *Module) hasModule(name string) bool {
	m.modMu.Lock()
	defer m.modMu.Unlock()
	if m.modules == nil || time.Since(m.modulesAt) > 5*time.Minute {
		m.modules, m.modulesAt = map[string]bool{}, time.Now()
	}
	if ok, seen := m.modules[name]; seen {
		return ok
	}
	ok := m.hw.HasModule(name)
	m.modules[name] = ok
	return ok
}

func (m *Module) forgetModules() {
	m.modMu.Lock()
	m.modules = nil
	m.modMu.Unlock()
}

// secureBoot lit la variable EFI SecureBoot (dernier octet à 1 : actif).
func secureBoot() bool {
	b, err := os.ReadFile("/sys/firmware/efi/efivars/SecureBoot-8be4df61-93ca-11d2-aa0d-00e098032b8c")
	return err == nil && len(b) > 0 && b[len(b)-1] == 1
}

func (m *Module) Start(ctx context.Context, b *bus.Bus) {
	m.bus = b
	m.load()
	// Langue du système changée : traductions des applications déjà installées (LibreOffice, Firefox…).
	go func() {
		ch := b.Subscribe()
		defer b.Unsubscribe(ch)
		for {
			select {
			case <-ctx.Done():
				return
			case ev := <-ch:
				if ev.Type != "sysconf.locale" {
					continue
				}
				if locale, ok := ev.Data.(string); ok {
					go m.installLanguage(strings.SplitN(locale, "_", 2)[0])
				}
			}
		}
	}()
	go m.watchHardware(ctx)
	// Cache préchauffé (dpkg-query, apt list, flatpak list : plusieurs secondes sur un disque dur) : après le
	// démarrage du système et l'ouverture de session, pas pendant. Ouverte plus tôt, la logithèque le lit
	// elle-même.
	go func() {
		if _, real := m.backend.(System); real && !osutil.AfterBoot(ctx, 5*time.Minute, time.Minute) {
			return
		}
		m.mu.Lock()
		cat := m.cat
		m.mu.Unlock()
		if cat != nil {
			m.installed(cat.Apps, true)
		}
	}()
	go func() {
		// Catalogue en ligne au démarrage (après la connexion au réseau), puis une fois par jour.
		select {
		case <-ctx.Done():
			return
		case <-time.After(20 * time.Second):
		}
		for {
			if err := m.fetch(); err == nil {
				b.Publish("store.changed", m.State())
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(24 * time.Hour):
			}
		}
	}()
	go m.Watch(ctx, func(j helper.Job) {
		if j.Name != "store" {
			return
		}
		m.mu.Lock()
		if m.job == nil {
			m.mu.Unlock()
			return
		}
		if !j.Done {
			m.job.Percent, m.job.Message = j.Percent, j.Message
			if j.Message != "" && (len(m.log) == 0 || m.log[len(m.log)-1] != j.Message) {
				m.log = append(m.log, j.Message)
				if len(m.log) > 300 {
					m.log = m.log[len(m.log)-300:]
				}
			}
			job := *m.job
			m.mu.Unlock()
			b.Publish("store.progress", job)
			return
		}
		job := *m.job
		m.job = nil
		if !j.OK {
			m.lastErr = j.Message
			m.log = append(m.log, j.Message)
		}
		m.mu.Unlock()
		b.Publish("store.finished", map[string]any{"action": job.Action, "ids": job.IDs, "ok": j.OK, "message": j.Message})
		m.mu.Lock()
		cat := m.cat
		m.mu.Unlock()
		m.forgetModules()
		if cat != nil {
			m.installed(cat.Apps, true)
		}
		b.Publish("store.changed", m.State())
		go m.advance()
	}, func() {
		// Helper disparu en pleine tâche : on considère la tâche terminée, l'état réel est relu.
		m.mu.Lock()
		job := m.job
		m.job = nil
		m.mu.Unlock()
		if job != nil {
			b.Publish("store.finished", map[string]any{"action": job.Action, "ids": job.IDs, "ok": false, "message": "helper"})
			b.Publish("store.changed", m.State())
			go m.advance()
		}
	})
}

// System lit l'état réel (dpkg, apt, flatpak, statfs, /proc/meminfo).
type System struct{}

func (System) Installed(apps []catalog.App) map[string]string {
	out := map[string]string{}
	var pkgs []string
	for _, a := range apps {
		if a.Method != "flatpak" {
			pkgs = append(pkgs, a.Packages...)
		}
	}
	status := map[string]bool{}
	if len(pkgs) > 0 {
		b, _ := osutil.Output("dpkg-query", append([]string{"-W", "-f", "${Package} ${db:Status-Abbrev}\n"}, pkgs...)...)
		for _, l := range strings.Split(string(b), "\n") {
			if f := strings.Fields(l); len(f) == 2 && f[1] == "ii" {
				status[f[0]] = true
			}
		}
	}
	upgradable := map[string]bool{}
	{
		for _, l := range strings.Split(aptlist.Upgradable(), "\n") {
			if name, _, ok := strings.Cut(l, "/"); ok {
				upgradable[name] = true
			}
		}
	}
	flatpaks := map[string]bool{}
	if _, err := exec.LookPath("flatpak"); err == nil {
		b, _ := osutil.Output("flatpak", "list", "--system", "--app", "--columns=application")
		for _, l := range strings.Split(string(b), "\n") {
			flatpaks[strings.TrimSpace(l)] = true
		}
	}
	for _, a := range apps {
		if a.Method == "flatpak" {
			if flatpaks[a.Ref] {
				out[a.ID] = "installed"
			}
			continue
		}
		all, upd := true, false
		for _, p := range a.Packages {
			all = all && status[p]
			upd = upd || upgradable[p]
		}
		if all {
			out[a.ID] = "installed"
			if upd {
				out[a.ID] = "update"
			}
		}
	}
	return out
}

func (System) FreeMB() int {
	return int(sysinfo.FreeBytes("/") >> 20)
}

func (System) RAMMB() int { return sysinfo.MemTotalMB() }

// installLanguage installe les paquets de traduction (l10n_packages du catalogue) des applications apt déjà
// installées, pour cette langue. apt ne fait rien pour les paquets déjà présents.
func (m *Module) installLanguage(lang string) {
	m.mu.Lock()
	cat := m.cat
	m.mu.Unlock()
	if cat == nil {
		return
	}
	installed := m.installed(cat.Apps, true)
	var ids []string
	for _, a := range cat.Apps {
		if a.Method == "apt" && installed[a.ID] != "" && len(a.L10n[lang]) > 0 {
			ids = append(ids, a.ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	// Une tâche en cours : les traductions passent après, dans la file d'attente.
	if err := m.startLang("install", ids, lang); err != nil {
		log.Printf("traductions %s : %v", lang, err)
		return
	}
	log.Printf("traductions %s : %v", lang, ids)
}
