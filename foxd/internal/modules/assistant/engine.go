package assistant

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"crazyfox/foxd/internal/appscope"
	"crazyfox/foxd/internal/osutil"
)

// Message : un tour de conversation au format OpenAI (rôle system, user ou assistant).
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Result : réponse complète et vitesse de génération (tokens par seconde).
type Result struct {
	Text string
	TPS  float64
}

type EngineState struct {
	State string `json:"state"` // stopped, loading, ready
	Model string `json:"model"` // fichier chargé
	RSSMB int    `json:"rss_mb"`
}

// Engine : moteur de génération (llama-server, ou simulation).
type Engine interface {
	Chat(ctx context.Context, model string, msgs []Message, maxTokens int, onLoading func(), onDelta func(string)) (Result, error)
	State() EngineState
	Stop()
}

// Llama : llama-server démarré à la demande, arrêté après Idle sans requête (libère la mémoire).
type Llama struct {
	Path string
	Ctx  int
	Idle time.Duration

	mu      sync.Mutex
	cmd     *exec.Cmd
	model   string
	base    string
	key     string        // clé de l'API du llama-server en cours (aléatoire, passée par l'environnement)
	started chan struct{} // fermé à chaque lancement (puis remplacé) : les surveillances dorment tant qu'il est arrêté
	loading bool
	last    time.Time
}

var ErrEngine = errors.New("engine")

// healthClient : un llama-server figé ne bloque pas la boucle d'attente du chargement.
var healthClient = &http.Client{Timeout: 3 * time.Second}

func (l *Llama) State() EngineState {
	l.mu.Lock()
	defer l.mu.Unlock()
	st := EngineState{State: "stopped"}
	if l.cmd != nil {
		st.State, st.Model = "ready", l.model
		if l.loading {
			st.State = "loading"
		}
		st.RSSMB = rssMB(l.cmd.Process.Pid)
	}
	return st
}

func rssMB(pid int) int {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return 0
	}
	for _, l := range strings.Split(string(b), "\n") {
		if f := strings.Fields(l); len(f) >= 2 && f[0] == "VmRSS:" {
			kb, _ := strconv.Atoi(f[1])
			return kb / 1024
		}
	}
	return 0
}

// ensure démarre llama-server avec ce modèle (ou le redémarre si le modèle a changé).
func (l *Llama) ensure(ctx context.Context, model string, onLoading func()) (string, error) {
	l.mu.Lock()
	if l.cmd != nil && l.model == model && !l.loading {
		l.last = time.Now()
		base := l.base
		l.mu.Unlock()
		return base, nil
	}
	if l.cmd != nil && l.model != model {
		_ = l.cmd.Process.Kill()
		l.cmd = nil
	}
	if l.cmd == nil {
		port, err := osutil.FreePort()
		if err != nil {
			l.mu.Unlock()
			return "", err
		}
		threads := runtime.NumCPU()
		if threads > 4 {
			threads = threads / 2 // cœurs physiques, en général
		}
		cmd := exec.Command(l.Path, "-m", model, "--host", "127.0.0.1", "--port", strconv.Itoa(port),
			"-c", strconv.Itoa(l.Ctx), "-t", strconv.Itoa(threads), "--jinja", "-np", "1", "--no-webui", "--no-slots")
		// Port local ouvert à tous les comptes de l'ordinateur : une clé aléatoire à chaque lancement, par
		// l'environnement (lisible par ce compte seul, jamais en argument) ; --no-slots : la conversation en
		// cours n'est pas consultable par l'API.
		key := randomKey()
		cmd.Env = append(os.Environ(), "LLAMA_API_KEY="+key)
		// Groupe systemd à part : systemd-oomd peut arrêter le modèle (souvent le plus gros programme sur un
		// PC de 2 Go) sans toucher à foxd ; il s'arrête avec foxd, et la question suivante le relance.
		if err := appscope.Start(cmd, "assistant", "foxd.service"); err != nil {
			l.mu.Unlock()
			return "", err
		}
		l.cmd, l.model, l.base, l.key, l.loading, l.last = cmd, model, fmt.Sprintf("http://127.0.0.1:%d", port), key, true, time.Now()
		go func(c *exec.Cmd) {
			_ = c.Wait()
			l.mu.Lock()
			if l.cmd == c {
				l.cmd = nil
			}
			l.mu.Unlock()
		}(cmd)
		log.Printf("assistant : llama-server démarré (%s)", model)
		if l.started != nil {
			close(l.started) // réveille toutes les surveillances en attente
		}
		l.started = make(chan struct{})
	}
	base := l.base
	l.mu.Unlock()
	if onLoading != nil {
		onLoading()
	}
	// Chargement du modèle : jusqu'à 3 minutes sur un vieux disque.
	for i := 0; i < 360; i++ {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		resp, err := healthClient.Get(base + "/health") // sans clé : /health est public
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				l.mu.Lock()
				l.loading = false
				l.mu.Unlock()
				return base, nil
			}
		}
		l.mu.Lock()
		alive := l.cmd != nil
		l.mu.Unlock()
		if !alive {
			return "", fmt.Errorf("%w : llama-server s'est arrêté au chargement (mémoire insuffisante ?)", ErrEngine)
		}
		time.Sleep(500 * time.Millisecond)
	}
	return "", fmt.Errorf("%w : modèle trop long à charger", ErrEngine)
}

func (l *Llama) Chat(ctx context.Context, model string, msgs []Message, maxTokens int, onLoading func(), onDelta func(string)) (Result, error) {
	base, err := l.ensure(ctx, model, onLoading)
	if err != nil {
		return Result{}, err
	}
	body, _ := json.Marshal(map[string]any{
		"messages": msgs, "stream": true, "max_tokens": maxTokens, "temperature": 0.5, "top_p": 0.9,
		"chat_template_kwargs": map[string]any{"enable_thinking": false}, // réponses directes : plus rapides
		"timings_per_token":    false,
	})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/chat/completions", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	l.mu.Lock()
	req.Header.Set("Authorization", "Bearer "+l.key)
	l.mu.Unlock()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return Result{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Result{}, fmt.Errorf("%w : %s", ErrEngine, resp.Status)
	}
	var out strings.Builder
	res := Result{}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		line, ok := strings.CutPrefix(sc.Text(), "data: ")
		if !ok || line == "[DONE]" {
			continue
		}
		var chunk struct {
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
			Timings *struct {
				PredictedPerSecond float64 `json:"predicted_per_second"`
			} `json:"timings"`
		}
		if json.Unmarshal([]byte(line), &chunk) != nil {
			continue
		}
		if chunk.Error != nil {
			return res, fmt.Errorf("%w : %s", ErrEngine, chunk.Error.Message)
		}
		for _, c := range chunk.Choices {
			if c.Delta.Content != "" {
				out.WriteString(c.Delta.Content)
				onDelta(c.Delta.Content)
			}
		}
		if chunk.Timings != nil {
			res.TPS = chunk.Timings.PredictedPerSecond
		}
	}
	l.mu.Lock()
	l.last = time.Now()
	l.mu.Unlock()
	res.Text = out.String()
	if err := sc.Err(); err != nil && ctx.Err() == nil {
		return res, err
	}
	return res, ctx.Err()
}

func (l *Llama) Stop() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.cmd != nil {
		_ = l.cmd.Process.Kill()
		l.cmd = nil
		log.Print("assistant : llama-server arrêté")
	}
}

// Started : canal fermé au prochain lancement de llama-server.
func (l *Llama) Started() <-chan struct{} {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.started == nil {
		l.started = make(chan struct{})
	}
	return l.started
}

// Running : llama-server tourne.
func (l *Llama) Running() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cmd != nil
}

// Reap arrête le moteur après Idle sans requête. Moteur arrêté : attend le prochain lancement (aucun réveil).
func (l *Llama) Reap(ctx context.Context) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		if started := l.Started(); !l.Running() { // canal pris avant le test : un lancement entre les deux le ferme
			select {
			case <-ctx.Done():
				return
			case <-started:
			}
		}
		select {
		case <-ctx.Done():
			l.Stop()
			return
		case <-t.C:
			l.mu.Lock()
			idle := l.cmd != nil && !l.loading && l.Idle > 0 && time.Since(l.last) > l.Idle
			l.mu.Unlock()
			if idle {
				l.Stop()
			}
		}
	}
}

// randomKey : clé d'API à usage unique (128 bits).
func randomKey() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
