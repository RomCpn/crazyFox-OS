package copytorrents

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"crazyfox/foxd/internal/osutil"
)

const pub = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIA36o0SEjUykd507oMA1ponrTkynZCnwnrPYUFP/+JiI crazyfox-to-pc@renard-pc"

func TestValidate(t *testing.T) {
	ok := Config{Source: "/home/renard/Téléchargements/Torrents", Host: "192.168.1.50", User: "renard", Dest: "/mnt/media films"}
	if err := ok.Validate("/home/renard"); err != nil {
		t.Fatalf("réglages valides refusés : %v", err)
	}
	for _, c := range []Config{
		{Source: "/home/renard"},                  // le dossier personnel lui-même
		{Source: "/home/autre/x"},             // hors du dossier personnel
		{Source: "/home/renard/../etc"},           // sortie par ..
		{Source: "Téléchargements"},            // relatif
		{Source: ok.Source, Host: "a b"},       // espace
		{Source: ok.Source, User: "Renard;rm"},    // caractères interdits
		{Source: ok.Source, Dest: "/"},         // racine
		{Source: ok.Source, Dest: "/mnt/l'a"},  // apostrophe (ligne de clé)
		{Source: ok.Source, Dest: "/mnt/$(x)"}, // substitution
		{Source: ok.Source, Dest: "relatif"},
	} {
		if c.Validate("/home/renard") == nil {
			t.Errorf("accepté : %+v", c)
		}
	}
}

func TestFingerprint(t *testing.T) {
	// Valeur donnée par ssh-keygen -lf pour cette clé.
	if got := Fingerprint(pub); got != "SHA256:LkvtczJr6BsUL3fW6GfNarsCFm8Vt5GRCt8s0o6r0HQ" {
		t.Errorf("empreinte : %s", got)
	}
}

func TestKeyLine(t *testing.T) {
	if got := KeyLine("192.168.1.30", "/mnt/media", pub); got != `from="192.168.1.30",restrict,command="/usr/local/bin/crazyfox-to-pc /mnt/media" `+pub {
		t.Errorf("ligne : %s", got)
	}
	if got := KeyLine("10.0.0.2", "/mnt/mes films", pub); !strings.Contains(got, `crazyfox-to-pc '/mnt/mes films'"`) {
		t.Errorf("chemin avec espace : %s", got)
	}
}

// Les commandes du guide, lancées avec un faux sudo dans un faux système : la ligne de clé arrive entière,
// remplace l'ancienne ligne de ce PC et garde celles des autres.
func TestGuideRuns(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash absent")
	}
	root := t.TempDir()
	c := Config{Source: "/home/renard/T", Host: "192.168.1.50", User: "renard", Dest: "/mnt/mes films"}
	steps := Guide(c, "192.168.1.30", pub, "renard-pc")
	ids := []string{}
	for _, s := range steps {
		ids = append(ids, s.ID)
		if strings.Contains(s.Command, "\n") {
			t.Errorf("%s : saut de ligne dans la commande", s.ID)
		}
		if out, err := exec.Command(bash, "-n", "-c", s.Command).CombinedOutput(); err != nil {
			t.Errorf("%s : syntaxe : %v %s", s.ID, err, out)
		}
	}
	if strings.Join(ids, ",") != "install,check,fingerprint,config,script,key,restart" {
		t.Errorf("étapes : %v", ids)
	}
	// Faux sudo : les chemins /etc/ssh sont redirigés dans root.
	bin := filepath.Join(root, "bin")
	os.MkdirAll(bin, 0o755)
	os.WriteFile(filepath.Join(bin, "sudo"), []byte("#!/bin/sh\nexec \"$@\"\n"), 0o755)
	cmd := func(s Step) string {
		c := strings.ReplaceAll(s.Command, "/etc/ssh", root+"/etc/ssh")
		if s.ID == "script" {
			c = strings.ReplaceAll(c, "| sudo tee /usr/local/bin", "| sudo tee "+root+"/usr/local/bin")
			c = strings.ReplaceAll(c, "chmod 755 /usr/local/bin", "chmod 755 "+root+"/usr/local/bin")
		}
		return c
	}
	os.MkdirAll(filepath.Join(root, "usr/local/bin"), 0o755)
	keys := filepath.Join(root, "etc/ssh/authorized_keys/renard")
	os.MkdirAll(filepath.Dir(keys), 0o755)
	os.MkdirAll(filepath.Join(root, "etc/ssh/sshd_config.d"), 0o755)
	os.WriteFile(keys, []byte(`from="1.2.3.4",restrict ssh-ed25519 AAAAautre crazyfox-to-pc@autre-pc`+"\n"+
		`from="9.9.9.9",restrict ssh-ed25519 AAAAancienne crazyfox-to-pc@renard-pc`+"\n"), 0o644)
	for _, s := range steps {
		if s.ID != "key" && s.ID != "config" && s.ID != "script" {
			continue
		}
		run := exec.Command(bash, "-c", cmd(s))
		run.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"))
		if out, err := run.CombinedOutput(); err != nil {
			t.Fatalf("%s : %v %s", s.ID, err, out)
		}
	}
	b, _ := os.ReadFile(keys)
	want := `from="1.2.3.4",restrict ssh-ed25519 AAAAautre crazyfox-to-pc@autre-pc` + "\n" + KeyLine("192.168.1.30", c.Dest, pub) + "\n"
	if string(b) != want {
		t.Errorf("authorized_keys :\n%s\nattendu :\n%s", b, want)
	}
	// La commande installée est le script, à l'octet près, et exécutable.
	script := filepath.Join(root, "usr/local/bin/crazyfox-to-pc")
	if b, _ := os.ReadFile(script); string(b) != strings.Join(remoteScript, "\n")+"\n" {
		t.Errorf("script installé :\n%s", b)
	}
	if fi, err := os.Stat(script); err != nil || fi.Mode().Perm() != 0o755 {
		t.Errorf("droits du script : %v", err)
	}
	conf, _ := os.ReadFile(filepath.Join(root, "etc/ssh/sshd_config.d/10-crazyfox-to-pc.conf"))
	if !strings.Contains(string(conf), "PasswordAuthentication no\n") || !strings.Contains(string(conf), "AuthorizedKeysFile "+root+"/etc/ssh/authorized_keys/%u\n") {
		t.Errorf("configuration :\n%s", conf)
	}
}

func TestParseProgress(t *testing.T) {
	b, speed, eta, ok := osutil.ParseRsyncProgress("    126,779,392   0%   11.71MB/s    1:04:11 (xfr#1, to-chk=70/76)")
	if !ok || b != 126779392 || speed != "11.71MB/s" || eta != "1:04:11" {
		t.Errorf("progression : %d %s %s %v", b, speed, eta, ok)
	}
	if _, _, _, ok := osutil.ParseRsyncProgress(">f+++++++++|12|FILMS/a.mkv"); ok {
		t.Error("ligne de fichier prise pour la progression")
	}
}

func TestParseItems(t *testing.T) {
	out := ".d         |4096|./\n>f.sT......|3|FILMS/diff.mkv\n.f         |2|FILMS/same.mkv\ncd+++++++++|4096|FILMS/a/\n>f+++++++++|2|FILMS/a/new|x.mkv\n"
	items := parseItems([]byte(out))
	if len(items) != 3 || items[2].path != "FILMS/a/new|x.mkv" || items[0].size != 3 || items[1].flags != ".f         " {
		t.Errorf("%+v", items)
	}
	// Vers un autre ordinateur, rsync note « <f » (vu lors d'un vrai essai : la liste restait vide).
	remote := parseItems([]byte("<f+++++++++|838860800|FILMS/film.mkv\ncd+++++++++|4096|SERIES/\n.f         |2|FILMS/same.mkv\n"))
	if len(remote) != 2 || !remote[0].sent() || remote[1].sent() {
		t.Errorf("envoi distant : %+v", remote)
	}
}

// Suppression : seulement les fichiers vérifiés, jamais les exclus ; dossiers vidés retirés, sauf ceux du
// premier niveau (le rangement).
func TestDeleteVerified(t *testing.T) {
	src := t.TempDir()
	files := []string{"FILMS/a.mkv", "FILMS/b.mkv", "SERIES/S/Saison 01/e1.mkv", "SERIES/S/e2.mkv.!qB", ".cache/x"}
	for _, f := range files {
		os.MkdirAll(filepath.Dir(filepath.Join(src, f)), 0o755)
		os.WriteFile(filepath.Join(src, f), []byte("x"), 0o644)
	}
	n := DeleteVerified(src, map[string]bool{"FILMS/a.mkv": true, "SERIES/S/Saison 01/e1.mkv": true, ".cache/x": true, "SERIES/S/e2.mkv.!qB": true})
	if n != 2 {
		t.Errorf("%d fichiers supprimés, attendu 2", n)
	}
	for f, want := range map[string]bool{"FILMS/a.mkv": false, "FILMS/b.mkv": true, "SERIES/S/Saison 01": false,
		"SERIES/S": true, "SERIES/S/e2.mkv.!qB": true, ".cache/x": true, "FILMS": true} {
		if _, err := os.Stat(filepath.Join(src, f)); (err == nil) != want {
			t.Errorf("%s : présent=%v, attendu %v", f, err == nil, want)
		}
	}
	os.Remove(filepath.Join(src, "FILMS/b.mkv"))
	DeleteVerified(src, map[string]bool{})
	if _, err := os.Stat(filepath.Join(src, "FILMS")); err != nil {
		t.Error("dossier du premier niveau supprimé")
	}
}

func TestSetupQBittorrent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "qBittorrent.conf")
	os.WriteFile(path, []byte("[BitTorrent]\nSession\\Port=51413\n\n[LegalNotice]\nAccepted=true\n"), 0o644)
	c := Config{Source: "/home/renard/Téléchargements/Films, séries", Auto: true}
	if err := SetupQBittorrent(path, c, "/usr/libexec/crazyfox/copy-torrents-done"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	want := "[BitTorrent]\nSession\\Port=51413\nSession\\DefaultSavePath=\"/home/renard/Téléchargements/Films, séries\"\n" +
		"Session\\TempPathEnabled=true\nSession\\TempPath=/home/renard/Téléchargements/.torrents-en-cours\n" +
		"Session\\AddExtensionToIncompleteFiles=true\n\n[LegalNotice]\nAccepted=true\n\n[AutoRun]\nenabled=true\nprogram=/usr/libexec/crazyfox/copy-torrents-done\n"
	if string(b) != want {
		t.Errorf("qBittorrent.conf :\n%s", b)
	}
	if qbtValue(path, "BitTorrent", `Session\DefaultSavePath`) != c.Source {
		t.Error("relecture du dossier")
	}
	c.Auto = false
	SetupQBittorrent(path, c, "/usr/libexec/crazyfox/copy-torrents-done")
	if qbtValue(path, "AutoRun", "enabled") != "false" {
		t.Error("programme de fin de torrent non désactivé")
	}
}

func TestSetupTransmission(t *testing.T) {
	path := filepath.Join(t.TempDir(), "transmission", "settings.json")
	os.MkdirAll(filepath.Dir(path), 0o755)
	os.WriteFile(path, []byte(`{"peer-port": 51413, "script-torrent-done-filename": "/autre"}`), 0o644)
	if err := SetupTransmission(path, Config{Source: "/home/renard/T"}, "/hook"); err != nil {
		t.Fatal(err)
	}
	s := readJSON(path)
	if s["download-dir"] != "/home/renard/T" || s["incomplete-dir"] != "/home/renard/.torrents-en-cours" || s["peer-port"] != float64(51413) ||
		s["script-torrent-done-filename"] != "/autre" || s["script-torrent-done-enabled"] != nil {
		t.Errorf("%v", s)
	}
}

func TestScanLines(t *testing.T) {
	data := []byte("  1,000  1%  1MB/s  0:00:09\r  2,000  2%  1MB/s  0:00:08\r>f+++++++++|5|a.mkv\nfin")
	var got []string
	for len(data) > 0 {
		adv, tok, _ := osutil.ScanLinesCR(data, true)
		got = append(got, string(tok))
		data = data[adv:]
	}
	if len(got) != 4 || got[2] != ">f+++++++++|5|a.mkv" || got[3] != "fin" {
		t.Errorf("%q", got)
	}
}
