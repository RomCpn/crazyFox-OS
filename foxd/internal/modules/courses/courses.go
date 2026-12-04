// Package courses : cours hors ligne avec Kolibri (Bibliothèque > Cours). Kolibri (Learning Equality,
// application de la logithèque, dépôt de l'éditeur) n'est lancé qu'à la demande, par l'utilisateur et avec
// ses propres données (~/.kolibri), dans son propre groupe systemd : le gestionnaire de tâches le montre,
// systemd-oomd peut l'arrêter, il s'arrête avec foxd. Son service système est désactivé à l'installation.
package courses

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/appscope"
	"crazyfox/foxd/internal/bus"
)

// Port de Kolibri : propre à chaque compte (30000 + uid), réservé à ce compte par le pare-feu de CrazyFox
// (crazyfox-firewall) : un autre compte de l'ordinateur ne peut ni lire ses cours ni faire à sa place la
// première configuration (en devenir l'administrateur).
var port = 30000 + os.Getuid()

// State : réponse de GET /api/courses.
type State struct {
	Installed bool   `json:"installed"`
	Phase     string `json:"phase"` // stopped, starting, running
	URL       string `json:"url"`
}

type Module struct {
	mu    sync.Mutex
	bus   *bus.Bus
	phase string
	cmd   *exec.Cmd
	mock  bool
	// Open ouvre une adresse dans le navigateur (posé par main : appscope).
	Open func(url string) error
}

func New(mock bool) *Module { return &Module{phase: "stopped", mock: mock} }

func (m *Module) Name() string                          { return "courses" }
func (m *Module) Start(ctx context.Context, b *bus.Bus) { m.bus = b }

func (m *Module) installed() bool {
	if m.mock {
		return true
	}
	_, err := exec.LookPath("kolibri")
	return err == nil
}

func (m *Module) State() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	return State{Installed: m.installed(), Phase: m.phase, URL: fmt.Sprintf("http://127.0.0.1:%d/", port)}
}

func (m *Module) setPhase(p string) {
	m.mu.Lock()
	m.phase = p
	m.mu.Unlock()
	if m.bus != nil {
		m.bus.Publish("courses.state", m.State())
	}
}

// open : Kolibri démarré s'il ne tourne pas, puis ouvert dans le navigateur dès qu'il répond (la première
// fois, il prépare sa base : une à deux minutes sur un disque dur).
func (m *Module) open() error {
	if !m.installed() {
		return api.NewError(http.StatusNotFound, "courses_missing")
	}
	m.mu.Lock()
	phase := m.phase
	if phase == "stopped" {
		m.phase = "starting"
	}
	m.mu.Unlock()
	url := fmt.Sprintf("http://127.0.0.1:%d/", port)
	switch phase {
	case "running":
		return m.Open(url)
	case "starting":
		return nil
	}
	// Port déjà pris (par un autre compte qui servirait une fausse page) : on ne l'ouvre pas.
	if !m.mock {
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err != nil {
			m.setPhase("stopped")
			log.Printf("cours : port %d déjà pris : %v", port, err)
			return api.NewError(http.StatusConflict, "courses_port_busy")
		}
		ln.Close()
	}
	m.setPhase("starting")
	if m.mock {
		go func() { time.Sleep(2 * time.Second); m.setPhase("running") }()
		return nil
	}
	cmd := exec.Command("kolibri", "start", "--foreground", fmt.Sprintf("--port=%d", port))
	// Réservé à cet ordinateur : par défaut, Kolibri écoute sur tout le réseau local (n'importe qui pourrait
	// faire sa première configuration et en devenir l'administrateur) et s'y annonce (zeroconf).
	cmd.Env = append(os.Environ(), "KOLIBRI_LISTEN_ADDRESS=127.0.0.1", "KOLIBRI_ZEROCONF_ENABLED=false")
	if err := appscope.Start(cmd, "kolibri", "foxd.service"); err != nil {
		m.setPhase("stopped")
		log.Printf("cours : Kolibri ne démarre pas : %v", err)
		return api.NewError(http.StatusInternalServerError, "courses_failed")
	}
	m.mu.Lock()
	m.cmd = cmd
	m.mu.Unlock()
	go func() {
		err := cmd.Wait()
		log.Printf("cours : Kolibri arrêté (%v)", err)
		m.mu.Lock()
		if m.cmd == cmd {
			m.cmd = nil
		}
		m.mu.Unlock()
		m.setPhase("stopped")
	}()
	go func() {
		client := &http.Client{Timeout: 3 * time.Second}
		for range 240 { // au plus 4 minutes
			time.Sleep(time.Second)
			m.mu.Lock()
			alive := m.cmd == cmd
			m.mu.Unlock()
			if !alive {
				return
			}
			if resp, err := client.Get(url); err == nil {
				resp.Body.Close()
				if resp.StatusCode < 500 {
					m.setPhase("running")
					if m.Open != nil {
						_ = m.Open(url)
					}
					return
				}
			}
		}
		log.Printf("cours : Kolibri ne répond pas après 4 minutes")
		_ = m.stop()
	}()
	return nil
}

// stop : Kolibri arrêté (mémoire rendue) ; il se relance au prochain « Ouvrir les cours ».
func (m *Module) stop() error {
	m.mu.Lock()
	cmd := m.cmd
	m.mu.Unlock()
	if m.mock {
		m.setPhase("stopped")
		return nil
	}
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		go func() {
			time.Sleep(15 * time.Second)
			m.mu.Lock()
			still := m.cmd == cmd
			m.mu.Unlock()
			if still {
				_ = cmd.Process.Kill()
			}
		}()
	}
	return nil
}

func (m *Module) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/courses", func(w http.ResponseWriter, r *http.Request) { api.OK(w, m.State()) })
	mux.HandleFunc("POST /api/courses/open", func(w http.ResponseWriter, r *http.Request) {
		if err := m.open(); err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, m.State())
	})
	mux.HandleFunc("POST /api/courses/stop", func(w http.ResponseWriter, r *http.Request) {
		_ = m.stop()
		api.OK(w, m.State())
	})
}
