// Package printers : imprimantes (CUPS), impression sans pilote (IPP Everywhere).
package printers

import (
	"context"
	"net/http"
	"regexp"
	"strings"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/bus"
)

type Printer struct {
	Name    string `json:"name"`
	Info    string `json:"info"`
	Model   string `json:"model"`
	URI     string `json:"uri"`
	State   string `json:"state"` // idle, printing, stopped
	Default bool   `json:"default"`
	Jobs    int    `json:"jobs"`
}

type Found struct {
	URI  string `json:"uri"`
	Info string `json:"info"`
}

type Backend interface {
	List() ([]Printer, error)
	Discover() ([]Found, error)
	Add(name, uri string) error
	SetDefault(name string) error
	Remove(name string) error
	TestPage(name string) error
	CancelAll(name string) error
}

var (
	nameRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	uriRe  = regexp.MustCompile(`^(ipp|ipps|dnssd|usb|socket|lpd)://[^\s'"]{1,400}$`)
)

// PrinterName : nom CUPS valide à partir d'une description (« HP LaserJet 400 » → « HP_LaserJet_400 »).
func PrinterName(info string) string {
	var b strings.Builder
	for _, r := range info {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-':
			b.WriteRune(r)
		case r == ' ' || r == '_' || r == '.':
			b.WriteRune('_')
		}
	}
	name := strings.Trim(b.String(), "_")
	if len(name) > 64 {
		name = name[:64]
	}
	if name == "" {
		name = "Imprimante"
	}
	return name
}

type Module struct {
	backend Backend
	bus     *bus.Bus
}

func New(b Backend) *Module { return &Module{backend: b} }

func (m *Module) Name() string                          { return "printers" }
func (m *Module) Start(ctx context.Context, b *bus.Bus) { m.bus = b }

func (m *Module) list(w http.ResponseWriter, err error) {
	if err != nil {
		api.Fail(w, err)
		return
	}
	list, err := m.backend.List()
	if err != nil {
		api.Fail(w, err)
		return
	}
	api.OK(w, list)
}

func (m *Module) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/printers", func(w http.ResponseWriter, r *http.Request) { m.list(w, nil) })
	mux.HandleFunc("GET /api/printers/discover", func(w http.ResponseWriter, r *http.Request) {
		found, err := m.backend.Discover()
		if err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, found)
	})
	mux.HandleFunc("POST /api/printers", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			URI  string `json:"uri"`
			Info string `json:"info"`
		}
		if err := api.Decode(r, &b); err != nil || !uriRe.MatchString(b.URI) || len(b.Info) > 128 {
			api.Fail(w, api.ErrBadRequest)
			return
		}
		m.list(w, m.backend.Add(PrinterName(b.Info), b.URI))
	})
	action := func(name string, do func(string) error) {
		mux.HandleFunc("POST /api/printers/{name}/"+name, func(w http.ResponseWriter, r *http.Request) {
			p := r.PathValue("name")
			if !nameRe.MatchString(p) {
				api.Fail(w, api.ErrBadRequest)
				return
			}
			m.list(w, do(p))
		})
	}
	action("default", m.backend.SetDefault)
	action("remove", m.backend.Remove)
	action("test", m.backend.TestPage)
	action("cancel", m.backend.CancelAll)
}
