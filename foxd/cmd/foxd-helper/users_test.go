package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const greetd = `# Commentaire qui cite [initial_session] sans être la section
[terminal]
vt = 7

[default_session]
command = "crazyfox-greeter"
user = "_greetd"

[initial_session]
command = "crazyfox-session"
user = "renard"
`

func TestWithAutologin(t *testing.T) {
	off, ok := withAutologin(greetd, "", "")
	if !ok || strings.Contains(off, `user = "renard"`) || !strings.Contains(off, `command = "crazyfox-greeter"`) {
		t.Fatalf("désactivation incorrecte :\n%s", off)
	}
	on, _ := withAutologin(off, "lea", "")
	if !strings.Contains(on, "[initial_session]\ncommand = \"crazyfox-session\"\nuser = \"lea\"") || !strings.Contains(on, "[default_session]") {
		t.Fatalf("activation incorrecte :\n%s", on)
	}
	if _, changed := withAutologin(greetd, "", "lea"); changed {
		t.Fatal("la suppression de lea ne doit pas toucher la connexion automatique de renard")
	}
}

func TestValidPassword(t *testing.T) {
	for _, p := range []string{"x\nroot:abc", "a\rb", "a\x00b", strings.Repeat("a", 129)} {
		if validPassword(p) {
			t.Fatalf("accepté : %q", p)
		}
	}
	if !validPassword("") || !validPassword("Renard roux 42 !") {
		t.Fatal("mot de passe ordinaire refusé")
	}
	if validFullName("Léa, admin") || !validFullName("Léa Dupont") {
		t.Fatal("nom affiché")
	}
}

func TestShadowField(t *testing.T) {
	f := filepath.Join(t.TempDir(), "shadow")
	_ = os.WriteFile(f, []byte("root:*:1::::::\nlea::19000:0:99999:7:::\nrenard:$y$j9T$abc:19000::::::\ncrazyfox:!:19000::::::\ntom:!$y$j9T$x:19000::::::\n"), 0o600)
	for name, want := range map[string]string{"lea": "", "renard": "$y$j9T$abc", "crazyfox": "!"} {
		if got, ok := shadowField(f, name); !ok || got != want {
			t.Fatalf("%s : %q", name, got)
		}
	}
	if _, ok := shadowField(f, "absent"); ok {
		t.Fatal("compte absent trouvé")
	}
}
