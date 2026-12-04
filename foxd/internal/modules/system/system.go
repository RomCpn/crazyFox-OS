// Package system : informations sur la machine (page « À propos », choix du modèle IA plus tard).
package system

import (
	"bufio"
	"context"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/bus"
	"crazyfox/foxd/internal/diag"
	"crazyfox/foxd/internal/helper"
	"crazyfox/foxd/internal/osutil"
	"crazyfox/foxd/internal/sysinfo"
)

type Info struct {
	Hostname string `json:"hostname"`
	OS       string `json:"os"`
	Kernel   string `json:"kernel"`
	CPU      string `json:"cpu"`
	Cores    int    `json:"cores"`
	AVX2     bool   `json:"avx2"`
	MemMB    int    `json:"mem_mb"`
	Render   string `json:"render"` // gpu ou soft (session en cours)
	Version  string `json:"crazyfox_version"`
	// Installed : version installée (dpkg), si elle diffère de celle en cours (mise à jour à terminer).
	Installed string `json:"installed_version,omitempty"`
	Live      bool   `json:"live"` // session live (clé USB) : pas de verrouillage
}

// IsLive : voir helper.IsLive.
func IsLive() bool { return helper.IsLive() }

type Module struct {
	version string
	helper  helper.Caller
	// ScreenReader : lecteur d'écran actif (l'installeur lancé depuis le live parle alors aussi).
	ScreenReader func() bool
	// ReportDir : dossier où enregistrer le rapport de diagnostic (Téléchargements).
	ReportDir string
	// Mock : simulation (bilan de l'ordinateur fictif).
	Mock  bool
	bus   *bus.Bus
	check checkupState
	// Info en cache (voir Info).
	infoOnce  sync.Once
	info      Info
	infoMu    sync.Mutex
	dpkgStamp time.Time
	installed string
}

// LoadCheckup : fichier du dernier bilan de l'ordinateur (~/.config/crazyfox/checkup.json).
func (m *Module) LoadCheckup(path string) { m.loadCheckup(path) }

func (m *Module) publish(event string) {
	if m.bus != nil {
		m.bus.Publish(event, nil)
	}
}

func New(version string, h helper.Caller) *Module { return &Module{version: version, helper: h} }

func (m *Module) Name() string                          { return "system" }
func (m *Module) Start(ctx context.Context, b *bus.Bus) { m.bus = b }

func (m *Module) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/system/info", func(w http.ResponseWriter, r *http.Request) {
		api.OK(w, m.Info())
	})
	m.checkupRoutes(mux)
	// Rapport de diagnostic anonymisé, enregistré dans Téléchargements (à joindre à une demande d'aide).
	mux.HandleFunc("POST /api/system/report", func(w http.ResponseWriter, r *http.Request) {
		var journal string
		if err := m.helper.Call("DiagnosticJournal", []any{&journal}); err != nil {
			journal = "(journal du système indisponible)"
		}
		name := "crazyfox-diagnostic-" + time.Now().Format("2006-01-02-1504") + ".txt"
		if err := os.MkdirAll(m.ReportDir, 0o755); err != nil {
			api.Fail(w, err)
			return
		}
		path := filepath.Join(m.ReportDir, name)
		if err := os.WriteFile(path, []byte(diag.Report(m.version, journal)), 0o600); err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, map[string]string{"name": name, "path": path})
	})
	// Session live : redémarre directement sur l'installeur de la clé (kexec, par foxd-helper).
	mux.HandleFunc("POST /api/system/install", func(w http.ResponseWriter, r *http.Request) {
		if !IsLive() {
			api.Fail(w, api.NewError(http.StatusBadRequest, "not_live"))
			return
		}
		speech := m.ScreenReader != nil && m.ScreenReader()
		if err := m.helper.Call("StartInstaller", nil, speech); err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, nil)
	})
}

// Info : demandée par plusieurs vues à chaque ouverture de session. Ce qui ne change pas pendant la session
// (processeur, mémoire, système, live) est lu une fois ; la version installée (dpkg-query) seulement quand la
// base de dpkg change (date de /var/lib/dpkg/status).
func (m *Module) Info() Info {
	m.infoOnce.Do(func() {
		info := Info{Cores: runtime.NumCPU(), Version: m.version}
		info.OS = keyValue("/etc/os-release", "PRETTY_NAME", "=")
		if b, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
			info.Kernel = strings.TrimSpace(string(b))
		}
		info.CPU = sysinfo.CPUModel()
		info.AVX2 = sysinfo.CPUFlag("avx2")
		info.MemMB = sysinfo.MemTotalMB()
		info.Live = IsLive()
		info.Render = os.Getenv("CRAZYFOX_RENDER")
		if info.Render == "" {
			info.Render = "gpu"
		}
		m.info = info
	})
	info := m.info
	info.Hostname, _ = os.Hostname()
	var stamp time.Time
	if fi, err := os.Stat("/var/lib/dpkg/status"); err == nil {
		stamp = fi.ModTime()
	}
	m.infoMu.Lock()
	defer m.infoMu.Unlock()
	if stamp.IsZero() || !stamp.Equal(m.dpkgStamp) {
		m.installed = ""
		if out, err := osutil.Output("dpkg-query", "-W", "-f=${Version}", "crazyfox-daemon"); err == nil {
			if v := strings.TrimSpace(string(out)); v != "" && v != m.version {
				m.installed = v
			}
		}
		m.dpkgStamp = stamp
	}
	info.Installed = m.installed
	return info
}

// keyValue renvoie la valeur de la première ligne « clé<sep>valeur » du fichier.
func keyValue(path, key, sep string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), sep)
		if ok && strings.TrimSpace(k) == key {
			return strings.Trim(strings.TrimSpace(v), `"`)
		}
	}
	return ""
}
