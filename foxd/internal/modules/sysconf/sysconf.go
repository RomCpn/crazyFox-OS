// Package sysconf : réglages du système appliqués par foxd-helper (capot, clavier, langue, fuseau).
package sysconf

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/bus"
	"crazyfox/foxd/internal/helper"
	"crazyfox/foxd/internal/osutil"
)

type State struct {
	LidBattery string `json:"lid_battery"`
	LidAC      string `json:"lid_ac"`
	PowerKey   string `json:"power_key"`
	Layout     string `json:"layout"`
	Variant    string `json:"variant"`
	Locale     string `json:"locale"`
	Timezone   string `json:"timezone"`
}

// Backend : lecture de l'état et application en session (labwc). L'écriture système passe par le helper.
type Backend interface {
	Read() State
	ApplySessionKeyboard(layout, variant string)
	ApplySessionLocale(lang string)
	Timezones() []string
}

type Module struct {
	backend Backend
	helper  helper.Caller
	bus     *bus.Bus
}

func New(b Backend, h helper.Caller) *Module { return &Module{backend: b, helper: h} }

func (m *Module) Name() string                          { return "sysconf" }
func (m *Module) Start(ctx context.Context, b *bus.Bus) { m.bus = b }

func (m *Module) reply(w http.ResponseWriter, err error) {
	if err != nil {
		api.Fail(w, err)
		return
	}
	api.OK(w, m.backend.Read())
}

func (m *Module) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/sysconf", func(w http.ResponseWriter, r *http.Request) { api.OK(w, m.backend.Read()) })
	mux.HandleFunc("GET /api/sysconf/timezones", func(w http.ResponseWriter, r *http.Request) { api.OK(w, m.backend.Timezones()) })
	mux.HandleFunc("POST /api/sysconf/power", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			LidBattery string `json:"lid_battery"`
			LidAC      string `json:"lid_ac"`
			PowerKey   string `json:"power_key"`
		}
		if err := api.Decode(r, &b); err != nil {
			api.Fail(w, err)
			return
		}
		m.reply(w, m.helper.Call("SetPowerKeys", nil, b.LidBattery, b.LidAC, b.PowerKey))
	})
	mux.HandleFunc("POST /api/sysconf/keyboard", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Layout  string `json:"layout"`
			Variant string `json:"variant"`
		}
		if err := api.Decode(r, &b); err != nil {
			api.Fail(w, err)
			return
		}
		err := m.helper.Call("SetKeyboard", nil, b.Layout, b.Variant)
		if err == nil {
			m.backend.ApplySessionKeyboard(b.Layout, b.Variant)
		}
		m.reply(w, err)
	})
	mux.HandleFunc("POST /api/sysconf/locale", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Locale string `json:"locale"`
		}
		if err := api.Decode(r, &b); err != nil {
			api.Fail(w, err)
			return
		}
		err := m.helper.Call("SetLocale", nil, b.Locale)
		if err == nil {
			m.backend.ApplySessionLocale(b.Locale)
			if m.bus != nil {
				m.bus.Publish("sysconf.locale", b.Locale) // la logithèque installe les traductions
			}
		}
		m.reply(w, err)
	})
	mux.HandleFunc("POST /api/sysconf/timezone", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Timezone string `json:"timezone"`
		}
		if err := api.Decode(r, &b); err != nil {
			api.Fail(w, err)
			return
		}
		m.reply(w, m.helper.Call("SetTimezone", nil, b.Timezone))
	})
	// Fuseau détecté en ligne (facultatif, sur demande) d'après l'adresse IP, puis appliqué.
	mux.HandleFunc("POST /api/sysconf/timezone/detect", func(w http.ResponseWriter, r *http.Request) {
		tz, err := DetectTimezone()
		if err != nil || !slices.Contains(m.backend.Timezones(), tz) {
			api.Fail(w, api.NewError(http.StatusBadGateway, "timezone_detect_failed"))
			return
		}
		m.reply(w, m.helper.Call("SetTimezone", nil, tz))
	})
}

// DetectTimezone : fuseau horaire de l'adresse IP publique. Plusieurs services gratuits, essayés dans
// l'ordre (l'un d'eux peut être limité ou en panne) : ipinfo.io, ipapi.co (texte), puis ipwho.is (JSON).
var DetectTimezone = func() (string, error) {
	client := &http.Client{Timeout: 8 * time.Second}
	get := func(url string) ([]byte, error) {
		resp, err := client.Get(url)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("%s : %s", url, resp.Status)
		}
		return io.ReadAll(io.LimitReader(resp.Body, 4096))
	}
	for _, url := range []string{"https://ipinfo.io/timezone", "https://ipapi.co/timezone/"} {
		if b, err := get(url); err == nil {
			if tz := strings.TrimSpace(string(b)); tzName.MatchString(tz) {
				return tz, nil
			}
		}
	}
	b, err := get("https://ipwho.is/?fields=timezone")
	if err != nil {
		return "", err
	}
	var v struct {
		Timezone struct {
			ID string `json:"id"`
		} `json:"timezone"`
	}
	if err := json.Unmarshal(b, &v); err != nil || !tzName.MatchString(v.Timezone.ID) {
		return "", errors.New("fuseau introuvable")
	}
	return v.Timezone.ID, nil
}

var tzName = regexp.MustCompile(`^[A-Za-z_]+(/[A-Za-z0-9_+-]+){0,2}$`)

// System lit l'état réel (logind, localectl, timedatectl).
type System struct{ LabwcDir string }

func (s System) Read() State {
	st := State{LidBattery: "suspend", LidAC: "suspend", PowerKey: "ask"}
	if b, err := os.ReadFile(helper.LogindConf); err == nil {
		st.PowerKey = "poweroff" // ancien fichier sans HandlePowerKey : valeur de logind
		for _, l := range strings.Split(string(b), "\n") {
			k, v, _ := strings.Cut(l, "=")
			switch k {
			case "HandleLidSwitch":
				st.LidBattery = v
			case "HandleLidSwitchExternalPower":
				st.LidAC = v
			case "HandlePowerKey":
				st.PowerKey = v
			}
		}
		if strings.Contains(string(b), "# crazyfox-power-key=ask") {
			st.PowerKey = "ask" // HandlePowerKey=ignore, menu ouvert par labwc
		}
	}
	// Fichiers standard de Debian : /etc/default/keyboard et /etc/default/locale.
	for k, v := range shellVars(helper.KeyboardFile) {
		switch k {
		case "XKBLAYOUT":
			st.Layout = v
		case "XKBVARIANT":
			st.Variant = v
		}
	}
	st.Variant = cleanVariants(st.Layout, st.Variant)
	st.Locale = shellVars(helper.LocaleFile)["LANG"]
	if st.Locale == "" {
		st.Locale = "C.UTF-8"
	}
	if out, err := osutil.Output("timedatectl", "show", "-p", "Timezone", "--value"); err == nil {
		st.Timezone = strings.TrimSpace(string(out))
	}
	return st
}

// cleanVariants : variantes inconnues de xkb-data retirées, une par disposition (listes « fr,us » / « ,intl »).
func cleanVariants(layout, variant string) string {
	layouts, variants := strings.Split(layout, ","), strings.Split(variant, ",")
	out := make([]string, len(layouts))
	for i, l := range layouts {
		if i < len(variants) && knownVariant(l, variants[i]) {
			out[i] = variants[i]
		}
	}
	joined := strings.Join(out, ",")
	if strings.Trim(joined, ",") == "" {
		return ""
	}
	return joined
}

// knownVariant : la variante existe-t-elle dans les fichiers de xkb-data ?
func knownVariant(layout, variant string) bool {
	if variant == "" {
		return true
	}
	if layout == "" || strings.ContainsAny(layout, "/.") {
		return false
	}
	b, err := os.ReadFile(filepath.Join("/usr/share/X11/xkb/symbols", layout))
	return err == nil && strings.Contains(string(b), `xkb_symbols "`+variant+`"`)
}

// shellVars lit un fichier de variables « CLE="valeur" ».
func shellVars(path string) map[string]string {
	vars := map[string]string{}
	b, err := os.ReadFile(path)
	if err != nil {
		return vars
	}
	for _, l := range strings.Split(string(b), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(l), "=")
		if ok && !strings.HasPrefix(k, "#") {
			vars[k] = strings.Trim(v, `"'`)
		}
	}
	return vars
}

// ApplySessionKeyboard : labwc relit XKB_DEFAULT_* dans son fichier environment au rechargement. layout et
// variant peuvent être des listes.
func (s System) ApplySessionKeyboard(layout, variant string) {
	path := filepath.Join(s.LabwcDir, "environment")
	b, _ := os.ReadFile(path)
	var keep []string
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if l != "" && !strings.HasPrefix(l, "XKB_DEFAULT_LAYOUT=") && !strings.HasPrefix(l, "XKB_DEFAULT_VARIANT=") &&
			!strings.HasPrefix(l, "XKB_DEFAULT_OPTIONS=") {
			keep = append(keep, l)
		}
	}
	keep = append(keep, "XKB_DEFAULT_LAYOUT="+layout)
	if strings.Trim(variant, ",") != "" {
		keep = append(keep, "XKB_DEFAULT_VARIANT="+variant)
	}
	if strings.Contains(layout, ",") { // plusieurs dispositions : Super+Espace pour passer de l'une à l'autre
		keep = append(keep, "XKB_DEFAULT_OPTIONS=grp:win_space_toggle")
	}
	if osutil.WriteFile(path, []byte(strings.Join(keep, "\n")+"\n"), 0o644) == nil {
		_ = osutil.Run("pkill", "-HUP", "-x", "labwc")
	}
}

// ApplySessionLocale : les applications lancées ensuite utilisent la nouvelle langue.
func (s System) ApplySessionLocale(lang string) {
	_ = osutil.Run("systemctl", "--user", "set-environment", "LANG="+lang)
	_ = osutil.Run("dbus-update-activation-environment", "LANG="+lang)
	_ = os.Setenv("LANG", lang)
}

func (s System) Timezones() []string {
	out, err := osutil.Output("timedatectl", "list-timezones")
	if err != nil {
		return []string{}
	}
	return strings.Fields(string(out))
}

// Mock : état en mémoire (développement).
type Mock struct {
	mu sync.Mutex
	st State
}

func NewMock() *Mock {
	return &Mock{st: State{LidBattery: "suspend", LidAC: "suspend", PowerKey: "ask", Layout: "fr", Locale: "fr_FR.UTF-8", Timezone: "Europe/Paris"}}
}

func (m *Mock) Read() State { m.mu.Lock(); defer m.mu.Unlock(); return m.st }
func (m *Mock) ApplySessionKeyboard(layout, variant string) {
	m.mu.Lock()
	m.st.Layout, m.st.Variant = layout, variant
	m.mu.Unlock()
}
func (m *Mock) ApplySessionLocale(lang string) { m.mu.Lock(); m.st.Locale = lang; m.mu.Unlock() }
func (m *Mock) Timezones() []string {
	return []string{"Africa/Abidjan", "America/Montreal", "Europe/Brussels", "Europe/Paris", "Europe/Zurich", "Indian/Reunion", "Pacific/Tahiti"}
}

// MockHelper : accepte tout, sauf la fonction (mock) Fail ; pour le développement et les tests.
type MockHelper struct {
	mu    sync.Mutex
	Calls []string
	Apply func(method string, out []any, args ...any) error
}

func (h *MockHelper) Call(method string, out []any, args ...any) error {
	h.mu.Lock()
	h.Calls = append(h.Calls, method)
	h.mu.Unlock()
	if h.Apply != nil {
		return h.Apply(method, out, args...)
	}
	return nil
}
