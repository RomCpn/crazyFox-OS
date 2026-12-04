package settings

import (
	"path/filepath"
	"testing"
	"time"
)

func TestUntilSwitch(t *testing.T) {
	loc := time.Local
	for at, want := range map[string]time.Duration{
		"06:00": time.Hour, "07:00": 12 * time.Hour, "18:30": 30 * time.Minute, "23:00": 8 * time.Hour,
	} {
		h, _ := time.Parse("15:04", at)
		now := time.Date(2026, 10, 17, h.Hour(), h.Minute(), 0, 0, loc)
		if got := untilSwitch(now); got != want {
			t.Errorf("%s : %v, attendu %v", at, got, want)
		}
	}
}

// Contraste élevé quitté : le thème d'avant est retenu (sombre ici), pas « auto ».
func TestThemeBefore(t *testing.T) {
	dir := t.TempDir()
	old := Cmdline
	defer func() { Cmdline = old }()
	Cmdline = filepath.Join(dir, "cmdline")
	m := New(filepath.Join(dir, "settings.json"), func() []string { return []string{"fr"} }, Nop{})
	for _, th := range []string{"dark", "contrast", "contrast"} {
		if _, err := m.Set(Patch{Theme: &th}); err != nil {
			t.Fatal(err)
		}
	}
	if got := m.Current().ThemeBefore; got != "dark" {
		t.Fatalf("thème d'avant = %q, attendu dark", got)
	}
}
