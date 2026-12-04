package notify

import "testing"

func TestAddReplaceRemove(t *testing.T) {
	m := New()
	a := m.Add(Notification{Summary: "Un"}, 0)
	b := m.Add(Notification{Summary: "Deux"}, 0)
	if a == b || len(m.list) != 2 || m.list[0].Summary != "Deux" {
		t.Fatalf("liste inattendue : %+v", m.list)
	}
	if id := m.Add(Notification{Summary: "Un bis"}, a); id != a || len(m.list) != 2 || m.list[0].Summary != "Un bis" {
		t.Fatalf("remplacement : %+v", m.list)
	}
	if !m.Remove(b, closedDismissed) || m.Remove(b, closedDismissed) || len(m.list) != 1 {
		t.Fatal("suppression incorrecte")
	}
	for i := 0; i < keep+5; i++ {
		m.Add(Notification{}, 0)
	}
	if len(m.list) != keep {
		t.Fatalf("historique limité à %d, obtenu %d", keep, len(m.list))
	}
}

func TestPlain(t *testing.T) {
	if got := plain(`<b>Téléchargement</b> terminé &amp; vérifié`); got != "Téléchargement terminé & vérifié" {
		t.Fatalf("plain = %q", got)
	}
}
