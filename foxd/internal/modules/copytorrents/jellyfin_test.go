package copytorrents

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// writeScript : la commande crazyfox-to-pc du PC de destination, écrite dans dir.
func writeScript(t *testing.T, dir string) string {
	t.Helper()
	p := filepath.Join(dir, "crazyfox-to-pc")
	if err := os.WriteFile(p, []byte(strings.Join(remoteScript, "\n")+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// fakeSSH : faux ssh dans bin, qui lance crazyfox-to-pc sur dst ici, comme le ferait la ligne de la clé.
func fakeSSH(t *testing.T, bin, dst string) {
	t.Helper()
	script := writeScript(t, bin)
	os.WriteFile(filepath.Join(bin, "ssh"), []byte(`#!/bin/sh
while [ $# -gt 0 ]; do case "$1" in rsync|crazyfox-*) break ;; esac; shift; done
SSH_ORIGINAL_COMMAND="$*" exec python3 -I `+script+` "`+dst+`"
`), 0o755)
}

func needPython(t *testing.T) {
	if !inPath("python3") {
		t.Skip("python3 absent")
	}
}

func runScript(t *testing.T, script, dst, command string, stdin []byte) ([]string, int) {
	t.Helper()
	cmd := exec.Command("python3", "-I", script, dst)
	cmd.Env = append(os.Environ(), "SSH_ORIGINAL_COMMAND="+command)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	out, err := cmd.Output()
	f := strings.Split(string(out), "\x00")
	if len(f) > 0 && f[len(f)-1] == "" {
		f = f[:len(f)-1]
	}
	if err == nil {
		return f, 0
	}
	return f, exitCode(err)
}

// La commande du PC de destination : liste sans fichiers cachés ni liens, renommages sûrs seulement,
// toute autre commande refusée.
func TestRemoteScript(t *testing.T) {
	needPython(t)
	root := t.TempDir()
	script := writeScript(t, root)
	dst := filepath.Join(root, "media")
	outside := filepath.Join(root, "dehors")
	for _, f := range []string{"FILMS/a.mkv", "FILMS/b.mkv", "FILMS/.cache/x", "SERIES/S/e.mkv", ".essai"} {
		os.MkdirAll(filepath.Dir(filepath.Join(dst, f)), 0o755)
		os.WriteFile(filepath.Join(dst, f), []byte("abc"), 0o644)
	}
	os.MkdirAll(outside, 0o755)
	os.WriteFile(filepath.Join(outside, "secret.mkv"), []byte("x"), 0o644)
	os.Symlink(outside, filepath.Join(dst, "FILMS/lien"))

	got, code := runScript(t, script, dst, "crazyfox-list", nil)
	if code != 0 || len(got) == 0 || got[0] != remoteVersion {
		t.Fatalf("liste : %d %q", code, got)
	}
	entries, _ := parseEntries(got[1:])
	paths := []string{}
	for _, e := range entries {
		paths = append(paths, e.Path)
	}
	if !slices.Equal(paths, []string{"FILMS", "FILMS/a.mkv", "FILMS/b.mkv", "SERIES", "SERIES/S", "SERIES/S/e.mkv"}) {
		t.Errorf("liste : %v", paths)
	}
	if entries[1].Size != 3 || !entries[0].Dir {
		t.Errorf("tailles et dossiers : %+v", entries[:2])
	}

	in := strings.Join([]string{
		"FILMS/a.mkv", "A.mkv", // ok
		"FILMS/b.mkv", "A.mkv", // déjà pris
		"FILMS/zz.mkv", "z.mkv", // absent
		"FILMS/../FILMS/A.mkv", "c.mkv", // « .. »
		"FILMS/A.mkv", "../c.mkv", // « / » dans le nom
		"FILMS/A.mkv", ".cache", // caché
		"FILMS", "MOVIES", // bibliothèque
		"FILMS/lien/secret.mkv", "s.mkv", // par un lien symbolique
		"FILMS/lien", "l", // le lien lui-même
		"SERIES/S", "Série", // dossier
		"/etc/passwd", "x", // absolu
	}, "\x00") + "\x00"
	got, code = runScript(t, script, dst, "crazyfox-rename", []byte(in))
	want := []string{remoteVersion, "ok", "exists", "missing", "bad", "bad", "bad", "bad", "bad", "bad", "ok", "bad"}
	if code != 0 || !slices.Equal(got, want) {
		t.Errorf("renommages : %d %q", code, got)
	}
	for _, f := range []string{"FILMS/A.mkv", "FILMS/b.mkv", "SERIES/Série/e.mkv", "../dehors/secret.mkv"} {
		if _, err := os.Stat(filepath.Join(dst, f)); err != nil {
			t.Errorf("%s absent", f)
		}
	}

	if got, code := runScript(t, script, dst, "rm -rf /", nil); code != 2 || len(got) != 0 {
		t.Errorf("commande libre : %d %q", code, got)
	}
}

func issueMap(r Report) map[string]Issue {
	out := map[string]Issue{}
	for _, is := range r.Issues {
		out[is.Path] = is
	}
	return out
}

func TestAudit(t *testing.T) {
	entries := mockLibrary()
	entries = append(entries,
		Entry{Path: "FILMS/Film (2010)"}, // fichier sans extension : ignoré
		Entry{Path: "FILMS/[ a.com ] Deja.mkv"}, Entry{Path: "FILMS/Deja.mkv"},
		Entry{Path: "FILMS/Bad\xffName.mkv"},
		Entry{Path: "DOCUMENTAIRES/1280x720 - Le blob  ARTE.mp4"}, Entry{Path: "DOCUMENTAIRES/Zapping  2004.avi"},
		Entry{Path: "FILMS/Extras", Dir: true}, Entry{Path: "FILMS/Extras/Making of.mkv"},
	)
	r := Audit(entries, Config{Kinds: map[string]string{"DOCUMENTAIRES": KindMovies}})
	libs := map[string]Library{}
	for _, l := range r.Libraries {
		libs[l.Name] = l
	}
	if libs["FILMS"].Kind != KindMovies || libs["SERIES"].Kind != KindShows || libs["FILMS ANIMATION"].Kind != KindMovies ||
		!libs["FILMS"].Guessed || libs["DOCUMENTAIRES"].Guessed || libs["DOCUMENTAIRES"].Kind != KindMovies {
		t.Errorf("bibliothèques : %+v", r.Libraries)
	}
	got := issueMap(r)
	want := map[string]Issue{
		"FILMS/Le Grand Voyage (2024)/sous-titres.fr.srt":                       {Name: "Le Grand Voyage (2024).fr.srt", Codes: []string{PbSub}},
		"FILMS/[ www.Torrent911.io ] Les.Renards.du.Nord.2023.FRENCH.1080p.mkv": {Name: "Les.Renards.du.Nord.2023.FRENCH.1080p.mkv", Codes: []string{PbClean}},
		"FILMS/Mission: Lune.mkv":                                               {Name: "Mission - Lune.mkv", Codes: []string{PbChars, PbYear}},
		"FILMS/La Forêt.mkv":                                                    {Codes: []string{PbYear}},
		"FILMS/Renards.S01E03.mkv":                                              {Codes: []string{PbEpInMovie}},
		"FILMS/Gros Fichier.mkv.!qB":                                            {Codes: []string{PbPartial}},
		"FILMS/[ a.com ] Deja.mkv":                                              {Codes: []string{PbClean, PbTaken, PbYear}},
		"FILMS/Deja.mkv":                                                        {Codes: []string{PbYear}},
		"FILMS/Bad\xffName.mkv":                                                 {Codes: []string{PbEncoding}},
		"SERIES/[ OxTorrent.com ] Renards S01":                                  {Name: "Renards S01", Codes: []string{PbClean, PbSeason}},
		"SERIES/Les Terriers/Saison 1/Bonus making of.mkv":                      {Codes: []string{PbEpisode}},
		"SERIES/Les Terriers.S02E01.mkv":                                        {Codes: []string{PbLoose}},
		"DOCUMENTAIRES/La vie des renards ?.mp4":                                {Name: "La vie des renards.mp4", Codes: []string{PbChars, PbYear}},
		"DOCUMENTAIRES/1280x720 - Le blob  ARTE.mp4":                            {Name: "Le blob  ARTE.mp4", Codes: []string{PbRes, PbYear}},
	}
	for p, w := range want {
		g, ok := got[p]
		if !ok {
			t.Errorf("%s : rien signalé", p)
			continue
		}
		if g.Name != w.Name || !slices.Equal(g.Codes, w.Codes) {
			t.Errorf("%s : %q %v, attendu %q %v", p, g.Name, g.Codes, w.Name, w.Codes)
		}
	}
	for p := range got {
		if _, ok := want[p]; !ok {
			t.Errorf("%s : signalé à tort %v", p, got[p].Codes)
		}
	}
	// Seules les corrections du bilan passent, des plus profondes aux moins profondes.
	order := renameOrder(&r, []Rename{
		{Path: "SERIES/[ OxTorrent.com ] Renards S01", Name: "Renards S01"},
		{Path: "FILMS/Le Grand Voyage (2024)/sous-titres.fr.srt", Name: "Le Grand Voyage (2024).fr.srt"},
		{Path: "FILMS/La Forêt.mkv", Name: "x.mkv"},                         // aucune correction proposée
		{Path: "FILMS/Mission: Lune.mkv", Name: "../../etc/x"},              // autre nom que celui proposé
		{Path: "SERIES/[ OxTorrent.com ] Renards S01", Name: "Renards S01"}, // en double
	})
	if len(order) != 2 || order[0].Path != "FILMS/Le Grand Voyage (2024)/sous-titres.fr.srt" {
		t.Errorf("ordre : %+v", order)
	}
}

func TestSeries(t *testing.T) {
	for in, want := range map[string]string{
		"[LapouX].Monster.01.-.Herr.Doktor.Tenma.mkv": "Monster.01.-.Herr.Doktor.Tenma.mkv",
		"[Elecman] Ajin S1 [BDRIP]":                   "Ajin S1 [BDRIP]",
		"[1080p].mkv":                                 "[1080p].mkv", // plus qu'une extension
		"Film [YTS].mkv":                              "Film [YTS].mkv",
	} {
		if got := fixGroup(in); got != want {
			t.Errorf("équipe %q : %q, attendu %q", in, got, want)
		}
	}
	for in, want := range map[string]int{"Saison 1": 1, "Season 02": 2, "Ajin S1 [BDRIP]": 1, "Dark.S03.MULTi.1080p": 3,
		"American Dad - S12 (2015)": 12, "Specials": 0, "Monster 01-34": -1, "Koma Theater": -1, "Fallout": -1} {
		if got := seasonOf(in); got != want {
			t.Errorf("saison %q : %d, attendu %d", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"Monster.01.-.Herr.Doktor.Tenma.-.DVDRip.mkv": "Monster.S01E01.-.Herr.Doktor.Tenma.-.DVDRip.mkv",
		"Shaun 01.avi":                                         "Shaun S01E01.avi",
		"Afro.Samurai.05.dvdrip.fr.avi":                        "Afro.Samurai.S01E05.dvdrip.fr.avi",
		"Renards Episode 12.mkv":                               "Renards S01E12.mkv",
		"Berserk.Partie.1.2012.mkv":                            "",
		"Lascars - Carotte.avi":                                "",
		"Show.WEB.DDP5.1.x264.mkv":                             "",
		"Film.AAC.2.0.mkv":                                     "",
		"Cyber City Oedo 808 - 03 - Virus.mkv":                 "Cyber City Oedo 808 - S01E03 - Virus.mkv",
		"SHAUN.LE.MOUTON.2006.S03.EP14.TRUEFRENCH.mkv":         "SHAUN.LE.MOUTON.2006.S03E14.TRUEFRENCH.mkv",
		"Tu mourras moins bête - 28 jours plus tard  ARTE.mp4": "",
		"Les 3 petits cochons.mkv":                             "",
		"Shaun 12 [VF].avi":                                    "Shaun S01E12 [VF].avi",
	} {
		if got := epNumName(in, 1, "Cyber City OEDO 808"); got != want {
			t.Errorf("épisode %q : %q, attendu %q", in, got, want)
		}
	}
	r := Audit([]Entry{
		{Path: "SERIES", Dir: true}, {Path: "SERIES/Monster", Dir: true},
		{Path: "SERIES/Monster/Monster 01-34", Dir: true},
		{Path: "SERIES/Monster/Monster 01-34/[LapouX].Monster.01.-.Herr.mkv"},
		{Path: "SERIES/Monster/Monster 35-74", Dir: true},
		{Path: "SERIES/Monster/Monster 35-74/[LapouX].Monster.35.-.Le.Hero.mkv"},
		{Path: "SERIES/Dark", Dir: true}, {Path: "SERIES/Dark/Dark.S02.MULTi", Dir: true},
		{Path: "SERIES/Dark/Dark.S02.MULTi/Dark 03.mkv"},
		{Path: "SERIES/Dark/Bonus", Dir: true}, {Path: "SERIES/Dark/Bonus/Making of 1.mkv"},
	}, Config{})
	got := issueMap(r)
	for p, w := range map[string]Issue{
		"SERIES/Monster/Monster 01-34/[LapouX].Monster.01.-.Herr.mkv":    {Name: "Monster.S01E01.-.Herr.mkv", Codes: []string{PbGroup, PbEpNum}},
		"SERIES/Monster/Monster 35-74/[LapouX].Monster.35.-.Le.Hero.mkv": {Name: "Monster.S01E35.-.Le.Hero.mkv", Codes: []string{PbGroup, PbEpNum}},
		"SERIES/Monster/Monster 01-34":                                   {Codes: []string{PbSeasonDir}},
		"SERIES/Monster/Monster 35-74":                                   {Codes: []string{PbSeasonDir}},
		"SERIES/Dark/Dark.S02.MULTi/Dark 03.mkv":                         {Name: "Dark S02E03.mkv", Codes: []string{PbEpNum}},
	} {
		g := got[p]
		if g.Name != w.Name || !slices.Equal(g.Codes, w.Codes) {
			t.Errorf("%s : %q %v, attendu %q %v", p, g.Name, g.Codes, w.Name, w.Codes)
		}
	}
	if len(got) != 5 {
		t.Errorf("signalés : %v", got)
	}
}

func TestFixAndSub(t *testing.T) {
	for in, want := range map[string]string{
		"1280x720 - Tu mourras moins bête - Le blob  ARTE.mp4": "Tu mourras moins bête - Le blob  ARTE.mp4",
		"1080p.Film.2010.mkv": "Film.2010.mkv",
		"Film.2010.1080p.mkv": "Film.2010.1080p.mkv", // seulement en tête
		"1984 (1984).mkv":     "1984 (1984).mkv",
		"1280x720.mkv":        "1280x720.mkv",
	} {
		if got := fixRes(in); got != want {
			t.Errorf("définition %q : %q, attendu %q", in, got, want)
		}
	}
	if got := cleanName("It.2017.720p.BluRay.x264.[YTS.MX]-French.srt", Config{}); got != "It.2017.720p.BluRay.x264-French.srt" {
		t.Errorf("étiquette avant un tiret : %q", got)
	}
	if got := cleanName("Sita.2008.XviD-PROD.[www.FilmsBT.com]", Config{}); got != "Sita.2008.XviD-PROD" {
		t.Errorf("étiquette en fin de dossier : %q", got)
	}
	for in, want := range map[string]string{
		"Film: Le Retour.mkv": "Film - Le Retour.mkv",
		"Quoi ?.mkv":          "Quoi.mkv",
		"Nom .mkv":            "Nom .mkv", // sans effet sur Jellyfin : laissé
		"Zapping  2004.avi":   "Zapping  2004.avi",
		"George & A.J..mp4":   "George & A.J..mp4",
		"Lune ?.mkv":          "Lune.mkv",
		"a|b.mkv":             "a-b.mkv",
		`"Cité".mkv`:          "'Cité'.mkv",
		"?.mkv":               "?.mkv", // plus qu'une extension : gardé
		"Normal (2010).mkv":   "Normal (2010).mkv",
	} {
		if got := fixChars(in, false); got != want {
			t.Errorf("%q : %q, attendu %q", in, got, want)
		}
	}
	if got := fixChars("Dossier. ", true); got != "Dossier" {
		t.Errorf("dossier : %q", got)
	}
	for in, want := range map[string]string{
		"x.fr.srt":                       "V (2010).fr.srt",
		"x.fr.forced.srt":                "V (2010).fr.forced.srt",
		"Film.FRENCH.ass":                "V (2010).fr.ass",
		"escape room-French.srt":         "V (2010).fr.srt",
		"The Man from Earth-French2.srt": "V (2010).fr.srt",
		"Rock-HANDJOB_Fra.srt":           "V (2010).fr.srt",
		"rock_and_rule_FR.srt":           "V (2010).fr.srt",
		"grizzly.man.eng.srt":            "V (2010).en.srt",
		// Langue inconnue : pas de correction (elle serait perdue).
		"x.1080p.srt":               "",
		"sans-langue.srt":           "",
		"Justin.MP3-RARBG.srt":      "",
		"south park.srt":            "",
		"Princes et Princesses.srt": "",
	} {
		if got := subName(in, "V (2010).mkv"); got != want {
			t.Errorf("%q : %q, attendu %q", in, got, want)
		}
	}
}

// Vérification et renommage de bout en bout, par le faux ssh et le vrai script.
func TestAuditRenameThroughScript(t *testing.T) {
	needPython(t)
	root := t.TempDir()
	dst, bin := filepath.Join(root, "dst"), filepath.Join(root, "bin")
	os.MkdirAll(bin, 0o755)
	fakeSSH(t, bin, dst)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	for _, f := range []string{"SERIES/[ a.io ] Renards S01/[ a.io ] Renards.S01E01.mkv", "FILMS/Film: Suite (2010).mkv", "FILMS/Film - Suite (2010).mkv"} {
		os.MkdirAll(filepath.Dir(filepath.Join(dst, f)), 0o755)
		os.WriteFile(filepath.Join(dst, f), []byte("x"), 0o644)
	}
	p := Paths{Home: root, Config: filepath.Join(root, "c.json"), KnownHosts: filepath.Join(root, "kh"), Key: filepath.Join(root, "key")}
	os.WriteFile(p.KnownHosts, []byte("127.0.0.1 "+pub[:strings.LastIndex(pub, " ")]+"\n"), 0o600)
	m := New(p, nil, false)
	m.cfg = Config{Source: root, Host: "127.0.0.1", User: "renard", Dest: dst}
	if !m.tools() {
		t.Skip("rsync ou ssh-keygen absent")
	}
	ctx := context.Background()
	if _, err := m.Rename(ctx, nil); err == nil {
		t.Error("renommage sans bilan accepté")
	}
	r, err := m.Audit(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	var picks []Rename
	for _, is := range r.Issues {
		if is.Name != "" {
			picks = append(picks, Rename{Path: is.Path, Name: is.Name})
		}
	}
	if len(picks) != 2 { // le film : nom déjà pris
		t.Fatalf("corrections : %+v", r.Issues)
	}
	res, err := m.Rename(ctx, picks)
	if err != nil || res.Renamed != 2 || len(res.Failed) != 0 {
		t.Fatalf("renommage : %+v %v", res, err)
	}
	if _, err := os.Stat(filepath.Join(dst, "SERIES/Renards S01/Renards.S01E01.mkv")); err != nil {
		t.Error("fichier et dossier pas renommés")
	}
	for _, is := range res.Report.Issues {
		if is.Name != "" {
			t.Errorf("correction restante : %+v", is)
		}
	}
	// Commande d'avant (rrsync seul) : mise à jour demandée.
	os.WriteFile(filepath.Join(bin, "ssh"), []byte("#!/bin/sh\necho 'rrsync error: SSH_ORIGINAL_COMMAND does not run rsync' >&2\nexit 1\n"), 0o755)
	if _, err := m.Audit(ctx, true); errKey(err) != "ct_remote_update" {
		t.Errorf("ancienne commande : %v", err)
	}
}
