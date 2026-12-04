// Package tasks : gestionnaire de tâches. Applications ouvertes et programmes de l'utilisateur, avec leur
// mémoire et leur part du processeur, et arrêt d'une application qui ne répond plus.
//
// Aucun travail au repos : /proc n'est lu qu'à la demande de la fenêtre du gestionnaire, qui redemande
// la liste toutes les 2 s tant qu'elle est ouverte (une fenêtre fermée est détruite par foxshell).
package tasks

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/bus"
	"crazyfox/foxd/internal/modules/apps"
)

// Matcher reconnaît l'application d'un processus (module apps).
type Matcher func(scope string, pid int, start uint64, exe, argv0 string) (apps.Running, bool)

// Group : une ligne du gestionnaire (une application et ses processus, un programme, ou le système).
type Group struct {
	ID      string  `json:"id"`
	Kind    string  `json:"kind"`               // app, background ou system
	Name    string  `json:"name,omitempty"`     // nom de l'application ou du programme
	NameKey string  `json:"name_key,omitempty"` // nom traduit par le shell (programmes de CrazyFox)
	AppID   string  `json:"app_id,omitempty"`
	HasIcon bool    `json:"has_icon,omitempty"`
	Detail  string  `json:"detail,omitempty"` // ligne de commande d'un programme en arrière-plan
	Mem     int64   `json:"mem"`
	CPU     float64 `json:"cpu"` // pour cent de tout le processeur (tous les cœurs)
	Count   int     `json:"count"`

	pids []pidStart
}

type pidStart struct {
	pid   int
	start uint64
}

// Snapshot : réponse de GET /api/tasks.
type Snapshot struct {
	MemTotal  int64   `json:"mem_total"`
	MemUsed   int64   `json:"mem_used"`
	SwapTotal int64   `json:"swap_total"`
	SwapUsed  int64   `json:"swap_used"`
	CPU       float64 `json:"cpu"`
	Cores     int     `json:"cores"`
	Pressure  float64 `json:"pressure"` // attente de mémoire sur 10 s, en pour cent
	Groups    []Group `json:"groups"`
}

// Programmes qui contiennent les autres : on remonte jusqu'à eux pour trouver l'application d'un processus.
var containers = map[string]bool{"systemd": true, "foxd": true, "labwc": true, "greetd": true, "login": true}

// Programmes de la session (bureau, son, accessibilité…) : regroupés sur une ligne « système », jamais arrêtés.
var systemNames = map[string]bool{
	"systemd": true, "(sd-pam)": true, "foxd": true, "foxshell": true, "labwc": true, "Xwayland": true,
	"swaybg": true, "swayidle": true, "gtklock": true, "wlopm": true, "pipewire": true, "pipewire-pulse": true,
	"wireplumber": true, "mpris-proxy": true, "dconf-service": true, "bwrap": true, "xdg-dbus-proxy": true,
	"nmcli": true, "pactl": true, "udevadm": true, "pw-record": true, "sshd-session": true, "sshd": true,
	"gnome-keyring-d": true, "obexd": true, "polkit-agent": true,
	// Services communs aux applications Flatpak (démarrés par la première, gardés ensuite).
	"flatpak-portal": true, "flatpak-session-helper": true,
}

var systemPrefixes = []string{"WebKit", "dbus-", "at-spi", "gvfs", "xdg-", "crazyfox"}

// Programmes lancés par CrazyFox, au nom traduit par le shell ; ils peuvent être arrêtés.
var knownNames = map[string]string{
	"llama-server": "tasks.name_assistant", "kiwix-serve": "tasks.name_library", "wf-recorder": "tasks.name_capture",
	"rsync": "tasks.name_copy", "apt": "tasks.name_apt", "apt-get": "tasks.name_apt", "dpkg": "tasks.name_apt",
}

// Programmes de CrazyFox reconnus par leur groupe systemd (lancés par un interpréteur : python3…).
var scopeNames = map[string]string{"kolibri": "tasks.name_courses", "assistant": "tasks.name_assistant"}

func isSystem(p proc) bool {
	name := p.comm
	if systemNames[name] || systemNames[filepath.Base(p.exe)] {
		return true
	}
	for _, pre := range systemPrefixes {
		if strings.HasPrefix(name, pre) {
			return true
		}
	}
	return false
}

// group regroupe les processus par application. Un processus appartient au groupe de son ancêtre le plus
// haut sous un conteneur (systemd, foxd, labwc) ; un processus reconnu comme application, lancé par un
// autre programme (Thunar qui ouvre une vidéo), forme son propre groupe.
func group(procs []proc, match Matcher, self int) []Group {
	byPid := make(map[int]*proc, len(procs))
	for i := range procs {
		byPid[procs[i].pid] = &procs[i]
	}
	type ident struct {
		app apps.Running
		ok  bool
	}
	idents := map[int]ident{}
	identOf := func(p *proc) ident {
		if id, done := idents[p.pid]; done {
			return id
		}
		var id ident
		if match != nil && !isSystem(*p) {
			id.app, id.ok = match(p.scope, p.pid, p.start, p.exe, p.argv0)
		}
		idents[p.pid] = id
		return id
	}
	isContainer := func(p *proc) bool { return p.pid == 1 || p.pid == self || containers[p.comm] }
	rootOf := func(p *proc) *proc {
		for range 64 { // garde-fou contre une boucle (processus lus à des instants différents)
			par := byPid[p.ppid]
			if id := identOf(p); id.ok && (par == nil || identOf(par).app.ID != id.app.ID) {
				return p
			}
			if par == nil || isContainer(par) {
				return p
			}
			p = par
		}
		return p
	}
	groups := map[string]*Group{}
	var order []string
	for i := range procs {
		p := &procs[i]
		root := rootOf(p)
		var key string
		g := &Group{}
		switch id := identOf(root); {
		case isSystem(*root):
			key, g.Kind, g.ID = "system", "system", "system"
		case id.ok:
			// Une ligne par application, même lancée plusieurs fois (deux Mousepad, Firefox et son
			// programme d'aide).
			key = "app:" + id.app.ID
			g.ID, g.Kind, g.Name, g.AppID, g.HasIcon = key, "app", id.app.Name, id.app.ID, id.app.HasIcon
		default:
			key = fmt.Sprintf("%d-%d", root.pid, root.start)
			g.ID, g.Kind, g.Detail = key, "background", root.cmdline
			name := filepath.Base(root.argv0)
			if name == "." || name == "" || strings.Contains(name, " ") {
				name = root.comm
			}
			g.Name = name
			if k, ok := knownNames[name]; ok {
				g.NameKey = k
			} else if k, ok := knownNames[root.comm]; ok {
				g.NameKey = k
			} else if k, ok := scopeNames[root.scope]; ok {
				g.NameKey = k
			}
		}
		if prev, ok := groups[key]; ok {
			g = prev
		} else {
			groups[key] = g
			order = append(order, key)
		}
		g.Mem += p.mem
		g.Count++
		g.pids = append(g.pids, pidStart{p.pid, p.start})
	}
	out := make([]Group, 0, len(order))
	for _, k := range order {
		out = append(out, *groups[k])
	}
	return out
}

// Module : routes /api/tasks.
type Module struct {
	mu    sync.Mutex
	proc  string // /proc
	uid   int
	self  int
	match func() Matcher
	// Lecture précédente, pour la part du processeur : tops par processus et de tout l'ordinateur.
	prev      map[pidStart]uint64
	prevTotal uint64
	prevIdle  uint64
	prevAt    time.Time
	mem       map[pidStart]int64 // mémoire relevée, relue entièrement toutes les 6 s
	memAt     time.Time
	mock      *mockState
}

// New : matcher fournit, à chaque lecture, la reconnaissance des applications (apps.Module.Matcher).
func New(matcher func() Matcher) *Module {
	return &Module{proc: "/proc", uid: os.Getuid(), self: os.Getpid(), match: matcher}
}

func (m *Module) Name() string                          { return "tasks" }
func (m *Module) Start(ctx context.Context, b *bus.Bus) {}

func (m *Module) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/tasks", func(w http.ResponseWriter, r *http.Request) {
		api.OK(w, m.Snapshot())
	})
	mux.HandleFunc("POST /api/tasks/end", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ID string `json:"id"`
		}
		if err := api.Decode(r, &body); err != nil || body.ID == "" {
			api.Fail(w, api.ErrBadRequest)
			return
		}
		forced, err := m.End(body.ID)
		if err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, map[string]bool{"forced": forced})
	})
}

// read relit /proc ; cpu : part du processeur occupée depuis la lecture précédente.
func (m *Module) read() (groups []Group, mi memInfo, cpu float64, cores int, psi float64) {
	var match Matcher
	if m.match != nil {
		match = m.match()
	}
	if time.Since(m.memAt) > 6*time.Second {
		m.mem, m.memAt = nil, time.Now()
	}
	procs := readProcs(m.proc, m.uid, m.mem)
	ticks := make(map[pidStart]uint64, len(procs))
	mem := make(map[pidStart]int64, len(procs))
	for _, p := range procs {
		ticks[pidStart{p.pid, p.start}] = p.ticks
		mem[pidStart{p.pid, p.start}] = p.mem
	}
	m.mem = mem
	groups = group(procs, match, m.self)
	mb, _ := os.ReadFile(filepath.Join(m.proc, "meminfo"))
	sb, _ := os.ReadFile(filepath.Join(m.proc, "stat"))
	pb, _ := os.ReadFile(filepath.Join(m.proc, "pressure/memory"))
	total, idle, cores := cpuStat(sb)
	// Part du processeur depuis la lecture précédente.
	if m.prev != nil && total > m.prevTotal {
		span := float64(total - m.prevTotal)
		for i := range groups {
			var d uint64
			for _, ps := range groups[i].pids {
				if old, ok := m.prev[ps]; ok && ticks[ps] >= old {
					d += ticks[ps] - old
				}
			}
			groups[i].CPU = round1(float64(d) / span * 100)
		}
		cpu = round1(float64((total-m.prevTotal)-(idle-m.prevIdle)) / span * 100)
	}
	m.prev, m.prevTotal, m.prevIdle, m.prevAt = ticks, total, idle, time.Now()
	return groups, parseMeminfo(mb), cpu, cores, pressure(pb)
}

// Snapshot : mémoire, processeur et lignes du gestionnaire, de la plus gourmande en mémoire à la moins.
func (m *Module) Snapshot() Snapshot {
	if m.mock != nil {
		return m.mock.snapshot()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	// Première lecture (ou ancienne) : deux relevés à 0,4 s d'écart pour avoir déjà la part du processeur.
	if m.prev == nil || time.Since(m.prevAt) > 10*time.Second {
		m.read()
		time.Sleep(400 * time.Millisecond)
	}
	groups, mi, cpu, cores, psi := m.read()
	s := Snapshot{MemTotal: mi.Total, MemUsed: mi.Total - mi.Available, SwapTotal: mi.SwapTotal,
		SwapUsed: mi.SwapTotal - mi.SwapFree, CPU: cpu, Cores: cores, Pressure: psi, Groups: groups}
	sort.SliceStable(s.Groups, func(i, j int) bool { return s.Groups[i].Mem > s.Groups[j].Mem })
	return s
}

func round1(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 100 {
		v = 100
	}
	return float64(int(v*10+0.5)) / 10
}

// End arrête une ligne du gestionnaire : demande de fermeture (SIGTERM) à tous ses processus, puis arrêt
// forcé (SIGKILL) de ceux encore là après 3 s. forced : l'application ne s'est pas fermée d'elle-même.
func (m *Module) End(id string) (forced bool, err error) {
	if m.mock != nil {
		return m.mock.end(id)
	}
	if id == "system" {
		return false, api.NewError(http.StatusForbidden, "task_protected")
	}
	m.mu.Lock()
	var match Matcher
	if m.match != nil {
		match = m.match()
	}
	groups := group(readProcs(m.proc, m.uid, m.mem), match, m.self)
	m.mu.Unlock()
	var target *Group
	for i := range groups {
		if groups[i].ID == id {
			target = &groups[i]
		}
	}
	if target == nil {
		return false, api.NewError(http.StatusNotFound, "task_gone")
	}
	if target.Kind == "system" {
		return false, api.NewError(http.StatusForbidden, "task_protected")
	}
	alive := func() []pidStart {
		var out []pidStart
		for _, ps := range target.pids {
			if ps.pid <= 1 || ps.pid == m.self {
				continue
			}
			b, err := os.ReadFile(filepath.Join(m.proc, fmt.Sprint(ps.pid), "stat"))
			if err != nil {
				continue
			}
			// Processus zombie (terminé, pas encore relevé par son parent) : il ne tourne plus.
			if _, _, _, start, ok := parseStat(b); ok && start == ps.start && !zombie(b) {
				out = append(out, ps)
			}
		}
		return out
	}
	for _, ps := range alive() {
		_ = syscall.Kill(ps.pid, syscall.SIGTERM)
	}
	for wait := 0; wait < 30; wait++ {
		if len(alive()) == 0 {
			return false, nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	for _, ps := range alive() {
		_ = syscall.Kill(ps.pid, syscall.SIGKILL)
	}
	return true, nil
}

func zombie(stat []byte) bool {
	end := strings.LastIndexByte(string(stat), ')')
	return end >= 0 && end+2 < len(stat) && stat[end+2] == 'Z'
}
