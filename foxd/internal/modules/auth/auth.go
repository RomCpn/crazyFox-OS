// Package auth : agent d'authentification polkit de la session. Quand une action demande le mot de passe
// d'un administrateur (compte standard qui installe un logiciel, fait une mise à jour…), polkit appelle
// cet agent ; foxd ouvre l'écran « auth » du shell, puis vérifie le mot de passe saisi avec
// polkit-agent-helper-1 (PAM). Le mot de passe ne fait que traverser foxd, il n'est jamais conservé.
package auth

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/bus"
)

const (
	agentPath  = dbus.ObjectPath("/org/crazyfox/AuthenticationAgent")
	agentIface = "org.freedesktop.PolicyKit1.AuthenticationAgent"
	helperBin  = "/usr/lib/polkit-1/polkit-agent-helper-1"
	maxTries   = 3
)

// Admin : compte qui peut autoriser l'action.
type Admin struct {
	Name     string `json:"name"`
	FullName string `json:"full_name"`
}

// Request : demande en cours, telle que la page la voit.
type Request struct {
	ID      string  `json:"id"`
	Message string  `json:"message"`
	Admins  []Admin `json:"admins"`
	Tries   int     `json:"tries"` // essais ratés
}

type answer struct {
	user, password string
	cancel         bool
}

type pending struct {
	req    Request
	cookie string
	answer chan answer
	result chan error // réponse au POST /api/auth/respond
}

type Module struct {
	bus      *bus.Bus
	mu       sync.Mutex
	cur      *pending
	disabled bool
	// passwordless : administrateurs sans mot de passe (foxd-helper) ; nil = inconnu.
	passwordless func() []string
}

// New : disabled en simulation (pas de polkit). passwordless : administrateurs sans mot de passe, pour qui
// rien n'est demandé.
func New(disabled bool, passwordless func() []string) *Module {
	return &Module{disabled: disabled, passwordless: passwordless}
}

func (m *Module) Name() string { return "auth" }

func (m *Module) Start(ctx context.Context, b *bus.Bus) {
	m.bus = b
	if m.disabled {
		return
	}
	go m.register(ctx)
}

// register exporte l'agent et l'inscrit auprès de polkit pour la session graphique de l'utilisateur
// (nouvel essai toutes les 10 s tant que la session n'est pas trouvée).
func (m *Module) register(ctx context.Context) {
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		log.Printf("auth : bus système : %v", err)
		return
	}
	if err := conn.Export(&agent{m}, agentPath, agentIface); err != nil {
		log.Printf("auth : %v", err)
		return
	}
	for {
		id, err := sessionID(conn)
		if err == nil {
			subject := struct {
				Kind    string
				Details map[string]dbus.Variant
			}{"unix-session", map[string]dbus.Variant{"session-id": dbus.MakeVariant(id)}}
			err = conn.Object("org.freedesktop.PolicyKit1", "/org/freedesktop/PolicyKit1/Authority").
				Call("org.freedesktop.PolicyKit1.Authority.RegisterAuthenticationAgent", 0,
					subject, locale(), string(agentPath)).Err
			if err == nil {
				log.Printf("auth : agent polkit inscrit (session %s)", id)
				<-ctx.Done()
				conn.Close()
				return
			}
		}
		log.Printf("auth : inscription de l'agent : %v", err)
		select {
		case <-ctx.Done():
			conn.Close()
			return
		case <-time.After(10 * time.Second):
		}
	}
}

// sessionID : session graphique de l'utilisateur (foxd est un service systemd, hors de la session).
func sessionID(conn *dbus.Conn) (string, error) {
	if id := os.Getenv("XDG_SESSION_ID"); id != "" {
		return id, nil
	}
	var userPath dbus.ObjectPath
	if err := conn.Object("org.freedesktop.login1", "/org/freedesktop/login1").
		Call("org.freedesktop.login1.Manager.GetUser", 0, uint32(os.Getuid())).Store(&userPath); err != nil {
		return "", err
	}
	v, err := conn.Object("org.freedesktop.login1", userPath).GetProperty("org.freedesktop.login1.User.Display")
	if err != nil {
		return "", err
	}
	if d, ok := v.Value().([]any); ok && len(d) == 2 {
		if id, ok := d[0].(string); ok && id != "" {
			return id, nil
		}
	}
	return "", errors.New("aucune session graphique")
}

func locale() string {
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	return "fr_FR.UTF-8"
}

// agent : méthodes appelées par polkitd.
type agent struct{ m *Module }

type identity struct {
	Kind    string
	Details map[string]dbus.Variant
}

func (a *agent) BeginAuthentication(actionID, message, iconName string, details map[string]string,
	cookie string, identities []identity) *dbus.Error {
	return a.m.begin(actionID, message, cookie, identities)
}

func (a *agent) CancelAuthentication(cookie string) *dbus.Error {
	a.m.mu.Lock()
	p := a.m.cur
	a.m.mu.Unlock()
	if p != nil && p.cookie == cookie {
		select {
		case p.answer <- answer{cancel: true}:
		default:
		}
	}
	return nil
}

var (
	errCancelled = dbus.NewError("org.freedesktop.PolicyKit1.Error.Cancelled", []any{"annulé"})
	errFailed    = dbus.NewError("org.freedesktop.PolicyKit1.Error.Failed", []any{"échec"})
)

// crazyfoxAction : actions de foxd-helper (réglages de CrazyFox), les seules validées sans rien afficher
// pour un administrateur sans mot de passe.
func crazyfoxAction(id string) bool { return strings.HasPrefix(id, "org.crazyfox.helper.") }

func (m *Module) begin(actionID, message, cookie string, identities []identity) *dbus.Error {
	admins := adminsOf(identities)
	if len(admins) == 0 {
		return errFailed
	}
	// Administrateur sans mot de passe : une demande de CrazyFox est validée sans rien afficher (mot de
	// passe vide, accepté par PAM avec nullok, comme à l'écran de connexion). Celle d'un autre programme
	// (pkexec, logiciel tiers) affiche la fenêtre : rien ne devient administrateur à l'insu de l'utilisateur,
	// même lancé par un autre compte de l'ordinateur ; elle se valide par Entrée.
	if m.passwordless != nil && crazyfoxAction(actionID) {
		for _, name := range m.passwordless() {
			if allowed(admins, name) && check(cookie, name, "") == nil {
				return nil
			}
		}
	}
	sum := sha256.Sum256([]byte(cookie))
	p := &pending{req: Request{ID: hex.EncodeToString(sum[:8]), Message: message, Admins: admins},
		cookie: cookie, answer: make(chan answer), result: make(chan error, 1)}
	m.mu.Lock()
	if m.cur != nil { // une seule demande à la fois : polkit réessaiera
		m.mu.Unlock()
		return errFailed
	}
	m.cur = p
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.cur = nil
		m.mu.Unlock()
		m.bus.Publish("auth.done", map[string]string{"id": p.req.ID})
	}()
	m.bus.Publish("auth.request", p.req)
	for {
		var ans answer
		select {
		case ans = <-p.answer:
		case <-time.After(5 * time.Minute):
			return errCancelled
		}
		if ans.cancel {
			return errCancelled
		}
		if !allowed(admins, ans.user) {
			p.result <- api.ErrBadRequest
			continue
		}
		err := check(cookie, ans.user, ans.password)
		if err == nil {
			p.result <- nil
			return nil
		}
		m.mu.Lock()
		p.req.Tries++
		tries := p.req.Tries
		m.mu.Unlock()
		p.result <- api.NewError(http.StatusForbidden, "wrong_password")
		if tries >= maxTries {
			return errFailed
		}
	}
}

func allowed(admins []Admin, name string) bool {
	for _, a := range admins {
		if a.Name == name {
			return true
		}
	}
	return false
}

// adminsOf : comptes Unix proposés par polkit (administrateurs), avec leur nom affiché.
func adminsOf(ids []identity) []Admin {
	var out []Admin
	for _, id := range ids {
		if id.Kind != "unix-user" {
			continue
		}
		uid, ok := id.Details["uid"].Value().(uint32)
		if !ok {
			continue
		}
		u, err := user.LookupId(strconv.FormatUint(uint64(uid), 10))
		if err != nil || uid == 0 {
			continue // root : jamais proposé (compte désactivé sur CrazyFox)
		}
		full, _, _ := strings.Cut(u.Name, ",")
		if full == "" {
			full = u.Username
		}
		out = append(out, Admin{Name: u.Username, FullName: full})
	}
	return out
}

// check vérifie le mot de passe par polkit-agent-helper-1 : le cookie sur l'entrée standard, puis
// la conversation PAM (« PAM_PROMPT_ECHO_OFF … » → mot de passe), jusqu'à SUCCESS ou FAILURE.
func check(cookie, name, password string) error {
	cmd := exec.Command(helperBin, name)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	defer cmd.Wait()
	defer stdin.Close()
	if _, err := io.WriteString(stdin, cookie+"\n"); err != nil {
		return err
	}
	sc := bufio.NewScanner(stdout)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "PAM_PROMPT_ECHO_OFF"):
			if _, err := io.WriteString(stdin, password+"\n"); err != nil {
				return err
			}
		case strings.HasPrefix(line, "PAM_PROMPT_ECHO_ON"):
			if _, err := io.WriteString(stdin, name+"\n"); err != nil {
				return err
			}
		case line == "SUCCESS":
			return nil
		case line == "FAILURE":
			return errors.New("refusé")
		}
	}
	return fmt.Errorf("polkit-agent-helper-1 : fin inattendue")
}

func (m *Module) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/auth", func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.cur == nil {
			api.OK(w, nil)
			return
		}
		api.OK(w, m.cur.req)
	})
	// Réponse de l'écran « auth » : renvoie seulement quand le mot de passe a été vérifié.
	mux.HandleFunc("POST /api/auth/respond", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			ID       string `json:"id"`
			User     string `json:"user"`
			Password string `json:"password"`
			Cancel   bool   `json:"cancel"`
		}
		if err := api.Decode(r, &b); err != nil {
			api.Fail(w, err)
			return
		}
		m.mu.Lock()
		p := m.cur
		m.mu.Unlock()
		if p == nil || p.req.ID != b.ID {
			api.Fail(w, api.NewError(http.StatusNotFound, "not_found"))
			return
		}
		select {
		case p.answer <- answer{user: b.User, password: b.Password, cancel: b.Cancel}:
		case <-time.After(5 * time.Second):
			api.Fail(w, api.NewError(http.StatusConflict, "busy"))
			return
		}
		if b.Cancel {
			api.OK(w, nil)
			return
		}
		if err := <-p.result; err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, nil)
	})
}
