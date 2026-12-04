package apps

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"crazyfox/foxd/internal/bus"
)

func TestSplitExec(t *testing.T) {
	cases := map[string][]string{
		"firefox-esr %u":                   {"firefox-esr"},
		`"/opt/My App/run" --flag %F`:      {"/opt/My App/run", "--flag"},
		`sh -c "echo \"salut\" && ls"`:     {"sh", "-c", `echo "salut" && ls`},
		"gimp-2.10 %U":                     {"gimp-2.10"},
		"vlc --started-from-file 100%% %U": {"vlc", "--started-from-file", "100%"},
	}
	for in, want := range cases {
		if got := splitExec(in); !reflect.DeepEqual(got, want) {
			t.Errorf("splitExec(%q) = %q ; attendu %q", in, got, want)
		}
	}
}

func TestListAndLaunch(t *testing.T) {
	share := t.TempDir()
	appsDir := filepath.Join(share, "applications")
	os.MkdirAll(filepath.Join(appsDir, "sub"), 0o755)
	write := func(name, body string) { os.WriteFile(filepath.Join(appsDir, name), []byte(body), 0o644) }
	write("thunar.desktop", "[Desktop Entry]\nType=Application\nName=File Manager\nName[fr]=Gestionnaire de fichiers\nExec=thunar %F\nIcon=org.xfce.thunar\n")
	write("hidden.desktop", "[Desktop Entry]\nType=Application\nName=Caché\nExec=x\nNoDisplay=true\n")
	write("gnome-only.desktop", "[Desktop Entry]\nType=Application\nName=G\nExec=g\nOnlyShowIn=GNOME;\n")
	write("sub/tool.desktop", "[Desktop Entry]\nType=Application\nName=Outil\nExec=outil\nTerminal=true\n[Desktop Action new]\nName=Ne pas lire\n")
	os.MkdirAll(filepath.Join(share, "icons/hicolor/scalable/apps"), 0o755)
	os.WriteFile(filepath.Join(share, "icons/hicolor/scalable/apps/org.xfce.thunar.svg"), []byte("<svg/>"), 0o644)

	var launched []string
	m := &Module{locale: func() string { return "fr" }, desktop: "CrazyFox", dirs: []string{share},
		terminal: []string{"foot", "-e"}, launch: func(_ string, a []string) (int, error) { launched = a; return 0, nil }}

	list := m.List()
	if len(list) != 2 || list[0].Name != "Gestionnaire de fichiers" || list[1].ID != "sub-tool" {
		t.Fatalf("liste inattendue : %+v", list)
	}
	if !list[0].HasIcon || m.iconPath("thunar") == "" {
		t.Error("icône de thunar introuvable")
	}
	if err := m.Launch("sub-tool"); err != nil || !reflect.DeepEqual(launched, []string{"foot", "-e", "outil"}) {
		t.Errorf("lancement terminal : %v %q", err, launched)
	}
	if err := m.Launch("inconnu"); err == nil {
		t.Error("une application inconnue ne doit pas se lancer")
	}
	// Clics répétés pendant le lancement : un seul lancement ; de nouveau possible après le délai.
	now := time.Now()
	m.now = func() time.Time { return now }
	count := 0
	m.launch = func(string, []string) (int, error) { count++; return 0, nil }
	for range 4 {
		_ = m.Launch("thunar")
	}
	now = now.Add(relaunchGuard)
	_ = m.Launch("thunar")
	if count != 2 {
		t.Errorf("%d lancements, attendu 2 (clics répétés ignorés pendant %v)", count, relaunchGuard)
	}
	// Raccourci clavier (repeat) : deux terminaux de suite.
	_ = m.launchApp("thunar", true)
	if count != 3 {
		t.Errorf("%d lancements, attendu 3 (lancement répété voulu)", count)
	}
}

// Client torrent (exécutable connu, même avec un chemin) : signalé au lancement, pour l'alerte sans VPN.
func TestTorrentLaunchReported(t *testing.T) {
	share := t.TempDir()
	os.MkdirAll(filepath.Join(share, "applications"), 0o755)
	os.WriteFile(filepath.Join(share, "applications", "org.qbittorrent.qBittorrent.desktop"),
		[]byte("[Desktop Entry]\nType=Application\nName=qBittorrent\nExec=/usr/bin/qbittorrent %U\n"), 0o644)
	os.WriteFile(filepath.Join(share, "applications", "thunar.desktop"),
		[]byte("[Desktop Entry]\nType=Application\nName=Fichiers\nExec=thunar %F\n"), 0o644)
	var got []string
	m := &Module{locale: func() string { return "fr" }, desktop: "CrazyFox", dirs: []string{share},
		launch: func(string, []string) (int, error) { return 0, nil }, OnTorrent: func(name string) { got = append(got, name) }}
	_ = m.Launch("thunar")
	_ = m.Launch("org.qbittorrent.qBittorrent")
	if !reflect.DeepEqual(got, []string{"qBittorrent"}) {
		t.Errorf("signalés : %q", got)
	}
}

// Une application retirée est signalée aux pages même quand la liste est relue par une demande (la
// logithèque la redemande à la fin d'une désinstallation) avant la relecture périodique.
func TestRemovalAnnounced(t *testing.T) {
	share := t.TempDir()
	appsDir := filepath.Join(share, "applications")
	os.MkdirAll(appsDir, 0o755)
	game := filepath.Join(appsDir, "jeu.desktop")
	os.WriteFile(game, []byte("[Desktop Entry]\nType=Application\nName=Jeu\nExec=jeu\n"), 0o644)
	b := bus.New()
	events := b.Subscribe()
	removed := make(chan []string, 1)
	m := &Module{locale: func() string { return "fr" }, desktop: "CrazyFox", dirs: []string{share}, bus: b,
		OnRemoved: func(ids []string) { removed <- ids }}
	if len(m.List()) != 1 {
		t.Fatal("jeu absent de la liste")
	}
	select {
	case ev := <-events:
		t.Fatalf("première lecture signalée : %s", ev.Type)
	default:
	}
	os.Remove(game)
	old := time.Now().Add(-time.Minute) // date du dossier forcément différente
	os.Chtimes(appsDir, old, old)
	if len(m.List()) != 0 {
		t.Fatal("jeu encore listé après sa suppression")
	}
	select {
	case ev := <-events:
		if ev.Type != "apps.changed" {
			t.Fatalf("événement inattendu : %s", ev.Type)
		}
	default:
		t.Fatal("suppression non signalée aux pages")
	}
	select {
	case ids := <-removed:
		if len(ids) != 1 || ids[0] != "jeu" {
			t.Fatalf("applications retirées : %v", ids)
		}
	case <-time.After(time.Second):
		t.Fatal("OnRemoved non appelé")
	}
	m.List()
	select {
	case ev := <-events:
		t.Fatalf("relecture sans changement signalée : %s", ev.Type)
	default:
	}
}

// qBittorrent : port des pairs réglé sur celui du pare-feu avant le premier lancement, jamais ensuite.
func TestSeedQBittorrent(t *testing.T) {
	home := t.TempDir()
	if err := seedQBittorrent(home); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, "qBittorrent", "qBittorrent.conf")
	b, _ := os.ReadFile(path)
	if string(b) != "[BitTorrent]\nSession\\Port=51413\n" {
		t.Fatalf("configuration créée : %q", b)
	}
	os.WriteFile(path, []byte("[BitTorrent]\nSession\\Port=6000\n"), 0o644)
	seedQBittorrent(home)
	if b, _ := os.ReadFile(path); string(b) != "[BitTorrent]\nSession\\Port=6000\n" {
		t.Fatalf("configuration existante modifiée : %q", b)
	}
}

// Gestionnaire de tâches : application d'un processus d'après son programme et son groupe de lancement.
func TestMatcher(t *testing.T) {
	share := t.TempDir()
	appsDir := filepath.Join(share, "applications")
	os.MkdirAll(appsDir, 0o755)
	write := func(name, body string) { os.WriteFile(filepath.Join(appsDir, name), []byte(body), 0o644) }
	// Deux entrées pour le même programme : celle sans option l'emporte, quel que soit l'ordre de lecture.
	write("a-mousepad-settings.desktop", "[Desktop Entry]\nType=Application\nName=Réglages\nExec=mousepad --preferences\n")
	write("org.xfce.mousepad.desktop", "[Desktop Entry]\nType=Application\nName=Mousepad\nExec=mousepad %U\n")
	write("foot.desktop", "[Desktop Entry]\nType=Application\nName=Foot\nExec=foot\n")
	m := &Module{locale: func() string { return "fr" }, desktop: "CrazyFox", dirs: []string{share}}
	match := m.Matcher()
	if a, ok := match("", 10, 1, "/usr/bin/mousepad", "mousepad"); !ok || a.ID != "org.xfce.mousepad" {
		t.Errorf("mousepad : %+v %v", a, ok)
	}
	if a, ok := match("", 11, 1, "/usr/lib/firefox/firefox-bin", "/usr/lib/firefox/firefox-bin"); ok {
		t.Errorf("firefox non installé reconnu : %+v", a)
	}
	// Programme inconnu dans le groupe d'un terminal (bash) : application du groupe.
	if a, ok := match("foot", 12, 1, "/usr/bin/bash", "bash"); !ok || a.ID != "foot" {
		t.Errorf("bash dans foot : %+v %v", a, ok)
	}
	// Lancé par foxd : reconnu par son numéro, mais plus après réutilisation du numéro par un autre processus.
	m.noteLaunch(20, "foot")
	if a, ok := match("", 20, 5, "/bin/sh", "sh"); !ok || a.ID != "foot" {
		t.Errorf("lancement : %+v %v", a, ok)
	}
	if _, ok := match("", 20, 9, "/bin/sh", "sh"); ok {
		t.Error("numéro réutilisé reconnu")
	}
}
