package helper

import "testing"

func TestLoginLookValid(t *testing.T) {
	if !(LoginLook{"dark", "ocean", 1.25}).Valid() {
		t.Fatal("apparence valable refusée")
	}
	for _, l := range []LoginLook{{"auto", "fox", 1}, {"dark", "rouge", 1}, {"light", "fox", 0}, {"light", "fox", 3}} {
		if l.Valid() {
			t.Fatalf("apparence invalide acceptée : %+v", l)
		}
	}
}
