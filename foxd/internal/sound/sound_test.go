package sound

import (
	"bytes"
	"testing"
)

func TestChime(t *testing.T) {
	w := Chime()
	if !bytes.HasPrefix(w, []byte("RIFF")) || !bytes.Equal(w[8:16], []byte("WAVEfmt ")) || len(w) < 44+20000 {
		t.Fatalf("WAV invalide (%d octets)", len(w))
	}
	var plays int
	p := NewPlayer(t.TempDir())
	p.Play = func(string) error { plays++; return nil }
	p.Chime()
	p.Chime() // rafale : un seul son
	if plays != 1 {
		t.Fatalf("%d sons joués", plays)
	}
}
