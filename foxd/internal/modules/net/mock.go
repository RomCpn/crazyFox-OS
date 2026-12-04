package net

import (
	"context"
	"os"
	"sync"

	"crazyfox/foxd/internal/api"
)

// Mock : quelques réseaux fictifs. Mot de passe « renard123 » partout ; « eduroam » attend
// en plus l'identifiant « renard » ; le réseau masqué « Fox-Cache » est en WPA2.
type Mock struct {
	mu      sync.Mutex
	enabled bool
	plane   bool
	vpn     string // UUID du VPN actif
	portal  bool   // CRAZYFOX_MOCK_PORTAL=1 : le réseau demande une page de connexion
	ssid    string
	known   map[string]bool
	changed func()
	report  func(VPNEvent)
}

func NewMock() *Mock {
	return &Mock{enabled: true, ssid: "Fox-Maison", known: map[string]bool{"Fox-Maison": true}, portal: os.Getenv("CRAZYFOX_MOCK_PORTAL") == "1"}
}

var mockNets = []Network{
	{SSID: "Fox-Maison", Signal: 82, Security: "wpa"},
	{SSID: "Bibliothèque municipale", Signal: 64},
	{SSID: "Livebox-7A2C", Signal: 48, Security: "wpa"},
	{SSID: "Voisin WPA3", Signal: 30, Security: "wpa3"},
	{SSID: "eduroam", Signal: 22, Security: "enterprise"},
}

func (m *Mock) State() (State, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := State{WifiAvailable: true, WifiEnabled: m.enabled && !m.plane, Kind: "none", Radios: true, Airplane: m.plane, HasVPN: len(mockVPNs) > 0}
	for _, v := range mockVPNs {
		if v.UUID == m.vpn {
			st.VPN = v.Name
		}
	}
	if st.WifiEnabled && m.ssid != "" {
		st.Kind, st.SSID, st.Signal, st.Portal = "wifi", m.ssid, 82, m.portal
	}
	return st, nil
}

func (m *Mock) Networks(bool) ([]Network, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.enabled {
		return []Network{}, nil
	}
	out := make([]Network, len(mockNets))
	for i, n := range mockNets {
		n.Known, n.Active = m.known[n.SSID], n.SSID == m.ssid
		out[i] = n
	}
	return out, nil
}

func (m *Mock) set(f func()) {
	m.mu.Lock()
	f()
	m.mu.Unlock()
	if m.changed != nil {
		m.changed()
	}
}

func (m *Mock) SetWifi(on bool) error {
	m.set(func() {
		m.enabled = on
		if !on {
			m.ssid = ""
		}
	})
	return nil
}

func (m *Mock) Connect(req ConnectRequest) error {
	ssid := req.SSID
	nets := append(append([]Network{}, mockNets...), Network{SSID: "Fox-Cache", Security: "wpa"})
	for _, n := range nets {
		if n.SSID != ssid || (n.SSID == "Fox-Cache" && !req.Hidden) {
			continue
		}
		m.mu.Lock()
		known := m.known[ssid]
		m.mu.Unlock()
		ok := known || n.Security == "" || req.Password == "renard123"
		if n.Security == "enterprise" && !known {
			ok = req.EAP != nil && req.EAP.Identity == "renard" && req.Password == "renard123"
		}
		if !ok {
			return api.NewError(400, "wifi_failed")
		}
		m.set(func() { m.ssid, m.known[ssid] = ssid, true })
		return nil
	}
	return api.NewError(400, "wifi_failed")
}

// VPN de démonstration (mot de passe : renard123).
var mockVPNs = []VPN{{UUID: "0f6a2c34-8f1e-4b7a-9c3d-2e5f6a7b8c9d", Name: "Bureau", Kind: "openvpn", User: "renard", Server: "vpn.exemple.fr", BlockLeaks: true}, {UUID: "5b1d7e2a-3c4f-4a6b-8d9e-0f1a2b3c4d5e", Name: "wg-maison", Kind: "wireguard"}}

func (m *Mock) VPNs() ([]VPN, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []VPN{}
	for _, v := range mockVPNs {
		v.Active = v.UUID == m.vpn
		out = append(out, v)
	}
	return out, nil
}

// ImportVPN : même préparation que le vrai (zip, certificats à joindre), sans NetworkManager.
func (m *Mock) ImportVPN(v VPNImport) error {
	c, err := v.prepare()
	if err != nil {
		return err
	}
	if len(c.Missing) > 0 {
		return api.NewError(400, "vpn_missing_files")
	}
	name := v.Name
	if name == "" {
		name = c.Base
	}
	user := v.User
	if user == "" {
		user = c.User
	}
	m.set(func() {
		mockVPNs = append(mockVPNs, VPN{UUID: "9c8b7a6d-5e4f-4321-8765-0a9b8c7d6e5f", Name: name, Kind: c.Kind, User: user,
			BlockLeaks: c.Kind == "openvpn" && v.BlockLeaks})
		mockPass["9c8b7a6d-5e4f-4321-8765-0a9b8c7d6e5f"] = v.Password
	})
	return nil
}

// Mot de passe des VPN importés en simulation : « renard123 » se connecte, un autre est refusé.
var mockPass = map[string]string{}

func (m *Mock) EditVPN(uuid string, e VPNEdit) error {
	m.set(func() {
		for i, v := range mockVPNs {
			if v.UUID == uuid {
				mockVPNs[i].Name, mockVPNs[i].User = e.Name, e.User
				mockVPNs[i].BlockLeaks = v.Kind == "openvpn" && e.BlockLeaks
				if e.Password != "" {
					mockPass[uuid] = e.Password
				}
			}
		}
	})
	return nil
}

func (m *Mock) SetVPN(uuid string, up bool) error {
	name := ""
	for _, v := range mockVPNs {
		if v.UUID == uuid {
			name = v.Name
		}
	}
	if p, ok := mockPass[uuid]; up && ok && p != "renard123" {
		m.event(VPNEvent{Name: name, Event: "failed", Reason: "auth"})
		return api.NewError(400, "vpn_failed_auth")
	}
	m.set(func() {
		if up {
			m.vpn = uuid
		} else if m.vpn == uuid {
			m.vpn = ""
		}
	})
	if up {
		m.event(VPNEvent{Name: name, Event: "connected"})
	}
	return nil
}

func (m *Mock) event(ev VPNEvent) {
	m.mu.Lock()
	f := m.report
	m.mu.Unlock()
	if f != nil {
		f(ev)
	}
}

func (m *Mock) WatchVPN(_ context.Context, report func(VPNEvent)) {
	m.mu.Lock()
	m.report = report
	m.mu.Unlock()
}

func (m *Mock) DeleteVPN(uuid string) error {
	m.set(func() {
		for i, v := range mockVPNs {
			if v.UUID == uuid {
				mockVPNs = append(mockVPNs[:i], mockVPNs[i+1:]...)
				break
			}
		}
	})
	return nil
}

func (m *Mock) SetAirplane(on bool) error { m.set(func() { m.plane = on }); return nil }

func (m *Mock) Disconnect() error        { m.set(func() { m.ssid = "" }); return nil }
func (m *Mock) Forget(ssid string) error { m.set(func() { delete(m.known, ssid) }); return nil }
func (m *Mock) Watch(_ context.Context, changed func()) {
	m.mu.Lock()
	m.changed = changed
	m.mu.Unlock()
}
