// Package audio : volume et sourdine de la sortie son par défaut.
package audio

import (
	"context"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/bus"
	"crazyfox/foxd/internal/events"
)

type State struct {
	Volume float64 `json:"volume"` // 0.0 → 1.0
	Muted  bool    `json:"muted"`
}

type Backend interface {
	Get() (State, error)
	SetVolume(v float64) error
	SetMuted(m bool) error
	DeviceBackend
}

type Module struct {
	backend Backend
	bus     *bus.Bus
	every   time.Duration
	meter   Meter
	ms      meterState
	micMark string // témoin : micro déjà coupé une fois pour ce compte (voir MuteMicOnce)
	// Dernier état lu : renvoyé aux vues qui le demandent à leur chargement (wpctl n'est pas relancé).
	mu   sync.Mutex
	last *State
}

func (m *Module) remember(st State) {
	m.mu.Lock()
	m.last = &st
	m.mu.Unlock()
}

func New(b Backend, every time.Duration) *Module { return &Module{backend: b, every: every} }

func (m *Module) Name() string { return "audio" }

// MuteMicOnce coupe le micro à la première session du compte (vie privée : rien n'est capté tant que
// l'utilisateur ne l'a pas rallumé). Le témoin, un fichier, empêche de le recouper aux sessions suivantes.
func (m *Module) MuteMicOnce(marker string) { m.micMark = marker }

// muteMic essaie de couper le micro (PipeWire peut démarrer après foxd) ; vrai une fois fait ou inutile.
func (m *Module) muteMic() bool {
	if m.micMark == "" {
		return true
	}
	if _, err := os.Stat(m.micMark); err == nil {
		return true
	}
	muted := true
	if err := m.backend.SetInput(nil, &muted); err != nil {
		return false
	}
	_ = os.MkdirAll(filepath.Dir(m.micMark), 0o755)
	_ = os.WriteFile(m.micMark, nil, 0o644)
	return true
}

func (m *Module) Routes(mux *http.ServeMux) {
	m.meterRoutes(mux)
	mux.HandleFunc("GET /api/audio/state", func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		last := m.last
		m.mu.Unlock()
		if last != nil {
			api.OK(w, *last)
			return
		}
		st, err := m.backend.Get()
		if err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, st)
	})
	// Volume absolu (value) ou relatif (step, ex. 0.05 pour les touches du clavier).
	mux.HandleFunc("POST /api/audio/volume", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Value *float64 `json:"value"`
			Step  *float64 `json:"step"`
		}
		if err := api.Decode(r, &body); err != nil || (body.Value == nil) == (body.Step == nil) {
			api.Fail(w, api.ErrBadRequest)
			return
		}
		target := 0.0
		if body.Value != nil {
			target = *body.Value
			if target < 0 || target > 1 {
				api.Fail(w, api.ErrBadRequest)
				return
			}
		} else {
			if *body.Step < -1 || *body.Step > 1 {
				api.Fail(w, api.ErrBadRequest)
				return
			}
			cur, err := m.backend.Get()
			if err != nil {
				api.Fail(w, err)
				return
			}
			target = math.Round(math.Min(1, math.Max(0, cur.Volume+*body.Step))*100) / 100
			// Monter le volume rétablit le son s'il était coupé.
			if *body.Step > 0 && cur.Muted {
				_ = m.backend.SetMuted(false)
			}
		}
		m.apply(w, m.backend.SetVolume(target))
	})
	mux.HandleFunc("GET /api/audio/devices", func(w http.ResponseWriter, r *http.Request) {
		d, err := m.backend.Devices()
		if err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, d)
	})
	mux.HandleFunc("POST /api/audio/default", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ID int `json:"id"`
		}
		if err := api.Decode(r, &body); err != nil || body.ID <= 0 {
			api.Fail(w, api.ErrBadRequest)
			return
		}
		if err := m.backend.SetDefault(body.ID); err != nil {
			api.Fail(w, api.ErrUnavailable)
			return
		}
		m.apply(w, nil) // renvoie et diffuse le volume du nouveau périphérique
	})
	mux.HandleFunc("POST /api/audio/input", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Volume *float64 `json:"volume"`
			Muted  *bool    `json:"muted"`
		}
		if err := api.Decode(r, &body); err != nil || (body.Volume != nil && (*body.Volume < 0 || *body.Volume > 1)) {
			api.Fail(w, api.ErrBadRequest)
			return
		}
		if err := m.backend.SetInput(body.Volume, body.Muted); err != nil {
			api.Fail(w, api.ErrUnavailable)
			return
		}
		d, _ := m.backend.Devices()
		api.OK(w, d)
	})
	mux.HandleFunc("POST /api/audio/mute", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Muted bool `json:"muted"`
		}
		if err := api.Decode(r, &body); err != nil {
			api.Fail(w, err)
			return
		}
		m.apply(w, m.backend.SetMuted(body.Muted))
	})
}

// apply renvoie le nouvel état et le diffuse aux autres surfaces (dock, centre de contrôle).
func (m *Module) apply(w http.ResponseWriter, err error) {
	if err != nil {
		api.Fail(w, err)
		return
	}
	st, err := m.backend.Get()
	if err != nil {
		api.Fail(w, err)
		return
	}
	m.remember(st)
	if m.bus != nil {
		m.bus.Publish("audio.state", st)
	}
	api.OK(w, st)
}

// Start détecte les changements faits ailleurs (casque branché, autre application) : événements de
// pipewire-pulse (pactl subscribe), rien au repos. Sans pactl : interrogation toutes les m.every.
func (m *Module) Start(ctx context.Context, b *bus.Bus) {
	m.bus = b
	ev := events.Follow(ctx, soundEvent, "pactl", "subscribe")
	go func() {
		var tick <-chan time.Time
		if ev == nil {
			t := time.NewTicker(m.every)
			defer t.Stop()
			tick = t.C
		}
		var last State
		micDone := m.muteMic()
		for {
			if !micDone {
				micDone = m.muteMic()
			}
			if st, err := m.backend.Get(); err == nil {
				m.remember(st)
				if st != last {
					last = st
					b.Publish("audio.state", st)
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-ev: // rafale d'événements (nouvel appareil, plusieurs réglages) : une seule lecture
				events.Settle(ev, 300*time.Millisecond, 2*time.Second)
			case <-tick:
			}
		}
	}()
}

// soundEvent : volume, appareil, carte son ou appareil par défaut changés (« Event 'change' on sink #51 »).
// Les événements « client » sont ignorés : la lecture du volume par foxd (wpctl) en crée un à chaque fois,
// et se réveillerait elle-même en boucle.
func soundEvent(line string) bool {
	for _, k := range []string{" on sink #", " on source #", " on card #", " on server"} {
		if strings.Contains(line, k) {
			return true
		}
	}
	return false
}
