package main

import (
	"strings"
	"testing"

	"crazyfox/foxd/internal/catalog"
)

func TestRepoPrefs(t *testing.T) {
	a := &catalog.App{ID: "kolibri", Packages: []string{"kolibri"}, L10n: map[string][]string{"fr": {"kolibri-fr"}}}
	p := repoPrefs(a, "learningequality.github.io")
	for _, want := range []string{"Package: *\nPin: origin learningequality.github.io\nPin-Priority: 100\n",
		"Package: kolibri kolibri-fr\nPin: origin learningequality.github.io\nPin-Priority: 500\n"} {
		if !strings.Contains(p, want) {
			t.Fatalf("préférences :\n%s", p)
		}
	}
}
