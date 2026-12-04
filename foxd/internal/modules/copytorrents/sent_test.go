package copytorrents

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Registre des envois, avec le vrai rsync et la commande du PC de destination : un fichier envoyé puis
// renommé ou déplacé là-bas n'est plus proposé ; un fichier renommé là-bas avant le registre est reconnu
// à sa taille, jamais envoyé par la copie automatique, et s'inscrit à la demande.
func TestSentRegistry(t *testing.T) {
	for _, exe := range []string{"rsync", "rrsync", "python3"} {
		if !inPath(exe) {
			t.Skip(exe + " absent")
		}
	}
	if _, err := os.Stat("/usr/bin/rrsync"); err != nil {
		t.Skip("/usr/bin/rrsync absent")
	}
	old := minMatch
	minMatch = 1
	t.Cleanup(func() { minMatch = old })
	root := t.TempDir()
	src, dst, bin := filepath.Join(root, "src"), filepath.Join(root, "dst"), filepath.Join(root, "bin")
	os.MkdirAll(bin, 0o755)
	fakeSSH(t, bin, dst)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	put := func(dir, rel, data string) {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, rel)), 0o755)
		os.WriteFile(filepath.Join(dir, rel), []byte(data), 0o644)
	}
	move := func(from, to string) {
		os.MkdirAll(filepath.Dir(filepath.Join(dst, to)), 0o755)
		if err := os.Rename(filepath.Join(dst, from), filepath.Join(dst, to)); err != nil {
			t.Fatal(err)
		}
	}
	put(src, "FILMS/A.mkv", "aaaaaaaa")
	put(src, "SERIES/S/E01.mkv", "e1e1e1")
	put(src, "FILMS/Deja.mkv", "dd")
	put(src, "FILMS/Vieux.mkv", "VVVVV")
	put(dst, "FILMS/Deja.mkv", "dd")
	put(dst, "FILMS/Vieux (1990)/Vieux (1990).mkv", "vvvvv") // renommé là-bas avant le registre
	p := Paths{Home: root, Config: filepath.Join(root, "c.json"), KnownHosts: filepath.Join(root, "kh"),
		Key: filepath.Join(root, "key"), Sent: filepath.Join(root, "sent.json")}
	os.WriteFile(p.KnownHosts, []byte("127.0.0.1 "+pub[:strings.LastIndex(pub, " ")]+"\n"), 0o600)
	m := New(p, nil, false)
	m.cfg = Config{Source: src, Host: "127.0.0.1", User: "renard", Dest: dst}
	ctx := context.Background()
	list := func() map[string]string {
		t.Helper()
		plan, err := m.plan(ctx, true)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, f := range plan.Files {
			got[f.Path] = f.Found
		}
		return got
	}
	same := func(step string, got, want map[string]string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s : %v, attendu %v", step, got, want)
		}
		for k, v := range want {
			if g, ok := got[k]; !ok || g != v {
				t.Fatalf("%s : %v, attendu %v", step, got, want)
			}
		}
	}
	same("début", list(), map[string]string{"FILMS/A.mkv": "", "SERIES/S/E01.mkv": "", "FILMS/Vieux.mkv": "FILMS/Vieux (1990)/Vieux (1990).mkv"})

	// Déjà là-bas au premier relevé : inscrit, plus proposé une fois renommé.
	move("FILMS/Deja.mkv", "FILMS/Deja (2020)/Deja (2020).mkv")
	same("Deja renommé", list(), map[string]string{"FILMS/A.mkv": "", "SERIES/S/E01.mkv": "", "FILMS/Vieux.mkv": "FILMS/Vieux (1990)/Vieux (1990).mkv"})

	// Copie automatique : tout sauf le fichier sans doute déjà là-bas.
	if r := m.copy(ctx, m.cfg, nil); !r.OK || r.Copied != 2 {
		t.Fatalf("copie : %+v", r)
	}
	if _, err := os.Stat(filepath.Join(dst, "FILMS/Vieux.mkv")); err == nil {
		t.Fatal("Vieux.mkv envoyé en double")
	}
	move("SERIES/S/E01.mkv", "SERIES/S/Saison 1/S - S01E01.mkv")
	move("FILMS/A.mkv", "FILMS/A (2001).mkv")
	same("après la copie et les renommages", list(), map[string]string{"FILMS/Vieux.mkv": "FILMS/Vieux (1990)/Vieux (1990).mkv"})

	// « Déjà là-bas » : inscrit à la demande ; chemins hors du dossier refusés.
	for _, bad := range []string{"../x", "/etc/passwd", "FILMS/../../x", ""} {
		if m.markSent([]string{bad}) == nil {
			t.Errorf("chemin accepté : %q", bad)
		}
	}
	if err := m.markSent([]string{"FILMS/Vieux.mkv", "FILMS/absent.mkv"}); err != nil {
		t.Fatal(err)
	}
	same("après « déjà là-bas »", list(), map[string]string{})

	// Retéléchargé avec une autre taille : proposé de nouveau. Fichier disparu d'ici : retiré du registre.
	put(src, "FILMS/A.mkv", "AAAAAAAAAAAA")
	os.Remove(filepath.Join(src, "SERIES/S/E01.mkv"))
	same("autre taille", list(), map[string]string{"FILMS/A.mkv": ""})
	reg := m.sentFor(m.cfg)
	keys := []string{}
	for k := range reg {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	if !slices.Equal(keys, []string{"FILMS/A.mkv", "FILMS/Deja.mkv", "FILMS/Vieux.mkv"}) {
		t.Errorf("registre : %v", reg)
	}

	// Autre PC de destination : registre à part.
	m.cfg.Host = "127.0.0.2"
	if len(m.sentFor(m.cfg)) != 0 {
		t.Error("registre partagé entre deux PC de destination")
	}
}
