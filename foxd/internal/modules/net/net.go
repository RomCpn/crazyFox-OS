// Package net : état du réseau et Wi-Fi (NetworkManager).
package net

import (
	"context"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"time"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/bus"
)

type State struct {
	WifiAvailable bool   `json:"wifi_available"` // une carte Wi-Fi est présente
	WifiEnabled   bool   `json:"wifi_enabled"`
	Kind          string `json:"kind"` // wifi, ethernet, none
	SSID          string `json:"ssid,omitempty"`
	Signal        int    `json:"signal"` // 0–100 (Wi-Fi)
	Connecting    bool   `json:"connecting"`
	Radios        bool   `json:"radios"`        // au moins une radio (mode avion possible)
	Airplane      bool   `json:"airplane"`      // toutes les radios coupées
	Portal        bool   `json:"portal"`        // réseau à page de connexion (portail captif)
	VPN           string `json:"vpn,omitempty"` // VPN actif (nom)
	HasVPN        bool   `json:"has_vpn"`       // au moins un VPN enregistré
}

type Network struct {
	SSID     string `json:"ssid"`
	Signal   int    `json:"signal"`
	Security string `json:"security"` // "" (ouvert), wpa, wpa3, enterprise
	Known    bool   `json:"known"`
	Active   bool   `json:"active"`
}

// EAP : paramètres d'un réseau d'entreprise (802.1X).
type EAP struct {
	Method    string `json:"method"`             // peap, ttls
	Identity  string `json:"identity"`           // identifiant
	Anonymous string `json:"anonymous_identity"` // identité anonyme (facultatif)
	Phase2    string `json:"phase2"`             // mschapv2, pap
	CA        string `json:"ca"`                 // system (certificats du système) ou none
	Domain    string `json:"domain"`             // domaine attendu du serveur (avec ca=system)
}

type ConnectRequest struct {
	SSID     string `json:"ssid"`
	Password string `json:"password"`
	Security string `json:"security"` // "" (ouvert), wpa, wpa3, enterprise
	Hidden   bool   `json:"hidden"`
	EAP      *EAP   `json:"eap"`
}

// Validate vérifie la demande avant de la transmettre à NetworkManager.
func (r ConnectRequest) Validate() bool {
	if r.SSID == "" || len(r.SSID) > 32 || len(r.Password) > 128 {
		return false
	}
	switch r.Security {
	case "":
	case "wpa", "wpa3":
		if r.Password != "" && (len(r.Password) < 8 || len(r.Password) > 64) {
			return false
		}
	case "enterprise":
		e := r.EAP
		if e == nil || e.Identity == "" || len(e.Identity) > 128 || len(e.Anonymous) > 128 || len(e.Domain) > 253 {
			return false
		}
		if e.Method != "peap" && e.Method != "ttls" {
			return false
		}
		if e.Phase2 != "mschapv2" && e.Phase2 != "pap" {
			return false
		}
		if e.CA != "system" && e.CA != "none" {
			return false
		}
	default:
		return false
	}
	return true
}

type Backend interface {
	State() (State, error)
	Networks(rescan bool) ([]Network, error)
	SetWifi(on bool) error
	SetAirplane(on bool) error
	VPNs() ([]VPN, error)
	ImportVPN(v VPNImport) error
	EditVPN(uuid string, e VPNEdit) error
	SetVPN(uuid string, up bool) error
	DeleteVPN(uuid string) error
	// WatchVPN signale les VPN connectés, en échec ou perdus (notifications).
	WatchVPN(ctx context.Context, report func(VPNEvent))
	Connect(req ConnectRequest) error
	Disconnect() error
	Forget(ssid string) error
	// Watch appelle changed à chaque évolution signalée par NetworkManager.
	Watch(ctx context.Context, changed func())
}

type Module struct {
	backend Backend
	bus     *bus.Bus
	refresh chan struct{}
	// Dernier état publié : renvoyé aux vues qui le demandent (chacune le lit à son chargement), sans
	// nouvelle lecture.
	mu   sync.Mutex
	last *State
	// OnPortal : appelé quand un réseau à page de connexion vient d'être rejoint (une fois par connexion).
	OnPortal func()
	// OnVPN : VPN connecté, connexion impossible ou perdue (notification).
	OnVPN func(VPNEvent)
}

func New(b Backend) *Module { return &Module{backend: b, refresh: make(chan struct{}, 1)} }

func (m *Module) Name() string { return "net" }

func (m *Module) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/net/state", func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		last := m.last
		m.mu.Unlock()
		if last != nil {
			reply(w, *last, nil)
			return
		}
		st, err := m.backend.State()
		reply(w, st, err)
	})
	mux.HandleFunc("GET /api/net/wifi", func(w http.ResponseWriter, r *http.Request) {
		list, err := m.backend.Networks(r.URL.Query().Get("rescan") == "1")
		reply(w, list, err)
	})
	mux.HandleFunc("POST /api/net/wifi/enabled", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Enabled bool `json:"enabled"`
		}
		if err := api.Decode(r, &body); err != nil {
			api.Fail(w, err)
			return
		}
		m.done(w, m.backend.SetWifi(body.Enabled))
	})
	mux.HandleFunc("GET /api/net/vpn", func(w http.ResponseWriter, r *http.Request) {
		list, err := m.backend.VPNs()
		reply(w, list, err)
	})
	mux.HandleFunc("POST /api/net/vpn/import", func(w http.ResponseWriter, r *http.Request) {
		var body VPNImport
		if err := api.DecodeLimit(r, &body, api.MaxUpload); err != nil {
			api.Fail(w, err)
			return
		}
		if !body.Validate() {
			api.Fail(w, api.ErrBadRequest)
			return
		}
		m.done(w, m.backend.ImportVPN(body))
	})
	mux.HandleFunc("POST /api/net/vpn/{uuid}/edit", func(w http.ResponseWriter, r *http.Request) {
		var body VPNEdit
		if err := api.Decode(r, &body); err != nil || !validUUID(r.PathValue("uuid")) || !body.Validate() {
			api.Fail(w, api.ErrBadRequest)
			return
		}
		m.done(w, m.backend.EditVPN(r.PathValue("uuid"), body))
	})
	mux.HandleFunc("POST /api/net/vpn/{uuid}/{action}", func(w http.ResponseWriter, r *http.Request) {
		uuid, action := r.PathValue("uuid"), r.PathValue("action")
		if !validUUID(uuid) {
			api.Fail(w, api.ErrBadRequest)
			return
		}
		switch action {
		case "up", "down":
			m.done(w, m.backend.SetVPN(uuid, action == "up"))
		case "delete":
			m.done(w, m.backend.DeleteVPN(uuid))
		default:
			api.Fail(w, api.ErrBadRequest)
		}
	})
	mux.HandleFunc("POST /api/net/airplane", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Enabled bool `json:"enabled"`
		}
		if err := api.Decode(r, &body); err != nil {
			api.Fail(w, err)
			return
		}
		m.done(w, m.backend.SetAirplane(body.Enabled))
	})
	mux.HandleFunc("POST /api/net/wifi/connect", func(w http.ResponseWriter, r *http.Request) {
		var body ConnectRequest
		if err := api.Decode(r, &body); err != nil || !body.Validate() {
			api.Fail(w, api.ErrBadRequest)
			return
		}
		m.done(w, m.backend.Connect(body))
	})
	mux.HandleFunc("POST /api/net/wifi/disconnect", func(w http.ResponseWriter, r *http.Request) {
		m.done(w, m.backend.Disconnect())
	})
	mux.HandleFunc("POST /api/net/wifi/forget", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			SSID string `json:"ssid"`
		}
		if err := api.Decode(r, &body); err != nil || body.SSID == "" {
			api.Fail(w, api.ErrBadRequest)
			return
		}
		m.done(w, m.backend.Forget(body.SSID))
	})
}

func validUUID(s string) bool { return len(s) == 36 && strings.Trim(s, "0123456789abcdef-") == "" }

func reply(w http.ResponseWriter, data any, err error) {
	if err != nil {
		api.Fail(w, err)
		return
	}
	api.OK(w, data)
}

func (m *Module) done(w http.ResponseWriter, err error) {
	m.poke()
	reply(w, nil, err)
}

func (m *Module) poke() {
	select {
	case m.refresh <- struct{}{}:
	default:
	}
}

// Start publie « net.state » à chaque changement signalé par NetworkManager (nmcli monitor, force du
// signal du point d'accès par D-Bus) : rien au repos.
func (m *Module) Start(ctx context.Context, b *bus.Bus) {
	m.bus = b
	go m.backend.Watch(ctx, m.poke)
	go m.backend.WatchVPN(ctx, func(ev VPNEvent) {
		if m.OnVPN != nil {
			m.OnVPN(ev)
		}
	})
	go func() {
		var last State
		for {
			if st, err := m.backend.State(); err == nil {
				m.mu.Lock()
				m.last = &st
				m.mu.Unlock()
				if !reflect.DeepEqual(st, last) {
					if st.Portal && !last.Portal && m.OnPortal != nil {
						go m.OnPortal()
					}
					last = st
					b.Publish("net.state", st)
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-m.refresh:
				time.Sleep(300 * time.Millisecond) // regroupe les rafales d'événements
			}
		}
	}()
}
