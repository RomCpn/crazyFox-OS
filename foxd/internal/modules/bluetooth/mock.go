package bluetooth

import (
	"context"
	"sync"
	"time"

	"crazyfox/foxd/internal/api"
)

// Mock : un casque appairé, une souris et un téléphone à proximité (code 482913 pour le téléphone).
type Mock struct {
	mu      sync.Mutex
	st      State
	changed func()
	confirm func(Confirm)
	answer  chan bool
}

func NewMock() *Mock {
	return &Mock{st: State{Available: true, Powered: true, Devices: []Device{
		{Address: "00:1A:7D:DA:71:13", Name: "Casque Fox", Icon: "audio-headset", Paired: true, Connected: true},
		{Address: "C8:3F:26:11:22:33", Name: "Souris Bluetooth", Icon: "input-mouse"},
		{Address: "AC:37:43:44:55:66", Name: "Téléphone de Léa", Icon: "phone"},
	}}}
}

func (m *Mock) State() (State, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.st
	st.Devices = append([]Device{}, m.st.Devices...)
	if !st.Powered {
		st.Devices = []Device{}
	}
	return st, nil
}

func (m *Mock) update(f func(*State)) {
	m.mu.Lock()
	f(&m.st)
	notify := m.changed
	m.mu.Unlock()
	if notify != nil {
		notify()
	}
}

func (m *Mock) SetPowered(on bool) error { m.update(func(s *State) { s.Powered = on }); return nil }
func (m *Mock) SetDiscovering(on bool) error {
	m.update(func(s *State) { s.Discovering = on })
	return nil
}

func (m *Mock) dev(addr string, f func(*Device)) error {
	found := false
	m.update(func(s *State) {
		for i := range s.Devices {
			if s.Devices[i].Address == addr {
				f(&s.Devices[i])
				found = true
			}
		}
	})
	if !found {
		return api.NewError(404, "not_found")
	}
	return nil
}

func (m *Mock) Pair(addr string) error {
	if addr == "AC:37:43:44:55:66" { // le téléphone demande une confirmation du code
		m.mu.Lock()
		m.answer = make(chan bool, 1)
		ask, ch := m.confirm, m.answer
		m.mu.Unlock()
		if ask != nil {
			ask(Confirm{Address: addr, Name: "Téléphone de Léa", Passkey: "482913"})
		}
		select {
		case ok := <-ch:
			if !ok {
				return api.NewError(400, "bluetooth_failed")
			}
		case <-time.After(30 * time.Second):
			return api.NewError(400, "bluetooth_failed")
		}
	}
	return m.dev(addr, func(d *Device) { d.Paired, d.Connected = true, true })
}

func (m *Mock) Connect(addr string) error { return m.dev(addr, func(d *Device) { d.Connected = true }) }
func (m *Mock) Disconnect(addr string) error {
	return m.dev(addr, func(d *Device) { d.Connected = false })
}
func (m *Mock) Remove(addr string) error {
	return m.dev(addr, func(d *Device) { d.Paired, d.Connected = false, false })
}

func (m *Mock) Watch(ctx context.Context, changed func(), confirm func(Confirm)) {
	m.mu.Lock()
	m.changed, m.confirm = changed, confirm
	m.mu.Unlock()
}

func (m *Mock) Answer(addr string, accept bool) {
	m.mu.Lock()
	ch := m.answer
	m.mu.Unlock()
	if ch != nil {
		ch <- accept
	}
}
