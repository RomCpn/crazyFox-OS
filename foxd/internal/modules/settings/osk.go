package settings

import (
	"os/exec"
	"sync"

	"crazyfox/foxd/internal/proc"
)

// OSK : clavier visuel (wvkbd) pour les écrans tactiles, ancré en bas de l'écran ; relancé s'il s'arrête.
type OSK struct {
	mu   sync.Mutex
	on   bool
	dark bool
	sup  *proc.Supervisor
}

func NewOSK(sup *proc.Supervisor) *OSK { return &OSK{sup: sup} }

// Set : n'agit qu'au changement (Apply est appelé à chaque réglage modifié) ; les couleurs suivent le thème.
func (o *OSK) Set(on, dark bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if on == o.on && (!on || dark == o.dark) {
		return
	}
	o.on, o.dark = on, dark
	if !on {
		o.sup.Stop()
		return
	}
	if _, err := exec.LookPath("wvkbd-mobintl"); err != nil {
		return
	}
	bg, key, sp, text := "f0ebe3", "ffffff", "ddd4c8", "1f1a16"
	if dark {
		bg, key, sp, text = "1b1917", "2e2a27", "45403b", "f3eee8"
	}
	o.sup.Start("wvkbd-mobintl", "-H", "300", "-L", "240", "--fn", "Inter 20", "-l", "full,special,emoji",
		"--bg", bg, "--fg", key, "--fg-sp", sp, "--text", text, "--text-sp", text, "--press", "e8780a", "--press-sp", "e8780a")
}
