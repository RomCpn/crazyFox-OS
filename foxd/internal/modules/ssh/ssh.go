// Package ssh : connexion à distance (Réglages > Comptes), par foxd-helper (SetSSH). Désactivée par
// défaut ; serveur installé à la première activation ; administrateurs seulement (voir foxd-helper/ssh.go).
package ssh

import (
	"context"
	"net"
	"net/http"
	"os"
	"os/user"
	"slices"
	"strings"
	"sync"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/bus"
	"crazyfox/foxd/internal/helper"
	"crazyfox/foxd/internal/osutil"
)

type State struct {
	Available   bool     `json:"available"` // faux en session live
	Installed   bool     `json:"installed"` // openssh-server présent
	Enabled     bool     `json:"enabled"`   // démarré avec l'ordinateur
	Active      bool     `json:"active"`    // en service
	Running     bool     `json:"running"`   // activation (installation) en cours
	Fingerprint string   `json:"fingerprint"`
	Addresses   []string `json:"addresses"` // adresses IPv4 de l'ordinateur sur le réseau
	// NoPassword : le compte de la session est un administrateur sans mot de passe ; le serveur le refuse
	// (PermitEmptyPasswords no), la carte le dit.
	NoPassword bool `json:"no_password"`
}

type Progress struct {
	Percent float64 `json:"percent"`
	Message string  `json:"message"`
}

type Finished struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

// Backend : état réel (sans privilèges).
type Backend interface {
	Read() State
}

type Module struct {
	backend Backend
	helper  helper.Caller
	mu      sync.Mutex
	running bool
	// Watch : suivi de la tâche « ssh » du helper (remplacé en simulation).
	Watch func(ctx context.Context, progress func(Progress), finished func(Finished))
}

func New(b Backend, h helper.Caller) *Module {
	return &Module{backend: b, helper: h, Watch: watchHelper}
}

func (m *Module) Name() string { return "ssh" }

func (m *Module) state() State {
	st := m.backend.Read()
	m.mu.Lock()
	st.Running = m.running
	m.mu.Unlock()
	var names []string
	if u, err := user.Current(); err == nil && m.helper.Call("PasswordlessAdmins", []any{&names}) == nil {
		st.NoPassword = slices.Contains(names, u.Username)
	}
	return st
}

func (m *Module) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/ssh", func(w http.ResponseWriter, r *http.Request) { api.OK(w, m.state()) })
	mux.HandleFunc("POST /api/ssh", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Enabled bool `json:"enabled"`
		}
		if err := api.Decode(r, &b); err != nil {
			api.Fail(w, err)
			return
		}
		if err := m.helper.Call("SetSSH", nil, b.Enabled); err != nil {
			api.Fail(w, err)
			return
		}
		if b.Enabled { // la fin arrive par Watch
			m.mu.Lock()
			m.running = true
			m.mu.Unlock()
		}
		api.OK(w, m.state())
	})
}

func (m *Module) Start(ctx context.Context, b *bus.Bus) {
	go m.Watch(ctx, func(p Progress) { b.Publish("ssh.progress", p) }, func(f Finished) {
		m.mu.Lock()
		m.running = false
		m.mu.Unlock()
		b.Publish("ssh.finished", f)
		b.Publish("ssh.changed", m.state())
	})
}

func watchHelper(ctx context.Context, progress func(Progress), finished func(Finished)) {
	helper.WatchJobs(ctx, func(j helper.Job) {
		if j.Name != "ssh" {
			return
		}
		if j.Done {
			finished(Finished{OK: j.OK, Message: j.Message})
		} else {
			progress(Progress{Percent: j.Percent, Message: j.Message})
		}
	}, func() {})
}

// System lit l'état réel.
type System struct{}

func (System) Read() State {
	st := State{Addresses: addresses()}
	st.Available = !helper.IsLive()
	if _, err := os.Stat("/usr/sbin/sshd"); err != nil {
		return st
	}
	st.Installed = true
	out, _ := osutil.Output("systemctl", "is-enabled", "ssh.service")
	st.Enabled = strings.TrimSpace(string(out)) == "enabled"
	out, _ = osutil.Output("systemctl", "is-active", "ssh.service")
	st.Active = strings.TrimSpace(string(out)) == "active"
	out, _ = osutil.Output("ssh-keygen", "-l", "-f", "/etc/ssh/ssh_host_ed25519_key.pub")
	st.Fingerprint = fingerprint(string(out))
	return st
}

// fingerprint : « 256 SHA256:AbC… root@crazyfox (ED25519) » → « SHA256:AbC… ».
func fingerprint(out string) string {
	for _, f := range strings.Fields(out) {
		if strings.HasPrefix(f, "SHA256:") {
			return f
		}
	}
	return ""
}

// addresses : adresses IPv4 des cartes réseau actives (hors boucle locale).
func addresses() []string {
	list := []string{}
	ifaces, _ := net.Interfaces()
	for _, i := range ifaces {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsGlobalUnicast() {
				list = append(list, n.IP.String())
			}
		}
	}
	return list
}
