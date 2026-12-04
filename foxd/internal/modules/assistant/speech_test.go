package assistant

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSpeechText(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"Le renard **roux** vit en Europe [1].", "Le renard roux vit en Europe."},
		{"Voir [1, 2] et [3][4] ici.", "Voir et ici."},
		{"## Titre\n\n- un\n- deux\n1. trois", "Titre\nun\ndeux\n1. trois"},
		{"Lien [Wikipédia](https://fr.wikipedia.org/wiki/Renard) et https://exemple.org/page.", "Lien Wikipédia et"},
		{"Avant\n```sh\nrm -rf /\n```\nAprès", "Avant\nAprès"},
		{"Un *mot* et `code`, 3 * 4 = 12.", "Un mot et code, 3 4 = 12."},
		{"| a | b |\n|---|---|\n| 1 | 2 |", ", a , b ,\n, 1 , 2 ,"},
		{"---\nFin", "Fin"},
		{"snake_case reste", "snake_case reste"},
		{"De la famille des *Canidés*.", "De la famille des Canidés."},
	} {
		if got := speechText(c.in); got != c.want {
			t.Errorf("speechText(%q) = %q, attendu %q", c.in, got, c.want)
		}
	}
}

func TestChunker(t *testing.T) {
	var c chunker
	var got []string
	text := "Bonjour. La photosynthèse transforme la lumière en énergie chimique dans les feuilles. Elle produit de l'oxygène.\n\n```\nx. y\n```\nFin courte."
	for _, w := range strings.SplitAfter(text, " ") {
		got = append(got, c.add(w)...)
	}
	got = append(got, c.flush())
	if strings.Join(got, "") != text {
		t.Fatalf("texte perdu ou dupliqué : %q", got)
	}
	if len(got) < 3 {
		t.Fatalf("pas assez de morceaux : %q", got)
	}
	if !strings.HasSuffix(got[0], "feuilles.") {
		t.Errorf("premier morceau %q : la phrase courte « Bonjour. » doit attendre la suivante", got[0])
	}
	for _, g := range got {
		if strings.Count(g, "```")%2 == 1 {
			t.Errorf("bloc de code coupé : %q", g)
		}
	}
}

// fakeSpeechd : serveur SSIP minimal. Chaque message reçu est fini (702 END) après end, sauf annulation.
type fakeSpeechd struct {
	mu       sync.Mutex
	commands []string
	texts    []string
}

func (f *fakeSpeechd) serve(t *testing.T, l net.Listener, end time.Duration) {
	c, err := l.Accept()
	if err != nil {
		return
	}
	defer c.Close()
	var wmu sync.Mutex
	write := func(s string) { wmu.Lock(); fmt.Fprint(c, s); wmu.Unlock() }
	r := bufio.NewReader(c)
	id, queued := 0, map[int]*time.Timer{}
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		f.mu.Lock()
		f.commands = append(f.commands, line)
		f.mu.Unlock()
		switch {
		case line == "SPEAK":
			write("230 OK RECEIVING DATA\r\n")
			var b []string
			for {
				l, _ := r.ReadString('\n')
				l = strings.TrimRight(l, "\r\n")
				if l == "." {
					break
				}
				b = append(b, strings.TrimPrefix(l, "."))
			}
			f.mu.Lock()
			f.texts = append(f.texts, strings.Join(b, "\n"))
			f.mu.Unlock()
			id++
			n := id
			// L'événement de fin peut arriver avant la réponse à une autre commande.
			queued[n] = time.AfterFunc(end, func() { write(fmt.Sprintf("702-%d\r\n702-1\r\n702 END\r\n", n)) })
			write(fmt.Sprintf("225-%d\r\n225 OK MESSAGE QUEUED\r\n", n))
		case line == "CANCEL SELF":
			for n, tm := range queued {
				if tm.Stop() {
					write(fmt.Sprintf("703-%d\r\n703-1\r\n703 CANCELED\r\n", n))
				}
			}
			write("210 OK CANCELED\r\n")
		case line == "QUIT":
			write("231 HAPPY HACKING\r\n")
			return
		default:
			write("200 OK\r\n")
		}
	}
}

func newFake(t *testing.T, end time.Duration) (*SSIP, *fakeSpeechd, chan bool) {
	sock := filepath.Join(t.TempDir(), "speechd.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	f := &fakeSpeechd{}
	go f.serve(t, l, end)
	changes := make(chan bool, 10)
	s := &SSIP{Socket: sock, IdleAfter: 50 * time.Millisecond}
	s.Watch(func(on bool) { changes <- on })
	return s, f, changes
}

func expect(t *testing.T, ch chan bool, want bool) {
	t.Helper()
	select {
	case got := <-ch:
		if got != want {
			t.Fatalf("lecture = %v, attendu %v", got, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("pas de changement (attendu %v)", want)
	}
}

func TestSSIPSpeakAndEnd(t *testing.T) {
	s, f, changes := newFake(t, 30*time.Millisecond)
	if err := s.Say("fr", "Bonjour.\n.Point en tête"); err != nil {
		t.Fatal(err)
	}
	expect(t, changes, true)
	if err := s.Say("fr", "Suite."); err != nil { // l'événement de fin du premier arrive pendant cette commande
		t.Fatal(err)
	}
	expect(t, changes, false)
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.texts) != 2 || f.texts[0] != "Bonjour.\n.Point en tête" {
		t.Fatalf("textes reçus : %q", f.texts)
	}
	want := []string{"SET SELF PRIORITY message", "SET SELF NOTIFICATION END on", "SET SELF LANGUAGE fr"}
	for _, w := range want {
		found := false
		for _, c := range f.commands {
			found = found || c == w
		}
		if !found {
			t.Errorf("commande %q non envoyée (%q)", w, f.commands)
		}
	}
}

func TestSSIPStop(t *testing.T) {
	s, _, changes := newFake(t, time.Hour)
	if err := s.Say("en", "A long answer."); err != nil {
		t.Fatal(err)
	}
	expect(t, changes, true)
	s.Stop()
	expect(t, changes, false)
	// Connexion fermée après le délai d'inactivité, rouverte à la lecture suivante.
	time.Sleep(200 * time.Millisecond)
	s.mu.Lock()
	open := s.conn != nil
	s.mu.Unlock()
	if open {
		t.Fatal("connexion encore ouverte après le délai d'inactivité")
	}
}

func TestSSIPUnavailable(t *testing.T) {
	s := &SSIP{Socket: filepath.Join(t.TempDir(), "absent.sock")}
	if err := s.Say("fr", "x"); err == nil {
		t.Fatal("erreur attendue sans speech-dispatcher")
	}
	s.Stop() // sans connexion : rien
}

func TestClients(t *testing.T) {
	sock := "/run/user/1000/speech-dispatcher/speechd.sock"
	proc := filepath.Join(t.TempDir(), "unix")
	data := "Num       RefCount Protocol Flags    Type St Inode Path\n" +
		"0000000000000000: 00000002 00000000 00010000 0001 01 21410 " + sock + "\n" + // écoute (systemd)
		"0000000000000000: 00000003 00000000 00000000 0001 03 21890 " + sock + "\n" + // Orca
		"0000000000000000: 00000003 00000000 00000000 0001 03 21891\n" + // côté client, sans chemin
		"0000000000000000: 00000003 00000000 00000000 0001 03 21892 /run/user/1000/bus\n"
	if err := os.WriteFile(proc, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	if n := clients(proc, sock); n != 1 {
		t.Fatalf("clients = %d, attendu 1", n)
	}
	if n := clients(filepath.Join(t.TempDir(), "absent"), sock); n != -1 {
		t.Fatalf("fichier absent : %d, attendu -1", n)
	}
}

func TestSSIPRelease(t *testing.T) {
	s, _, changes := newFake(t, 10*time.Millisecond)
	proc := filepath.Join(t.TempDir(), "unix")
	_ = os.WriteFile(proc, []byte("Num RefCount Protocol Flags Type St Inode Path\n"), 0o644)
	released := make(chan bool, 1)
	s.ProcUnix, s.Release = proc, func() { released <- true }
	if err := s.Say("fr", "Fin."); err != nil {
		t.Fatal(err)
	}
	expect(t, changes, true)
	expect(t, changes, false)
	select {
	case <-released:
	case <-time.After(2 * time.Second):
		t.Fatal("speech-dispatcher non libéré sans autre client")
	}
}
