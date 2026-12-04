// Package users : comptes de l'ordinateur (lecture directe, modifications par foxd-helper).
package users

import (
	"context"
	"net/http"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/bus"
	"crazyfox/foxd/internal/helper"
)

type User struct {
	Name      string `json:"name"`
	FullName  string `json:"full_name"`
	Admin     bool   `json:"admin"`
	Current   bool   `json:"current"`
	Autologin bool   `json:"autologin"`
	Encrypted bool   `json:"encrypted"` // dossier personnel chiffré (fscrypt)
	Avatar    bool   `json:"avatar"`    // photo choisie (AvatarDir/<nom>)
	// NoPassword : administrateur sans mot de passe (avertissement dans Réglages > Comptes quand
	// l'ordinateur a d'autres comptes : ils peuvent prendre ses droits).
	NoPassword bool `json:"no_password,omitempty"`
}

// Source : lecture des comptes (fichiers système, ou simulation).
type Source interface {
	List() []User
}

type Module struct {
	source Source
	helper helper.Caller
	bus    *bus.Bus
	// Passwordless : administrateurs sans mot de passe (foxd-helper) ; nil : inconnu.
	Passwordless func() []string
}

// list : comptes, administrateurs sans mot de passe marqués.
func (m *Module) list() []User {
	l := m.source.List()
	if m.Passwordless == nil {
		return l
	}
	names := m.Passwordless()
	for i := range l {
		l[i].NoPassword = slices.Contains(names, l[i].Name)
	}
	return l
}

func New(s Source, h helper.Caller) *Module { return &Module{source: s, helper: h} }

func (m *Module) Name() string                          { return "users" }
func (m *Module) Start(ctx context.Context, b *bus.Bus) { m.bus = b }

// AvatarDir : photos des comptes (écrites par foxd-helper ; autre dossier en simulation).
var AvatarDir = helper.AvatarDir

func hasAvatar(name string) bool {
	_, err := os.Stat(filepath.Join(AvatarDir, name))
	return err == nil
}

// FirstAccountFile : voir foxd-helper (posé par l'installeur, retiré une fois le compte choisi).
var FirstAccountFile = helper.FirstAccountFile

// firstAccountPending : le compte de cette session attend son nom et son mot de passe.
func (m *Module) firstAccountPending() bool {
	if p, ok := m.source.(interface{ FirstAccountPending() bool }); ok {
		return p.FirstAccountPending() // simulation
	}
	b, err := os.ReadFile(FirstAccountFile)
	if err != nil {
		return false
	}
	u, err := user.Current()
	return err == nil && strings.TrimSpace(string(b)) == u.Username
}

func (m *Module) done(w http.ResponseWriter, err error) {
	if err != nil {
		api.Fail(w, err)
		return
	}
	list := m.list()
	if m.bus != nil {
		m.bus.Publish("users.changed", list)
	}
	api.OK(w, list)
}

func (m *Module) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/users", func(w http.ResponseWriter, r *http.Request) { api.OK(w, m.list()) })
	mux.HandleFunc("POST /api/users", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Name     string `json:"name"`
			FullName string `json:"full_name"`
			Password string `json:"password"`
			Admin    bool   `json:"admin"`
			Encrypt  bool   `json:"encrypt"`
		}
		if err := api.Decode(r, &b); err != nil {
			api.Fail(w, err)
			return
		}
		var key string
		if err := m.helper.Call("CreateUser", []any{&key}, b.Name, b.FullName, b.Password, b.Admin, b.Encrypt); err != nil {
			api.Fail(w, err)
			return
		}
		list := m.list()
		if m.bus != nil {
			m.bus.Publish("users.changed", list)
		}
		// La clé de récupération n'est montrée qu'une fois : elle n'est conservée nulle part.
		api.OK(w, map[string]any{"users": list, "recovery_key": key})
	})
	mux.HandleFunc("POST /api/users/{name}/recover", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Key      string `json:"key"`
			Password string `json:"password"`
		}
		if err := api.Decode(r, &b); err != nil {
			api.Fail(w, err)
			return
		}
		m.done(w, m.helper.Call("RecoverPassword", nil, r.PathValue("name"), b.Key, b.Password))
	})
	mux.HandleFunc("POST /api/users/{name}/delete", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			RemoveHome bool `json:"remove_home"`
		}
		if err := api.Decode(r, &b); err != nil {
			api.Fail(w, err)
			return
		}
		m.done(w, m.helper.Call("DeleteUser", nil, r.PathValue("name"), b.RemoveHome))
	})
	mux.HandleFunc("POST /api/users/{name}/password", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Current  string `json:"current"`
			Password string `json:"password"`
		}
		if err := api.Decode(r, &b); err != nil {
			api.Fail(w, err)
			return
		}
		m.done(w, m.helper.Call("SetPassword", nil, r.PathValue("name"), b.Current, b.Password))
	})
	mux.HandleFunc("POST /api/users/{name}/admin", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Admin bool `json:"admin"`
		}
		if err := api.Decode(r, &b); err != nil {
			api.Fail(w, err)
			return
		}
		m.done(w, m.helper.Call("SetAdmin", nil, r.PathValue("name"), b.Admin))
	})
	mux.HandleFunc("POST /api/users/{name}/full-name", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			FullName string `json:"full_name"`
		}
		if err := api.Decode(r, &b); err != nil {
			api.Fail(w, err)
			return
		}
		m.done(w, m.helper.Call("SetFullName", nil, r.PathValue("name"), b.FullName))
	})
	// Premier compte (après l'installation) : nom affiché et mot de passe choisis dans l'accueil.
	mux.HandleFunc("GET /api/users/first-account", func(w http.ResponseWriter, r *http.Request) {
		api.OK(w, map[string]bool{"pending": m.firstAccountPending()})
	})
	mux.HandleFunc("POST /api/users/first-account", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			FullName string `json:"full_name"`
			Password string `json:"password"`
		}
		if err := api.Decode(r, &b); err != nil {
			api.Fail(w, err)
			return
		}
		m.done(w, m.helper.Call("SetupFirstAccount", nil, b.FullName, b.Password))
	})
	// Photo du compte : PNG carrée (256 px) préparée par Réglages > Comptes, en base64 ; vide = retirer.
	mux.HandleFunc("GET /api/users/{name}/avatar", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		if strings.ContainsAny(name, "/.") || name == "" {
			api.Fail(w, api.ErrBadRequest)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, filepath.Join(AvatarDir, name))
	})
	mux.HandleFunc("POST /api/users/{name}/avatar", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			PNG []byte `json:"png"` // base64 en JSON
		}
		if err := api.DecodeLimit(r, &b, api.MaxUpload); err != nil {
			api.Fail(w, err)
			return
		}
		m.done(w, m.helper.Call("SetAvatar", nil, r.PathValue("name"), b.PNG))
	})
	mux.HandleFunc("POST /api/users/autologin", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Name string `json:"name"` // "" : désactiver
		}
		if err := api.Decode(r, &b); err != nil {
			api.Fail(w, err)
			return
		}
		m.done(w, m.helper.Call("SetAutologin", nil, b.Name))
	})
}

// System lit /etc/passwd et /etc/group ; le chiffrement est demandé au helper.
type System struct {
	GreetdConfig string
	Helper       helper.Caller
}

func (s System) List() []User {
	me, _ := user.Current()
	admins := map[string]bool{}
	for _, n := range helper.Admins() {
		admins[n] = true
	}
	auto := helper.Autologin(s.GreetdConfig)
	encrypted := map[string]bool{}
	var names []string
	if s.Helper != nil && s.Helper.Call("EncryptedUsers", []any{&names}) == nil {
		for _, n := range names {
			encrypted[n] = true
		}
	}
	list := []User{}
	for _, a := range helper.Accounts() {
		list = append(list, User{Name: a.Name, FullName: a.FullName, Admin: admins[a.Name],
			Current: me != nil && me.Username == a.Name, Autologin: auto == a.Name, Encrypted: encrypted[a.Name], Avatar: hasAvatar(a.Name)})
	}
	return list
}

// Mock : deux comptes fictifs, modifiés par le faux helper.
type Mock struct {
	mu   sync.Mutex
	list []User
	// FirstPending : premier compte à choisir (CRAZYFOX_MOCK_FIRST_ACCOUNT=1 pour tester l'accueil).
	FirstPending bool
}

func (m *Mock) FirstAccountPending() bool { m.mu.Lock(); defer m.mu.Unlock(); return m.FirstPending }

func NewMock() *Mock {
	return &Mock{FirstPending: os.Getenv("CRAZYFOX_MOCK_FIRST_ACCOUNT") == "1", list: []User{
		{Name: "renard", FullName: "Renard Roux", Admin: true, Current: true, Autologin: true},
		{Name: "lea", FullName: "Léa"},
	}}
}

func (m *Mock) List() []User { m.mu.Lock(); defer m.mu.Unlock(); return append([]User{}, m.list...) }

// Apply simule les actions du helper sur la liste (out : valeurs de retour).
func (m *Mock) Apply(method string, out []any, args ...any) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	find := func(name string) int {
		for i, u := range m.list {
			if u.Name == name {
				return i
			}
		}
		return -1
	}
	switch method {
	case "CreateUser":
		if find(args[0].(string)) >= 0 {
			return api.NewError(400, "user_exists")
		}
		enc := args[4].(bool)
		if enc && args[2].(string) == "" {
			return api.NewError(400, "user_encrypt_needs_password")
		}
		m.list = append(m.list, User{Name: args[0].(string), FullName: args[1].(string), Admin: args[3].(bool), Encrypted: enc})
		if enc && out != nil {
			*out[0].(*string) = "K7QX-M2PA-RW9D-T4HN-ZC8E-V3LB"
		}
	case "DeleteUser":
		if i := find(args[0].(string)); i >= 0 && !m.list[i].Current {
			m.list = append(m.list[:i], m.list[i+1:]...)
		}
	case "SetAdmin":
		if i := find(args[0].(string)); i >= 0 {
			m.list[i].Admin = args[1].(bool)
		}
	case "SetFullName":
		if i := find(args[0].(string)); i >= 0 {
			m.list[i].FullName = args[1].(string)
		}
	case "SetPassword":
		if i := find(args[0].(string)); i >= 0 && m.list[i].Current && args[1].(string) != "renard123" {
			return api.NewError(403, "wrong_password")
		} else if i >= 0 && m.list[i].Encrypted && !m.list[i].Current {
			return api.NewError(400, "user_encrypted_needs_recovery")
		}
	case "RecoverPassword":
		if args[1].(string) != "K7QX-M2PA-RW9D-T4HN-ZC8E-V3LB" {
			return api.NewError(403, "wrong_recovery_key")
		}
	case "SetAvatar":
		name, png := args[0].(string), args[1].([]byte)
		i := find(name)
		if i < 0 {
			return api.ErrBadRequest
		}
		_ = os.MkdirAll(AvatarDir, 0o755)
		if len(png) == 0 {
			_ = os.Remove(filepath.Join(AvatarDir, name))
		} else {
			_ = os.WriteFile(filepath.Join(AvatarDir, name), png, 0o644)
		}
		m.list[i].Avatar = len(png) > 0
	case "SetupFirstAccount":
		if !m.FirstPending {
			return api.NewError(400, "user_no_first_account")
		}
		for i := range m.list {
			if m.list[i].Current {
				m.list[i].FullName, m.list[i].Autologin = args[0].(string), false
			}
		}
		m.FirstPending = false
	case "SetAutologin":
		if i := find(args[0].(string)); i >= 0 && m.list[i].Encrypted {
			return api.NewError(400, "user_encrypted_autologin")
		}
		for i := range m.list {
			m.list[i].Autologin = m.list[i].Name == args[0].(string)
		}
	}
	return nil
}
