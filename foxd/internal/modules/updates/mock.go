package updates

import (
	"context"
	"sync"
	"time"
)

// Mock : deux mises à jour ; le rafraîchissement et l'installation sont simulés avec progression.
type Mock struct {
	mu      sync.Mutex
	st      State
	trigger chan string
}

func NewMock() *Mock {
	return &Mock{trigger: make(chan string, 1), st: State{Channel: "stable", Auto: true, LastCheck: time.Now().Add(-3 * time.Hour).UnixMilli(),
		Packages: []Package{
			{Name: "crazyfox-shell", From: "0.1.0", To: "0.1.1", CrazyFox: true},
			{Name: "firefox-esr", From: "128.3.0esr-1", To: "128.3.1esr-1", Security: true},
		}}}
}

func (m *Mock) Read() State { m.mu.Lock(); defer m.mu.Unlock(); return m.st }

// Helper simulé : les appels déclenchent une opération fictive.
func (m *Mock) Call(method string, out []any, args ...any) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch method {
	case "RefreshUpdates":
		m.trigger <- "refresh"
	case "InstallUpdates":
		m.trigger <- "install"
	case "InstallSecurity":
		m.trigger <- "security"
	case "SetChannel":
		m.st.Channel = args[0].(string)
	case "SetAutoUpdates":
		m.st.Auto = args[0].(bool)
	}
	return nil
}

func (m *Mock) Watch(ctx context.Context, progress func(Progress), finished func(Finished)) {
	for {
		select {
		case <-ctx.Done():
			return
		case job := <-m.trigger:
			for p := 0.0; p <= 100; p += 20 {
				progress(Progress{Job: job, Percent: p, Message: "crazyfox-shell"})
				time.Sleep(250 * time.Millisecond)
			}
			m.mu.Lock()
			m.st.LastCheck = time.Now().UnixMilli()
			if job == "install" {
				m.st.Packages = []Package{}
				m.st.RebootRequired = true
			}
			m.mu.Unlock()
			finished(Finished{Job: job, OK: true})
		}
	}
}
