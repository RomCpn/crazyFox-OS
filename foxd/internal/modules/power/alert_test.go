package power

import "testing"

func TestAlertLevel(t *testing.T) {
	sent := 0
	at := func(p int, state string) int {
		return alertLevel(Battery{Present: true, Percent: p, State: state}, &sent)
	}
	steps := []struct {
		p     int
		state string
		want  int
	}{
		{40, "discharging", 0}, {15, "discharging", 15}, {14, "discharging", 0}, {6, "discharging", 0},
		{5, "discharging", 5}, {4, "discharging", 0}, // une seule alerte par seuil
		{4, "charging", 0}, {14, "discharging", 15}, // rebranché puis débranché : réarmé
		{3, "discharging", 5},
	}
	for _, s := range steps {
		if got := at(s.p, s.state); got != s.want {
			t.Fatalf("%d %% %s : alerte %d, attendu %d", s.p, s.state, got, s.want)
		}
	}
	if alertLevel(Battery{Present: false, Percent: 3, State: "discharging"}, &sent) != 0 {
		t.Fatal("pas de batterie : pas d'alerte")
	}
}
