// Package helper : client de foxd-helper, le service système (root) qui exécute
// une liste fermée d'actions privilégiées après autorisation polkit.
package helper

import (
	"errors"
	"net/http"
	"strings"

	"github.com/godbus/dbus/v5"

	"crazyfox/foxd/internal/api"
)

const (
	Name  = "org.crazyfox.Helper"
	Path  = "/org/crazyfox/Helper"
	Iface = "org.crazyfox.Helper1"

	// Erreurs D-Bus renvoyées par le helper.
	ErrNotAuthorized    = Iface + ".Error.NotAuthorized"
	ErrInvalid          = Iface + ".Error.Invalid"
	ErrFailed           = Iface + ".Error.Failed"
	ErrWrongPassword    = Iface + ".Error.WrongPassword"
	ErrWrongRecoveryKey = Iface + ".Error.WrongRecoveryKey"
	ErrBadCatalog       = Iface + ".Error.BadCatalog"
)

// Caller appelle une méthode du helper ; remplacé par un faux en mode simulation.
type Caller interface {
	Call(method string, out []any, args ...any) error
}

type Bus struct{}

func (Bus) Call(method string, out []any, args ...any) error {
	conn, err := dbus.SystemBus()
	if err != nil {
		return api.ErrUnavailable
	}
	call := conn.Object(Name, Path).Call(Iface+"."+method, 0, args...)
	if call.Err != nil {
		return translate(call.Err)
	}
	if len(out) > 0 {
		if err := call.Store(out...); err != nil {
			return api.ErrUnavailable
		}
	}
	return nil
}

// translate convertit les erreurs D-Bus en erreurs de l'API (clés de traduction).
func translate(err error) error {
	var e dbus.Error
	if !errors.As(err, &e) {
		return api.ErrUnavailable
	}
	switch {
	case e.Name == ErrNotAuthorized:
		return api.NewError(http.StatusForbidden, "not_authorized")
	case e.Name == ErrInvalid:
		if len(e.Body) > 0 {
			if what, ok := e.Body[0].(string); ok {
				switch what {
				case "last_admin", "exists", "encrypt_needs_password", "encrypted_needs_recovery", "encrypted_autologin":
					return api.NewError(http.StatusBadRequest, "user_"+what)
				case "busy":
					return api.NewError(http.StatusConflict, "busy")
				}
			}
		}
		return api.ErrBadRequest
	case e.Name == ErrWrongPassword:
		return api.NewError(http.StatusForbidden, "wrong_password")
	case e.Name == ErrBadCatalog:
		return api.NewError(http.StatusBadRequest, "bad_catalog")
	case e.Name == ErrWrongRecoveryKey:
		return api.NewError(http.StatusForbidden, "wrong_recovery_key")
	case strings.HasPrefix(e.Name, Iface):
		return api.NewError(http.StatusInternalServerError, "helper_failed")
	default:
		return api.ErrUnavailable
	}
}
