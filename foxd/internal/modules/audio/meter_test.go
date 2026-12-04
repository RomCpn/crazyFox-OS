package audio

import "testing"

func TestLevel(t *testing.T) {
	silence := make([]int16, 1600)
	loud := make([]int16, 1600)
	for i := range loud {
		if i%2 == 0 {
			loud[i] = 30000
		} else {
			loud[i] = -30000
		}
	}
	quiet := make([]int16, 1600)
	for i := range quiet {
		quiet[i] = 100
	}
	q := Level(quiet) // -50 dB environ
	if Level(silence) != 0 || Level(loud) < 0.95 || q <= 0 || q >= 0.5 {
		t.Fatalf("niveaux : %v %v %v", Level(silence), Level(loud), Level(quiet))
	}
}
