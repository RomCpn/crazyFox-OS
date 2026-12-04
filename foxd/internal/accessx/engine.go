// Package accessx : touches rémanentes, touches lentes et anti-rebond (ce que fait AccessX sous X11, absent
// de labwc et de wlroots). Le moteur ne connaît que des codes de touches et l'heure : il est indépendant des
// périphériques (voir evdev.go) et se teste seul.
package accessx

import (
	"time"
)

// Config : réglages (0 = désactivé pour les délais).
type Config struct {
	Sticky   bool `json:"sticky"`    // touches rémanentes
	SlowMS   int  `json:"slow_ms"`   // touches lentes : durée d'appui avant prise en compte
	BounceMS int  `json:"bounce_ms"` // anti-rebond : appui ignoré si la même touche vient d'être relâchée
}

func (c Config) Active() bool { return c.Sticky || c.SlowMS > 0 || c.BounceMS > 0 }

// Codes Linux des modificateurs rémanents (Super n'en fait pas partie : seule, elle ouvre le menu).
var sticky = map[uint16]bool{42: true, 54: true, 29: true, 97: true, 56: true, 100: true}

type modState int

const (
	modOff     modState = iota
	modLatched          // relâché seul : reste appuyé pour la prochaine touche
	modLocked           // appuyé seul deux fois : reste appuyé jusqu'au prochain appui
)

// Engine transforme les appuis réels (Key) en appuis émis (emit). value : 1 appui, 0 relâchement.
type Engine struct {
	cfg  Config
	emit func(code uint16, value int32)

	down     map[uint16]bool      // touches réellement appuyées
	sent     map[uint16]bool      // touches dont l'appui a été émis
	pending  map[uint16]time.Time // touches lentes en attente : moment où elles seront acceptées
	released map[uint16]time.Time // dernier relâchement (anti-rebond)
	mods     map[uint16]modState
	used     map[uint16]bool // modificateur utilisé avec une autre touche pendant qu'il était appuyé
	// OnState : changement d'un modificateur rémanent (pour l'annoncer), facultatif.
	OnState func(code uint16, latched, locked bool)
}

func NewEngine(cfg Config, emit func(code uint16, value int32)) *Engine {
	return &Engine{cfg: cfg, emit: emit, down: map[uint16]bool{}, sent: map[uint16]bool{}, pending: map[uint16]time.Time{},
		released: map[uint16]time.Time{}, mods: map[uint16]modState{}, used: map[uint16]bool{}}
}

// Key : événement réel. Les répétitions du noyau (value 2) sont ignorées : le compositeur répète lui-même.
func (e *Engine) Key(code uint16, value int32, now time.Time) {
	switch value {
	case 1:
		if e.down[code] {
			return
		}
		if e.cfg.BounceMS > 0 {
			if at, ok := e.released[code]; ok && now.Sub(at) < time.Duration(e.cfg.BounceMS)*time.Millisecond {
				return // rebond : la touche vient d'être relâchée
			}
		}
		e.down[code] = true
		if e.cfg.SlowMS > 0 {
			e.pending[code] = now.Add(time.Duration(e.cfg.SlowMS) * time.Millisecond)
			return
		}
		e.press(code)
	case 0:
		if !e.down[code] {
			return
		}
		delete(e.down, code)
		e.released[code] = now
		if _, waiting := e.pending[code]; waiting {
			delete(e.pending, code) // touche lente relâchée trop tôt : ignorée
			return
		}
		if e.sent[code] {
			e.release(code)
		}
	}
}

// Flush accepte les touches lentes appuyées assez longtemps ; renvoie la prochaine échéance (zéro : aucune).
func (e *Engine) Flush(now time.Time) time.Time {
	var next time.Time
	for code, at := range e.pending {
		if !now.Before(at) {
			delete(e.pending, code)
			e.press(code)
		} else if next.IsZero() || at.Before(next) {
			next = at
		}
	}
	return next
}

func (e *Engine) press(code uint16) {
	if e.cfg.Sticky && sticky[code] {
		e.used[code] = false
		if e.mods[code] != modOff {
			return // déjà maintenu par le mode rémanent
		}
	} else {
		for m := range e.down { // un modificateur appuyé sert à cette touche : ce n'est pas un appui seul
			if sticky[m] && m != code {
				e.used[m] = true
			}
		}
	}
	e.sent[code] = true
	e.emit(code, 1)
}

func (e *Engine) release(code uint16) {
	if e.cfg.Sticky && sticky[code] {
		if e.used[code] {
			e.mods[code] = modOff
		} else {
			switch e.mods[code] {
			case modOff:
				e.mods[code] = modLatched
				e.notify(code)
				return
			case modLatched:
				e.mods[code] = modLocked
				e.notify(code)
				return
			case modLocked:
				e.mods[code] = modOff
				e.notify(code)
			}
		}
		delete(e.sent, code)
		e.emit(code, 0)
		return
	}
	delete(e.sent, code)
	e.emit(code, 0)
	// Après une touche ordinaire : les modificateurs « une fois » se relâchent.
	for m, st := range e.mods {
		if st == modLatched && !e.down[m] {
			e.mods[m] = modOff
			delete(e.sent, m)
			e.emit(m, 0)
			e.notify(m)
		}
	}
}

func (e *Engine) notify(code uint16) {
	if e.OnState != nil {
		e.OnState(code, e.mods[code] == modLatched, e.mods[code] == modLocked)
	}
}

// Reset relâche tout ce qui a été émis (arrêt du service, changement de réglages).
func (e *Engine) Reset() {
	for code := range e.sent {
		e.emit(code, 0)
	}
	*e = *NewEngine(e.cfg, e.emit)
}
