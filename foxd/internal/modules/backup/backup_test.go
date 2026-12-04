package backup

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"crazyfox/foxd/internal/modules/storage"
)

func TestCleanFolder(t *testing.T) {
	for in, want := range map[string]string{"Sauvegarde CrazyFox (pc)": "Sauvegarde CrazyFox (pc)", "/Sauvegardes/PC salon/": "Sauvegardes/PC salon", "a/./b": "a/b"} {
		if got, err := cleanFolder(in); err != nil || got != want {
			t.Errorf("%q : %q %v", in, got, err)
		}
	}
	// Jamais la racine du disque ni au-dessus.
	for _, in := range []string{"", "/", ".", "..", "../x", "a/../../b", " "} {
		if got, err := cleanFolder(in); err == nil {
			t.Errorf("%q accepté : %q", in, got)
		}
	}
}

func TestArgs(t *testing.T) {
	fat := Args("/home/renard", "/media/renard/DISQUE/Sauvegarde", "exfat", "2026-10-16 15h00", 3, false)
	if !contains(fat, "-rt") || !contains(fat, "--modify-window=2") || contains(fat, "-rlpt") {
		t.Errorf("exFAT : %q", fat)
	}
	ext := Args("/home/renard", "/media/renard/DISQUE/Sauvegarde", "ext4", "x", 0, true)
	if !contains(ext, "-rlpt") || !contains(ext, "--dry-run") || contains(ext, "--backup") {
		t.Errorf("ext4 : %q", ext)
	}
	n := len(fat)
	if fat[n-2] != "/home/renard/" || fat[n-1] != "/media/renard/DISQUE/Sauvegarde/Dossier personnel/" {
		t.Errorf("source et destination : %q", fat[n-2:])
	}
	if !contains(fat, "--backup-dir=/media/renard/DISQUE/Sauvegarde/Versions/2026-10-16 15h00") || !contains(fat, "--exclude=/.cache/") {
		t.Errorf("versions et exclusions : %q", fat)
	}
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func TestParse(t *testing.T) {
	stats := "Number of files: 1,234\nTotal file size: 9,999 bytes\nTotal transferred file size: 3,400,000,512 bytes\n"
	if n := TransferSize(stats); n != 3400000512 {
		t.Errorf("taille : %d", n)
	}
	stderr := `rsync: [receiver] mkstemp "/media/renard/D/Sauvegarde/Dossier personnel/Documents/.Notes: réunion?.txt.Ab12Cd" failed: Invalid argument (22)
rsync: [receiver] mkstemp "/media/renard/D/Sauvegarde/Dossier personnel/Documents/.r\#303\#251union: 16h?.txt.Xy12Zw" failed: Invalid argument (22)
rsync: [receiver] write failed on "/media/renard/D/Sauvegarde/Dossier personnel/Vidéos/film.mkv": File too large (27)
rsync error: some files/attrs were not transferred (see previous errors) (code 23)`
	got := Skipped(stderr, "/home/renard", "/media/renard/D/Sauvegarde")
	want := []string{"Documents/Notes: réunion?.txt", "Documents/réunion: 16h?.txt", "Vidéos/film.mkv"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("non copiés : %q", got)
	}
}

// Sauvegarde réelle (rsync) dans un disque simulé : copie, versions des fichiers modifiés et supprimés,
// dossier voisin jamais touché, refus d'un « Dossier personnel » étranger.
func TestRun(t *testing.T) {
	if _, err := exec.LookPath("rsync"); err != nil {
		t.Skip("rsync absent")
	}
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	write := func(p, s string) {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(home, "Documents/lettre.txt"), "v1")
	write(filepath.Join(home, "Images/photo.jpg"), "photo")
	write(filepath.Join(home, ".cache/gros.bin"), "cache")
	st := storage.New(storage.Paths{Home: home}, nil)
	drives := storage.NewMockDrives(filepath.Join(tmp, "media"))
	st.UseDrives(drives)
	list, _ := st.Drives()
	vol := list[1].Volumes[0] // disque de 1 To simulé (exFAT)
	write(filepath.Join(vol.MountPoint, "Films/a garder.mkv"), "film")

	m := New(filepath.Join(tmp, "backup.json"), home, st, false)
	if _, err := m.SetConfig(Config{VolumeUUID: vol.UUID, Folder: "Sauvegarde CrazyFox (pc)", Keep: 1}); err != nil {
		t.Fatal(err)
	}
	run := func() Result {
		t.Helper()
		if err := m.Run(false); err != nil {
			t.Fatal(err)
		}
		for range 200 {
			if m.State().Running == nil {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		return *m.State().Last
	}
	if r := run(); !r.OK || r.Copied != 2 {
		t.Fatalf("première sauvegarde : %+v", r)
	}
	dest := filepath.Join(vol.MountPoint, "Sauvegarde CrazyFox (pc)")
	if b, _ := os.ReadFile(filepath.Join(dest, "Dossier personnel/Documents/lettre.txt")); string(b) != "v1" {
		t.Fatalf("copie : %q", b)
	}
	if _, err := os.Stat(filepath.Join(dest, "Dossier personnel/.cache")); err == nil {
		t.Fatal("cache copié")
	}
	// Fichier modifié et fichier supprimé : l'ancienne version et le supprimé partent dans Versions.
	time.Sleep(2100 * time.Millisecond) // dates à 2 s près sur FAT/exFAT
	write(filepath.Join(home, "Documents/lettre.txt"), "version 2")
	_ = os.Remove(filepath.Join(home, "Images/photo.jpg"))
	if r := run(); !r.OK {
		t.Fatalf("deuxième sauvegarde : %+v", r)
	}
	if b, _ := os.ReadFile(filepath.Join(dest, "Dossier personnel/Documents/lettre.txt")); string(b) != "version 2" {
		t.Fatalf("mise à jour : %q", b)
	}
	if n, _ := versions(dest); n != 1 {
		t.Fatalf("%d dossiers de versions", n)
	}
	vs, _ := filepath.Glob(filepath.Join(dest, "Versions/*/Documents/lettre.txt"))
	ps, _ := filepath.Glob(filepath.Join(dest, "Versions/*/Images/photo.jpg"))
	if len(vs) != 1 || len(ps) != 1 {
		t.Fatalf("versions : %q %q", vs, ps)
	}
	if b, _ := os.ReadFile(filepath.Join(vol.MountPoint, "Films/a garder.mkv")); string(b) != "film" {
		t.Fatal("dossier voisin touché")
	}
	if err := m.CleanVersions(); err != nil {
		t.Fatal(err)
	}
	if n, _ := versions(dest); n != 0 {
		t.Fatal("versions non vidées")
	}
	// Dossier choisi qui contient déjà un « Dossier personnel » sans la marque de CrazyFox : refusé.
	_ = os.MkdirAll(filepath.Join(vol.MountPoint, "Autre/Dossier personnel"), 0o755)
	if _, err := m.SetConfig(Config{VolumeUUID: vol.UUID, Folder: "Autre"}); err != nil {
		t.Fatal(err)
	}
	if r := run(); r.OK || r.Error != "backup_folder_used" {
		t.Fatalf("dossier étranger : %+v", r)
	}
	entries, _ := os.ReadDir(filepath.Join(vol.MountPoint, "Autre/Dossier personnel"))
	if len(entries) != 0 {
		t.Fatal("dossier étranger modifié")
	}
}

func TestAutoOncePerHour(t *testing.T) {
	m := &Module{cfg: Config{Auto: true, VolumeUUID: "64A1-77F2", Folder: "S"},
		last: &Result{OK: true, Time: time.Now().Add(-10 * time.Minute).UnixMilli()}}
	list := []storage.Drive{{Volumes: []storage.Volume{{UUID: "64A1-77F2"}}}}
	m.maybeAuto(list) // dernière sauvegarde il y a 10 min : rien
	if m.running != nil {
		t.Fatal("sauvegarde relancée trop tôt")
	}
}

func TestPruneVersions(t *testing.T) {
	dest := t.TempDir()
	for _, d := range []string{"2026-10-01 10h00", "2026-10-08 10h00", "2026-10-15 10h00", "2026-10-16 09h30"} {
		_ = os.MkdirAll(filepath.Join(dest, versionsDir, d), 0o755)
	}
	pruneVersions(dest, 3)
	if n, oldest := versions(dest); n != 3 || oldest != "2026-10-08 10h00" {
		t.Fatalf("3 gardées : %d, la plus ancienne %q", n, oldest)
	}
	pruneVersions(dest, 0)
	if n, _ := versions(dest); n != 0 {
		t.Fatalf("aucune gardée : %d", n)
	}
}

func TestNoLinks(t *testing.T) {
	mp := t.TempDir()
	home := t.TempDir()
	os.MkdirAll(filepath.Join(mp, "Sauvegarde", "Dossier personnel"), 0o755)
	if err := noLinks(mp, filepath.Join(mp, "Sauvegarde", "Dossier personnel")); err != nil {
		t.Fatalf("vrais dossiers refusés : %v", err)
	}
	if err := noLinks(mp, filepath.Join(mp, "Sauvegarde", "Versions")); err != nil {
		t.Fatalf("dossier absent refusé : %v", err)
	}
	// Clé piégée : « Versions » mène au dossier personnel, ou le dossier de sauvegarde lui-même.
	os.Symlink(home, filepath.Join(mp, "Sauvegarde", "Versions"))
	os.Symlink(home, filepath.Join(mp, "Piège"))
	for _, p := range []string{filepath.Join(mp, "Sauvegarde", "Versions"), filepath.Join(mp, "Piège", "Versions"), filepath.Join(mp, "..")} {
		if noLinks(mp, p) == nil {
			t.Errorf("%s accepté", p)
		}
	}
	// pruneVersions ne suit pas le lien : le dossier personnel reste intact.
	os.MkdirAll(filepath.Join(home, "Documents"), 0o755)
	pruneVersions(filepath.Join(mp, "Sauvegarde"), 0)
	if _, err := os.Stat(filepath.Join(home, "Documents")); err != nil {
		t.Fatal("pruneVersions a suivi le lien")
	}
}

func TestCheckKey(t *testing.T) {
	dest := t.TempDir()
	m := &Module{path: filepath.Join(t.TempDir(), "backup.json")}
	m.cfg = Config{VolumeUUID: "AAAA", Folder: "Sauvegarde"}
	os.WriteFile(filepath.Join(dest, marker), []byte("Sauvegarde faite par CrazyFox.\n"), 0o644)
	if err := m.checkKey(dest, m.cfg); err != nil || len(m.cfg.KeyID) != 32 {
		t.Fatalf("premier passage : %v %q", err, m.cfg.KeyID)
	}
	b, _ := os.ReadFile(filepath.Join(dest, marker))
	if markerID(b) != m.cfg.KeyID {
		t.Fatalf("marque : %q", b)
	}
	if err := m.checkKey(dest, m.cfg); err != nil {
		t.Fatalf("même disque refusé : %v", err)
	}
	// Clone : même UUID, marque d'un autre disque (ou sans identifiant).
	os.WriteFile(filepath.Join(dest, marker), []byte("id=autre\n"), 0o644)
	if m.checkKey(dest, m.cfg) == nil {
		t.Fatal("disque cloné accepté")
	}
	os.Remove(filepath.Join(dest, marker))
	os.Symlink("/etc/passwd", filepath.Join(dest, marker))
	if m.checkKey(dest, m.cfg) == nil {
		t.Fatal("marque en lien acceptée")
	}
}
