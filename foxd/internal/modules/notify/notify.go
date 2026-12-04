// Package notify : serveur de notifications freedesktop (org.freedesktop.Notifications).
// Les applications envoient leurs notifications par D-Bus ; le shell les affiche.
package notify

import (
	"context"
	"html"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/bus"
)

const (
	path  = "/org/freedesktop/Notifications"
	iface = "org.freedesktop.Notifications"
	keep  = 50 // historique conservé
)

// Raisons de fermeture (spécification) : 2 = fermée par l'utilisateur, 3 = par CloseNotification.
const (
	closedDismissed = 2
	closedByCall    = 3
)

type Action struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

type Notification struct {
	ID      uint32   `json:"id"`
	App     string   `json:"app"`
	Summary string   `json:"summary"`
	Body    string   `json:"body"`
	Actions []Action `json:"actions"`
	Urgency int      `json:"urgency"` // 0 faible, 1 normale, 2 critique
	Time    int64    `json:"time"`    // ms depuis 1970
	// sender : programme qui l'a envoyée par D-Bus (vide : foxd) ; lui seul peut la remplacer ou la fermer.
	sender string
}

type Module struct {
	mu   sync.Mutex
	list []Notification // plus récente en premier
	next uint32
	bus  *bus.Bus
	conn *dbus.Conn
	// OnAdded : appelé pour chaque nouvelle notification (son des notifications), facultatif.
	OnAdded func(n Notification)
}

func New() *Module { return &Module{} }

func (m *Module) Name() string { return "notify" }

func (m *Module) Start(ctx context.Context, b *bus.Bus) {
	m.bus = b
	conn, err := dbus.SessionBus()
	if err != nil {
		log.Printf("notifications : bus de session indisponible (%v)", err)
		return
	}
	if err := conn.Export(dbusServer{m}, path, iface); err != nil {
		log.Printf("notifications : %v", err)
		return
	}
	reply, err := conn.RequestName(iface, dbus.NameFlagDoNotQueue)
	if err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		log.Printf("notifications : le nom %s est déjà pris par un autre service", iface)
		return
	}
	m.conn = conn
}

// Add enregistre une notification (ou en remplace une) et prévient le shell.
func (m *Module) Add(n Notification, replaces uint32) uint32 {
	m.mu.Lock()
	if replaces != 0 {
		m.removeLocked(replaces)
		n.ID = replaces
	} else {
		m.next++
		n.ID = m.next
	}
	n.Time = time.Now().UnixMilli()
	m.list = append([]Notification{n}, m.list...)
	if len(m.list) > keep {
		m.list = m.list[:keep]
	}
	m.mu.Unlock()
	if m.bus != nil {
		m.bus.Publish("notify.added", n)
	}
	if m.OnAdded != nil {
		go m.OnAdded(n)
	}
	return n.ID
}

func (m *Module) removeLocked(id uint32) bool {
	for i, n := range m.list {
		if n.ID == id {
			m.list = append(m.list[:i], m.list[i+1:]...)
			return true
		}
	}
	return false
}

func (m *Module) Remove(id uint32, reason uint32) bool {
	m.mu.Lock()
	ok := m.removeLocked(id)
	m.mu.Unlock()
	if !ok {
		return false
	}
	if m.bus != nil {
		m.bus.Publish("notify.removed", map[string]uint32{"id": id})
	}
	if m.conn != nil {
		_ = m.conn.Emit(path, iface+".NotificationClosed", id, reason)
	}
	return true
}

func (m *Module) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/notifications", func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		list := append([]Notification{}, m.list...)
		m.mu.Unlock()
		api.OK(w, list)
	})
	mux.HandleFunc("POST /api/notifications/{id}/dismiss", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.ParseUint(r.PathValue("id"), 10, 32)
		m.Remove(uint32(id), closedDismissed)
		api.OK(w, nil)
	})
	mux.HandleFunc("POST /api/notifications/{id}/action", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Key string `json:"key"`
		}
		if err := api.Decode(r, &body); err != nil {
			api.Fail(w, err)
			return
		}
		id64, _ := strconv.ParseUint(r.PathValue("id"), 10, 32)
		id := uint32(id64)
		if m.conn != nil {
			_ = m.conn.Emit(path, iface+".ActionInvoked", id, body.Key)
		}
		m.Remove(id, closedDismissed)
		api.OK(w, nil)
	})
	mux.HandleFunc("POST /api/notifications/clear", func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		ids := make([]uint32, len(m.list))
		for i, n := range m.list {
			ids[i] = n.ID
		}
		m.mu.Unlock()
		for _, id := range ids {
			m.Remove(id, closedDismissed)
		}
		api.OK(w, nil)
	})
}

var tags = regexp.MustCompile(`<[^>]*>`)

// plain : le corps peut contenir un peu de balisage ; on n'affiche que le texte.
func plain(s string) string { return html.UnescapeString(tags.ReplaceAllString(s, "")) }

// dbusServer expose les méthodes de la spécification sur le bus de session.
type dbusServer struct{ m *Module }

func (s dbusServer) GetCapabilities() ([]string, *dbus.Error) {
	return []string{"body", "actions"}, nil
}

func (s dbusServer) Notify(sender dbus.Sender, app string, replaces uint32, icon, summary, body string,
	actions []string, hints map[string]dbus.Variant, timeout int32) (uint32, *dbus.Error) {
	// Le nom « CrazyFox » est réservé aux avis du système : une application ne peut pas s'en servir pour
	// faire passer une fausse demande (mot de passe, mise à jour).
	if strings.EqualFold(strings.TrimSpace(app), "crazyfox") || strings.TrimSpace(app) == "" {
		app = "Application"
	}
	n := Notification{App: app, Summary: plain(summary), Body: plain(body), Urgency: 1, Actions: []Action{}, sender: string(sender)}
	// Remplacer une notification : seulement une des siennes (sinon, nouvelle notification).
	if replaces != 0 && !s.m.sentBy(replaces, string(sender)) {
		replaces = 0
	}
	for i := 0; i+1 < len(actions); i += 2 {
		// « open:<surface> » est réservé aux notifications de CrazyFox : une application ne peut pas,
		// derrière un libellé trompeur, ouvrir l'installeur ou les réglages.
		if strings.HasPrefix(actions[i], "open:") {
			continue
		}
		n.Actions = append(n.Actions, Action{Key: actions[i], Label: actions[i+1]})
	}
	if u, ok := hints["urgency"]; ok {
		if b, ok := u.Value().(byte); ok {
			n.Urgency = int(b)
		}
	}
	return s.m.Add(n, replaces), nil
}

func (s dbusServer) CloseNotification(sender dbus.Sender, id uint32) *dbus.Error {
	// Une application ne ferme que ses propres notifications (pas l'avis « Sauvegarde en cours »).
	if s.m.sentBy(id, string(sender)) {
		s.m.Remove(id, closedByCall)
	}
	return nil
}

// sentBy : la notification id a été envoyée par sender (par D-Bus).
func (m *Module) sentBy(id uint32, sender string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, n := range m.list {
		if n.ID == id {
			return sender != "" && n.sender == sender
		}
	}
	return false
}

func (s dbusServer) GetServerInformation() (string, string, string, string, *dbus.Error) {
	return "CrazyFox", "CrazyFox", "0.1", "1.2", nil
}
