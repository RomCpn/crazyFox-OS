package net

import (
	"testing"

	"github.com/godbus/dbus/v5"
)

func TestStrengthChanged(t *testing.T) {
	activeAP.path, activeAP.step = "/org/freedesktop/NetworkManager/AccessPoint/1", 70
	defer func() { activeAP.path, activeAP.step = "", 0 }()
	cases := []struct {
		path string
		s    byte
		want bool
	}{
		{"/org/freedesktop/NetworkManager/AccessPoint/1", 72, false}, // même arrondi (70)
		{"/org/freedesktop/NetworkManager/AccessPoint/1", 76, true},  // 80
		{"/org/freedesktop/NetworkManager/AccessPoint/2", 20, false}, // voisin
		{"", 20, false},
	}
	for _, c := range cases {
		if got := strengthChanged(dbus.ObjectPath(c.path), c.s); got != c.want {
			t.Errorf("%s %d : %v", c.path, c.s, got)
		}
	}
}
