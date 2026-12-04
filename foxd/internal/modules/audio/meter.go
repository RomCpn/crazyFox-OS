package audio

import (
	"bufio"
	"context"
	"encoding/binary"
	"io"
	"math"
	"net/http"
	"os/exec"
	"sync"
	"time"

	"crazyfox/foxd/internal/api"
)

// Vu-mètre du micro (Réglages > Son) : capture de l'entrée par défaut seulement pendant que la page le
// demande (la page renouvelle sa demande ; sans nouvelle, la capture s'arrête au bout de 10 s), niveau publié
// sur « audio.level » dix fois par seconde.
type Meter interface {
	// Run appelle level (0 → 1) toutes les 100 ms jusqu'à l'annulation du contexte.
	Run(ctx context.Context, level func(float64)) error
}

// PwRecord : enregistrement brut (16 bits, 16 kHz, mono) de la source par défaut.
type PwRecord struct{}

func (PwRecord) Run(ctx context.Context, level func(float64)) error {
	cmd := exec.CommandContext(ctx, "pw-record", "--format", "s16", "--rate", "16000", "--channels", "1", "-")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	defer cmd.Wait()
	r := bufio.NewReader(out)
	buf := make([]int16, 1600) // 100 ms
	for ctx.Err() == nil {
		if err := binary.Read(r, binary.LittleEndian, buf); err != nil {
			if err == io.EOF || ctx.Err() != nil {
				return nil
			}
			return err
		}
		level(Level(buf))
	}
	return nil
}

// Level : niveau perçu (RMS en dB, de -60 dB à 0 dB ramenés entre 0 et 1).
func Level(samples []int16) float64 {
	if len(samples) == 0 {
		return 0
	}
	var sum float64
	for _, s := range samples {
		v := float64(s) / 32768
		sum += v * v
	}
	rms := math.Sqrt(sum / float64(len(samples)))
	if rms <= 0 {
		return 0
	}
	return math.Max(0, math.Min(1, (20*math.Log10(rms)+60)/60))
}

// MockMeter : niveau qui ondule (simulation).
type MockMeter struct{}

func (MockMeter) Run(ctx context.Context, level func(float64)) error {
	t := time.NewTicker(100 * time.Millisecond)
	defer t.Stop()
	for i := 0; ; i++ {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			level(0.35 + 0.3*math.Abs(math.Sin(float64(i)/4)))
		}
	}
}

type meterState struct {
	mu    sync.Mutex
	until time.Time
	on    bool
}

// SetMeter : choisit l'implémentation du vu-mètre (pw-record par défaut).
func (m *Module) SetMeter(mt Meter) { m.meter = mt }

func (m *Module) meterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/audio/meter", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			On bool `json:"on"`
		}
		if err := api.Decode(r, &body); err != nil {
			api.Fail(w, err)
			return
		}
		m.ms.mu.Lock()
		if !body.On {
			m.ms.until = time.Time{}
			m.ms.mu.Unlock()
			api.OK(w, nil)
			return
		}
		m.ms.until = time.Now().Add(10 * time.Second)
		start := !m.ms.on
		m.ms.on = true
		m.ms.mu.Unlock()
		if start {
			go m.runMeter()
		}
		api.OK(w, nil)
	})
}

func (m *Module) runMeter() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { // arrêt quand la page ne renouvelle plus sa demande
		for {
			time.Sleep(500 * time.Millisecond)
			m.ms.mu.Lock()
			expired := time.Now().After(m.ms.until)
			m.ms.mu.Unlock()
			if expired {
				cancel()
				return
			}
		}
	}()
	meter := m.meter
	if meter == nil {
		meter = PwRecord{}
	}
	_ = meter.Run(ctx, func(level float64) {
		if m.bus != nil {
			m.bus.Publish("audio.level", map[string]float64{"level": math.Round(level*100) / 100})
		}
	})
	m.ms.mu.Lock()
	m.ms.on = false
	m.ms.mu.Unlock()
}
