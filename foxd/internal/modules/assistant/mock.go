package assistant

import (
	"context"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"crazyfox/foxd/internal/download"
)

// MockEngine : réponse fictive écrite mot à mot (citant la première source).
type MockEngine struct {
	mu    sync.Mutex
	state string
	model string
}

func (e *MockEngine) State() EngineState {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.state == "" {
		return EngineState{State: "stopped"}
	}
	return EngineState{State: e.state, Model: e.model, RSSMB: 812}
}

func (e *MockEngine) Stop() { e.mu.Lock(); e.state = ""; e.mu.Unlock() }

func (e *MockEngine) Chat(ctx context.Context, model string, msgs []Message, maxTokens int, onLoading func(), onDelta func(string)) (Result, error) {
	e.mu.Lock()
	cold := e.state == "" || e.model != model
	e.state, e.model = "loading", model
	e.mu.Unlock()
	if cold {
		onLoading()
		time.Sleep(800 * time.Millisecond)
	}
	e.mu.Lock()
	e.state = "ready"
	e.mu.Unlock()
	answer := "Voici ce que je sais (réponse **simulée**) :\n\n- Le renard roux vit en Europe, en Asie et en Amérique du Nord [1].\n- C'est un mammifère de la famille des *Canidés*.\n\nVérifiez toujours les informations importantes."
	if !strings.Contains(msgs[len(msgs)-1].Content, "renard") {
		answer = "Réponse simulée : je n'ai pas de vrai modèle en mode développement. Posez une question sur le **renard** pour voir les sources [1]."
	}
	var out strings.Builder
	for _, w := range strings.SplitAfter(answer, " ") {
		select {
		case <-ctx.Done():
			return Result{Text: out.String(), TPS: 12}, ctx.Err()
		case <-time.After(40 * time.Millisecond):
		}
		out.WriteString(w)
		onDelta(w)
	}
	return Result{Text: out.String(), TPS: 12.4}, nil
}

type MockRetrieval struct{}

func (MockRetrieval) Wikipedia(ctx context.Context, lang, q string, n int) ([]Source, error) {
	return []Source{{Kind: "wiki", Title: "Renard roux", From: "Wikipédia", URL: "https://fr.wikipedia.org/wiki/Renard_roux",
		Text: "Le Renard roux est l'espèce de renards la plus répandue dans le monde."}}, nil
}

func (MockRetrieval) Web(ctx context.Context, searx, lang, q string, n int) ([]Source, error) {
	if searx == "" {
		return nil, errNoSearx
	}
	return []Source{{Kind: "web", Title: "Le renard, animal du mois", From: "exemple.org", URL: "https://exemple.org/renard",
		Text: "Le renard est un animal opportuniste qui s'adapte à la ville."}}, nil
}

// MockFetch simule le téléchargement (fichier creux de la bonne taille, sans occuper le disque).
func MockFetch(ctx context.Context, urls []string, part string, size int64, sha string, progress download.Progress) error {
	for i := int64(1); i <= 10; i++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
		progress(size*i/10, size, i == 10)
	}
	f, err := os.Create(part)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Truncate(size)
}

// MockSpeaker : lecture simulée (journal de foxd), d'une durée proportionnelle au texte.
type MockSpeaker struct {
	mu       sync.Mutex
	until    time.Time
	timer    *time.Timer
	onChange func(bool)
}

func (s *MockSpeaker) Available() bool    { return true }
func (s *MockSpeaker) Watch(f func(bool)) { s.onChange = f }

func (s *MockSpeaker) Say(lang, text string) error {
	log.Printf("[mock] lecture (%s) : %s", lang, text)
	s.mu.Lock()
	defer s.mu.Unlock()
	start := time.Now()
	if s.until.After(start) {
		start = s.until
	} else if s.onChange != nil {
		go s.onChange(true)
	}
	s.until = start.Add(time.Duration(len(text)) * 60 * time.Millisecond)
	if s.timer != nil {
		s.timer.Stop()
	}
	s.timer = time.AfterFunc(time.Until(s.until), func() { s.done() })
	return nil
}

func (s *MockSpeaker) Stop() {
	s.mu.Lock()
	speaking := s.until.After(time.Now())
	if s.timer != nil {
		s.timer.Stop()
	}
	s.mu.Unlock()
	if speaking {
		s.done()
	}
}

func (s *MockSpeaker) done() {
	s.mu.Lock()
	s.until = time.Time{}
	s.mu.Unlock()
	if s.onChange != nil {
		s.onChange(false)
	}
}
