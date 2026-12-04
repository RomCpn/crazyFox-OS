// foxd-helper : actions système de CrazyFox (root), activé à la demande par D-Bus.
//
// Liste FERMÉE d'actions ; chaque appel est autorisé par polkit pour l'appelant :
//
//	org.crazyfox.helper.system    capot, clavier, langue, fuseau horaire, mises à jour, SSH
//	org.crazyfox.helper.packages  installation et désinstallation des applications
//	org.crazyfox.helper.users     comptes, mots de passe, connexion automatique
//	org.crazyfox.helper.session   accessibilité, journal du diagnostic, recherche des mises à jour
//	                              (sans mot de passe, session active)
//
// Le helper s'arrête de lui-même après une minute d'inactivité.
package main

import (
	"log"
	"os"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"

	"crazyfox/foxd/internal/helper"
)

const (
	idleExit  = time.Minute
	dbusPath  = helper.Path
	ifaceName = helper.Iface
)

type Helper struct {
	conn *dbus.Conn
	mu   sync.Mutex // une action système à la fois
	last time.Time
}

// authorize interroge polkit pour l'appelant D-Bus, avec interaction : un compte standard voit l'écran
// « auth » de CrazyFox (agent de foxd) et peut saisir le mot de passe d'un administrateur.
func (h *Helper) authorize(sender dbus.Sender, action string) *dbus.Error {
	// Administrateur sans mot de passe (compte provisoire du premier démarrage, ou choix de l'utilisateur) :
	// rien à demander, la règle des réglages système s'applique (session locale et active, groupe sudo).
	if (action == actionUsers || action == actionPackages) && noPasswordAdmin(h.callerName(sender)) {
		action = actionSystem
	}
	subject := struct {
		Kind    string
		Details map[string]dbus.Variant
	}{"system-bus-name", map[string]dbus.Variant{"name": dbus.MakeVariant(string(sender))}}
	var result struct {
		Authorized, Challenge bool
		Details               map[string]string
	}
	err := h.conn.Object("org.freedesktop.PolicyKit1", "/org/freedesktop/PolicyKit1/Authority").
		Call("org.freedesktop.PolicyKit1.Authority.CheckAuthorization", 0,
			subject, action, map[string]string{}, uint32(1), "").Store(&result)
	if err != nil {
		log.Printf("polkit : %v", err)
		return dbus.NewError(helper.ErrFailed, []any{"polkit"})
	}
	if !result.Authorized {
		return dbus.NewError(helper.ErrNotAuthorized, []any{action})
	}
	return nil
}

// begin : autorisation + exclusion mutuelle + horodatage d'activité.
func (h *Helper) begin(sender dbus.Sender, action string) (func(), *dbus.Error) {
	if err := h.authorize(sender, action); err != nil {
		return nil, err
	}
	h.mu.Lock()
	h.last = time.Now()
	return func() { h.last = time.Now(); h.mu.Unlock() }, nil
}

func invalid(what string) *dbus.Error { return dbus.NewError(helper.ErrInvalid, []any{what}) }

func failed(err error) *dbus.Error {
	log.Print(err)
	return dbus.NewError(helper.ErrFailed, []any{err.Error()})
}

func main() {
	log.SetFlags(0)
	// foxd-helper autologin <compte> : connexion automatique écrite à l'installation (late.sh) et dans la
	// VM de test, comme Réglages > Comptes ; compte vide : aucune.
	if len(os.Args) == 3 && os.Args[1] == "autologin" {
		if name := os.Args[2]; name != "" && !userName.MatchString(name) {
			log.Fatalf("compte invalide : %q", name)
		}
		if err := (&Helper{}).setAutologinLocked(os.Args[2], ""); err != nil {
			log.Fatal(err)
		}
		return
	}
	conn, err := dbus.SystemBus()
	if err != nil {
		log.Fatal(err)
	}
	h := &Helper{conn: conn, last: time.Now()}
	if err := conn.Export(h, helper.Path, helper.Iface); err != nil {
		log.Fatal(err)
	}
	reply, err := conn.RequestName(helper.Name, dbus.NameFlagDoNotQueue)
	if err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		log.Fatalf("nom %s indisponible", helper.Name)
	}
	if os.Getenv("FOXD_HELPER_STAY") != "" {
		select {}
	}
	for {
		time.Sleep(10 * time.Second)
		h.mu.Lock()
		idle := time.Since(h.last) > idleExit
		h.mu.Unlock()
		if idle {
			return
		}
	}
}
