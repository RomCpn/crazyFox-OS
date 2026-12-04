// Package display : luminosité de l'écran (rétroéclairage).
package display

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/bus"
	"crazyfox/foxd/internal/events"
)

type Brightness struct {
	Available bool `json:"available"`
	Percent   int  `json:"percent"`
}

type Backend interface {
	Get() (Brightness, error)
	Set(percent int) error
}

type Module struct {
	backend Backend
	outputs *Outputs
	every   time.Duration
}

func New(b Backend, o *Outputs, every time.Duration) *Module {
	return &Module{backend: b, outputs: o, every: every}
}

func (m *Module) Name() string { return "display" }

func (m *Module) Routes(mux *http.ServeMux) {
	m.outputs.Routes(mux)
	mux.HandleFunc("GET /api/display/brightness", func(w http.ResponseWriter, r *http.Request) {
		b, err := m.backend.Get()
		if err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, b)
	})
	mux.HandleFunc("POST /api/display/brightness", func(w http.ResponseWriter, r *http.Request) {
		// Luminosité absolue (percent) ou relative (step, ex. 5 pour les touches du clavier).
		var body struct {
			Percent *int `json:"percent"`
			Step    *int `json:"step"`
		}
		if err := api.Decode(r, &body); err != nil || (body.Percent == nil) == (body.Step == nil) {
			api.Fail(w, api.ErrBadRequest)
			return
		}
		target := 0
		if body.Percent != nil {
			target = *body.Percent
		} else {
			cur, err := m.backend.Get()
			if err != nil || !cur.Available {
				api.Fail(w, api.ErrUnavailable)
				return
			}
			target = min(100, max(5, cur.Percent+*body.Step))
		}
		if target < 1 || target > 100 {
			api.Fail(w, api.ErrBadRequest)
			return
		}
		if err := m.backend.Set(target); err != nil {
			api.Fail(w, err)
			return
		}
		b, _ := m.backend.Get()
		api.OK(w, b)
	})
}

// Start suit les changements de luminosité, faits par foxd ou ailleurs : événement « backlight » du noyau,
// émis à chaque écriture. Relecture toutes les m.every seulement sans cet événement (simulation) : avant,
// la lecture toutes les 10 s réveillait foxd au repos (lire le rétroéclairage prend quelques millisecondes).
func (m *Module) Start(ctx context.Context, b *bus.Bus) {
	go m.outputs.Restore()
	go m.outputs.Watch(ctx, 3*time.Second)
	go func() {
		var last Brightness
		var ev <-chan struct{}
		if _, real := m.backend.(*Sysfs); real {
			ev = events.Uevents(ctx, "backlight")
		}
		var tick <-chan time.Time
		if ev == nil {
			t := time.NewTicker(m.every)
			defer t.Stop()
			tick = t.C
		}
		for {
			if v, err := m.backend.Get(); err == nil && v != last {
				last = v
				b.Publish("display.brightness", v)
			}
			select {
			case <-ctx.Done():
				return
			case <-ev:
			case <-tick:
			}
		}
	}()
}

// Sysfs lit /sys/class/backlight ; l'écriture passe par logind (SetBrightness), sans droits root.
type Sysfs struct{ Root string }

func NewSysfs() *Sysfs { return &Sysfs{Root: "/sys/class/backlight"} }

func (s *Sysfs) device() string {
	entries, _ := os.ReadDir(s.Root)
	best, bestMax := "", 0
	for _, e := range entries {
		if max := readInt(filepath.Join(s.Root, e.Name(), "max_brightness")); max > bestMax {
			best, bestMax = e.Name(), max
		}
	}
	return best
}

func (s *Sysfs) Get() (Brightness, error) {
	dev := s.device()
	if dev == "" {
		return Brightness{}, nil
	}
	cur, max := readInt(filepath.Join(s.Root, dev, "brightness")), readInt(filepath.Join(s.Root, dev, "max_brightness"))
	if max <= 0 {
		return Brightness{}, nil
	}
	return Brightness{Available: true, Percent: (cur*100 + max/2) / max}, nil
}

func (s *Sysfs) Set(percent int) error {
	dev := s.device()
	if dev == "" {
		return api.ErrUnavailable
	}
	max := readInt(filepath.Join(s.Root, dev, "max_brightness"))
	value := uint32(max * percent / 100)
	if value == 0 {
		value = 1 // jamais d'écran complètement noir
	}
	conn, err := dbus.SystemBus()
	if err != nil {
		return api.ErrUnavailable
	}
	session := conn.Object("org.freedesktop.login1", "/org/freedesktop/login1/session/auto")
	if call := session.Call("org.freedesktop.login1.Session.SetBrightness", 0, "backlight", dev, value); call.Err != nil {
		return api.ErrUnavailable
	}
	return nil
}

func readInt(path string) int {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	return n
}

// Mock : écran simulé à 70 %.
type Mock struct {
	mu sync.Mutex
	v  int
}

func NewMock() *Mock { return &Mock{v: 70} }

func (m *Mock) Get() (Brightness, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return Brightness{Available: true, Percent: m.v}, nil
}

func (m *Mock) Set(p int) error {
	m.mu.Lock()
	m.v = p
	m.mu.Unlock()
	return nil
}
