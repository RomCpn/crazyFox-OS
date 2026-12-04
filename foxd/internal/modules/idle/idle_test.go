package idle

import (
	"strings"
	"testing"

	"crazyfox/foxd/internal/modules/settings"
)

func TestConfig(t *testing.T) {
	s := settings.Defaults()
	s.EffectiveTheme = "dark"
	ac := Config(s, true)
	bat := Config(s, false)
	if !strings.Contains(ac, "timeout 615 'wlopm") || strings.Contains(ac, "systemctl suspend") {
		t.Errorf("secteur : écran 600 s (+15), pas de veille :\n%s", ac)
	}
	if !strings.Contains(bat, "timeout 300 'loginctl lock-session'") || !strings.Contains(bat, "timeout 900 'systemctl suspend'") {
		t.Errorf("batterie : verrouillage 300 s, veille 900 s :\n%s", bat)
	}
	if !strings.Contains(bat, "lock 'gtklock -d -c ") {
		t.Errorf("verrouillage par gtklock :\n%s", bat)
	}
	if st := LockStyle(s); !strings.Contains(st, "background: #16130f") || !strings.Contains(st, "#f28a1e") {
		t.Error("le verrouillage doit suivre le thème sombre et l'accent")
	}
	s.Idle.Lock = false
	if strings.Contains(Config(s, true), "gtklock") {
		t.Error("verrouillage désactivé : pas de gtklock")
	}
}

func TestNoLockInLive(t *testing.T) {
	s := settings.Defaults()
	Live = true
	defer func() { Live = false }()
	if strings.Contains(Config(s, true), "lock") {
		t.Fatal("verrouillage en session live")
	}
}

type lastRun struct{ config string }

func (r *lastRun) Run(config, _, _ string) { r.config = config }
func (r *lastRun) Stop()                   {}

// Enregistrement de l'écran (capture.state) : ni extinction de l'écran ni veille, rétablies après.
func TestNoIdleWhileRecording(t *testing.T) {
	r := &lastRun{}
	m := New(settings.Defaults, func() bool { return false }, r)
	m.apply()
	if !strings.Contains(r.config, "systemctl suspend") {
		t.Fatalf("veille attendue sur batterie :\n%s", r.config)
	}
	m.setRecording(recordingOf(map[string]any{"recording": true, "zone": ""}))
	if strings.Contains(r.config, "timeout") {
		t.Errorf("délais pendant l'enregistrement :\n%s", r.config)
	}
	m.setRecording(recordingOf(struct {
		Recording bool `json:"recording"`
	}{false}))
	if !strings.Contains(r.config, "wlopm --off") {
		t.Errorf("délais non rétablis :\n%s", r.config)
	}
}

// Écran de verrouillage aux tailles de l'écran de connexion (heure 5rem, date 1,25rem, carte de 26rem).
func TestLockCSS(t *testing.T) {
	s := settings.Defaults()
	st := LockStyle(s)
	for _, want := range []string{"#time-box { margin: 40px 0 0 48px; }", "letter-spacing: -2.4px", "#clock-label { font-size: 80px; font-weight: 200;",
		"#date-label { font-size: 20px; font-weight: 500; margin-top: 3px;", "min-width: 366px;", "min-height: 44px;"} {
		if !strings.Contains(st, want) {
			t.Fatalf("%q absent :\n%s", want, st)
		}
	}
	if strings.Contains(st, "%!") || strings.Contains(st, "font-weight: 250") {
		t.Fatal("style mal formé :", st)
	}
	s.TextScale, s.Density = 1.5, "large"
	if st := LockStyle(s); !strings.Contains(st, "font-size: 120px") || !strings.Contains(st, "min-height: 78px;") {
		t.Fatal(st)
	}
}
