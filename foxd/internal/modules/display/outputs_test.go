package display

import "testing"

func TestPlan(t *testing.T) {
	outs := []Output{
		{Name: "HDMI-A-1", Mode: "1920x1080", Scale: 1, Modes: []string{"1920x1080", "1366x768"}},
		{Name: "eDP-1", Mode: "1366x768", Scale: 1.25, Modes: []string{"1366x768"}},
	}
	ext := Plan("extend", outs)
	if ext["eDP-1"].X != 0 || ext["HDMI-A-1"].X != 1092 || !ext["HDMI-A-1"].On {
		t.Fatalf("étendre : écran intégré à gauche, externe à sa droite (1366/1,25) : %v", ext)
	}
	mir := Plan("mirror", outs)
	if mir["HDMI-A-1"].Mode != "1366x768" || mir["HDMI-A-1"].X != 0 {
		t.Fatalf("dupliquer : même définition, même position : %v", mir)
	}
	if p := Plan("external", outs); p["eDP-1"].On || !p["HDMI-A-1"].On {
		t.Fatalf("externe seul : %v", p)
	}
	if p := Plan("internal", outs); !p["eDP-1"].On || p["HDMI-A-1"].On {
		t.Fatalf("intégré seul : %v", p)
	}
}
