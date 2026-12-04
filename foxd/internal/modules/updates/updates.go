// Package updates : mises à jour de Debian et de CrazyFox (apt, par foxd-helper).
package updates

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"time"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/aptlist"
	"crazyfox/foxd/internal/bus"
	"crazyfox/foxd/internal/helper"
	"crazyfox/foxd/internal/osutil"
)

type Package struct {
	Name     string `json:"name"`
	From     string `json:"from"`
	To       string `json:"to"`
	Security bool   `json:"security"`
	CrazyFox bool   `json:"crazyfox"`
}

type State struct {
	Channel        string    `json:"channel"` // stable, beta
	Auto           bool      `json:"auto"`    // correctifs de sécurité automatiques
	Running        string    `json:"running"` // "", refresh, install
	Packages       []Package `json:"packages"`
	RebootRequired bool      `json:"reboot_required"`
	LastCheck      int64     `json:"last_check"` // ms
}

type Progress struct {
	Job     string  `json:"job"`
	Percent float64 `json:"percent"`
	Message string  `json:"message"`
}

type Finished struct {
	Job     string `json:"job"`
	OK      bool   `json:"ok"`
	Message string `json:"message"`
	Reason  string `json:"reason,omitempty"` // échec : network, broken, busy, space ou "" (autre)
}

// failureReasons : messages d'apt, de dpkg et d'unattended-upgrade (LC_ALL=C) qui disent pourquoi
// l'opération a échoué ; l'écran en tire une phrase utile au lieu de toujours accuser la connexion.
var failureReasons = []struct{ reason, text string }{
	{"busy", "Could not get lock"},
	{"busy", "Unable to acquire the dpkg"},
	{"space", "enough free space"},
	{"space", "No space left on device"},
	{"broken", "Unmet dependencies"},
	{"broken", "broken packages"},
	{"broken", "dpkg was interrupted"},
	{"network", "Failed to fetch"},
	{"network", "Temporary failure resolving"},
	{"network", "Could not resolve"},
	{"network", "Could not connect"},
	{"network", "Connection failed"},
	{"network", "Connection timed out"},
	{"network", "Unable to fetch"},
}

func failureReason(msg string) string {
	for _, r := range failureReasons {
		if strings.Contains(msg, r.text) {
			return r.reason
		}
	}
	return ""
}

// Backend : lecture de l'état d'apt (sans privilèges).
type Backend interface {
	Read() State
}

// Notifier : notification de bureau « n mises à jour disponibles » (module notify).
type Notifier func(count int)

type Module struct {
	backend Backend
	helper  helper.Caller
	notify  Notifier
	bus     *bus.Bus
	mu      sync.Mutex
	running string
	told    string // dernière liste annoncée par notification
	// Watch : abonnement aux signaux du helper (remplacé en simulation).
	Watch func(ctx context.Context, progress func(Progress), finished func(Finished))
	// Changes : changements d'apt et de dpkg faits hors de foxd (voir watchApt) ; nil en simulation.
	Changes func(ctx context.Context, changed func(lists bool))
	// Online : connexion utilisable (ni absente, ni portail captif). Nil : pas de recherche au démarrage
	// (session live, simulation).
	Online func() bool
}

// bootDelay : après la fin du démarrage du système, le disque dur reste occupé (ouverture de session,
// chargement des applications) ; la recherche attend encore.
const bootDelay = 3 * time.Minute

// bootWait : attente maximale de la fin du démarrage du système.
const bootWait = 10 * time.Minute

func New(b Backend, h helper.Caller, n Notifier) *Module {
	return &Module{backend: b, helper: h, notify: n, Watch: watchHelper, Changes: watchApt}
}

func (m *Module) Name() string { return "updates" }

func (m *Module) state() State {
	st := m.backend.Read()
	m.mu.Lock()
	st.Running = m.running
	m.mu.Unlock()
	return st
}

// launch demande l'opération au helper ; la fin arrive par Watch.
func (m *Module) launch(method, job string) error {
	if err := m.helper.Call(method, nil); err != nil {
		return err
	}
	m.mu.Lock()
	m.running = job
	m.mu.Unlock()
	current.Lock()
	current.job = job
	current.Unlock()
	return nil
}

func (m *Module) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/updates", func(w http.ResponseWriter, r *http.Request) { api.OK(w, m.state()) })
	start := func(path, method, job string) {
		mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
			if err := m.launch(method, job); err != nil {
				api.Fail(w, err)
				return
			}
			api.OK(w, m.state())
		})
	}
	start("/api/updates/refresh", "RefreshUpdates", "refresh")
	start("/api/updates/install", "InstallUpdates", "install")
	mux.HandleFunc("POST /api/updates/channel", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Channel string `json:"channel"`
		}
		if err := api.Decode(r, &b); err != nil {
			api.Fail(w, err)
			return
		}
		if err := m.helper.Call("SetChannel", nil, b.Channel); err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, m.state())
	})
	mux.HandleFunc("POST /api/updates/auto", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Enabled bool `json:"enabled"`
		}
		if err := api.Decode(r, &b); err != nil {
			api.Fail(w, err)
			return
		}
		if err := m.helper.Call("SetAutoUpdates", nil, b.Enabled); err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, m.state())
	})
}

func (m *Module) Start(ctx context.Context, b *bus.Bus) {
	m.bus = b
	go m.Watch(ctx, func(p Progress) { b.Publish("updates.progress", p) }, func(f Finished) {
		m.mu.Lock()
		m.running = ""
		m.mu.Unlock()
		current.Lock()
		current.job = ""
		current.Unlock()
		if !f.OK && f.Reason == "" {
			f.Reason = failureReason(f.Message)
		}
		b.Publish("updates.finished", f)
		if !f.OK {
			log.Printf("mises à jour : échec de « %s » : %s", f.Job, f.Message)
		}
		st := m.state()
		b.Publish("updates.changed", st)
		if f.OK && f.Job == "refresh" {
			// Correctifs de sécurité trouvés et installation automatique choisie : installés tout de suite.
			if st.Auto && hasSecurity(st) {
				if err := m.launch("InstallSecurity", "security"); err != nil {
					log.Printf("mises à jour : correctifs de sécurité non installés tout de suite : %v", err)
				} else {
					log.Printf("mises à jour : installation des correctifs de sécurité lancée")
					b.Publish("updates.changed", m.state())
					return
				}
			}
			m.announce(st)
		}
		if f.Job == "security" {
			m.announce(st) // ce qui reste (hors sécurité, ou correctif en échec)
		}
	})
	if m.Online != nil {
		go m.checkAtBoot(ctx, b)
	}
	if m.Changes != nil {
		go m.Changes(ctx, m.aptChanged)
	}
	// Toutes les 6 heures (ordinateur resté allumé) : nouvelle recherche si une connexion est là, sinon
	// annonce de ce qu'apt sait déjà.
	go func() {
		t := time.NewTicker(6 * time.Hour)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if m.Online == nil || !m.Online() || !m.refresh(b, "toutes les 6 heures") {
					m.announce(m.state())
				}
			}
		}
	}()
}

// checkAtBoot : une recherche par démarrage, bootDelay après la fin du démarrage du système, dès qu'une
// connexion est disponible. Elle a lieu même si les correctifs automatiques sont désactivés (ce réglage
// ne concerne que leur installation) et même si apt a déjà rafraîchi ses listes : quelques centaines de
// ko quand rien n'a changé, et plus de recherche sautée sur une date trompeuse. Chaque étape est notée
// dans le journal (journalctl --user -t foxd).
func (m *Module) checkAtBoot(ctx context.Context, b *bus.Bus) {
	events := b.Subscribe() // avant l'attente : l'état du réseau publié entre-temps n'est pas perdu
	defer b.Unsubscribe(events)
	// Au plus bootWait : un service qui ne finit jamais de démarrer ne doit pas empêcher la recherche.
	wait, cancel := context.WithTimeout(ctx, bootWait)
	err := exec.CommandContext(wait, "systemctl", "is-system-running", "--wait").Run()
	cancel()
	if wait.Err() == context.DeadlineExceeded {
		log.Printf("mises à jour : le système n'a pas fini de démarrer après %v, recherche quand même", bootWait)
	} else if err != nil && ctx.Err() == nil {
		log.Printf("mises à jour : démarrage du système terminé avec des services en échec")
	}
	ready := time.After(bootDelay)
	online, told := false, false
	for waiting := true; waiting || !online; {
		select {
		case <-ctx.Done():
			return
		case <-ready:
			waiting = false
		case ev, ok := <-events:
			if !ok {
				return
			}
			if ev.Type != "net.state" {
				continue
			}
		}
		if !waiting { // pendant l'attente, les événements sont seulement vidés
			if online = m.Online(); !online && !told {
				log.Printf("mises à jour : recherche en attente d'une connexion")
				told = true
			}
		}
	}
	m.refresh(b, "au démarrage")
}

// refresh lance une recherche (apt-get update par foxd-helper) ; faux si elle n'a pas pu partir.
func (m *Module) refresh(b *bus.Bus, when string) bool {
	if st := m.state(); st.Running != "" {
		log.Printf("mises à jour : recherche %s sautée, « %s » déjà en cours", when, st.Running)
		return false
	}
	if err := m.launch("RefreshUpdates", "refresh"); err != nil {
		log.Printf("mises à jour : recherche %s impossible : %v", when, err)
		return false
	}
	log.Printf("mises à jour : recherche %s lancée", when)
	b.Publish("updates.changed", m.state())
	return true
}

func hasSecurity(st State) bool {
	for _, p := range st.Packages {
		if p.Security {
			return true
		}
	}
	return false
}

// announce : une notification quand la liste des mises à jour change (et n'est pas vide).
func (m *Module) announce(st State) {
	if len(st.Packages) == 0 || m.notify == nil {
		return
	}
	names := make([]string, len(st.Packages))
	for i, p := range st.Packages {
		names[i] = p.Name + "=" + p.To
	}
	key := strings.Join(names, ",")
	m.mu.Lock()
	same := key == m.told
	m.told = key
	m.mu.Unlock()
	if !same {
		m.notify(len(st.Packages))
	}
}

// watchHelper suit les tâches « refresh », « install » et « security » du helper.
func watchHelper(ctx context.Context, progress func(Progress), finished func(Finished)) {
	helper.WatchJobs(ctx, func(j helper.Job) {
		if j.Name != "refresh" && j.Name != "install" && j.Name != "security" {
			return
		}
		if j.Done {
			finished(Finished{Job: j.Name, OK: j.OK, Message: j.Message})
		} else {
			progress(Progress{Job: j.Name, Percent: j.Percent, Message: j.Message})
		}
	}, func() { vanished(finished) })
}

// vanished : le helper a disparu. Si une opération apt était en cours, on attend la fin réelle
// d'apt et de dpkg, puis on vérifie qu'aucun paquet n'est resté à moitié configuré.
var current struct {
	sync.Mutex
	job string
}

func vanished(finished func(Finished)) {
	current.Lock()
	job := current.job
	current.Unlock()
	if job == "" {
		return
	}
	go func() {
		for i := 0; i < 600; i++ { // au plus 20 minutes
			if osutil.Run("pgrep", "-x", "apt-get|dpkg") != nil {
				break
			}
			time.Sleep(2 * time.Second)
		}
		out, _ := osutil.Output("dpkg-query", "-W", "-f", "${db:Status-Abbrev}\n")
		ok := true
		for _, l := range strings.Split(string(out), "\n") {
			if len(l) >= 2 && l[0] == 'i' && l[1] != 'i' { // iU, iF… : à moitié installé
				ok = false
			}
		}
		f := Finished{Job: job, OK: ok}
		if !ok {
			f.Reason = "broken"
		}
		finished(f)
	}()
}

// Apt lit l'état réel.
type Apt struct{}

func (Apt) Read() State {
	st := State{Channel: "stable", Packages: []Package{}}
	if b, err := os.ReadFile(helper.AptSources); err == nil && strings.Contains(string(b), "trixie-beta") {
		st.Channel = "beta"
	}
	if b, err := os.ReadFile(helper.AutoUpgrades); err == nil {
		st.Auto = strings.Contains(string(b), `Unattended-Upgrade "1"`)
	}
	_, err := os.Stat("/run/reboot-required")
	st.RebootRequired = err == nil
	st.LastCheck = lastCheck(CheckStamps)
	st.Packages = parseUpgradable(aptlist.Upgradable())
	return st
}

// CheckStamps : fichiers datés par une recherche réussie, de foxd-helper et du service quotidien d'apt
// (apt.systemd.daily). Pas pkgcache.bin : toute lecture d'apt en root le réécrit (correctifs automatiques
// au démarrage…), la recherche passait alors pour faite alors qu'elle n'avait pas eu lieu.
var CheckStamps = []string{helper.UpdatesStamp, "/var/lib/apt/periodic/update-stamp"}

// lastCheck : date de la recherche réussie la plus récente (ms), 0 si aucune.
func lastCheck(paths []string) int64 {
	var last int64
	for _, p := range paths {
		if fi, err := os.Stat(p); err == nil && fi.ModTime().UnixMilli() > last {
			last = fi.ModTime().UnixMilli()
		}
	}
	return last
}

// parseUpgradable lit « nom/suite nouvelle archi [upgradable from: ancienne] ».
func parseUpgradable(out string) []Package {
	list := []Package{}
	for _, l := range strings.Split(out, "\n") {
		name, rest, ok := strings.Cut(l, "/")
		if !ok || !strings.Contains(rest, "upgradable from:") {
			continue
		}
		f := strings.Fields(rest)
		if len(f) < 2 {
			continue
		}
		from := ""
		if i := strings.Index(rest, "upgradable from: "); i >= 0 {
			from = strings.TrimSuffix(strings.TrimSpace(rest[i+len("upgradable from: "):]), "]")
		}
		list = append(list, Package{Name: name, From: from, To: f[1],
			Security: strings.Contains(f[0], "-security"), CrazyFox: strings.HasPrefix(name, "crazyfox-")})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].CrazyFox != list[j].CrazyFox {
			return list[i].CrazyFox
		}
		return list[i].Name < list[j].Name
	})
	return list
}
