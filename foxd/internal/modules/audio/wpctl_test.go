package audio

import "testing"

func TestParse(t *testing.T) {
	cases := map[string]State{
		"Volume: 0.40\n":         {Volume: 0.40},
		"Volume: 0.75 [MUTED]\n": {Volume: 0.75, Muted: true},
		"Volume: 1.30\n":         {Volume: 1},
	}
	for in, want := range cases {
		got, err := parse(in)
		if err != nil || got != want {
			t.Errorf("parse(%q) = %+v, %v ; attendu %+v", in, got, err, want)
		}
	}
	if _, err := parse("n'importe quoi"); err == nil {
		t.Error("une sortie invalide doit renvoyer une erreur")
	}
}
