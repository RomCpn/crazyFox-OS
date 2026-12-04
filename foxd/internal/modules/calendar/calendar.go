// Package calendar : l'agenda personnel, rangé dans Documents/Agenda/agenda.ics (format iCalendar) : visible
// dans Thunar, emporté par la sauvegarde USB, lisible par Thunderbird ou un téléphone. Rappels en
// notification : un seul minuteur, jusqu'au prochain rappel (rien ne tourne entre-temps), recalculé à chaque
// modification du fichier et à la sortie de veille (le minuteur de Go ne compte pas le temps de veille).
package calendar

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/bus"
	"crazyfox/foxd/internal/osutil"
)

const (
	maxFile   = 8 << 20             // fichier de l'agenda lu au plus
	horizon   = 31 * 24 * time.Hour // le minuteur se réveille au plus tard une fois par mois
	lateLimit = time.Hour           // rappel manqué (ordinateur éteint, en veille) : montré s'il date de moins d'une heure
)

// Config : réglages de l'agenda (~/.config/crazyfox/calendar.json).
type Config struct {
	Holidays string `json:"holidays"` // fr, none
}

type Module struct {
	mu       sync.Mutex
	path     string // agenda.ics
	cfgPath  string
	roots    []*component
	events   []*ev
	cfg      Config
	bus      *bus.Bus
	timer    *time.Timer
	notified map[string]time.Time // rappels déjà montrés (rendez-vous et date)
	now      func() time.Time

	// Notify montre un rappel (posé par main).
	Notify func(o Occurrence)
	// OpenDir ouvre le dossier dans le gestionnaire de fichiers (posé par main).
	OpenDir func(dir string) error
	// Sleep : sortie de veille suivie par logind (faux en simulation).
	Sleep bool
}

// DefaultPath : Documents/Agenda/agenda.ics (documents : dossier Documents de user-dirs.dirs).
func DefaultPath(documents, home string) string {
	if documents == "" || documents == home {
		documents = filepath.Join(home, "Documents")
	}
	return filepath.Join(documents, "Agenda", "agenda.ics")
}

func New(path, cfgPath string) *Module {
	return &Module{path: path, cfgPath: cfgPath, notified: map[string]time.Time{}, now: time.Now, Sleep: true,
		cfg: Config{Holidays: "fr"}}
}

func (m *Module) Name() string { return "calendar" }

var (
	errMissing = api.NewError(http.StatusNotFound, "agenda_missing")
	errBadFile = api.NewError(http.StatusBadRequest, "agenda_bad_file")
	errInvalid = api.NewError(http.StatusBadRequest, "agenda_invalid")
)

func (m *Module) Start(ctx context.Context, b *bus.Bus) {
	m.bus = b
	if b, err := os.ReadFile(m.cfgPath); err == nil {
		_ = json.Unmarshal(b, &m.cfg)
	}
	m.mu.Lock()
	m.loadLocked()
	m.mu.Unlock()
	m.arm()
	go func() {
		_ = os.MkdirAll(filepath.Dir(m.path), 0o755)
		// Fichier changé ailleurs (Thunderbird, copie) : relu, rappels recalculés.
		err := osutil.WatchFile(ctx, m.path, func() {
			m.mu.Lock()
			m.loadLocked()
			m.mu.Unlock()
			m.changed()
		})
		if err != nil && ctx.Err() == nil {
			log.Printf("agenda : surveillance de %s : %v", m.path, err)
		}
	}()
	if m.Sleep {
		go m.watchSleep(ctx)
	}
	go func() {
		<-ctx.Done()
		m.mu.Lock()
		if m.timer != nil {
			m.timer.Stop()
		}
		m.mu.Unlock()
	}()
}

// watchSleep : à la sortie de veille, les rappels passés pendant la veille sont montrés.
func (m *Module) watchSleep(ctx context.Context) {
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		return
	}
	defer conn.Close()
	if err := conn.AddMatchSignal(dbus.WithMatchInterface("org.freedesktop.login1.Manager"),
		dbus.WithMatchMember("PrepareForSleep")); err != nil {
		return
	}
	ch := make(chan *dbus.Signal, 4)
	conn.Signal(ch)
	for {
		select {
		case <-ctx.Done():
			return
		case s := <-ch:
			if s == nil {
				return
			}
			if len(s.Body) == 1 && s.Body[0] == false {
				m.arm()
			}
		}
	}
}

func emptyCalendar() *component {
	return &component{Kind: "VCALENDAR", Props: []line{
		{Name: "VERSION", Params: map[string]string{}, Value: "2.0"},
		{Name: "PRODID", Params: map[string]string{}, Value: "-//CrazyFox//Agenda//FR"},
		{Name: "CALSCALE", Params: map[string]string{}, Value: "GREGORIAN"},
	}}
}

// loadLocked : relit le fichier (absent : agenda vide ; illisible : gardé tel quel, rien n'est écrasé).
func (m *Module) loadLocked() {
	fi, err := os.Stat(m.path)
	if errors.Is(err, os.ErrNotExist) {
		m.roots, m.events = []*component{emptyCalendar()}, nil
		return
	}
	if err != nil || fi.Size() > maxFile {
		log.Printf("agenda : %s illisible ou trop gros", m.path)
		return
	}
	b, err := os.ReadFile(m.path)
	if err != nil {
		return
	}
	roots, err := parse(b)
	if err != nil {
		log.Printf("agenda : %s : %v", m.path, err)
		return
	}
	m.roots = roots
	m.index()
}

// index : rendez-vous de tous les calendriers du fichier.
func (m *Module) index() {
	m.events = nil
	for _, r := range m.roots {
		for _, c := range r.Subs {
			if c.Kind == "VEVENT" {
				if e := readEvent(c); e != nil {
					m.events = append(m.events, e)
				}
			}
		}
	}
}

func (m *Module) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(m.path), 0o755); err != nil {
		return err
	}
	m.index()
	return osutil.WriteFile(m.path, write(m.roots), 0o644)
}

// changed : page prévenue, rappels recalculés.
func (m *Module) changed() {
	if m.bus != nil {
		m.bus.Publish("calendar.changed", nil)
	}
	m.arm()
}

// Range : occurrences et jours fériés entre from et to (dates locales, to exclu).
func (m *Module) Range(from, to time.Time) ([]Occurrence, []Holiday) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return occurrences(m.events, from, to), holidays(m.cfg.Holidays, from, to)
}

// find : rendez-vous d'identifiant id (UID, ou UID/date pour une occurrence modifiée à part).
func (m *Module) find(id string) *ev {
	for _, e := range m.events {
		if e.id() == id {
			return e
		}
	}
	return nil
}

// Save : nouveau rendez-vous (ID vide) ou rendez-vous modifié.
func (m *Module) Save(in Event) (Event, error) {
	if in.Birthday { // anniversaire : journée entière, chaque année
		in.AllDay, in.Repeat, in.End = true, "yearly", in.Start
		if len(in.Start) > 10 {
			in.Start, in.End = in.Start[:10], in.Start[:10]
		}
	}
	start, end, ok := checkEvent(in)
	if !ok {
		return Event{}, errInvalid
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var c *component
	if in.ID == "" {
		c = &component{Kind: "VEVENT", Props: []line{{Name: "UID", Params: map[string]string{}, Value: newUID()}}}
		m.roots[0].Subs = append(m.roots[0].Subs, c)
	} else {
		e := m.find(in.ID)
		if e == nil {
			return Event{}, errMissing
		}
		c = e.c
		if e.recur != nil { // occurrence modifiée à part : jamais de répétition à elle seule
			in.Repeat = ""
		}
	}
	apply(c, in, start, end, m.now())
	if err := m.saveLocked(); err != nil {
		return Event{}, err
	}
	defer func() { go m.changed() }()
	return readEvent(c).event(), nil
}

// Delete : rendez-vous supprimé (toute la série), ou une seule date d'une série (at : début de l'occurrence).
func (m *Module) Delete(id, at string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.find(id)
	if e == nil {
		return errMissing
	}
	if at != "" && e.rule != nil && e.recur == nil {
		layout := timeFmt
		if e.allDay {
			layout = dayFmt
		}
		t, err := time.ParseInLocation(layout, at, time.Local)
		if err != nil {
			return api.ErrBadRequest
		}
		e.c.Props = append(e.c.Props, e.start.format("EXDATE", t))
	} else {
		drop := map[*component]bool{e.c: true}
		if e.recur == nil { // série : ses occurrences modifiées à part aussi
			for _, o := range m.events {
				if o.uid == e.uid && o.recur != nil {
					drop[o.c] = true
				}
			}
		} else if master := m.master(e.uid); master != nil { // une occurrence modifiée à part : exclue de sa série
			master.c.Props = append(master.c.Props, master.start.format("EXDATE", e.recur.T))
		}
		for _, r := range m.roots {
			subs := r.Subs[:0]
			for _, s := range r.Subs {
				if !drop[s] {
					subs = append(subs, s)
				}
			}
			r.Subs = subs
		}
	}
	if err := m.saveLocked(); err != nil {
		return err
	}
	go m.changed()
	return nil
}

func (m *Module) master(uid string) *ev {
	for _, e := range m.events {
		if e.uid == uid && e.recur == nil {
			return e
		}
	}
	return nil
}

// Import : rendez-vous d'un fichier .ics ajoutés (ceux qui existent déjà, même UID, sont remplacés),
// avec les fuseaux horaires qu'ils citent.
func (m *Module) Import(b []byte) (added, updated int, err error) {
	roots, err := parse(b)
	if err != nil {
		return 0, 0, errBadFile
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	key := func(c *component) string {
		uid, _ := c.get("UID")
		rid, _ := c.get("RECURRENCE-ID")
		return uid.Value + "|" + rid.Value
	}
	have := map[string]*component{}
	zones := map[string]bool{}
	for _, r := range m.roots {
		for _, c := range r.Subs {
			switch c.Kind {
			case "VEVENT":
				have[key(c)] = c
			case "VTIMEZONE":
				id, _ := c.get("TZID")
				zones[id.Value] = true
			}
		}
	}
	dst := m.roots[0]
	for _, r := range roots {
		if r.Kind != "VCALENDAR" {
			continue
		}
		for _, c := range r.Subs {
			switch c.Kind {
			case "VTIMEZONE":
				id, _ := c.get("TZID")
				if !zones[id.Value] {
					zones[id.Value] = true
					dst.Subs = append([]*component{c}, dst.Subs...)
				}
			case "VEVENT":
				if readEvent(c) == nil {
					continue
				}
				if _, ok := c.get("UID"); !ok {
					c.Props = append([]line{{Name: "UID", Params: map[string]string{}, Value: newUID()}}, c.Props...)
				}
				if old, ok := have[key(c)]; ok {
					*old = *c
					updated++
				} else {
					dst.Subs = append(dst.Subs, c)
					have[key(c)] = c
					added++
				}
			}
		}
	}
	if added+updated == 0 {
		return 0, 0, errBadFile
	}
	if err := m.saveLocked(); err != nil {
		return 0, 0, err
	}
	go m.changed()
	return added, updated, nil
}

// Export : tout l'agenda au format .ics.
func (m *Module) Export() []byte {
	m.mu.Lock()
	defer m.mu.Unlock()
	return write(m.roots)
}

// arm : rappels dus montrés, minuteur posé jusqu'au prochain.
func (m *Module) arm() {
	m.mu.Lock()
	now := m.now()
	var due []Occurrence
	next := now.Add(horizon)
	for _, o := range occurrences(m.events, now.Add(-lateLimit-24*time.Hour), now.Add(horizon+28*24*time.Hour)) {
		if o.Reminder == nil {
			continue
		}
		at, ok := o.start()
		if !ok {
			continue
		}
		trig := at.Add(-time.Duration(*o.Reminder) * time.Minute)
		k := o.ID + "|" + o.At
		switch {
		case !trig.After(now) && trig.After(now.Add(-lateLimit)):
			if _, done := m.notified[k]; !done {
				m.notified[k] = trig
				due = append(due, o)
			}
		case trig.After(now) && trig.Before(next):
			next = trig
		}
	}
	for k, t := range m.notified { // oubli des rappels anciens
		if t.Before(now.Add(-2 * lateLimit)) {
			delete(m.notified, k)
		}
	}
	if m.timer != nil {
		m.timer.Stop()
	}
	m.timer = time.AfterFunc(next.Sub(now)+time.Second, m.arm)
	m.mu.Unlock()
	if m.Notify != nil {
		for _, o := range due {
			m.Notify(o)
		}
	}
}

// start : début de l'occurrence (heure locale).
func (o Occurrence) start() (time.Time, bool) {
	layout := timeFmt
	if o.AllDay {
		layout = dayFmt
	}
	t, err := time.ParseInLocation(layout, o.At, time.Local)
	return t, err == nil
}

func (m *Module) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/calendar", func(w http.ResponseWriter, r *http.Request) {
		from, err1 := time.ParseInLocation(dayFmt, r.URL.Query().Get("from"), time.Local)
		to, err2 := time.ParseInLocation(dayFmt, r.URL.Query().Get("to"), time.Local)
		if err1 != nil || err2 != nil || !to.After(from) || to.Sub(from) > 400*24*time.Hour {
			api.Fail(w, api.ErrBadRequest)
			return
		}
		items, hol := m.Range(from, to)
		m.mu.Lock()
		cfg := m.cfg
		m.mu.Unlock()
		api.OK(w, map[string]any{"items": items, "holidays": hol, "config": cfg, "file": m.path})
	})
	mux.HandleFunc("POST /api/calendar/save", func(w http.ResponseWriter, r *http.Request) {
		var in Event
		if err := api.DecodeLimit(r, &in, 64<<10); err != nil {
			api.Fail(w, err)
			return
		}
		e, err := m.Save(in)
		if err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, e)
	})
	mux.HandleFunc("POST /api/calendar/delete", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID string `json:"id"`
			At string `json:"at"` // une seule date d'une série
		}
		if err := api.Decode(r, &req); err != nil {
			api.Fail(w, err)
			return
		}
		if err := m.Delete(req.ID, req.At); err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, nil)
	})
	mux.HandleFunc("POST /api/calendar/import", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ICS string `json:"ics"`
		}
		if err := api.DecodeLimit(r, &req, 2*maxFile); err != nil {
			api.Fail(w, err)
			return
		}
		added, updated, err := m.Import([]byte(req.ICS))
		if err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, map[string]int{"added": added, "updated": updated})
	})
	mux.HandleFunc("GET /api/calendar/export", func(w http.ResponseWriter, r *http.Request) {
		api.OK(w, map[string]string{"ics": string(m.Export())})
	})
	mux.HandleFunc("POST /api/calendar/config", func(w http.ResponseWriter, r *http.Request) {
		var c Config
		if err := api.Decode(r, &c); err != nil || (c.Holidays != "fr" && c.Holidays != "none") {
			api.Fail(w, api.ErrBadRequest)
			return
		}
		m.mu.Lock()
		m.cfg = c
		err := osutil.WriteJSON(m.cfgPath, c, 0o644)
		m.mu.Unlock()
		if err != nil {
			api.Fail(w, err)
			return
		}
		if m.bus != nil {
			m.bus.Publish("calendar.changed", nil)
		}
		api.OK(w, c)
	})
	mux.HandleFunc("POST /api/calendar/open-folder", func(w http.ResponseWriter, r *http.Request) {
		dir := filepath.Dir(m.path)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			api.Fail(w, err)
			return
		}
		if m.OpenDir != nil {
			if err := m.OpenDir(dir); err != nil {
				api.Fail(w, err)
				return
			}
		}
		api.OK(w, nil)
	})
}
