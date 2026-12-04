package tasks

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"crazyfox/foxd/internal/modules/apps"
)

func TestParseStat(t *testing.T) {
	line := "1972 (Web Content) S 1829 1746 1746 0 -1 4194560 1 0 0 0 150 25 0 0 20 0 30 0 4242 1 1 1"
	comm, ppid, ticks, start, ok := parseStat([]byte(line))
	if !ok || comm != "Web Content" || ppid != 1829 || ticks != 175 || start != 4242 {
		t.Fatalf("lu %q %d %d %d %v", comm, ppid, ticks, start, ok)
	}
	// Nom avec parenthèses : les champs commencent après la dernière.
	comm, ppid, _, _, ok = parseStat([]byte("12 (a) b) R 7 0 0 0 0 0 0 0 0 0 1 1 0 0 0 0 1 0 9 1 1"))
	if !ok || comm != "a) b" || ppid != 7 {
		t.Fatalf("lu %q %d", comm, ppid)
	}
	if _, _, _, _, ok := parseStat([]byte("12 (x) S 1")); ok {
		t.Fatal("ligne tronquée acceptée")
	}
	if !zombie([]byte("12 (x) Z 1 0")) || zombie([]byte("12 (x) S 1 0")) {
		t.Fatal("état zombie mal lu")
	}
}

func TestParseFiles(t *testing.T) {
	mem, ok := parseRollup([]byte("55d0-7ffd ---p 00000000 00:00 0 [rollup]\nRss: 9000 kB\nPss: 4000 kB\nPss_Anon: 3000 kB\nSwapPss: 1000 kB\n"))
	if !ok || mem != 5000*1024 {
		t.Fatalf("mémoire %d %v", mem, ok)
	}
	mi := parseMeminfo([]byte("MemTotal: 2000 kB\nMemFree: 100 kB\nMemAvailable: 500 kB\nSwapTotal: 1200 kB\nSwapFree: 1000 kB\n"))
	if mi.Total != 2000*1024 || mi.Available != 500*1024 || mi.SwapTotal-mi.SwapFree != 200*1024 {
		t.Fatalf("meminfo %+v", mi)
	}
	total, idle, cores := cpuStat([]byte("cpu  10 0 10 70 10 0 0 0 0 0\ncpu0 5 0 5 35 5 0 0 0 0 0\ncpu1 5 0 5 35 5 0 0 0 0 0\nintr 1\n"))
	if total != 100 || idle != 80 || cores != 2 {
		t.Fatalf("cpu %d %d %d", total, idle, cores)
	}
	if p := pressure([]byte("some avg10=12.50 avg60=3.00 avg300=1.00 total=1\nfull avg10=4.00 avg60=0 avg300=0 total=1\n")); p != 12.5 {
		t.Fatalf("pression %v", p)
	}
}

// fakeProc écrit un /proc minimal : pid → (nom, parent, programme, mémoire en ko, tops).
func fakeProc(t *testing.T, procs map[int][5]any) string {
	t.Helper()
	root := t.TempDir()
	for pid, p := range procs {
		dir := filepath.Join(root, fmt.Sprint(pid))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		stat := fmt.Sprintf("%d (%s) S %d 0 0 0 0 0 0 0 0 0 %d 0 0 0 20 0 1 0 %d 1 1", pid, p[0], p[1], p[4], pid*10)
		_ = os.WriteFile(filepath.Join(dir, "stat"), []byte(stat), 0o644)
		_ = os.WriteFile(filepath.Join(dir, "cmdline"), []byte(p[2].(string)+"\x00--option\x00"), 0o644)
		_ = os.WriteFile(filepath.Join(dir, "smaps_rollup"), []byte(fmt.Sprintf("Pss: %d kB\n", p[3])), 0o644)
		_ = os.Symlink(p[2].(string), filepath.Join(dir, "exe"))
	}
	return root
}

func TestGroup(t *testing.T) {
	// Arbre relevé sur le PC de test (0.2.27), plus un terminal, un Mousepad ouvert depuis Thunar et le
	// modèle de l'assistant.
	root := fakeProc(t, map[int][5]any{
		791:  {"systemd", 1, "/usr/lib/systemd/systemd", 12000, 0},
		822:  {"labwc", 772, "/usr/bin/labwc", 110000, 0},
		819:  {"pipewire", 791, "/usr/bin/pipewire", 16000, 0},
		920:  {"foxd", 791, "/usr/bin/foxd", 28000, 0},
		953:  {"pactl", 920, "/usr/bin/pactl", 5000, 0},
		921:  {"foxshell", 1, "/usr/bin/foxshell", 180000, 0},
		1112: {"WebKitWebProces", 921, "/usr/lib/webkit/WebKitWebProcess", 450000, 0},
		1746: {"firefox-bin", 920, "/usr/lib/firefox/firefox-bin", 500000, 30},
		1829: {"forkserver", 1746, "/usr/lib/firefox/firefox-bin", 27000, 0},
		1972: {"Web Content", 1829, "/usr/lib/firefox/firefox-bin", 240000, 10},
		2000: {"foot", 822, "/usr/bin/foot", 20000, 0},
		2001: {"bash", 2000, "/usr/bin/bash", 4000, 0},
		2002: {"python3", 2001, "/usr/bin/python3", 30000, 5},
		2100: {"thunar", 920, "/usr/bin/thunar", 48000, 0},
		2101: {"mousepad", 2100, "/usr/bin/mousepad", 31000, 0},
		2200: {"llama-server", 920, "/usr/bin/llama-server", 600000, 0},
	})
	known := map[string]apps.Running{
		"firefox-bin": {ID: "firefox", Name: "Firefox"}, "foot": {ID: "foot", Name: "Foot"},
		"thunar": {ID: "thunar", Name: "Thunar"}, "mousepad": {ID: "mousepad", Name: "Mousepad"},
	}
	match := func(scope string, pid int, start uint64, exe, argv0 string) (apps.Running, bool) {
		a, ok := known[filepath.Base(exe)]
		return a, ok
	}
	procs := readProcs(root, os.Getuid(), nil)
	if len(procs) != 16 {
		t.Fatalf("%d processus lus", len(procs))
	}
	groups := group(procs, match, 920)
	got := map[string]Group{}
	for _, g := range groups {
		got[g.Name+"|"+g.Kind] = g
	}
	ff := got["Firefox|app"]
	if ff.Count != 3 || ff.Mem != (500000+27000+240000)*1024 || ff.ID != "app:firefox" {
		t.Fatalf("Firefox : %+v", ff)
	}
	if g := got["Foot|app"]; g.Count != 3 {
		t.Fatalf("terminal et ses programmes : %+v", g)
	}
	if g := got["Thunar|app"]; g.Count != 1 {
		t.Fatalf("Thunar sans Mousepad : %+v", g)
	}
	if g := got["Mousepad|app"]; g.Count != 1 {
		t.Fatalf("Mousepad à part : %+v", g)
	}
	if g := got["llama-server|background"]; g.NameKey != "tasks.name_assistant" || g.Detail != "/usr/bin/llama-server --option" {
		t.Fatalf("assistant : %+v", g)
	}
	// Système : systemd, labwc, pipewire, foxd, pactl, foxshell et WebKit.
	if g := got["|system"]; g.Count != 7 || g.ID != "system" {
		t.Fatalf("système : %+v", g)
	}
	if len(groups) != 6 {
		t.Fatalf("%d lignes : %+v", len(groups), groups)
	}
}

func TestScopeApp(t *testing.T) {
	for cg, want := range map[string]string{
		"0::/user.slice/user-1000.slice/user@1000.service/app.slice/app-crazyfox-org.xfce.mousepad-165056.scope\n":          "org.xfce.mousepad",
		"0::/user.slice/user-1000.slice/user@1000.service/app.slice/foxd.service\n":                                         "",
		"0::/user.slice/user-1000.slice/user@1000.service/app.slice/app-crazyfox-x.scope\n":                                 "",
		"0::/user.slice/user-1000.slice/user@1000.service/app.slice/app-flatpak-com.valvesoftware.Steam-3515877291.scope\n": "com.valvesoftware.Steam",
		"0::/user.slice/user-1000.slice/user@1000.service/app.slice/flatpak-portal.service\n":                               "",
	} {
		if got := scopeApp(cg); got != want {
			t.Errorf("%q : %q, attendu %q", cg, got, want)
		}
	}
}

// Steam (Flatpak) : son jeu et ses fenêtres web, démarrés par flatpak-portal dans des bacs à sable, restent
// sur la ligne de Steam ; flatpak-portal et flatpak-session-helper vont avec le système.
func TestGroupFlatpak(t *testing.T) {
	const steam = "com.valvesoftware.Steam"
	procs := []proc{
		{pid: 1037, ppid: 1, comm: "systemd"},
		{pid: 1650, ppid: 1037, comm: "bwrap", scope: steam},
		{pid: 1779, ppid: 1650, comm: "steam", exe: "/app/steam", scope: steam, mem: 300},
		{pid: 1654, ppid: 1037, comm: "flatpak-session", exe: "/usr/libexec/flatpak-session-helper", mem: 5},
		{pid: 1762, ppid: 1037, comm: "flatpak-portal", exe: "/usr/libexec/flatpak-portal", mem: 7},
		{pid: 3367, ppid: 1762, comm: "bwrap", scope: steam},
		{pid: 3378, ppid: 3367, comm: "pv-adverb", scope: steam},
		{pid: 3435, ppid: 3378, comm: "Deponia4", exe: "/game/Deponia4", scope: steam, mem: 400},
		{pid: 2178, ppid: 1762, comm: "pv-adverb", scope: steam},
		{pid: 2236, ppid: 2178, comm: "steamwebhelper", scope: steam, mem: 700},
	}
	match := func(scope string, pid int, start uint64, exe, argv0 string) (apps.Running, bool) {
		return apps.Running{ID: scope, Name: "Steam"}, scope == steam
	}
	got := map[string]Group{}
	for _, g := range group(procs, match, 1) {
		got[g.ID] = g
	}
	if g := got["app:"+steam]; g.Mem != 1400 {
		t.Fatalf("Steam : %+v (lignes : %+v)", g, got)
	}
	if g := got["system"]; g.Mem != 12 {
		t.Fatalf("système : %+v", g)
	}
	if len(got) != 2 {
		t.Fatalf("%d lignes : %+v", len(got), got)
	}
}

func TestCPU(t *testing.T) {
	root := fakeProc(t, map[int][5]any{
		1746: {"firefox-bin", 920, "/usr/lib/firefox/firefox-bin", 1000, 100},
	})
	write := func(total, idle uint64, ticks int) {
		_ = os.WriteFile(filepath.Join(root, "stat"), []byte(fmt.Sprintf("cpu  %d 0 0 %d 0 0 0 0 0 0\n", total-idle, idle)), 0o644)
		stat := fmt.Sprintf("1746 (firefox-bin) S 920 0 0 0 0 0 0 0 0 0 %d 0 0 0 20 0 1 0 17460 1 1", ticks)
		_ = os.WriteFile(filepath.Join(root, "1746", "stat"), []byte(stat), 0o644)
	}
	m := &Module{proc: root, uid: os.Getuid(), self: 920}
	write(1000, 800, 100)
	m.read()
	write(1200, 900, 150) // 200 tops passés, dont 100 d'attente ; Firefox en a pris 50
	groups, _, cpu, _, _ := m.read()
	if cpu != 50 || groups[0].CPU != 25 {
		t.Fatalf("processeur %v, Firefox %v", cpu, groups[0].CPU)
	}
}

func TestMockEnd(t *testing.T) {
	m := NewMock()
	n := len(m.Snapshot().Groups)
	if _, err := m.End("system"); err == nil {
		t.Fatal("système arrêté")
	}
	if forced, err := m.End("app:mousepad"); err != nil || forced {
		t.Fatalf("Mousepad : %v %v", forced, err)
	}
	if len(m.Snapshot().Groups) != n-1 {
		t.Fatal("ligne toujours là")
	}
	if _, err := m.End("app:mousepad"); err == nil {
		t.Fatal("ligne disparue acceptée")
	}
}
