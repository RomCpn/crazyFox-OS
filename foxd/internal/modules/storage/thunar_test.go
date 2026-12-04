package storage

import (
	"slices"
	"testing"
)

func TestHiddenEntries(t *testing.T) {
	user := []string{"file:///home/anne/Musique"} // masqué par l'utilisateur : gardé
	if got := hiddenEntries(append(user, "file:///"), true); !slices.Equal(got, []string{"file:///home/anne/Musique", "computer:///"}) {
		t.Fatal("administrateur :", got)
	}
	if got := hiddenEntries(append(user, "computer:///"), false); !slices.Equal(got, []string{"file:///home/anne/Musique", "computer:///", "file:///"}) {
		t.Fatal("compte standard :", got)
	}
}
