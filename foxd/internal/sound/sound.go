// Package sound : son des notifications, un carillon court généré une fois (WAV) et joué par PipeWire.
package sound

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

const rate = 44100

// Chime : deux notes douces (mi puis la), 260 ms, attaque et extinction progressives.
func Chime() []byte {
	notes := []struct{ freq, start, dur float64 }{{659.25, 0, 0.16}, {880, 0.09, 0.17}}
	n := int(0.26 * rate)
	samples := make([]float64, n)
	for _, nt := range notes {
		for i := int(nt.start * rate); i < int((nt.start+nt.dur)*rate) && i < n; i++ {
			t := float64(i)/rate - nt.start
			env := math.Min(1, t/0.008) * math.Exp(-t*14) // attaque 8 ms, extinction rapide
			samples[i] += 0.32 * env * math.Sin(2*math.Pi*nt.freq*t)
		}
	}
	var pcm bytes.Buffer
	for _, v := range samples {
		_ = binary.Write(&pcm, binary.LittleEndian, int16(math.Max(-1, math.Min(1, v))*32767))
	}
	var b bytes.Buffer
	b.WriteString("RIFF")
	_ = binary.Write(&b, binary.LittleEndian, uint32(36+pcm.Len()))
	b.WriteString("WAVEfmt ")
	for _, v := range []any{uint32(16), uint16(1), uint16(1), uint32(rate), uint32(rate * 2), uint16(2), uint16(16)} {
		_ = binary.Write(&b, binary.LittleEndian, v)
	}
	b.WriteString("data")
	_ = binary.Write(&b, binary.LittleEndian, uint32(pcm.Len()))
	b.Write(pcm.Bytes())
	return b.Bytes()
}

// Player : joue le carillon (au plus un toutes les 1,5 s, pour une rafale de notifications).
type Player struct {
	mu   sync.Mutex
	last time.Time
	path string
	Play func(path string) error // remplaçable (simulation, tests)
}

func NewPlayer(cacheDir string) *Player {
	return &Player{path: filepath.Join(cacheDir, "notification.wav"), Play: func(p string) error {
		cmd := exec.Command("pw-play", "--volume", "0.7", p)
		if err := cmd.Start(); err != nil {
			return err
		}
		go cmd.Wait()
		return nil
	}}
}

func (p *Player) Chime() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if time.Since(p.last) < 1500*time.Millisecond {
		return
	}
	p.last = time.Now()
	if _, err := os.Stat(p.path); err != nil {
		_ = os.MkdirAll(filepath.Dir(p.path), 0o755)
		if os.WriteFile(p.path, Chime(), 0o644) != nil {
			return
		}
	}
	_ = p.Play(p.path)
}
