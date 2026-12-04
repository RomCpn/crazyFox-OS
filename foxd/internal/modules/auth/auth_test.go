package auth

import "testing"

func TestCrazyfoxAction(t *testing.T) {
	for id, want := range map[string]bool{
		"org.crazyfox.helper.system":               true,
		"org.crazyfox.helper.packages":             true,
		"org.freedesktop.policykit.exec":           false, // pkexec
		"org.crazyfox.helperx":                     false,
		"org.freedesktop.udisks2.filesystem-mount": false,
	} {
		if crazyfoxAction(id) != want {
			t.Errorf("%s : %v", id, !want)
		}
	}
}
