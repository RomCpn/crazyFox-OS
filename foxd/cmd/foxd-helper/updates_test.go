package main

import "testing"

func TestOnlyCrazyFoxFailed(t *testing.T) {
	crazy := "E: The repository 'https://crazyfox.alchimiedupixel.fr/crazyfox-os/apt trixie Release' does not have a Release file."
	debian := "E: Failed to fetch http://deb.debian.org/debian/dists/trixie/InRelease  Could not resolve 'deb.debian.org'"
	cases := []struct {
		out  string
		want bool
	}{
		{"Hit:1 http://deb.debian.org/debian trixie InRelease\n" + crazy + "\n", true},
		{crazy + "\n" + debian + "\n", false},
		{debian + "\n", false},
		{"W: rien de grave\n", false},
	}
	for _, c := range cases {
		if got := onlyCrazyFoxFailed(c.out); got != c.want {
			t.Errorf("onlyCrazyFoxFailed(%q) = %v", c.out, got)
		}
	}
}
