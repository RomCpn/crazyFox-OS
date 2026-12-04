// sd_crazyfox : module de speech-dispatcher pour le lecteur d'écran de CrazyFox. Voix Piper (naturelles,
// /usr/share/crazyfox/piper) en français et en anglais, espeak-ng pour les autres langues ou si Piper manque.
// Le son est rendu à speech-dispatcher (sortie « server »), qui le joue et le coupe quand Orca l'interrompt.
// Protocole : « Communication Protocol for Output Modules » de speech-dispatcher (entrée et sortie standard).
// Fichier de configuration (argument 1, facultatif) : PiperBinary, PiperVoices, EspeakBinary.
package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"crazyfox/foxd/internal/xdg"
)

type module struct {
	out    *bufio.Writer
	outMu  sync.Mutex
	eng    *engine
	voices []voice
	prefs  string // settings.json de CrazyFox (voix choisie)
	piper  bool

	rate, volume int
	lang, name   string // langue et voix demandées par le client

	cancel context.CancelFunc
	paused atomic.Bool
	done   chan struct{}
}

func main() {
	conf := map[string]string{"PiperBinary": "/usr/lib/crazyfox/piper/piper", "PiperVoices": "/usr/share/crazyfox/piper",
		"EspeakBinary": "espeak-ng"}
	if len(os.Args) > 1 {
		readConf(os.Args[1], conf)
	}
	m := &module{out: bufio.NewWriter(os.Stdout), volume: 100, lang: "fr",
		prefs: filepath.Join(xdg.ConfigHome(), "crazyfox", "settings.json")}
	m.eng = newEngine(conf["PiperBinary"], conf["EspeakBinary"])
	m.voices = findVoices(conf["PiperVoices"])
	_, err := os.Stat(conf["PiperBinary"])
	m.piper = err == nil && len(m.voices) > 0
	os.Exit(m.run(bufio.NewReader(os.Stdin)))
}

// readConf : lignes « Nom "valeur" » (format dotconf de speech-dispatcher), commentaires « # ».
func readConf(path string, conf map[string]string) {
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for _, l := range strings.Split(string(b), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(l), " ")
		if ok && !strings.HasPrefix(k, "#") {
			if _, known := conf[k]; known {
				conf[k] = strings.Trim(strings.TrimSpace(v), `"`)
			}
		}
	}
}

func (m *module) send(lines ...string) {
	m.outMu.Lock()
	defer m.outMu.Unlock()
	for _, l := range lines {
		m.out.WriteString(l)
		m.out.WriteByte('\n')
	}
	m.out.Flush()
}

// audio envoie du son à speech-dispatcher par morceaux de 10 000 octets (comme module_tts_output_server),
// octets « \n » et 0x7d échappés (0x7d puis l'octet, bit 5 inversé).
func (m *module) audio(ctx context.Context, p pcm) {
	for off := 0; off < len(p.data); off += 10000 {
		if ctx.Err() != nil {
			return
		}
		chunk := p.data[off:min(off+10000, len(p.data))]
		m.outMu.Lock()
		fmt.Fprintf(m.out, "705-bits=16\n705-num_channels=1\n705-sample_rate=%d\n705-num_samples=%d\n705-big_endian=0\n705-AUDIO\x00",
			p.rate, len(chunk)/2)
		for _, c := range chunk {
			if c == '\n' || c == 0x7d {
				m.out.WriteByte(0x7d)
				c ^= 1 << 5
			}
			m.out.WriteByte(c)
		}
		m.out.WriteString("\n705 AUDIO\n")
		m.out.Flush()
		m.outMu.Unlock()
	}
}

func (m *module) run(in *bufio.Reader) int {
	if l, err := in.ReadString('\n'); err != nil || l != "INIT\n" {
		fmt.Fprintln(os.Stderr, "sd_crazyfox : INIT attendu")
		return 3
	}
	if _, err := exec.LookPath(m.eng.espeak); err != nil && !m.piper {
		m.send("399-ni Piper ni espeak-ng", "399 ERR CANT INIT MODULE")
		return 1
	}
	m.send(fmt.Sprintf("299-CrazyFox : %d voix Piper", len(m.voices)), "299 OK LOADED SUCCESSFULLY")
	for {
		line, err := in.ReadString('\n')
		if err != nil {
			m.stop(false)
			m.eng.stopAll()
			return 0
		}
		switch cmd := strings.TrimSuffix(line, "\n"); {
		case cmd == "SPEAK" || cmd == "CHAR" || cmd == "KEY" || cmd == "SOUND_ICON":
			m.send("202 OK RECEIVING MESSAGE")
			text, ok := readBlock(in)
			if !ok {
				return 0
			}
			if strings.TrimSpace(text) == "" {
				m.send("301 ERROR CANT SPEAK")
				continue
			}
			m.stop(false)
			m.send("200 OK SPEAKING")
			m.speak(cmd, text)
		case cmd == "STOP":
			m.stop(false)
		case cmd == "PAUSE":
			m.stop(true)
		case strings.HasPrefix(cmd, "LIST VOICES"):
			m.listVoices(strings.Fields(cmd)[2:])
		case cmd == "SET":
			m.send("203 OK RECEIVING SETTINGS")
			if !m.params(in, m.set) {
				return 0
			}
			m.send("203 OK SETTINGS RECEIVED")
		case cmd == "AUDIO":
			m.send("207 OK RECEIVING AUDIO SETTINGS")
			server := false
			if !m.params(in, func(k, v string) { server = server || k == "audio_output_method" && v == "server" }) {
				return 0
			}
			if server {
				m.send("203 OK AUDIO INITIALIZED")
			} else {
				m.send("300-sortie du son par speech-dispatcher seulement", "300 MODULE ERROR")
			}
		case cmd == "LOGLEVEL":
			m.send("207 OK RECEIVING LOGLEVEL SETTINGS")
			if !m.params(in, func(string, string) {}) {
				return 0
			}
			m.send("203 OK LOGLEVEL SET")
		case strings.HasPrefix(cmd, "DEBUG"):
			m.send("200 OK DEBUGGING " + strings.Fields(cmd + " OFF")[1])
		case cmd == "QUIT":
			m.stop(false)
			m.eng.stopAll()
			m.send("210 OK QUIT")
			return 0
		default:
			m.send("300 ERR UNKNOWN COMMAND")
		}
	}
}

// readBlock : texte jusqu'à la ligne « . » (un point en tête de ligne est doublé par l'expéditeur).
func readBlock(in *bufio.Reader) (string, bool) {
	var b strings.Builder
	for {
		l, err := in.ReadString('\n')
		if err != nil {
			return "", false
		}
		if l == ".\n" {
			return strings.TrimSuffix(b.String(), "\n"), true
		}
		b.WriteString(strings.TrimPrefix(l, "."))
	}
}

// params : lignes « nom=valeur » jusqu'à « . ».
func (m *module) params(in *bufio.Reader, set func(k, v string)) bool {
	for {
		l, err := in.ReadString('\n')
		if err != nil {
			return false
		}
		if l == ".\n" {
			return true
		}
		if k, v, ok := strings.Cut(strings.TrimSuffix(l, "\n"), "="); ok {
			if v == "NULL" {
				v = ""
			}
			set(k, v)
		}
	}
}

func (m *module) set(k, v string) {
	n, err := strconv.Atoi(v)
	switch {
	case k == "rate" && err == nil:
		m.rate = max(-100, min(n, 100))
	case k == "volume" && err == nil:
		m.volume = max(-100, min(n, 100))
	case k == "language":
		m.lang = v
	case k == "synthesis_voice":
		m.name = v
	}
}

func (m *module) listVoices(args []string) {
	var lines []string
	for _, v := range m.voices {
		if len(args) > 0 && !sameLang(v.Lang, args[0]) {
			continue
		}
		lines = append(lines, fmt.Sprintf("200-%s\t%s\tnone", v.Name, v.Lang))
	}
	if len(lines) == 0 {
		m.send("304 CANT LIST VOICES")
		return
	}
	m.send(append(lines, "200 OK VOICE LIST SENT")...)
}

// stop interrompt le message en cours et attend que son événement de fin (STOP ou PAUSE) soit parti.
func (m *module) stop(pause bool) {
	if m.cancel == nil {
		return
	}
	m.paused.Store(pause)
	m.cancel()
	<-m.done
	m.cancel = nil
}

func (m *module) speak(kind, text string) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	m.cancel, m.done = cancel, done
	m.paused.Store(false)
	rate, volume, lang, name := m.rate, m.volume, m.lang, m.name
	go func() {
		defer close(done)
		var segs []segment
		switch kind {
		case "SPEAK":
			segs = segments(text)
		case "KEY": // « kp-enter », « shift_l » : lu en mots
			segs = []segment{{text: strings.NewReplacer("-", " ", "_", " ").Replace(text)}}
		case "CHAR":
			segs = []segment{{text: text}}
		}
		v := (*voice)(nil)
		if m.piper {
			v = pick(m.voices, lang, name, preferred(m.prefs))
		}
		begun := false
		begin := func() {
			if !begun {
				m.send("701 BEGIN")
				begun = true
			}
		}
		if kind == "SOUND_ICON" {
			begin()
			m.send("706-"+text, "706 ICON")
		}
		for _, s := range segs {
			var p pcm
			var err error
			if s.text != "" {
				if v != nil {
					p, err = m.eng.piperSay(ctx, v, rate, s.text)
				}
				if v == nil || err != nil && ctx.Err() == nil { // pas de voix Piper pour cette langue, ou Piper en panne
					p, err = m.eng.espeakSay(ctx, lang, rate, s.text)
				}
			}
			if ctx.Err() != nil {
				break
			}
			begin()
			if err != nil {
				p.data = nil
			}
			gain(p.data, volume)
			// Repères posés dans le son au prorata de leur place dans le texte (suivi de la lecture par Orca).
			sent := 0
			for _, mk := range s.marks {
				cut := sent
				if len(s.text) > 0 {
					cut = max(sent, len(p.data)*mk.pos/len(s.text)&^1)
				}
				m.audio(ctx, pcm{data: p.data[sent:cut], rate: p.rate})
				sent = cut
				if ctx.Err() != nil {
					break
				}
				m.send("700-"+mk.name, "700 INDEX MARK")
			}
			m.audio(ctx, pcm{data: p.data[sent:], rate: p.rate})
		}
		switch {
		case ctx.Err() != nil && m.paused.Load():
			m.send("704 PAUSE")
		case ctx.Err() != nil:
			m.send("703 STOP")
		default:
			begin()
			m.send("702 END")
		}
	}()
}
