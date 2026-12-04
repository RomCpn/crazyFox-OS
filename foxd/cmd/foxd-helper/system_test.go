package main

import (
	"strings"
	"testing"
)

func TestPowerKeysConf(t *testing.T) {
	ask := PowerKeysConf("suspend", "lock", "ask")
	if !strings.Contains(ask, "HandlePowerKey=ignore\n") || !strings.Contains(ask, "# crazyfox-power-key=ask\n") ||
		!strings.Contains(ask, "HandleLidSwitch=suspend\n") || !strings.Contains(ask, "HandleLidSwitchExternalPower=lock\n") {
		t.Errorf("« Demander » :\n%s", ask)
	}
	off := PowerKeysConf("suspend", "suspend", "poweroff")
	if !strings.Contains(off, "HandlePowerKey=poweroff\n") || strings.Contains(off, "crazyfox-power-key") {
		t.Errorf("« Éteindre » :\n%s", off)
	}
}
