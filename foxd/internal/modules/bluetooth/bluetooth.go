// Package bluetooth : appareils Bluetooth (BlueZ par D-Bus), appairage avec confirmation du code.
package bluetooth

import (
	"context"
	"net/http"
	"regexp"
	"time"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/bus"
)

type Device struct {
	Address   string `json:"address"`
	Name      string `json:"name"`
	Icon      string `json:"icon"` // audio-headset, input-mouse, phone… (BlueZ)
	Paired    bool   `json:"paired"`
	Connected bool   `json:"connected"`
}

type State struct {
	Available   bool     `json:"available"`
	Powered     bool     `json:"powered"`
	Discovering bool     `json:"discovering"`
	Devices     []Device `json:"devices"`
}

// Confirm : demande de l'agent d'appairage (« le code 123456 s'affiche-t-il sur l'appareil ? »).
type Confirm struct {
	Address string `json:"address"`
	Name    string `json:"name"`
	Passkey string `json:"passkey"`
}

type Backend interface {
	State() (State, error)
	SetPowered(on bool) error
	SetDiscovering(on bool) error
	Pair(addr string) error // appairage + confiance + connexion
	Connect(addr string) error
	Disconnect(addr string) error
	Remove(addr string) error
	// Watch : changed à chaque évolution ; confirm quand l'agent attend une réponse.
	Watch(ctx context.Context, changed func(), confirm func(Confirm))
	Answer(addr string, accept bool)
}

var addrRe = regexp.MustCompile(`^([0-9A-F]{2}:){5}[0-9A-F]{2}$`)

type Module struct {
	backend Backend
	bus     *bus.Bus
	poke    chan struct{}
}

func New(b Backend) *Module { return &Module{backend: b, poke: make(chan struct{}, 1)} }

func (m *Module) Name() string { return "bluetooth" }

func (m *Module) changed() {
	select {
	case m.poke <- struct{}{}:
	default:
	}
}

func (m *Module) Start(ctx context.Context, b *bus.Bus) {
	m.bus = b
	go m.backend.Watch(ctx, m.changed, func(c Confirm) { b.Publish("bluetooth.confirm", c) })
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-m.poke:
				time.Sleep(200 * time.Millisecond) // regroupe les rafales de signaux
				if st, err := m.backend.State(); err == nil {
					b.Publish("bluetooth.state", st)
				}
			}
		}
	}()
}

func (m *Module) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/bluetooth", func(w http.ResponseWriter, r *http.Request) {
		st, err := m.backend.State()
		if err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, st)
	})
	toggle := func(path string, set func(bool) error) {
		mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
			var b struct {
				On bool `json:"on"`
			}
			if err := api.Decode(r, &b); err != nil {
				api.Fail(w, err)
				return
			}
			m.done(w, set(b.On))
		})
	}
	toggle("/api/bluetooth/power", m.backend.SetPowered)
	toggle("/api/bluetooth/scan", m.backend.SetDiscovering)
	action := func(name string, do func(string) error) {
		mux.HandleFunc("POST /api/bluetooth/device/{addr}/"+name, func(w http.ResponseWriter, r *http.Request) {
			addr := r.PathValue("addr")
			if !addrRe.MatchString(addr) {
				api.Fail(w, api.ErrBadRequest)
				return
			}
			m.done(w, do(addr))
		})
	}
	action("pair", m.backend.Pair)
	action("connect", m.backend.Connect)
	action("disconnect", m.backend.Disconnect)
	action("remove", m.backend.Remove)
	mux.HandleFunc("POST /api/bluetooth/confirm", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Address string `json:"address"`
			Accept  bool   `json:"accept"`
		}
		if err := api.Decode(r, &b); err != nil || !addrRe.MatchString(b.Address) {
			api.Fail(w, api.ErrBadRequest)
			return
		}
		m.backend.Answer(b.Address, b.Accept)
		api.OK(w, nil)
	})
}

func (m *Module) done(w http.ResponseWriter, err error) {
	m.changed()
	if err != nil {
		api.Fail(w, err)
		return
	}
	st, _ := m.backend.State()
	api.OK(w, st)
}
