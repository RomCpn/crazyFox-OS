package accessx

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

const (
	shift = 42
	ctrl  = 29
	keyA  = 30
	keyB  = 48
	super = 125
)

type rec struct{ out []string }

func (r *rec) emit(code uint16, v int32) { r.out = append(r.out, fmt.Sprintf("%d:%d", code, v)) }
func (r *rec) take() string              { s := strings.Join(r.out, " "); r.out = nil; return s }

func TestPassThrough(t *testing.T) {
	r := &rec{}
	e := NewEngine(Config{}, r.emit)
	t0 := time.Unix(0, 0)
	e.Key(keyA, 1, t0)
	e.Key(keyA, 2, t0) // répétition du noyau : ignorée
	e.Key(keyA, 0, t0)
	if got := r.take(); got != "30:1 30:0" {
		t.Fatal(got)
	}
}

func TestSticky(t *testing.T) {
	r := &rec{}
	e := NewEngine(Config{Sticky: true}, r.emit)
	t0 := time.Unix(0, 0)
	// Maj seule, puis a : « A », puis b redevient minuscule.
	e.Key(shift, 1, t0)
	e.Key(shift, 0, t0)
	e.Key(keyA, 1, t0)
	e.Key(keyA, 0, t0)
	e.Key(keyB, 1, t0)
	e.Key(keyB, 0, t0)
	if got := r.take(); got != "42:1 30:1 30:0 42:0 48:1 48:0" {
		t.Fatalf("Maj une fois : %s", got)
	}
	// Ctrl deux fois : verrouillé pour a et b, jusqu'au troisième appui.
	for i := 0; i < 2; i++ {
		e.Key(ctrl, 1, t0)
		e.Key(ctrl, 0, t0)
	}
	e.Key(keyA, 1, t0)
	e.Key(keyA, 0, t0)
	e.Key(keyB, 1, t0)
	e.Key(keyB, 0, t0)
	e.Key(ctrl, 1, t0)
	e.Key(ctrl, 0, t0)
	if got := r.take(); got != "29:1 30:1 30:0 48:1 48:0 29:0" {
		t.Fatalf("Ctrl verrouillé : %s", got)
	}
	// Combinaison classique (Ctrl maintenu) : rien ne reste appuyé.
	e.Key(ctrl, 1, t0)
	e.Key(keyA, 1, t0)
	e.Key(keyA, 0, t0)
	e.Key(ctrl, 0, t0)
	e.Key(keyB, 1, t0)
	e.Key(keyB, 0, t0)
	if got := r.take(); got != "29:1 30:1 30:0 29:0 48:1 48:0" {
		t.Fatalf("combinaison : %s", got)
	}
	// Super n'est jamais rémanente (seule, elle ouvre le menu).
	e.Key(super, 1, t0)
	e.Key(super, 0, t0)
	if got := r.take(); got != "125:1 125:0" {
		t.Fatalf("Super : %s", got)
	}
}

func TestSlowKeys(t *testing.T) {
	r := &rec{}
	e := NewEngine(Config{SlowMS: 300}, r.emit)
	t0 := time.Unix(0, 0)
	e.Key(keyA, 1, t0)
	e.Key(keyA, 0, t0.Add(100*time.Millisecond)) // trop bref : ignoré
	if next := e.Flush(t0.Add(400 * time.Millisecond)); !next.IsZero() || r.take() != "" {
		t.Fatal("appui bref accepté")
	}
	e.Key(keyB, 1, t0)
	if next := e.Flush(t0.Add(100 * time.Millisecond)); !next.Equal(t0.Add(300 * time.Millisecond)) {
		t.Fatalf("échéance %v", next)
	}
	e.Flush(t0.Add(300 * time.Millisecond))
	e.Key(keyB, 0, t0.Add(500*time.Millisecond))
	if got := r.take(); got != "48:1 48:0" {
		t.Fatal(got)
	}
}

func TestBounce(t *testing.T) {
	r := &rec{}
	e := NewEngine(Config{BounceMS: 200}, r.emit)
	t0 := time.Unix(0, 0)
	e.Key(keyA, 1, t0)
	e.Key(keyA, 0, t0.Add(50*time.Millisecond))
	e.Key(keyA, 1, t0.Add(120*time.Millisecond)) // rebond
	e.Key(keyA, 0, t0.Add(150*time.Millisecond))
	e.Key(keyA, 1, t0.Add(400*time.Millisecond)) // nouvel appui voulu
	e.Key(keyA, 0, t0.Add(450*time.Millisecond))
	if got := r.take(); got != "30:1 30:0 30:1 30:0" {
		t.Fatal(got)
	}
}

func TestReset(t *testing.T) {
	r := &rec{}
	e := NewEngine(Config{Sticky: true}, r.emit)
	t0 := time.Unix(0, 0)
	e.Key(shift, 1, t0)
	e.Key(shift, 0, t0) // Maj reste appuyée
	r.take()
	e.Reset()
	if got := r.take(); got != "42:0" {
		t.Fatalf("arrêt : %s", got)
	}
}
