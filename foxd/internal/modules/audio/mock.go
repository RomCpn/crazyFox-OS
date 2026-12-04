package audio

import "sync"

type Mock struct {
	mu      sync.Mutex
	st      State
	sink    int
	inVol   float64
	inMuted bool
}

func NewMock() *Mock { return &Mock{st: State{Volume: 0.5}, sink: 52, inVol: 0.7} }

func (m *Mock) Get() (State, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.st, nil
}

func (m *Mock) SetVolume(v float64) error {
	m.mu.Lock()
	m.st.Volume = v
	m.mu.Unlock()
	return nil
}

func (m *Mock) SetMuted(b bool) error {
	m.mu.Lock()
	m.st.Muted = b
	m.mu.Unlock()
	return nil
}
