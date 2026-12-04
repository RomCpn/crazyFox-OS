package copytorrents

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCleanName(t *testing.T) {
	c := Config{}
	for in, want := range map[string]string{
		"[ www.Torrent911.io ] Les.Renards.2023.mkv": "Les.Renards.2023.mkv",
		"[OxTorrent.com] - Le Film (2024).mkv":       "Le Film (2024).mkv",
		"[ www.cpasbien.ws ]_Film.mkv":               "Film.mkv",
		"Le.Film.2024 [ yggtorrent.top ].mkv":        "Le.Film.2024.mkv",
		"Le.Film.2024.[site.com].mkv":                "Le.Film.2024.mkv",
		"[ OxTorrent.com ] Renards S01":              "Renards S01",
		"Renards.S01E02 [FRENCH].mkv":                "Renards.S01E02 [FRENCH].mkv", // pas un site
		"[FRENCH.HDTV] Film.mkv":                     "[FRENCH.HDTV] Film.mkv",
		"...And Justice.mkv":                         "...And Justice.mkv", // rien retiré : nom intact
		"[ site.com ]":                               "[ site.com ]",       // vide sinon
		"[ site.com ] .mkv":                          "[ site.com ] .mkv",  // caché sinon
		"[ site.com ] Up.mkv":                        "Up.mkv",
	} {
		if got := cleanName(in, c); got != want {
			t.Errorf("%q : %q, attendu %q", in, got, want)
		}
	}
	c = Config{Keep: []string{"[ site.com ]"}, Rules: []Rule{{From: "FRENCH.", To: ""}, {From: "_", To: " "}}}
	if got := cleanName("[ site.com ] Film.FRENCH.1080p_x264.mkv", c); got != "[ site.com ] Film.1080p x264.mkv" {
		t.Errorf("règles et étiquette gardée : %q", got)
	}
	if got := CleanPath("SERIES/[ a.com ] Renards S01/[ a.com ] Renards.S01E01.mkv", Config{}); got != "SERIES/Renards S01/Renards.S01E01.mkv" {
		t.Errorf("chemin : %q", got)
	}
}

func TestTags(t *testing.T) {
	got := Tags([]string{"FILMS/[ b.com ] x.mkv", "SERIES/[ a.io ] S/[ a.io ] e.mkv", "FILMS/[FRENCH] y.mkv"})
	if !slices.Equal(got, []string{"[ a.io ]", "[ b.com ]"}) {
		t.Errorf("%q", got)
	}
}

func TestValidNames(t *testing.T) {
	src := Config{Source: "/home/renard/T"}
	for _, c := range []Config{
		{Source: src.Source, Rules: []Rule{{From: "", To: "x"}}},
		{Source: src.Source, Rules: []Rule{{From: "a", To: "b/c"}}},
		{Source: src.Source, Rules: []Rule{{From: "a/", To: ""}}},
		{Source: src.Source, Keep: []string{"a\nb"}},
	} {
		if c.Validate("/home/renard") == nil {
			t.Errorf("accepté : %+v", c)
		}
	}
	ok := Config{Source: src.Source, Rules: []Rule{{From: "[ x.com ]", To: ""}}, Keep: []string{"[ y.org ]"}}
	if err := ok.Validate("/home/renard"); err != nil {
		t.Error(err)
	}
}

// Nom nettoyé jamais à la place d'un autre fichier de la liste ; choix : chemins inconnus ignorés, nom
// d'origine si « nettoyer » est décoché.
func TestWithCleanChoose(t *testing.T) {
	files := withClean([]File{{Path: "F/[ a.com ] x.mkv", Size: 1}, {Path: "F/x.mkv", Size: 2}, {Path: "F/[ b.com ] y.mkv", Size: 3}}, Config{})
	if files[0].Clean != "" || files[1].Clean != "" || files[2].Clean != "F/y.mkv" {
		t.Errorf("%+v", files)
	}
	p := choose(newPlan(files), []Pick{{Path: "F/[ b.com ] y.mkv", Clean: false}, {Path: "F/x.mkv", Clean: true}, {Path: "/etc/passwd", Clean: true}})
	if len(p.Files) != 2 || p.Bytes != 5 || p.Files[1].Clean != "" {
		t.Errorf("%+v", p)
	}
	if all := choose(newPlan(files), nil); len(all.Files) != 3 || all.Files[2].Clean != "F/y.mkv" {
		t.Errorf("sans choix : %+v", all)
	}
}

// Dossier d'envoi : liens physiques sous le nom à l'arrivée, fichier d'origine intact, rien de supprimé
// à part le dossier d'envoi ; restes d'un arrêt brutal retirés.
func TestStage(t *testing.T) {
	src := t.TempDir()
	orig := filepath.Join(src, "F", "[ a.com ] x.mkv")
	os.MkdirAll(filepath.Dir(orig), 0o755)
	os.WriteFile(orig, []byte("film"), 0o644)
	st, err := newStage(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.add(src, "F/[ a.com ] x.mkv", "F/x.mkv"); err != nil {
		t.Fatal(err)
	}
	a, _ := os.Stat(orig)
	b, err := os.Lstat(filepath.Join(st.dir, "F/x.mkv"))
	if err != nil || !os.SameFile(a, b) || st.symlink || len(st.args()) != 0 {
		t.Errorf("lien physique attendu : %v", err)
	}
	if filepath.Base(st.dir)[0] != '.' {
		t.Error("dossier d'envoi visible : il serait copié et listé")
	}
	st.remove()
	if _, err := os.Stat(orig); err != nil {
		t.Error("fichier d'origine supprimé")
	}
	os.Mkdir(filepath.Join(src, stagePrefix+"reste"), 0o755)
	removeStages(src)
	if left, _ := filepath.Glob(filepath.Join(src, stagePrefix+"*")); len(left) != 0 {
		t.Errorf("restes : %v", left)
	}
}

// Liste et copie avec le vrai rsync derrière crazyfox-to-pc et le vrai rrsync (faux ssh qui les lance ici) : noms nettoyés à
// l'arrivée, fichier décoché gardé, fichier déjà là-bas sous son nom d'origine pas renvoyé, originaux
// intacts puis supprimés après vérification.
func TestCopyThroughRrsync(t *testing.T) {
	for _, exe := range []string{"rsync", "rrsync", "ssh-keygen", "python3"} {
		if !inPath(exe) {
			t.Skip(exe + " absent")
		}
	}
	if _, err := os.Stat("/usr/bin/rrsync"); err != nil {
		t.Skip("/usr/bin/rrsync absent")
	}
	root := t.TempDir()
	src, dst, bin := filepath.Join(root, "src"), filepath.Join(root, "dst"), filepath.Join(root, "bin")
	os.MkdirAll(bin, 0o755)
	fakeSSH(t, bin, dst)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	put := func(dir, rel, data string) {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, rel)), 0o755)
		os.WriteFile(filepath.Join(dir, rel), []byte(data), 0o644)
	}
	put(src, "FILMS/[ www.site.com ] Film.A.mkv", "aaaa")
	put(src, "FILMS/[ www.site.com ] Film.B é.mkv", "bb") // accent : rsync -8, sinon \#303\#251
	put(src, "FILMS/[ www.site.com ] Deja.mkv", "dd")
	put(src, "SERIES/[ a.io ] Serie S01/E01.mkv", "e1")
	put(src, "FILMS/en-cours.mkv.!qB", "x")
	put(dst, "FILMS/[ www.site.com ] Deja.mkv", "dd")
	p := Paths{Home: root, Config: filepath.Join(root, "c.json"), KnownHosts: filepath.Join(root, "kh"), Key: filepath.Join(root, "key")}
	os.WriteFile(p.KnownHosts, []byte("127.0.0.1 "+pub[:strings.LastIndex(pub, " ")]+"\n"), 0o600)
	m := New(p, nil, false)
	m.cfg = Config{Source: src, Host: "127.0.0.1", User: "renard", Dest: dst}
	ctx := context.Background()
	plan, err := m.plan(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, f := range plan.Files {
		got[f.Path] = f.Clean
	}
	want := map[string]string{"FILMS/[ www.site.com ] Film.A.mkv": "FILMS/Film.A.mkv", "FILMS/[ www.site.com ] Film.B é.mkv": "FILMS/Film.B é.mkv",
		"SERIES/[ a.io ] Serie S01/E01.mkv": "SERIES/Serie S01/E01.mkv"}
	if !maps.Equal(got, want) {
		t.Fatalf("liste : %v", got)
	}
	r := m.copy(ctx, m.cfg, []Pick{{Path: "FILMS/[ www.site.com ] Film.A.mkv", Clean: true}, {Path: "SERIES/[ a.io ] Serie S01/E01.mkv", Clean: false}})
	if !r.OK || r.Copied != 2 {
		t.Fatalf("copie : %+v", r)
	}
	for rel, present := range map[string]bool{"FILMS/Film.A.mkv": true, "SERIES/[ a.io ] Serie S01/E01.mkv": true,
		"FILMS/Film.B é.mkv": false, "FILMS/[ www.site.com ] Film.B é.mkv": false, "FILMS/en-cours.mkv.!qB": false} {
		if _, err := os.Stat(filepath.Join(dst, rel)); (err == nil) != present {
			t.Errorf("là-bas, %s : présent=%v", rel, err == nil)
		}
	}
	if _, err := os.Stat(filepath.Join(src, "FILMS/[ www.site.com ] Film.A.mkv")); err != nil {
		t.Error("original renommé ou supprimé ici")
	}
	if left, _ := filepath.Glob(filepath.Join(src, stagePrefix+"*")); len(left) != 0 {
		t.Errorf("dossier d'envoi laissé : %v", left)
	}
	// Déjà envoyé nettoyé : plus dans la liste.
	plan, _ = m.plan(ctx, false)
	if len(plan.Files) != 1 || plan.Files[0].Path != "FILMS/[ www.site.com ] Film.B é.mkv" {
		t.Errorf("liste après copie : %+v", plan.Files)
	}
	// Suppression : ce qui est vérifié là-bas, sous l'un ou l'autre nom.
	m.cfg.DeleteAfter = true
	r = m.copy(ctx, m.cfg, nil)
	if !r.OK || r.Copied != 1 || r.Deleted != 4 {
		t.Errorf("copie et suppression : %+v", r)
	}
	if entries, _ := os.ReadDir(filepath.Join(src, "FILMS")); len(entries) != 1 { // le .!qB
		t.Errorf("reste ici : %v", entries)
	}
}
