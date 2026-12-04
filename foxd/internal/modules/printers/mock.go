package printers

import (
	"sync"

	"crazyfox/foxd/internal/api"
)

// Mock : une imprimante installée, deux trouvées sur le réseau.
type Mock struct {
	mu   sync.Mutex
	list []Printer
}

func NewMock() *Mock {
	return &Mock{list: []Printer{{Name: "Brother_HL-L2350DW", Info: "Brother HL-L2350DW", Model: "Brother HL-L2350DW (IPP Everywhere)",
		URI: "ipp://brother.local/ipp/print", State: "idle", Default: true}}}
}

func (m *Mock) List() ([]Printer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Printer{}, m.list...), nil
}

func (m *Mock) Discover() ([]Found, error) {
	return []Found{
		{URI: "dnssd://HP%20LaserJet%20MFP._ipp._tcp.local/", Info: "HP LaserJet MFP M140we"},
		{URI: "ipp://epson.local/ipp/print", Info: "Epson ET-2850"},
	}, nil
}

func (m *Mock) find(name string) int {
	for i, p := range m.list {
		if p.Name == name {
			return i
		}
	}
	return -1
}

func (m *Mock) Add(name, uri string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.find(name) >= 0 {
		return api.NewError(400, "printer_failed")
	}
	m.list = append(m.list, Printer{Name: name, Info: name, Model: "IPP Everywhere", URI: uri, State: "idle", Default: len(m.list) == 0})
	return nil
}

func (m *Mock) SetDefault(name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.list {
		m.list[i].Default = m.list[i].Name == name
	}
	return nil
}

func (m *Mock) Remove(name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if i := m.find(name); i >= 0 {
		m.list = append(m.list[:i], m.list[i+1:]...)
	}
	return nil
}

func (m *Mock) TestPage(name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if i := m.find(name); i >= 0 {
		m.list[i].Jobs++
	}
	return nil
}

func (m *Mock) CancelAll(name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if i := m.find(name); i >= 0 {
		m.list[i].Jobs = 0
	}
	return nil
}
