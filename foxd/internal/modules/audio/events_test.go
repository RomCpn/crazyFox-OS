package audio

import "testing"

func TestSoundEvent(t *testing.T) {
	for line, want := range map[string]bool{
		"Event 'change' on sink #51":         true,
		"Event 'new' on source #60":          true,
		"Event 'change' on card #47":         true,
		"Event 'change' on server #-1":       true,
		"Event 'new' on client #592":         false, // la lecture du volume par foxd : pas de boucle
		"Event 'remove' on client #592":      false,
		"Event 'new' on sink-input #612":     false,
		"Event 'remove' on source-output #7": false,
	} {
		if soundEvent(line) != want {
			t.Errorf("%q : %v attendu", line, want)
		}
	}
}
