package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// pcm : son 16 bits mono, petit-boutiste.
type pcm struct {
	data []byte
	rate int
}

// piper : un processus Piper resté ouvert pour un modèle (chargement : environ 0,7 s ; une phrase courte
// ensuite : 0,3 s sur un i5 de 2011). Une ligne JSON par morceau de texte ; Piper écrit le .wav demandé puis
// son chemin sur la sortie standard.
type piper struct {
	model  string
	scale  float64
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	paths  chan string
	exited chan struct{}
}

// engine : moteurs Piper par modèle, lancés à la demande et arrêtés après idleAfter sans parole.
type engine struct {
	bin, espeak, dir string
	mu               sync.Mutex
	running          map[string]*piper
	seq              int
	idle             *time.Timer
}

const idleAfter = 5 * time.Minute

func newEngine(bin, espeak string) *engine {
	dir := filepath.Join(os.TempDir(), fmt.Sprintf("crazyfox-speech-%d", os.Getuid()))
	if rt := os.Getenv("XDG_RUNTIME_DIR"); rt != "" { // en mémoire : rien n'est écrit sur le disque dur
		dir = filepath.Join(rt, "crazyfox-speech")
	}
	_ = os.MkdirAll(dir, 0o700)
	return &engine{bin: bin, espeak: espeak, dir: dir, running: map[string]*piper{}}
}

// lengthScale : vitesse de speech-dispatcher (-100 à 100) en durée des phonèmes de Piper (2,7 fois plus
// lent à 2,7 fois plus rapide, comme espeak-ng).
func lengthScale(rate int) float64 {
	return math.Round(math.Pow(2, -float64(rate)/70)*100) / 100
}

// get rend le processus du modèle, relancé si la vitesse a changé ou s'il s'est arrêté.
func (e *engine) get(model string, scale float64) (*piper, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.idle == nil {
		e.idle = time.AfterFunc(idleAfter, e.stopAll)
	} else {
		e.idle.Reset(idleAfter)
	}
	if p := e.running[model]; p != nil {
		select {
		case <-p.exited:
		default:
			if p.scale == scale {
				return p, nil
			}
		}
		p.stop()
		delete(e.running, model)
	}
	cmd := exec.Command(e.bin, "--model", model, "--json-input", "--quiet",
		"--length_scale", strconv.FormatFloat(scale, 'f', 2, 64), "--sentence_silence", "0.1")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &piper{model: model, scale: scale, cmd: cmd, stdin: stdin, paths: make(chan string, 16), exited: make(chan struct{})}
	go func() {
		sc := bufio.NewScanner(stdout)
		for sc.Scan() {
			p.paths <- sc.Text()
		}
		_ = cmd.Wait()
		close(p.exited)
		close(p.paths)
	}()
	e.running[model] = p
	return p, nil
}

func (p *piper) stop() {
	_ = p.stdin.Close()
	if p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
	}
}

func (e *engine) stopAll() {
	e.mu.Lock()
	defer e.mu.Unlock()
	for m, p := range e.running {
		p.stop()
		delete(e.running, m)
	}
}

// piperSay synthétise un morceau de texte. Arrêté (ctx), le morceau en cours est abandonné : son fichier,
// rendu plus tard, est supprimé au passage par l'appel suivant.
func (e *engine) piperSay(ctx context.Context, v *voice, rate int, text string) (pcm, error) {
	p, err := e.get(v.Model, lengthScale(rate))
	if err != nil {
		return pcm{}, err
	}
	e.mu.Lock()
	e.seq++
	file := filepath.Join(e.dir, fmt.Sprintf("%d.wav", e.seq))
	e.mu.Unlock()
	line, _ := json.Marshal(map[string]any{"text": text, "speaker_id": v.Speaker, "output_file": file})
	if _, err := p.stdin.Write(append(line, '\n')); err != nil {
		return pcm{}, err
	}
	for {
		select {
		case <-ctx.Done():
			return pcm{}, ctx.Err()
		case got, ok := <-p.paths:
			if !ok {
				return pcm{}, errors.New("piper arrêté")
			}
			if got != file { // morceau d'un message interrompu
				_ = os.Remove(got)
				continue
			}
			b, err := os.ReadFile(file)
			_ = os.Remove(file)
			if err != nil {
				return pcm{}, err
			}
			return parseWAV(b)
		}
	}
}

// espeakSay : langues sans voix Piper (et secours si Piper manque), voix d'espeak-ng.
func (e *engine) espeakSay(ctx context.Context, lang string, rate int, text string) (pcm, error) {
	if lang == "" {
		lang = "fr"
	}
	wpm := int(175 * math.Pow(2, float64(rate)/70))
	out, err := exec.CommandContext(ctx, e.espeak, "-v", lang, "-s", strconv.Itoa(max(80, min(wpm, 450))),
		"--stdout", "--", text).Output()
	if err != nil {
		return pcm{}, err
	}
	return parseWAV(out)
}

// parseWAV : données d'un .wav 16 bits mono (Piper, espeak-ng), quelle que soit la taille de l'en-tête.
func parseWAV(b []byte) (pcm, error) {
	if len(b) < 12 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return pcm{}, errors.New("wav illisible")
	}
	var p pcm
	for i := 12; i+8 <= len(b); {
		id, size := string(b[i:i+4]), int(binary.LittleEndian.Uint32(b[i+4:i+8]))
		body := b[i+8:]
		switch id {
		case "fmt ":
			if len(body) < 16 || binary.LittleEndian.Uint16(body[2:4]) != 1 || binary.LittleEndian.Uint16(body[14:16]) != 16 {
				return pcm{}, errors.New("wav : 16 bits mono attendu")
			}
			p.rate = int(binary.LittleEndian.Uint32(body[4:8]))
		case "data":
			// espeak-ng sur un tube écrit une taille fictive (0x7fffffff) : tout ce qui suit.
			p.data = body[:min(size, len(body))&^1]
			if p.rate == 0 {
				return pcm{}, errors.New("wav sans format")
			}
			return p, nil
		}
		i += 8 + size + size&1
	}
	return pcm{}, errors.New("wav sans données")
}

// gain : volume de speech-dispatcher (-100 à 100, 100 par défaut chez Orca) appliqué aux échantillons.
func gain(data []byte, volume int) {
	g := float64(volume+100) / 200
	if g >= 0.999 {
		return
	}
	for i := 0; i+1 < len(data); i += 2 {
		s := float64(int16(binary.LittleEndian.Uint16(data[i:])))
		binary.LittleEndian.PutUint16(data[i:], uint16(int16(s*g)))
	}
}
