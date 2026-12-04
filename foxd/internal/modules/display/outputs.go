package display

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/events"
	"crazyfox/foxd/internal/osutil"
)

// Output : un écran, ses définitions possibles et sa mise à l'échelle.
type Output struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Enabled     bool     `json:"enabled"`
	Mode        string   `json:"mode"`  // définition actuelle « 1280x800 »
	Modes       []string `json:"modes"` // définitions disponibles, de la plus grande à la plus petite
	Scale       float64  `json:"scale"`
}

// Saved : réglage mémorisé d'un écran, réappliqué à chaque session.
type Saved struct {
	Mode  string  `json:"mode"`
	Scale float64 `json:"scale"`
}

var Scales = []float64{1, 1.25, 1.5, 1.75, 2}

type OutputBackend interface {
	Outputs() ([]Output, error)
	Apply(name, mode string, scale float64) error
	Arrange(layout string, outs []Output) error
}

// Layouts : disposition de plusieurs écrans.
var Layouts = []string{"mirror", "extend", "external", "internal"}

// layoutKey : la disposition est mémorisée avec les écrans, sous ce nom (Mode = disposition).
const layoutKey = "_layout"

// Internal : écran intégré d'un portable (eDP, LVDS, DSI), sinon le premier.
func Internal(outs []Output) int {
	for i, o := range outs {
		for _, p := range []string{"eDP", "LVDS", "DSI"} {
			if strings.HasPrefix(o.Name, p) {
				return i
			}
		}
	}
	return 0
}

// Placement : écran → [allumé, x, y, définition imposée (dupliquer)].
type Placement struct {
	On   bool
	X, Y int
	Mode string
}

// Plan calcule la position de chaque écran pour une disposition (pur, testé).
func Plan(layout string, outs []Output) map[string]Placement {
	plan := map[string]Placement{}
	if len(outs) == 0 {
		return plan
	}
	in := Internal(outs)
	width := func(o Output) int { // largeur logique (après mise à l'échelle)
		mode := o.Mode
		if mode == "" && len(o.Modes) > 0 {
			mode = o.Modes[0]
		}
		w, _, _ := strings.Cut(mode, "x")
		n, _ := strconv.Atoi(w)
		s := o.Scale
		if s <= 0 {
			s = 1
		}
		return int(float64(n) / s)
	}
	x := 0
	order := append([]int{in}, func() []int {
		var r []int
		for i := range outs {
			if i != in {
				r = append(r, i)
			}
		}
		return r
	}()...)
	for _, i := range order {
		o, internal := outs[i], i == in
		switch layout {
		case "mirror":
			p := Placement{On: true}
			if !internal && slices.Contains(o.Modes, outs[in].Mode) {
				p.Mode = outs[in].Mode // même définition : l'image est identique
			}
			plan[o.Name] = p
		case "external":
			plan[o.Name] = Placement{On: !internal}
		case "internal":
			plan[o.Name] = Placement{On: internal}
		default: // extend : de gauche à droite, l'écran intégré d'abord
			plan[o.Name] = Placement{On: true, X: x}
			x += width(o)
		}
	}
	return plan
}

// Outputs : gestion de la définition et de la mise à l'échelle, avec confirmation.
type Outputs struct {
	backend OutputBackend
	path    string // fichier des réglages mémorisés
	mu      sync.Mutex
}

func NewOutputs(b OutputBackend, path string) *Outputs { return &Outputs{backend: b, path: path} }

func (o *Outputs) load() map[string]Saved {
	saved := map[string]Saved{}
	if b, err := os.ReadFile(o.path); err == nil {
		_ = json.Unmarshal(b, &saved)
	}
	return saved
}

// Restore réapplique les réglages mémorisés (ouverture de session), puis la disposition des écrans.
func (o *Outputs) Restore() {
	o.mu.Lock()
	defer o.mu.Unlock()
	saved := o.load()
	for name, s := range saved {
		if name != layoutKey {
			_ = o.backend.Apply(name, s.Mode, s.Scale)
		}
	}
	o.arrangeLocked(saved)
}

func (o *Outputs) arrangeLocked(saved map[string]Saved) {
	if l := saved[layoutKey].Mode; l != "" {
		if list, err := o.backend.Outputs(); err == nil && len(list) >= 2 {
			_ = o.backend.Arrange(l, list)
		}
	}
}

func (o *Outputs) save(saved map[string]Saved) error {
	return osutil.WriteJSON(o.path, saved, 0o600)
}

// Watch : un écran branché ou débranché reçoit la disposition mémorisée (every : interrogation sans udevadm).
func (o *Outputs) Watch(ctx context.Context, every time.Duration) {
	names := func() string {
		list, _ := o.backend.Outputs()
		var n []string
		for _, x := range list {
			n = append(n, x.Name)
		}
		return strings.Join(n, ",")
	}
	last := names()
	// Branchement d'un écran : événement « drm » du noyau (netlink, sans processus ni scrutation) ; à
	// défaut, udevadm monitor ; sans l'un ni l'autre, interrogation toutes les every.
	ev := events.Uevents(ctx, "drm")
	if ev == nil {
		ev = events.Follow(ctx, nil, "udevadm", "monitor", "--udev", "--subsystem-match=drm")
	}
	var tick <-chan time.Time
	if ev == nil {
		t := time.NewTicker(every)
		defer t.Stop()
		tick = t.C
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-ev:
			// L'événement du noyau précède udev, puis labwc qui déclare l'écran : on attend le calme.
			events.Settle(ev, 2*time.Second, 6*time.Second)
		case <-tick:
		}
		if cur := names(); cur != last {
			last = cur
			o.mu.Lock()
			o.arrangeLocked(o.load())
			o.mu.Unlock()
		}
	}
}

func (o *Outputs) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/display/outputs", func(w http.ResponseWriter, r *http.Request) {
		list, err := o.backend.Outputs()
		if err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, list)
	})
	// Application provisoire : l'interface demande confirmation, sinon elle rétablit l'ancien réglage.
	mux.HandleFunc("POST /api/display/output", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Name  string  `json:"name"`
			Mode  string  `json:"mode"`
			Scale float64 `json:"scale"`
		}
		if err := api.Decode(r, &b); err != nil || !slices.Contains(Scales, b.Scale) {
			api.Fail(w, api.ErrBadRequest)
			return
		}
		if !o.known(b.Name, b.Mode) {
			api.Fail(w, api.ErrBadRequest)
			return
		}
		o.mu.Lock()
		err := o.backend.Apply(b.Name, b.Mode, b.Scale)
		o.mu.Unlock()
		if err != nil {
			api.Fail(w, api.ErrUnavailable)
			return
		}
		list, _ := o.backend.Outputs()
		api.OK(w, list)
	})
	// Plusieurs écrans : disposition provisoire (confirmée ensuite par /keep, comme la définition).
	mux.HandleFunc("GET /api/display/layout", func(w http.ResponseWriter, r *http.Request) {
		o.mu.Lock()
		l := o.load()[layoutKey].Mode
		o.mu.Unlock()
		if l == "" {
			l = "extend"
		}
		api.OK(w, map[string]string{"layout": l})
	})
	mux.HandleFunc("POST /api/display/layout", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Layout string `json:"layout"`
			Keep   bool   `json:"keep"`
		}
		if err := api.Decode(r, &b); err != nil || !slices.Contains(Layouts, b.Layout) {
			api.Fail(w, api.ErrBadRequest)
			return
		}
		list, err := o.backend.Outputs()
		if err != nil || len(list) < 2 {
			api.Fail(w, api.ErrBadRequest)
			return
		}
		o.mu.Lock()
		if b.Keep {
			saved := o.load()
			saved[layoutKey] = Saved{Mode: b.Layout}
			err = o.save(saved)
		} else {
			err = o.backend.Arrange(b.Layout, list)
		}
		o.mu.Unlock()
		if err != nil {
			api.Fail(w, api.ErrUnavailable)
			return
		}
		list, _ = o.backend.Outputs()
		api.OK(w, list)
	})
	mux.HandleFunc("POST /api/display/output/keep", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Name string `json:"name"`
		}
		if err := api.Decode(r, &b); err != nil {
			api.Fail(w, err)
			return
		}
		list, _ := o.backend.Outputs()
		for _, out := range list {
			if out.Name != b.Name {
				continue
			}
			o.mu.Lock()
			saved := o.load()
			saved[out.Name] = Saved{Mode: out.Mode, Scale: out.Scale}
			err := o.save(saved)
			o.mu.Unlock()
			if err != nil {
				api.Fail(w, err)
				return
			}
			api.OK(w, nil)
			return
		}
		api.Fail(w, api.ErrBadRequest)
	})
}

func (o *Outputs) known(name, mode string) bool {
	list, _ := o.backend.Outputs()
	for _, out := range list {
		if out.Name == name && slices.Contains(out.Modes, mode) {
			return true
		}
	}
	return false
}

// Randr : écrans via wlr-randr.
type Randr struct{}

type randrOut struct {
	Name, Description string
	Enabled           bool
	Scale             float64
	Modes             []struct {
		Width, Height int
		Refresh       float64
		Current       bool
	}
}

func (Randr) Outputs() ([]Output, error) {
	data, err := osutil.Output("wlr-randr", "--json")
	if err != nil {
		return nil, api.ErrUnavailable
	}
	var raw []randrOut
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, api.ErrUnavailable
	}
	out := make([]Output, 0, len(raw))
	for _, r := range raw {
		o := Output{Name: r.Name, Description: r.Description, Enabled: r.Enabled, Scale: r.Scale, Modes: []string{}}
		seen := map[string]bool{}
		type wh struct{ w, h int }
		var sizes []wh
		for _, m := range r.Modes {
			key := fmt.Sprintf("%dx%d", m.Width, m.Height)
			if m.Current {
				o.Mode = key
			}
			if !seen[key] {
				seen[key] = true
				sizes = append(sizes, wh{m.Width, m.Height})
			}
		}
		sort.Slice(sizes, func(i, j int) bool { return sizes[i].w*sizes[i].h > sizes[j].w*sizes[j].h })
		for _, s := range sizes {
			o.Modes = append(o.Modes, fmt.Sprintf("%dx%d", s.w, s.h))
		}
		out = append(out, o)
	}
	return out, nil
}

// Apply : la meilleure fréquence de la définition est choisie par wlr-randr.
func (Randr) Apply(name, mode string, scale float64) error {
	return osutil.Run("wlr-randr", "--output", name, "--mode", mode, "--scale", strconv.FormatFloat(scale, 'f', 2, 64))
}

// Arrange : une seule commande wlr-randr pour tous les écrans.
func (Randr) Arrange(layout string, outs []Output) error {
	var args []string
	for name, p := range Plan(layout, outs) {
		args = append(args, "--output", name)
		if !p.On {
			args = append(args, "--off")
			continue
		}
		args = append(args, "--on", "--pos", fmt.Sprintf("%d,%d", p.X, p.Y))
		if p.Mode != "" {
			args = append(args, "--mode", p.Mode)
		}
	}
	return osutil.Run("wlr-randr", args...)
}

// MockOutputs : un écran portable simulé.
type MockOutputs struct {
	mu    sync.Mutex
	mode  string
	scale float64
}

func (m *MockOutputs) Outputs() ([]Output, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.mode == "" {
		m.mode, m.scale = "1366x768", 1
	}
	list := []Output{{Name: "eDP-1", Description: "Écran intégré", Enabled: true, Mode: m.mode, Scale: m.scale,
		Modes: []string{"1366x768", "1280x720", "1024x768", "800x600"}}}
	if os.Getenv("CRAZYFOX_MOCK_SCREENS") == "2" { // tests : un écran externe branché
		list = append(list, Output{Name: "HDMI-A-1", Description: "Écran externe", Enabled: true, Mode: "1920x1080", Scale: 1,
			Modes: []string{"1920x1080", "1366x768", "1280x720"}})
	}
	return list, nil
}

func (m *MockOutputs) Arrange(layout string, outs []Output) error {
	log.Printf("[mock] écrans : %s %v", layout, Plan(layout, outs))
	return nil
}

func (m *MockOutputs) Apply(name, mode string, scale float64) error {
	m.mu.Lock()
	m.mode, m.scale = mode, scale
	m.mu.Unlock()
	return nil
}
