// Package power : batterie et actions d'alimentation (veille, redémarrage…).
package power

import (
	"context"
	"net/http"
	"reflect"
	"slices"
	"sync"
	"time"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/bus"
	"crazyfox/foxd/internal/events"
)

type Battery struct {
	Present     bool   `json:"present"`
	Percent     int    `json:"percent"`
	State       string `json:"state"` // charging, discharging, full, unknown
	OnAC        bool   `json:"on_ac"`
	MinutesLeft int    `json:"minutes_left"` // 0 si inconnu
}

type Backend interface {
	Battery() (Battery, error)
	Do(action string) error
}

var actions = map[string]bool{"suspend": true, "reboot": true, "poweroff": true, "lock": true, "logout": true}

// Actions que l'écran d'extinction peut faire confirmer : celles d'alimentation, plus « install »
// (session live : démarrer l'installeur, exécuté par /api/system/install).
func askable(a string) bool { return actions[a] || a == "install" }

type Module struct {
	backend  Backend
	profiles ProfileBackend
	bus      *bus.Bus
	every    time.Duration
	asked    string // action à confirmer sur l'écran d'extinction (plein écran)
	askedMu  sync.Mutex
	alert    func(level int, b Battery) // batterie faible (15) ou critique (5)
	pending  string                     // extinction ou redémarrage prévu à la fin d'une installation
	// OnScheduled : extinction prévue à la fin de l'installation (notification). Facultatif.
	OnScheduled func(action string)
	// installJob : installation qui bloque l'extinction (InstallJob ; remplacé en simulation et en test).
	installJob func() string
	afterEvery time.Duration // relecture de logind pendant l'attente de la fin d'une installation
}

// SetInstallJob remplace la lecture de logind (simulation).
func (m *Module) SetInstallJob(f func() string) { m.installJob = f }

// SetAlerter : notification de batterie faible (15 %) ou critique (5 %).
func (m *Module) SetAlerter(f func(level int, b Battery)) { m.alert = f }

// Seuils d'alerte de la batterie (sur batterie seulement).
const (
	lowLevel      = 15
	criticalLevel = 5
	criticalDelay = time.Minute // délai avant la mise en veille automatique, pour brancher l'ordinateur
)

// alertLevel : seuil franchi depuis la dernière alerte (0 : rien). sent : dernier seuil signalé,
// remis à zéro quand l'ordinateur est branché ou que la charge remonte au-dessus de 15 %.
func alertLevel(b Battery, sent *int) int {
	if !b.Present || b.State != "discharging" || b.Percent > lowLevel {
		*sent = 0
		return 0
	}
	level := lowLevel
	if b.Percent <= criticalLevel {
		level = criticalLevel
	}
	if *sent != 0 && *sent <= level {
		return 0
	}
	*sent = level
	return level
}

func New(b Backend, p ProfileBackend, every time.Duration) *Module {
	return &Module{backend: b, profiles: p, every: every, installJob: InstallJob, afterEvery: 5 * time.Second}
}

func (m *Module) Name() string { return "power" }

func (m *Module) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/power/battery", func(w http.ResponseWriter, r *http.Request) {
		bat, err := m.backend.Battery()
		if err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, bat)
	})
	mux.HandleFunc("GET /api/power/profile", func(w http.ResponseWriter, r *http.Request) {
		p, err := m.profiles.Profiles()
		if err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, p)
	})
	mux.HandleFunc("POST /api/power/profile", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Profile string `json:"profile"`
		}
		if err := api.Decode(r, &body); err != nil {
			api.Fail(w, err)
			return
		}
		cur, _ := m.profiles.Profiles()
		if !slices.Contains(cur.Choices, body.Profile) {
			api.Fail(w, api.ErrBadRequest)
			return
		}
		if err := m.profiles.SetProfile(body.Profile); err != nil {
			api.Fail(w, err)
			return
		}
		p, _ := m.profiles.Profiles()
		if m.bus != nil {
			m.bus.Publish("power.profile", p)
		}
		api.OK(w, p)
	})
	// Écran d'extinction : le centre de contrôle y dépose l'action choisie, l'écran la lit à l'ouverture.
	mux.HandleFunc("POST /api/power/ask", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Action string `json:"action"`
		}
		if err := api.Decode(r, &b); err != nil || !askable(b.Action) {
			api.Fail(w, api.ErrBadRequest)
			return
		}
		m.askedMu.Lock()
		m.asked = b.Action
		m.askedMu.Unlock()
		m.bus.Publish("power.ask", map[string]string{"action": b.Action})
		api.OK(w, nil)
	})
	mux.HandleFunc("GET /api/power/ask", func(w http.ResponseWriter, r *http.Request) {
		m.askedMu.Lock()
		defer m.askedMu.Unlock()
		api.OK(w, map[string]string{"action": m.asked})
	})
	mux.HandleFunc("GET /api/power/busy", func(w http.ResponseWriter, r *http.Request) { api.OK(w, m.busy()) })
	// Éteindre ou redémarrer à la fin de l'installation en cours ; action vide : prévision annulée.
	mux.HandleFunc("POST /api/power/after", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Action string `json:"action"`
		}
		if err := api.Decode(r, &b); err != nil {
			api.Fail(w, err)
			return
		}
		if err := m.after(b.Action); err != nil {
			api.Fail(w, err)
			return
		}
		if b.Action != "" && m.OnScheduled != nil {
			m.OnScheduled(b.Action)
		}
		api.OK(w, m.busy())
	})
	mux.HandleFunc("POST /api/power/{action}", func(w http.ResponseWriter, r *http.Request) {
		action := r.PathValue("action")
		if !actions[action] {
			api.Fail(w, api.NewError(http.StatusNotFound, "not_found"))
			return
		}
		// Installation en cours : l'extinction la couperait au milieu (logind la refuserait de toute façon).
		if (action == "poweroff" || action == "reboot") && m.installJob() != "" {
			api.Fail(w, busyError)
			return
		}
		if err := m.backend.Do(action); err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, nil)
	})
}

// Start surveille la batterie et publie « power.battery » quand elle change.
func (m *Module) Start(ctx context.Context, b *bus.Bus) {
	m.bus = b
	go func() {
		var last Battery
		sent := 0
		var sleepAt time.Time // veille automatique prévue (batterie critique)
		// Branchement du secteur, batterie ajoutée : événement « power_supply » du noyau. Relecture
		// périodique seulement avec une batterie (son pourcentage n'est pas toujours signalé) : rien au
		// repos sur un PC de bureau.
		ev := events.Uevents(ctx, "power_supply")
		t := time.NewTicker(m.every)
		defer t.Stop()
		for {
			bat, err := m.backend.Battery()
			tick := t.C
			if err == nil && !bat.Present && ev != nil {
				tick = nil
			}
			if err == nil {
				if !reflect.DeepEqual(bat, last) {
					last = bat
					b.Publish("power.battery", bat)
				}
				if level := alertLevel(bat, &sent); level != 0 && m.alert != nil {
					m.alert(level, bat)
					if level == criticalLevel {
						sleepAt = time.Now().Add(criticalDelay)
					}
				}
				if sent != criticalLevel {
					sleepAt = time.Time{} // branché entre-temps : pas de veille
				} else if !sleepAt.IsZero() && time.Now().After(sleepAt) {
					sleepAt = time.Time{}
					_ = m.backend.Do("suspend")
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-tick:
			case <-ev:
				events.Settle(ev, 300*time.Millisecond, 2*time.Second)
			}
		}
	}()
}
