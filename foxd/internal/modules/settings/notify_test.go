package settings

import (
	"os"
	"path/filepath"
	"testing"
)

// Durée des bulles : 10 s par défaut, y compris pour un fichier de réglages plus ancien ; seules les
// durées proposées sont acceptées.
func TestNotifySeconds(t *testing.T) {
	dir := t.TempDir()
	old := Cmdline
	defer func() { Cmdline = old }()
	Cmdline = filepath.Join(dir, "cmdline")
	langs := func() []string { return []string{"fr", "en"} }

	path := filepath.Join(dir, "settings.json")
	os.WriteFile(path, []byte(`{"theme":"light","dnd":true}`), 0o644)
	m := New(path, langs, Nop{})
	if got := m.Current().NotifySeconds; got != 10 {
		t.Fatalf("durée par défaut = %d, attendu 10", got)
	}
	for _, v := range []int{0, 5, 30} {
		if s, err := m.Set(Patch{NotifySeconds: &v}); err != nil || s.NotifySeconds != v {
			t.Fatalf("durée %d refusée : %v", v, err)
		}
	}
	bad := 7
	if _, err := m.Set(Patch{NotifySeconds: &bad}); err == nil {
		t.Fatal("durée de 7 s acceptée")
	}
}

// Application désinstallée : retirée du bureau, de sa place et des épingles ; rien à faire sinon.
func TestWithoutApps(t *testing.T) {
	s := Settings{Pinned: []string{"firefox-esr", "hedgewars"}, Desktop: []string{"hedgewars", "thunar"},
		DesktopPos: map[string][2]int{"hedgewars": {0, 1}, "thunar": {0, 0}}}
	p, ok := WithoutApps(s, []string{"hedgewars"})
	if !ok || len(*p.Pinned) != 1 || (*p.Pinned)[0] != "firefox-esr" || len(*p.Desktop) != 1 || (*p.Desktop)[0] != "thunar" {
		t.Fatalf("épingles ou bureau : %+v", p)
	}
	if _, here := (*p.DesktopPos)["hedgewars"]; here || len(*p.DesktopPos) != 1 {
		t.Fatalf("place du raccourci gardée : %v", *p.DesktopPos)
	}
	if _, ok := WithoutApps(s, []string{"gimp"}); ok {
		t.Fatal("modification pour une application ni épinglée ni sur le bureau")
	}
}
