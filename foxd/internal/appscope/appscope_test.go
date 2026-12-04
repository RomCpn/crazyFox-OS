package appscope

import (
	"testing"

	"github.com/godbus/dbus/v5"
)

func TestUnitName(t *testing.T) {
	for id, want := range map[string]string{
		"org.xfce.mousepad":  "app-crazyfox-org.xfce.mousepad-42.scope",
		"steam@flathub éè/x": "app-crazyfox-steam_flathub____x-42.scope",
	} {
		if got := UnitName(id, 42); got != want {
			t.Errorf("%q : %q, attendu %q", id, got, want)
		}
	}
}

func TestOOMSignal(t *testing.T) {
	sig := &dbus.Signal{Name: "org.freedesktop.DBus.Properties.PropertiesChanged",
		Path: "/org/freedesktop/systemd1/unit/app_2dcrazyfox_2dorg_2exfce_2emousepad_2d165056_2escope",
		Body: []any{"org.freedesktop.systemd1.Scope", map[string]dbus.Variant{"Result": dbus.MakeVariant("oom-kill")}, []string{}}}
	if id, ok := oomKilled(sig); !ok || id != "org.xfce.mousepad" {
		t.Fatalf("%q %v", id, ok)
	}
	sig.Body[1] = map[string]dbus.Variant{"Result": dbus.MakeVariant("success")}
	if _, ok := oomKilled(sig); ok {
		t.Fatal("fin normale prise pour un manque de mémoire")
	}
	if _, ok := AppOfUnit("app-gnome-firefox-12.scope"); ok {
		t.Fatal("groupe d'un autre lanceur")
	}
}
