package updates

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseUpgradable(t *testing.T) {
	out := `Listing...
crazyfox-shell/trixie 0.1.1 all [upgradable from: 0.1.0]
openssl/trixie-security 3.5.1-1+deb13u1 amd64 [upgradable from: 3.5.1-1]
zlib1g/trixie 1:1.3.dfsg-3.1 amd64 [upgradable from: 1:1.3.dfsg-3]
`
	l := parseUpgradable(out)
	if len(l) != 3 || l[0].Name != "crazyfox-shell" || !l[0].CrazyFox || l[0].To != "0.1.1" || l[0].From != "0.1.0" {
		t.Fatalf("liste inattendue : %+v", l)
	}
	if !l[1].Security || l[1].Name != "openssl" || l[2].From != "1:1.3.dfsg-3" {
		t.Fatalf("sécurité / versions : %+v", l)
	}
}

// Dernière vérification : la plus récente des recherches réussies ; aucun fichier = jamais.
func TestLastCheck(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	if got := lastCheck([]string{a, b}); got != 0 {
		t.Fatalf("sans fichier : %d", got)
	}
	os.WriteFile(a, nil, 0o644)
	os.WriteFile(b, nil, 0o644)
	old := time.Now().Add(-48 * time.Hour)
	os.Chtimes(a, old, old)
	if got := lastCheck([]string{a, b}); got < time.Now().Add(-time.Minute).UnixMilli() {
		t.Fatalf("date la plus récente non retenue : %d", got)
	}
}

// Listes rafraîchies par apt-daily (update-stamp) ou paquets changés par dpkg (status remplacé) : un seul
// signal par rafale, « lists » seulement pour le premier cas ; les autres fichiers sont ignorés.
func TestWatchApt(t *testing.T) {
	periodicDir, dpkgDir, aptSettle = t.TempDir(), t.TempDir(), 100*time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got := make(chan bool, 4)
	go watchApt(ctx, func(lists bool) { got <- lists })
	time.Sleep(50 * time.Millisecond) // surveillance en place
	wait := func(want bool) {
		t.Helper()
		select {
		case l := <-got:
			if l != want {
				t.Fatalf("lists = %v, attendu %v", l, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("aucun signal")
		}
	}
	os.WriteFile(filepath.Join(dpkgDir, "status-new"), []byte("x"), 0o644)
	os.Rename(filepath.Join(dpkgDir, "status-new"), filepath.Join(dpkgDir, "status"))
	wait(false)
	os.WriteFile(filepath.Join(periodicDir, "update-stamp"), nil, 0o644)
	os.WriteFile(filepath.Join(dpkgDir, "status"), []byte("y"), 0o644)
	wait(true)
	os.WriteFile(filepath.Join(periodicDir, "autre"), nil, 0o644)
	select {
	case l := <-got:
		t.Fatalf("signal inattendu : %v", l)
	case <-time.After(300 * time.Millisecond):
	}
}

func TestFailureReason(t *testing.T) {
	for msg, want := range map[string]string{
		"apt-get full-upgrade : exit status 100 : E: Unmet dependencies. Try 'apt --fix-broken install' with no packages (or specify a solution).": "broken",
		"unattended-upgrade : exit status 1 : Cache has broken packages, exiting":                                                                  "broken",
		"apt-get full-upgrade : exit status 100 : E: Unable to fetch some archives, maybe run apt-get update or try with --fix-missing?":           "network",
		"apt-get update : exit status 100 : E: Could not get lock /var/lib/dpkg/lock-frontend. It is held by process 812 (unattended-upgr)":        "busy",
		"apt-get full-upgrade : exit status 100 : E: You don't have enough free space in /var/cache/apt/archives/.":                                "space",
		"apt-get full-upgrade : signal: killed : ": "",
	} {
		if got := failureReason(msg); got != want {
			t.Errorf("%q : %q, attendu %q", msg, got, want)
		}
	}
}
