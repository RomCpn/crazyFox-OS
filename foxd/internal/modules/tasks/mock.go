package tasks

import (
	"math/rand/v2"
	"net/http"
	"sync"
	"time"

	"crazyfox/foxd/internal/api"
)

// Simulation (make dev) : un PC de 2 Go avec Firefox, LibreOffice (qui ne répond plus : arrêt forcé),
// Thunar, Mousepad, un programme en arrière-plan et le modèle de l'assistant.
type mockState struct {
	mu     sync.Mutex
	groups []Group
}

const mb = 1 << 20

// NewMock : gestionnaire simulé, sans lire ni arrêter de vrais processus.
func NewMock() *Module {
	return &Module{mock: &mockState{groups: []Group{
		{ID: "app:firefox-esr", Kind: "app", Name: "Firefox ESR", AppID: "firefox-esr", Mem: 690 * mb, CPU: 6, Count: 8},
		{ID: "system", Kind: "system", Mem: 420 * mb, CPU: 2, Count: 31},
		{ID: "app:libreoffice-writer", Kind: "app", Name: "LibreOffice Writer", AppID: "libreoffice-writer", Mem: 240 * mb, CPU: 24, Count: 2},
		{ID: "2950-410", Kind: "background", Name: "llama-server", NameKey: "tasks.name_assistant", Detail: "llama-server --model /home/demo/.local/share/crazyfox/models/qwen.gguf --port 8091", Mem: 610 * mb, CPU: 0, Count: 1},
		{ID: "app:thunar", Kind: "app", Name: "Thunar", AppID: "thunar", Mem: 48 * mb, CPU: 0, Count: 1},
		{ID: "app:mousepad", Kind: "app", Name: "Mousepad", AppID: "mousepad", Mem: 31 * mb, CPU: 0, Count: 1},
		{ID: "3320-520", Kind: "background", Name: "python3", Detail: "python3 /home/demo/scripts/sauvegarde-photos.py --tout", Mem: 22 * mb, CPU: 12, Count: 1},
	}}}
}

func (s *mockState) snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := Snapshot{MemTotal: 2048 * mb, SwapTotal: 1228 * mb, Cores: 2}
	var mem int64
	var cpu float64
	for _, g := range s.groups {
		// Petites variations, pour voir la liste vivre.
		if g.CPU > 0 {
			g.CPU = round1(g.CPU * (0.8 + rand.Float64()*0.4))
		}
		cpu += g.CPU
		mem += g.Mem
		out.Groups = append(out.Groups, g)
	}
	out.CPU = round1(cpu)
	out.MemUsed = min(mem, out.MemTotal-120*mb)
	out.SwapUsed = max(mem-out.MemUsed+180*mb, 0)
	if out.MemUsed > 1900*mb {
		out.Pressure = 18
	}
	return out
}

func (s *mockState) end(id string) (bool, error) {
	if id == "system" {
		return false, api.NewError(http.StatusForbidden, "task_protected")
	}
	s.mu.Lock()
	idx := -1
	for i, g := range s.groups {
		if g.ID == id {
			idx = i
		}
	}
	if idx < 0 {
		s.mu.Unlock()
		return false, api.NewError(http.StatusNotFound, "task_gone")
	}
	forced := s.groups[idx].AppID == "libreoffice-writer"
	s.groups = append(s.groups[:idx], s.groups[idx+1:]...)
	s.mu.Unlock()
	if forced {
		time.Sleep(3 * time.Second) // délai avant l'arrêt forcé
	} else {
		time.Sleep(300 * time.Millisecond)
	}
	return forced, nil
}
