package power

import (
	"sync"

	"github.com/godbus/dbus/v5"

	"crazyfox/foxd/internal/api"
)

// Profils d'énergie (power-profiles-daemon) : power-saver, balanced, performance.
type Profiles struct {
	Available bool     `json:"available"`
	Active    string   `json:"active"`
	Choices   []string `json:"choices"`
}

type ProfileBackend interface {
	Profiles() (Profiles, error)
	SetProfile(name string) error
}

const ppdName, ppdPath, ppdIface = "net.hadess.PowerProfiles", "/net/hadess/PowerProfiles", "net.hadess.PowerProfiles"

// PPD interroge power-profiles-daemon par D-Bus.
type PPD struct{}

func (PPD) Profiles() (Profiles, error) {
	conn, err := dbus.SystemBus()
	if err != nil {
		return Profiles{}, nil
	}
	obj := conn.Object(ppdName, ppdPath)
	active, err := obj.GetProperty(ppdIface + ".ActiveProfile")
	if err != nil {
		return Profiles{}, nil // démon absent : fonction masquée
	}
	p := Profiles{Available: true, Active: active.Value().(string)}
	if list, err := obj.GetProperty(ppdIface + ".Profiles"); err == nil {
		if items, ok := list.Value().([]map[string]dbus.Variant); ok {
			for _, it := range items {
				if name, ok := it["Profile"].Value().(string); ok {
					p.Choices = append(p.Choices, name)
				}
			}
		}
	}
	return p, nil
}

func (PPD) SetProfile(name string) error {
	conn, err := dbus.SystemBus()
	if err != nil {
		return api.ErrUnavailable
	}
	if err := conn.Object(ppdName, ppdPath).SetProperty(ppdIface+".ActiveProfile", dbus.MakeVariant(name)); err != nil {
		return api.ErrUnavailable
	}
	return nil
}

type MockProfiles struct {
	mu     sync.Mutex
	active string
}

func (m *MockProfiles) Profiles() (Profiles, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active == "" {
		m.active = "balanced"
	}
	return Profiles{Available: true, Active: m.active, Choices: []string{"power-saver", "balanced", "performance"}}, nil
}

func (m *MockProfiles) SetProfile(name string) error {
	m.mu.Lock()
	m.active = name
	m.mu.Unlock()
	return nil
}
