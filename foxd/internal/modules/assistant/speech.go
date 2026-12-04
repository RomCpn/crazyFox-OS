package assistant

import (
	"bufio"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Speaker : lecture des réponses à voix haute (option « Lire les réponses »).
type Speaker interface {
	Available() bool
	// Say ajoute un morceau de texte, déjà nettoyé, à la file de l'assistant.
	Say(lang, text string) error
	// Stop coupe la lecture en cours et vide la file (celle de l'assistant seulement, jamais celle d'Orca).
	Stop()
	// Watch : fonction appelée quand la lecture commence ou se termine.
	Watch(func(speaking bool))
}

// SSIP : speech-dispatcher, par sa socket (protocole SSIP). Les voix sont celles du lecteur d'écran (module
// crazyfox : Piper, voix choisie dans Réglages > Accessibilité, espeak-ng en secours). Priorité « message » :
// les morceaux sont lus dans l'ordre sans s'interrompre. La connexion est fermée IdleAfter après la fin de la
// lecture. speech-dispatcher, lui, reste lancé (service systemd de Debian, « -t 0 », environ 50 Mo avec
// ses modules) : Release, s'il est défini, est appelé quand plus aucun client n'y est connecté.
type SSIP struct {
	Socket    string        // $XDG_RUNTIME_DIR/speech-dispatcher/speechd.sock
	Spawn     []string      // commande qui démarre speech-dispatcher s'il ne tourne pas
	IdleAfter time.Duration // 0 : 30 s
	Release   func()        // plus aucun client après la lecture : arrêter speech-dispatcher
	ProcUnix  string        // /proc/net/unix (tests)
	onChange  func(speaking bool)

	mu      sync.Mutex // une commande à la fois (connexion, réponses)
	conn    net.Conn
	replies chan string

	pmu     sync.Mutex      // file de lecture : à part, car les événements arrivent pendant une commande
	pending map[string]bool // messages en file ou en cours de lecture
	idle    *time.Timer
}

// NewSSIP : socket et lancement habituels de speech-dispatcher pour cette session.
func NewSSIP() *SSIP {
	return &SSIP{Socket: filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), "speech-dispatcher", "speechd.sock"),
		Spawn: []string{"speech-dispatcher", "--spawn"}}
}

func (s *SSIP) Watch(f func(bool)) { s.onChange = f }

var errSpeech = errors.New("speech-dispatcher")

func (s *SSIP) Available() bool {
	if len(s.Spawn) == 0 {
		return true
	}
	_, err := exec.LookPath(s.Spawn[0])
	return err == nil
}

func (s *SSIP) Say(lang, text string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.connect(lang); err != nil {
		return err
	}
	if _, err := s.command("SPEAK"); err != nil {
		return err
	}
	// Fin du texte : une ligne « . » ; une ligne qui commence par un point en reçoit un second.
	var b strings.Builder
	for _, l := range strings.Split(text, "\n") {
		if strings.HasPrefix(l, ".") {
			b.WriteByte('.')
		}
		b.WriteString(strings.TrimRight(l, "\r"))
		b.WriteString("\r\n")
	}
	b.WriteString(".\r\n")
	reply, err := s.send(b.String())
	if err != nil {
		return err
	}
	if id, _, ok := strings.Cut(reply, "\n"); ok && strings.HasPrefix(id, "225-") {
		s.pmu.Lock()
		first := len(s.pending) == 0
		s.pending[strings.TrimPrefix(id, "225-")] = true
		s.stopIdle()
		s.pmu.Unlock()
		if first {
			s.changed(true)
		}
	}
	return nil
}

func (s *SSIP) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn != nil {
		_, _ = s.command("CANCEL SELF")
	}
}

// connect ouvre la connexion (en démarrant speech-dispatcher si besoin) et règle la langue de l'interface.
func (s *SSIP) connect(lang string) error {
	if s.conn == nil {
		c, err := net.Dial("unix", s.Socket)
		if err != nil && len(s.Spawn) > 0 {
			if out, e := exec.Command(s.Spawn[0], s.Spawn[1:]...).CombinedOutput(); e != nil {
				log.Printf("assistant : speech-dispatcher ne démarre pas : %v %s", e, strings.TrimSpace(string(out)))
			}
			for i := 0; i < 30 && err != nil; i++ {
				time.Sleep(100 * time.Millisecond)
				c, err = net.Dial("unix", s.Socket)
			}
		}
		if err != nil {
			return fmt.Errorf("%w : %v", errSpeech, err)
		}
		s.conn, s.replies = c, make(chan string, 4)
		s.pmu.Lock()
		s.pending = map[string]bool{}
		s.pmu.Unlock()
		go s.read(c, s.replies)
		for _, cmd := range []string{"SET SELF CLIENT_NAME " + clientName(), "SET SELF PRIORITY message",
			"SET SELF NOTIFICATION END on", "SET SELF NOTIFICATION CANCEL on"} {
			if _, err := s.command(cmd); err != nil {
				return err
			}
		}
	}
	if lang == "" {
		lang = "fr"
	}
	_, err := s.command("SET SELF LANGUAGE " + lang)
	return err
}

func clientName() string {
	u := os.Getenv("USER")
	if u == "" {
		u = "crazyfox"
	}
	return u + ":crazyfox:assistant"
}

// command envoie une ligne et attend la réponse (codes 2xx : réussite).
func (s *SSIP) command(line string) (string, error) { return s.send(line + "\r\n") }

func (s *SSIP) send(data string) (string, error) {
	if s.conn == nil {
		return "", errSpeech
	}
	_ = s.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if _, err := s.conn.Write([]byte(data)); err != nil {
		s.closeLocked()
		return "", fmt.Errorf("%w : %v", errSpeech, err)
	}
	select {
	case r, ok := <-s.replies:
		if !ok {
			s.closeLocked()
			return "", errSpeech
		}
		if last := r[strings.LastIndexByte(r, '\n')+1:]; !strings.HasPrefix(last, "2") {
			return r, fmt.Errorf("%w : %s", errSpeech, last)
		}
		return r, nil
	case <-time.After(5 * time.Second):
		s.closeLocked()
		return "", fmt.Errorf("%w : pas de réponse", errSpeech)
	}
}

// read sépare les réponses aux commandes des événements (7xx : fin ou annulation d'un message). Une réponse
// tient sur plusieurs lignes « NNN-… » terminées par « NNN … ».
func (s *SSIP) read(c net.Conn, replies chan<- string) {
	sc := bufio.NewScanner(c)
	var lines []string
	for sc.Scan() {
		l := strings.TrimRight(sc.Text(), "\r")
		lines = append(lines, l)
		if len(l) >= 4 && l[3] == '-' {
			continue
		}
		if strings.HasPrefix(l, "7") {
			s.event(lines)
		} else {
			replies <- strings.Join(lines, "\n")
		}
		lines = nil
	}
	close(replies) // avant le verrou : une commande en attente est débloquée
	s.mu.Lock()
	if s.conn == c {
		s.closeLocked()
	}
	s.mu.Unlock()
}

// event : « 702-<msg>, 702-<client>, 702 END » ou 703 CANCELED : le message n'est plus en file.
func (s *SSIP) event(lines []string) {
	if len(lines) < 3 || !(strings.HasPrefix(lines[2], "702") || strings.HasPrefix(lines[2], "703")) {
		return
	}
	id := lines[0][4:]
	s.pmu.Lock()
	defer s.pmu.Unlock()
	if !s.pending[id] {
		return
	}
	delete(s.pending, id)
	if len(s.pending) == 0 {
		s.changed(false)
		after := s.IdleAfter
		if after == 0 {
			after = 30 * time.Second
		}
		s.stopIdle()
		s.idle = time.AfterFunc(after, s.close)
	}
}

// close : fin du délai d'inactivité. La connexion est fermée ; sans autre client, speech-dispatcher est libéré
// (hors du verrou : une nouvelle lecture n'attend pas l'arrêt du service).
func (s *SSIP) close() {
	s.mu.Lock()
	s.pmu.Lock()
	busy := len(s.pending) > 0
	s.pmu.Unlock()
	if busy || s.conn == nil {
		s.mu.Unlock()
		return
	}
	_, _ = s.command("QUIT")
	s.closeLocked()
	s.mu.Unlock()
	if s.Release != nil {
		time.Sleep(200 * time.Millisecond) // le temps que speech-dispatcher ferme sa connexion
		if clients(s.ProcUnix, s.Socket) == 0 {
			s.Release()
		}
	}
}

// clients : connexions ouvertes sur la socket de speech-dispatcher (Orca, Firefox…), lues dans /proc/net/unix :
// chaque connexion acceptée y apparaît avec le chemin de la socket et l'état 03 (connectée). -1 : illisible.
func clients(procUnix, socket string) int {
	if procUnix == "" {
		procUnix = "/proc/net/unix"
	}
	b, err := os.ReadFile(procUnix)
	if err != nil {
		return -1
	}
	n := 0
	for _, l := range strings.Split(string(b), "\n") {
		f := strings.Fields(l)
		if len(f) == 8 && f[5] == "03" && f[7] == socket {
			n++
		}
	}
	return n
}

func (s *SSIP) stopIdle() {
	if s.idle != nil {
		s.idle.Stop()
		s.idle = nil
	}
}

func (s *SSIP) closeLocked() {
	if s.conn == nil {
		return
	}
	_ = s.conn.Close()
	s.conn = nil
	s.pmu.Lock()
	had := len(s.pending) > 0
	s.pending = map[string]bool{}
	s.pmu.Unlock()
	if had {
		s.changed(false)
	}
}

func (s *SSIP) changed(speaking bool) {
	if s.onChange != nil {
		go s.onChange(speaking)
	}
}

// ---- Texte lu

var (
	reFence   = regexp.MustCompile("(?s)```.*?(```|$)")
	reLink    = regexp.MustCompile(`\[([^\]]+)\]\((?:[^)]*)\)`)
	reCite    = regexp.MustCompile(`\s*\[\d+(?:\s*[,;]\s*\d+)*\]`)
	reURL     = regexp.MustCompile(`(?i)\b(?:https?://|www\.)\S+`)
	reHeading = regexp.MustCompile(`(?m)^\s{0,3}#{1,6}\s+`)
	reBullet  = regexp.MustCompile(`(?m)^\s*[-*+•]\s+`)
	reRule    = regexp.MustCompile(`(?m)^\s*([-*_])\s*(?:[-*_]\s*){2,}$`)
	reMarks   = regexp.MustCompile("\\*\\*|__|`")
	reItalic  = regexp.MustCompile(`\*([^*\n]+)\*`)
	reStar    = regexp.MustCompile(`(?:^|\s)\*|\*(?:\s|$)`)
	reTable   = regexp.MustCompile(`(?m)^\s*\|?(\s*:?-{3,}:?\s*\|)+\s*:?-*:?\s*$`)
	reSpaces  = regexp.MustCompile(`[ \t]+`)
	reBlank   = regexp.MustCompile(`\n{2,}`)
)

// speechText : réponse en Markdown → texte à lire. Sans mise en forme, sans numéros de sources ([1]), sans
// adresses web ni blocs de code (illisibles à voix haute).
func speechText(md string) string {
	s := reFence.ReplaceAllString(md, "\n")
	s = reLink.ReplaceAllString(s, "$1")
	s = reCite.ReplaceAllString(s, "")
	s = reURL.ReplaceAllString(s, "")
	s = reTable.ReplaceAllString(s, "")
	s = reRule.ReplaceAllString(s, "")
	s = reHeading.ReplaceAllString(s, "")
	s = reBullet.ReplaceAllString(s, "")
	s = reMarks.ReplaceAllString(s, "")
	s = reItalic.ReplaceAllString(s, "$1")
	s = reStar.ReplaceAllStringFunc(s, func(m string) string {
		if strings.TrimSpace(m) == m {
			return ""
		}
		return " " // « *mot* » en début de ligne ou après une espace : on garde l'espace
	})
	s = strings.ReplaceAll(s, "|", ", ")
	s = reSpaces.ReplaceAllString(s, " ")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSpace(l)
	}
	return strings.TrimSpace(reBlank.ReplaceAllString(strings.Join(lines, "\n"), "\n"))
}

// chunker découpe la réponse qui arrive mot à mot en morceaux à lire dès qu'ils sont complets : fin de
// paragraphe, ou fin de phrase une fois le morceau assez long (une phrase trop courte serait lue hachée).
// Le premier morceau peut être plus court : la voix commence vite. Rien n'est coupé dans un bloc de code.
type chunker struct {
	buf  strings.Builder
	sent bool // un morceau est déjà parti
}

const firstChunk, minChunk = 20, 60

func (c *chunker) add(delta string) []string {
	c.buf.WriteString(delta)
	s := c.buf.String()
	if strings.Count(s, "```")%2 == 1 {
		return nil
	}
	cut, need := 0, minChunk
	if !c.sent {
		need = firstChunk
	}
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '\n' && strings.TrimSpace(s[cut:i]) != "" && (i+1 < len(s) && s[i+1] == '\n' || i-cut >= need):
			cut, need = i+1, minChunk
		case (s[i] == '.' || s[i] == '!' || s[i] == '?') && i+1 < len(s) && (s[i+1] == ' ' || s[i+1] == '\n') && i-cut >= need:
			cut, need = i+1, minChunk
		}
	}
	if cut == 0 {
		return nil
	}
	out := s[:cut]
	c.sent = true
	c.buf.Reset()
	c.buf.WriteString(s[cut:])
	return []string{out}
}

func (c *chunker) flush() string {
	s := c.buf.String()
	c.buf.Reset()
	return s
}

// ---- Lecture d'une réponse

// reading : lecture d'une réponse, morceau par morceau dès qu'il est écrit (sur un vieux PC, Piper prend un
// peu de processeur au modèle : la réponse s'écrit un peu moins vite, mais on l'entend tout de suite).
type reading struct {
	sp     Speaker
	lang   string
	ch     chunker
	failed bool
}

// voice prépare la lecture de la réponse qui commence : rien si l'option est désactivée, si speech-dispatcher
// manque, ou si le lecteur d'écran est actif (il lit déjà la réponse).
func (m *Module) voice(lang string) *reading {
	m.mu.Lock()
	on := m.settings.Speak
	m.mu.Unlock()
	sp := m.cfg.Speaker
	if !on || sp == nil || !sp.Available() || (m.cfg.ReaderOn != nil && m.cfg.ReaderOn()) {
		return &reading{}
	}
	return &reading{sp: sp, lang: lang}
}

func (r *reading) add(delta string) {
	if r.sp == nil {
		return
	}
	for _, c := range r.ch.add(delta) {
		r.say(c)
	}
}

func (r *reading) finish() {
	if r.sp == nil {
		return
	}
	r.say(r.ch.flush())
}

func (r *reading) say(md string) {
	txt := speechText(md)
	if txt == "" || r.failed {
		return
	}
	if err := r.sp.Say(r.lang, txt); err != nil {
		log.Printf("assistant : lecture à voix haute impossible : %v", err)
		r.failed = true
	}
}

func (m *Module) stopSpeech() {
	if m.cfg.Speaker != nil {
		m.cfg.Speaker.Stop()
	}
}
