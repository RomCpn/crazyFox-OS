package store

import (
	"context"
	"os"
	"sync"
	"time"

	"crazyfox/foxd/internal/catalog"
	"crazyfox/foxd/internal/helper"
)

// Mock : Firefox et VLC installés, VLC à mettre à jour ; installations simulées avec progression.
type Mock struct {
	mu        sync.Mutex
	installed map[string]string
	jobs      chan mockJob
}

type mockJob struct {
	install bool
	ids     []string
}

func NewMock() *Mock {
	return &Mock{installed: map[string]string{"firefox": "installed", "vlc": "update"}, jobs: make(chan mockJob, 1)}
}

func (m *Mock) Installed([]catalog.App) map[string]string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]string{}
	for k, v := range m.installed {
		out[k] = v
	}
	return out
}

func (m *Mock) FreeMB() int { return 12000 }
func (m *Mock) RAMMB() int  { return 2048 }

// Call : faux helper (InstallApps, RemoveApps). Le catalogue reçu est vérifié comme le ferait le vrai.
func (m *Mock) Call(method string, out []any, args ...any) error {
	if err := catalog.Verify(args[0].([]byte), args[1].([]byte)); err != nil {
		return err
	}
	select {
	case m.jobs <- mockJob{install: method == "InstallApps", ids: args[2].([]string)}:
	default:
	}
	return nil
}

func (m *Mock) Watch(ctx context.Context, fn func(helper.Job), gone func()) {
	for {
		select {
		case <-ctx.Done():
			return
		case j := <-m.jobs:
			for p := 0.0; p < 100; p += 10 {
				fn(helper.Job{Name: "store", Percent: p, Message: "Unpacking " + j.ids[0] + " (simulation)"})
				time.Sleep(200 * time.Millisecond)
			}
			ok := true
			m.mu.Lock()
			for _, id := range j.ids {
				switch {
				case id == "veracrypt" && j.install: // échec simulé, pour l'interface
					ok = false
				case j.install:
					m.installed[id] = "installed"
				default:
					delete(m.installed, id)
				}
			}
			m.mu.Unlock()
			msg := ""
			if !ok {
				msg = "E: somme SHA-256 différente de celle du catalogue (simulation)"
			}
			fn(helper.Job{Name: "store", Done: true, OK: ok, Message: msg})
		}
	}
}

// MockDetector : une clé Wi-Fi AIC8800 (en mode stockage) « branchée », sans pilote.
func MockDetector(dir string) Detector {
	dev := dir + "/1-2"
	_ = os.MkdirAll(dev, 0o755)
	_ = os.WriteFile(dev+"/idVendor", []byte("a69c\n"), 0o644)
	_ = os.WriteFile(dev+"/idProduct", []byte("5721\n"), 0o644)
	return Detector{SysUSB: dir, HasModule: func(string) bool { return false }}
}
