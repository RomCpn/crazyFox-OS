package printers

import (
	"net/http"
	"strings"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/helper"
	"crazyfox/foxd/internal/osutil"
)

// CUPS : commandes lpstat, lpinfo, lpadmin (l'utilisateur fait partie du groupe lpadmin).
type CUPS struct{}

func out(name string, args ...string) (string, error) {
	b, err := osutil.Output(name, args...)
	return string(b), err
}

func do(name string, args ...string) error {
	if err := osutil.Run(name, args...); err != nil {
		return api.NewError(400, "printer_failed")
	}
	return nil
}

func (CUPS) List() ([]Printer, error) {
	list := []Printer{}
	status, err := out("lpstat", "-p")
	if err != nil && !strings.Contains(status, "printer") {
		if osutil.Run("lpstat", "-r") != nil {
			return nil, api.ErrUnavailable // CUPS ne tourne pas
		}
		return list, nil
	}
	def, _ := out("lpstat", "-d")
	_, defName, _ := strings.Cut(strings.TrimSpace(def), ": ")
	jobs, _ := out("lpstat", "-o")
	for _, l := range strings.Split(status, "\n") {
		if !strings.HasPrefix(l, "printer ") {
			continue
		}
		f := strings.Fields(l)
		p := Printer{Name: f[1], State: "idle", Default: f[1] == defName}
		switch {
		case strings.Contains(l, "disabled"):
			p.State = "stopped"
		case strings.Contains(l, "now printing"):
			p.State = "printing"
		}
		opts, _ := out("lpoptions", "-p", p.Name)
		p.Info, p.Model, p.URI = option(opts, "printer-info"), option(opts, "printer-make-and-model"), option(opts, "device-uri")
		if p.Info == "" {
			p.Info = p.Name
		}
		for _, j := range strings.Split(jobs, "\n") {
			if strings.HasPrefix(j, p.Name+"-") {
				p.Jobs++
			}
		}
		list = append(list, p)
	}
	return list, nil
}

// option lit une valeur de lpoptions : clé='valeur avec espaces' ou clé=valeur.
func option(s, key string) string {
	i := strings.Index(s, key+"=")
	if i < 0 {
		return ""
	}
	v := s[i+len(key)+1:]
	if strings.HasPrefix(v, "'") {
		end := strings.Index(v[1:], "'")
		if end >= 0 {
			return v[1 : end+1]
		}
	}
	v, _, _ = strings.Cut(v, " ")
	return v
}

// Discover : imprimantes réseau (dnssd, ipp) et USB sans pilote (ipp-usb).
func (CUPS) Discover() ([]Found, error) {
	s, err := out("lpinfo", "--include-schemes", "dnssd,ipp,ipps,usb", "-l", "-v")
	if err != nil {
		return nil, api.ErrUnavailable
	}
	var found []Found
	var cur *Found
	for _, l := range strings.Split(s, "\n") {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "Device: uri = ") {
			found = append(found, Found{URI: strings.TrimPrefix(t, "Device: uri = ")})
			cur = &found[len(found)-1]
		} else if cur != nil && strings.HasPrefix(t, "info = ") {
			cur.Info = strings.TrimPrefix(t, "info = ")
		}
	}
	out := []Found{}
	for _, f := range found {
		if strings.Contains(f.URI, "://") && f.URI != "usb://" && !strings.HasSuffix(f.URI, "://") {
			out = append(out, f)
		}
	}
	return out, nil
}

// errAdminOnly : ajouter ou retirer une imprimante (groupe lpadmin) est réservé aux administrateurs.
var errAdminOnly = api.NewError(http.StatusForbidden, "printers_admin_only")

// Add : impression sans pilote (IPP Everywhere) ; la première imprimante devient celle par défaut.
func (c CUPS) Add(name, uri string) error {
	if !helper.IsAdmin() {
		return errAdminOnly
	}
	if err := do("lpadmin", "-p", name, "-E", "-v", uri, "-m", "everywhere"); err != nil {
		_ = osutil.Run("lpadmin", "-x", name) // pas de file « brute » à moitié configurée
		return err
	}
	if list, _ := c.List(); len(list) == 1 {
		_ = do("lpadmin", "-d", name)
	}
	return nil
}

// SetDefault : pour tout l'ordinateur (administrateur), sinon pour ce compte seul (~/.cups/lpoptions, lu
// aussi par lpstat -d).
func (CUPS) SetDefault(name string) error {
	if !helper.IsAdmin() {
		return do("lpoptions", "-d", name)
	}
	return do("lpadmin", "-d", name)
}

func (CUPS) Remove(name string) error {
	if !helper.IsAdmin() {
		return errAdminOnly
	}
	return do("lpadmin", "-x", name)
}
func (CUPS) TestPage(name string) error {
	return do("lp", "-d", name, "-t", "Page de test CrazyFox", "/usr/share/cups/data/testprint")
}
func (CUPS) CancelAll(name string) error { return do("cancel", "-a", name) }
