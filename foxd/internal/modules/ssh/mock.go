package ssh

import (
	"context"
	"sync"
	"time"
)

// Mock : serveur absent au départ ; l'activation simule l'installation avec progression.
type Mock struct {
	mu      sync.Mutex
	st      State
	trigger chan struct{}
}

func NewMock() *Mock {
	return &Mock{trigger: make(chan struct{}, 1), st: State{Available: true, Addresses: []string{"192.168.1.42"}}}
}

func (m *Mock) Read() State { m.mu.Lock(); defer m.mu.Unlock(); return m.st }

// Call : helper simulé (SetSSH).
func (m *Mock) Call(method string, out []any, args ...any) error {
	if method != "SetSSH" {
		return nil
	}
	if args[0].(bool) {
		m.trigger <- struct{}{}
		return nil
	}
	m.mu.Lock()
	m.st.Enabled, m.st.Active = false, false
	m.mu.Unlock()
	return nil
}

func (m *Mock) Watch(ctx context.Context, progress func(Progress), finished func(Finished)) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-m.trigger:
			for p := 0.0; p <= 100; p += 25 {
				progress(Progress{Percent: p, Message: "openssh-server"})
				time.Sleep(300 * time.Millisecond)
			}
			m.mu.Lock()
			m.st.Installed, m.st.Enabled, m.st.Active = true, true, true
			m.st.Fingerprint = "SHA256:Q0Jx4mO2cXn8yWq7cr4fZ8n1kVb3D0sZ1vEw6pTfGhk"
			m.mu.Unlock()
			finished(Finished{OK: true})
		}
	}
}
