package capture

import (
	"slices"
	"testing"
)

func TestValidZone(t *testing.T) {
	for _, ok := range []string{"0,0 1600x900", "120,80 640x360"} {
		if !ValidZone(ok) {
			t.Errorf("refusée : %q", ok)
		}
	}
	for _, bad := range []string{"", "120,80 0x360", "120,80 640x0", "-5,0 10x10", "1,1 10x10; rm -rf /", "1,1 10x10\n", "abc"} {
		if ValidZone(bad) {
			t.Errorf("acceptée : %q", bad)
		}
	}
}

func TestArgs(t *testing.T) {
	a := Args("/v/x.mp4", "1,2 30x40", "alsa_output.pci")
	for _, want := range []string{"--file=/v/x.mp4", "--audio=alsa_output.pci.monitor", "yuv420p", "1,2 30x40"} {
		if !slices.Contains(a, want) {
			t.Errorf("absent : %q dans %v", want, a)
		}
	}
	if b := Args("/v/x.mp4", "", ""); slices.Contains(b, "-g") || slices.ContainsFunc(b, func(s string) bool { return len(s) > 7 && s[:7] == "--audio" }) {
		t.Errorf("tout l'écran, sans son : %v", b)
	}
}

func TestMockStartStop(t *testing.T) {
	m := New(true)
	var saved []string
	done := make(chan struct{})
	m.Notify = func(ok bool, file string) { saved = append(saved, file); close(done) }
	if err := m.start("1,2 30x40"); err != nil || !m.State().Recording || m.State().Zone != "1,2 30x40" {
		t.Fatalf("démarrage : %v %+v", err, m.State())
	}
	m.stop()
	<-done
	if m.State().Recording || len(saved) != 1 {
		t.Errorf("arrêt : %+v %v", m.State(), saved)
	}
}
