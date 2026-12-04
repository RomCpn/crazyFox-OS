package helper

import (
	"context"
	"strings"

	"github.com/godbus/dbus/v5"
)

// Job : signaux de progression d'une tâche longue du helper (apt, logithèque…).
type Job struct {
	Name    string
	Percent float64
	Message string
	Done    bool // signal Finished
	OK      bool
}

// WatchJobs suit les signaux Progress et Finished du helper ; gone est appelé quand le helper
// disparaît du bus (arrêt, mise à jour de lui-même…).
func WatchJobs(ctx context.Context, fn func(Job), gone func()) {
	conn, err := dbus.SystemBus()
	if err != nil {
		return
	}
	_ = conn.AddMatchSignal(dbus.WithMatchInterface(Iface))
	_ = conn.AddMatchSignal(dbus.WithMatchInterface("org.freedesktop.DBus"), dbus.WithMatchMember("NameOwnerChanged"), dbus.WithMatchArg(0, Name))
	ch := make(chan *dbus.Signal, 32)
	conn.Signal(ch)
	defer conn.RemoveSignal(ch)
	// Seuls les signaux émis par le helper (propriétaire actuel de son nom, suivi par NameOwnerChanged)
	// comptent : un autre programme du bus système ne peut pas simuler une fin de tâche.
	var owner string
	_ = conn.BusObject().Call("org.freedesktop.DBus.GetNameOwner", 0, Name).Store(&owner)
	for {
		select {
		case <-ctx.Done():
			return
		case s := <-ch:
			fromBus := s.Sender == "org.freedesktop.DBus"
			if s.Name == "org.freedesktop.DBus.NameOwnerChanged" && fromBus && len(s.Body) == 3 && s.Body[0] == Name {
				owner, _ = s.Body[2].(string)
			}
			if strings.HasPrefix(s.Name, Iface+".") && (owner == "" || s.Sender != owner) {
				continue
			}
			switch {
			case s.Name == Iface+".Progress" && len(s.Body) == 3:
				job, _ := s.Body[0].(string)
				p, _ := s.Body[1].(float64)
				msg, _ := s.Body[2].(string)
				fn(Job{Name: job, Percent: p, Message: msg})
			case s.Name == Iface+".Finished" && len(s.Body) == 3:
				job, _ := s.Body[0].(string)
				ok, _ := s.Body[1].(bool)
				msg, _ := s.Body[2].(string)
				fn(Job{Name: job, Done: true, OK: ok, Message: msg})
			case s.Name == "org.freedesktop.DBus.NameOwnerChanged" && fromBus && len(s.Body) == 3 && s.Body[0] == Name && s.Body[2] == "":
				gone()
			}
		}
	}
}
