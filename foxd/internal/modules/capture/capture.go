// Package capture : enregistrement vidéo de l'écran (Super+C, Super+Maj+C) par wf-recorder, qui copie
// l'écran directement auprès de labwc (wlr-screencopy) : ni portail, ni OpenGL, ni fenêtre filmée. La
// surface « capture » du shell montre le décompte, puis, pour une zone, le masque et les commandes autour.
package capture

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/bus"
	"crazyfox/foxd/internal/osutil"
	"crazyfox/foxd/internal/xdg"
)

type State struct {
	Available bool   `json:"available"`      // wf-recorder installé (logithèque)
	Recording bool   `json:"recording"`      // enregistrement en cours
	Zone      string `json:"zone,omitempty"` // « x,y lxh » (slurp), vide : tout l'écran
	Started   int64  `json:"started,omitempty"`
}

// Module : Notify(titre, fichier) prévient à la fin (vidéo enregistrée, ou échec si fichier vide).
type Module struct {
	mu   sync.Mutex
	st   State
	cmd  *exec.Cmd
	done chan struct{}
	file string
	bus  *bus.Bus
	mock bool
	// Title : début du nom des fichiers, dans la langue du compte (« Enregistrement », « Recording »).
	Title  func() string
	Notify func(saved bool, file string)
}

func New(mock bool) *Module {
	return &Module{mock: mock, Title: func() string { return "Enregistrement" }}
}

func (m *Module) Name() string                          { return "capture" }
func (m *Module) Start(ctx context.Context, b *bus.Bus) { m.bus = b }

var zoneRe = regexp.MustCompile(`^[0-9]{1,5},[0-9]{1,5} [0-9]{1,5}x[0-9]{1,5}$`)

// ValidZone : géométrie au format de slurp et de wf-recorder (« 120,80 640x360 »), non vide.
func ValidZone(z string) bool {
	return zoneRe.MatchString(z) && !strings.Contains(z, " 0x") && !strings.HasSuffix(z, "x0")
}

func (m *Module) available() bool {
	if m.mock {
		return true
	}
	_, err := exec.LookPath("wf-recorder")
	return err == nil
}

func (m *Module) State() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.st
	st.Available = m.available()
	return st
}

func (m *Module) publish() {
	if m.bus != nil {
		m.bus.Publish("capture.state", m.State())
	}
}

// Args : options de wf-recorder. MP4 H.264 à 30 images/s (montage, lecture partout), réglage rapide pour
// les petits processeurs ; son de l'ordinateur (moniteur de la sortie), pas le micro.
func Args(file, zone, sink string) []string {
	args := []string{"--file=" + file, "-c", "libx264", "-x", "yuv420p", "-r", "30", "-p", "preset=veryfast", "-p", "crf=23"}
	if sink != "" {
		args = append(args, "--audio="+sink+".monitor")
	}
	if zone != "" {
		args = append(args, "-g", zone)
	}
	return args
}

func videosDir() string { return xdg.Videos() }

func (m *Module) fileName() string {
	return filepath.Join(videosDir(), m.Title()+" "+time.Now().Format("2006-01-02 15-04-05")+".mp4")
}

func (m *Module) start(zone string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.st.Recording {
		return nil
	}
	if !m.available() {
		return api.NewError(http.StatusConflict, "capture_missing")
	}
	m.file = m.fileName()
	m.done = make(chan struct{})
	if !m.mock {
		_ = os.MkdirAll(filepath.Dir(m.file), 0o755)
		sink := ""
		if out, err := osutil.Output("pactl", "get-default-sink"); err == nil {
			sink = strings.TrimSpace(string(out))
		}
		cmd := exec.Command("wf-recorder", Args(m.file, zone, sink)...)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if err := cmd.Start(); err != nil {
			return api.NewError(http.StatusInternalServerError, "capture_failed")
		}
		m.cmd = cmd
		go m.wait(cmd, m.done)
	}
	m.st = State{Recording: true, Zone: zone, Started: time.Now().UnixMilli()}
	return nil
}

// wait : fin de wf-recorder, demandée (stop) ou non (erreur, écran débranché).
func (m *Module) wait(cmd *exec.Cmd, done chan struct{}) {
	_ = cmd.Wait()
	close(done)
	m.mu.Lock()
	if m.cmd != cmd {
		m.mu.Unlock()
		return
	}
	m.cmd, m.st = nil, State{}
	file := m.file
	m.mu.Unlock()
	m.finished(file)
	m.publish()
}

func (m *Module) finished(file string) {
	if m.Notify == nil {
		return
	}
	saved := m.mock
	if fi, err := os.Stat(file); err == nil && fi.Size() > 0 {
		saved = true
	}
	go m.Notify(saved, file)
}

func (m *Module) stop() {
	m.mu.Lock()
	cmd, done, file := m.cmd, m.done, m.file
	m.cmd, m.st = nil, State{}
	m.mu.Unlock()
	if cmd == nil {
		if m.mock && file != "" {
			m.finished(file)
		}
		return
	}
	// SIGINT : wf-recorder termine le fichier (sinon le MP4 est illisible) ; tué s'il traîne.
	_ = cmd.Process.Signal(os.Interrupt)
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		<-done
	}
	m.finished(file)
}

// selectZone : zone tracée à la souris (slurp) ; vide si l'utilisateur annule (Échap).
func (m *Module) selectZone(ctx context.Context) (string, error) {
	if m.mock {
		return "320,180 640x360", nil
	}
	out, err := exec.CommandContext(ctx, "slurp").Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return "", nil // annulé
	}
	if err != nil {
		return "", api.ErrUnavailable
	}
	zone := strings.TrimSpace(string(out))
	if !ValidZone(zone) {
		return "", nil
	}
	return zone, nil
}

func (m *Module) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/capture", func(w http.ResponseWriter, r *http.Request) { api.OK(w, m.State()) })
	mux.HandleFunc("POST /api/capture/select", func(w http.ResponseWriter, r *http.Request) {
		zone, err := m.selectZone(r.Context())
		if err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, map[string]string{"zone": zone})
	})
	mux.HandleFunc("POST /api/capture/start", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Zone string `json:"zone"`
		}
		if err := api.Decode(r, &b); err != nil || (b.Zone != "" && !ValidZone(b.Zone)) {
			api.Fail(w, api.ErrBadRequest)
			return
		}
		if err := m.start(b.Zone); err != nil {
			api.Fail(w, err)
			return
		}
		m.publish()
		api.OK(w, m.State())
	})
	mux.HandleFunc("POST /api/capture/stop", func(w http.ResponseWriter, r *http.Request) {
		m.stop()
		m.publish()
		api.OK(w, m.State())
	})
}
