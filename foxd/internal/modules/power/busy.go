package power

import (
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/helper"
)

// Extinction pendant une installation : foxd-helper bloque l'extinction auprès de logind tant qu'une
// installation tourne (motif : nom de la tâche). L'écran d'extinction prévient et propose d'éteindre (ou de
// redémarrer) à la fin ; foxd attend alors la fin du blocage, en relisant logind toutes les 5 s seulement
// pendant cette attente.

// InstallJob : tâche de foxd-helper qui bloque l'extinction (vide : aucune).
func InstallJob() string {
	conn, err := dbus.SystemBus()
	if err != nil {
		return ""
	}
	var list []struct {
		What, Who, Why, Mode string
		UID, PID             uint32
	}
	if err := conn.Object("org.freedesktop.login1", "/org/freedesktop/login1").Call(
		"org.freedesktop.login1.Manager.ListInhibitors", 0).Store(&list); err != nil {
		return ""
	}
	for _, i := range list {
		if i.Who == helper.InhibitWho && i.Mode == "block" && strings.Contains(i.What, "shutdown") {
			return i.Why
		}
	}
	return ""
}

// Busy : état lu par l'écran d'extinction.
type Busy struct {
	Job     string `json:"job"`     // installation en cours (vide : aucune)
	Pending string `json:"pending"` // poweroff ou reboot prévu à la fin de l'installation
}

func (m *Module) busy() Busy {
	m.askedMu.Lock()
	defer m.askedMu.Unlock()
	return Busy{Job: m.installJob(), Pending: m.pending}
}

// after : action faite à la fin de l'installation (« » : annulée).
func (m *Module) after(action string) error {
	if action != "" && action != "poweroff" && action != "reboot" {
		return api.ErrBadRequest
	}
	m.askedMu.Lock()
	start := m.pending == "" && action != ""
	m.pending = action
	m.askedMu.Unlock()
	if !start {
		return nil
	}
	go func() {
		for {
			time.Sleep(m.afterEvery)
			m.askedMu.Lock()
			act := m.pending
			m.askedMu.Unlock()
			if act == "" {
				return // annulé
			}
			if m.installJob() != "" {
				continue
			}
			m.askedMu.Lock()
			m.pending = ""
			m.askedMu.Unlock()
			log.Printf("alimentation : installation terminée, %s", act)
			if err := m.backend.Do(act); err != nil {
				log.Printf("alimentation : %s impossible : %v", act, err)
			}
			return
		}
	}()
	return nil
}

// busyError : extinction ou redémarrage refusés pendant une installation.
var busyError = api.NewError(http.StatusConflict, "power_busy")
