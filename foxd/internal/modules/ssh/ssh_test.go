package ssh

import "testing"

func TestFingerprint(t *testing.T) {
	out := "256 SHA256:Q0Jx4mO2cXn8yWq7cr4fZ8n1kVb3D0sZ1vEw6pTfGhk root@crazyfox (ED25519)\n"
	if got := fingerprint(out); got != "SHA256:Q0Jx4mO2cXn8yWq7cr4fZ8n1kVb3D0sZ1vEw6pTfGhk" {
		t.Fatalf("empreinte : %q", got)
	}
	if fingerprint("") != "" {
		t.Fatal("empreinte inventée sans clé")
	}
}
