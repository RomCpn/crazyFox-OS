package system

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseBoot(t *testing.T) {
	for out, want := range map[string]float64{
		"Startup finished in 3.142s (firmware) + 1.2s (loader) + 2.5s (kernel) + 11.4s (userspace) = 18.242s\ngraphical.target reached after 11.1s in userspace.\n": 18.2,
		"Startup finished in 4.8s (kernel) + 1min 9.312s (userspace) = 1min 14.112s\n":                                                                              74.1,
		"Bootup is not yet finished.": 0,
	} {
		if got := ParseBoot(out); got != want {
			t.Errorf("%q : %v, attendu %v", out, got, want)
		}
	}
}

func TestBatteryHealth(t *testing.T) {
	root := t.TempDir()
	if batteryHealth(root) != 0 {
		t.Fatal("batterie inventée")
	}
	bat := filepath.Join(root, "BAT0")
	_ = os.MkdirAll(bat, 0o755)
	_ = os.WriteFile(filepath.Join(bat, "charge_full"), []byte("2300000\n"), 0o644)
	_ = os.WriteFile(filepath.Join(bat, "charge_full_design"), []byte("4400000\n"), 0o644)
	if h := batteryHealth(root); h != 52 {
		t.Fatalf("usure : %d", h)
	}
}
