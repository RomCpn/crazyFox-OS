package settings

import (
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"

	"crazyfox/foxd/internal/proc"
)

// Reader : lecteur d'écran (Orca). WebKit n'émet les événements d'accessibilité de ses pages que si, au
// démarrage de ses processus web, org.a11y.Status.ScreenReaderEnabled est vrai ET un lecteur d'écran
// écoute déjà. À l'activation : drapeau à faux, Orca démarré, attente de son inscription auprès du
// registre AT-SPI, puis drapeau à vrai, ce qui fait relancer foxshell (voir foxshell.c, a11y_watch).
type Reader struct {
	mu   sync.Mutex
	on   bool
	orca *proc.Supervisor
	// Login, s'il est défini, reçoit chaque changement : l'écran de connexion suit le réglage (foxd-helper).
	Login func(on bool)
}

func NewReader(orca *proc.Supervisor) *Reader { return &Reader{orca: orca} }

// On : lecteur d'écran activé.
func (r *Reader) On() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.on
}

// Set ne fait quelque chose qu'au changement d'état (Apply est appelé à chaque réglage modifié).
func (r *Reader) Set(on bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if on == r.on {
		return
	}
	r.on = on
	if r.Login != nil {
		go r.Login(on)
	}
	if !on {
		r.orca.Stop()
		setScreenReaderFlag(false)
		return
	}
	setScreenReaderFlag(false)
	args := []string{"orca", "--replace"}
	if f := os.Getenv("CRAZYFOX_ORCA_DEBUG"); f != "" { // tests : journal de ce qu'Orca prononce
		args = append(args, "--debug-file="+f)
	}
	r.orca.Start(args...)
	go func() {
		start := time.Now()
		if waitForListener(20 * time.Second) {
			log.Printf("lecteur d'écran : Orca prêt en %s", time.Since(start).Round(100*time.Millisecond))
		} else {
			log.Printf("lecteur d'écran : Orca ne s'est pas inscrit à temps")
		}
		r.mu.Lock()
		still := r.on
		r.mu.Unlock()
		if still {
			setScreenReaderFlag(true)
		}
	}()
}

// setScreenReaderFlag écrit le drapeau du bus d'accessibilité et le réglage GNOME qui le reflète. Les
// deux ensemble : at-spi recopie le réglage GNOME dans le drapeau, si bien que l'écrire à vrai avant
// qu'Orca soit prêt relançait foxshell trop tôt (pages muettes quand Orca démarrait lentement).
func setScreenReaderFlag(on bool) {
	setScreenReaderPref(on)
	run("busctl", "--user", "set-property", "org.a11y.Bus", "/org/a11y/bus", "org.a11y.Status", "ScreenReaderEnabled", "b", fmt.Sprint(on))
}

func setScreenReaderPref(on bool) {
	run("gsettings", "set", "org.gnome.desktop.a11y.applications", "screen-reader-enabled", fmt.Sprint(on))
}

// waitForListener attend qu'un écouteur des changements de focus soit inscrit au registre AT-SPI
// (c'est ce que fait Orca une fois prêt).
func waitForListener(timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if focusListened() {
			return true
		}
		time.Sleep(300 * time.Millisecond)
	}
	return false
}

func focusListened() bool {
	session, err := dbus.SessionBus()
	if err != nil {
		return false
	}
	var addr string
	if err := session.Object("org.a11y.Bus", "/org/a11y/bus").Call("org.a11y.Bus.GetAddress", 0).Store(&addr); err != nil {
		return false
	}
	conn, err := dbus.Connect(addr)
	if err != nil {
		return false
	}
	defer conn.Close()
	var events []struct{ Bus, Event string }
	if err := conn.Object("org.a11y.atspi.Registry", "/org/a11y/atspi/registry").
		Call("org.a11y.atspi.Registry.GetRegisteredEvents", 0).Store(&events); err != nil {
		return false
	}
	// Le registre écrit « Object:StateChanged:Focused » ; comparé sans casse ni tirets.
	for _, e := range events {
		switch strings.ReplaceAll(strings.ToLower(e.Event), "-", "") {
		case "object:statechanged:focused", "object:statechanged:", "object:statechanged", "object:":
			return true
		}
	}
	return false
}
