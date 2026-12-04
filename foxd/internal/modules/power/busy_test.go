package power

import (
	"sync"
	"testing"
	"time"
)

type doRecorder struct {
	Mock
	mu   sync.Mutex
	done []string
}

func (d *doRecorder) Do(a string) error {
	d.mu.Lock()
	d.done = append(d.done, a)
	d.mu.Unlock()
	return nil
}

// Extinction prévue pendant une installation : faite seulement à sa fin ; annulable.
func TestAfterInstall(t *testing.T) {
	var mu sync.Mutex
	job := "store"
	rec := &doRecorder{Mock: *NewMock()}
	m := New(rec, nil, time.Hour)
	m.afterEvery = 20 * time.Millisecond
	m.SetInstallJob(func() string { mu.Lock(); defer mu.Unlock(); return job })
	if err := m.after("format"); err == nil {
		t.Fatal("action inconnue acceptée")
	}
	if err := m.after("poweroff"); err != nil {
		t.Fatal(err)
	}
	if b := m.busy(); b.Job != "store" || b.Pending != "poweroff" {
		t.Fatalf("état : %+v", b)
	}
	time.Sleep(150 * time.Millisecond)
	if len(rec.done) != 0 {
		t.Fatal("éteint pendant l'installation")
	}
	mu.Lock()
	job = ""
	mu.Unlock()
	time.Sleep(150 * time.Millisecond)
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.done) != 1 || rec.done[0] != "poweroff" {
		t.Fatalf("actions : %v", rec.done)
	}
}
