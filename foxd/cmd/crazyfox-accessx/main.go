// crazyfox-accessx : touches rémanentes, touches lentes et anti-rebond pour toute la session (service système).
// Les claviers réels sont interceptés et leurs touches réémises, transformées, par un clavier virtuel.
// Réglages : /etc/crazyfox/accessx.json (écrit par foxd-helper) ; rien d'actif : le service s'arrête.
package main

import (
	"encoding/json"
	"log"
	"os"
	"os/signal"
	"sort"
	"sync"
	"syscall"
	"time"

	"crazyfox/foxd/internal/accessx"
	"crazyfox/foxd/internal/osutil"
)

const (
	configPath = "/etc/crazyfox/accessx.json"       // = helper.AccessxConfig (copié : ce petit service ne charge pas D-Bus)
	statePath  = "/run/crazyfox/accessx-state.json" // = helper.AccessxState : modificateurs maintenus (lu par foxd)
)

type keyEvent struct {
	code  uint16
	value int32
	at    time.Time
}

func load() accessx.Config {
	var c accessx.Config
	if b, err := os.ReadFile(configPath); err == nil {
		_ = json.Unmarshal(b, &c)
	}
	return c
}

var modNames = map[uint16]string{42: "shift", 54: "shift", 29: "ctrl", 97: "ctrl", 56: "alt", 100: "altgr"}

func main() {
	log.SetFlags(0)
	cfg := load()
	if !cfg.Active() {
		log.Print("aucune aide au clavier activée")
		_ = os.Remove(statePath)
		return
	}
	virtual, err := accessx.NewVirtual()
	if err != nil {
		log.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond) // le compositeur découvre le clavier virtuel avant les premières touches

	var mu sync.Mutex
	keyboards := map[string]*accessx.Keyboard{}
	events := make(chan keyEvent, 64)
	gone := make(chan string, 8)

	mods := map[string]string{} // nom → latched | locked
	writeState := func(code uint16, latched, locked bool) {
		name := modNames[code]
		switch {
		case locked:
			mods[name] = "locked"
		case latched:
			mods[name] = "latched"
		default:
			delete(mods, name)
		}
		state := struct {
			Latched []string `json:"latched"`
			Locked  []string `json:"locked"`
		}{[]string{}, []string{}}
		for n, s := range mods {
			if s == "locked" {
				state.Locked = append(state.Locked, n)
			} else {
				state.Latched = append(state.Latched, n)
			}
		}
		sort.Strings(state.Latched)
		sort.Strings(state.Locked)
		b, _ := json.Marshal(state)
		_ = osutil.WriteFile(statePath, b, 0o644)
	}
	newEngine := func(c accessx.Config) *accessx.Engine {
		e := accessx.NewEngine(c, virtual.Key)
		e.OnState = writeState
		return e
	}
	engine := newEngine(cfg)
	writeState(0, false, false)

	scan := func() {
		mu.Lock()
		known := map[string]bool{}
		for p := range keyboards {
			known[p] = true
		}
		mu.Unlock()
		for _, k := range accessx.OpenKeyboards(known) {
			log.Printf("clavier intercepté : %s", k.Path)
			mu.Lock()
			keyboards[k.Path] = k
			mu.Unlock()
			go func(k *accessx.Keyboard) {
				for {
					code, value, at, err := k.Read()
					if err != nil {
						gone <- k.Path
						return
					}
					events <- keyEvent{code, value, at}
				}
			}(k)
		}
	}
	scan()
	go virtual.LEDs(func(code uint16, value int32) {
		mu.Lock()
		defer mu.Unlock()
		for _, k := range keyboards {
			k.SetLED(code, value)
		}
	})

	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGHUP, syscall.SIGTERM, syscall.SIGINT)
	rescan := time.NewTicker(2 * time.Second) // claviers branchés après le démarrage
	defer rescan.Stop()
	slow := time.NewTimer(time.Hour)
	stop := func() {
		engine.Reset()
		mu.Lock()
		for _, k := range keyboards {
			k.Close()
		}
		mu.Unlock()
		virtual.Close()
		_ = os.Remove(statePath)
	}
	for {
		select {
		case ev := <-events:
			engine.Key(ev.code, ev.value, ev.at)
			if next := engine.Flush(time.Now()); !next.IsZero() {
				slow.Reset(time.Until(next))
			}
		case <-slow.C:
			if next := engine.Flush(time.Now()); !next.IsZero() {
				slow.Reset(time.Until(next))
			}
		case p := <-gone:
			mu.Lock()
			if k := keyboards[p]; k != nil {
				k.Close()
				delete(keyboards, p)
			}
			mu.Unlock()
		case <-rescan.C:
			scan()
		case s := <-sigs:
			if s != syscall.SIGHUP {
				stop()
				return
			}
			cfg = load()
			if !cfg.Active() {
				log.Print("aides au clavier désactivées")
				stop()
				return
			}
			engine.Reset()
			engine = newEngine(cfg)
			mods = map[string]string{}
			writeState(0, false, false)
			log.Printf("réglages rechargés : %+v", cfg)
		}
	}
}
