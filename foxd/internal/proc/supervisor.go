// Package proc : processus enfants de foxd surveillés (relancés s'ils s'arrêtent).
package proc

import (
	"log"
	"os/exec"
	"sync"
	"time"
)

// Supervisor garde un programme en marche ; Start remplace l'éventuelle instance précédente.
type Supervisor struct {
	Name  string
	Delay time.Duration // attente avant relance (5 s par défaut)
	mu    sync.Mutex
	cmd   *exec.Cmd
	gen   int
}

func (s *Supervisor) Start(args ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopLocked()
	if _, err := exec.LookPath(args[0]); err != nil {
		log.Printf("%s absent : %v", s.Name, err)
		return
	}
	s.startLocked(s.gen, args)
}

func (s *Supervisor) startLocked(gen int, args []string) {
	cmd := exec.Command(args[0], args[1:]...)
	if err := cmd.Start(); err != nil {
		log.Printf("%s : %v", s.Name, err)
		return
	}
	s.cmd = cmd
	delay := s.Delay
	if delay == 0 {
		delay = 5 * time.Second
	}
	go func() {
		_ = cmd.Wait()
		time.Sleep(delay)
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.gen == gen && s.cmd == cmd {
			log.Printf("%s s'est arrêté : relance", s.Name)
			s.startLocked(gen, args)
		}
	}()
}

func (s *Supervisor) stopLocked() {
	s.gen++
	if s.cmd != nil && s.cmd.Process != nil {
		_ = s.cmd.Process.Kill()
	}
	s.cmd = nil
}

func (s *Supervisor) Stop() { s.mu.Lock(); s.stopLocked(); s.mu.Unlock() }

func (s *Supervisor) Running() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.cmd != nil }
