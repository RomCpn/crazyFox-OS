package power

import (
	"log"
	"sync"
	"time"
)

// Mock simule une batterie qui se décharge puis se recharge.
type Mock struct {
	mu    sync.Mutex
	start time.Time
}

func NewMock() *Mock { return &Mock{start: time.Now()} }

func (m *Mock) Battery() (Battery, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	// Cycle de 20 min : décharge de 80 % à 20 % puis recharge.
	t := int(time.Since(m.start).Seconds()) % 1200
	bat := Battery{Present: true}
	if t < 600 {
		bat.Percent, bat.State, bat.OnAC = 80-t/10, "discharging", false
		bat.MinutesLeft = bat.Percent * 3
	} else {
		bat.Percent, bat.State, bat.OnAC = 20+(t-600)/10, "charging", true
		bat.MinutesLeft = (100 - bat.Percent) * 2
	}
	return bat, nil
}

func (m *Mock) Do(action string) error {
	log.Printf("[mock] action d'alimentation : %s", action)
	return nil
}
