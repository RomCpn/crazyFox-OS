package calendar

import (
	"crypto/rand"
	"encoding/hex"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Event : un rendez-vous tel que le formulaire le montre. Start et End en heure locale : « 2026-10-23 »
// pour une journée entière (End : dernier jour compris), « 2026-10-23T14:00 » sinon.
type Event struct {
	ID       string `json:"id"` // UID, suivi de « / » et de la date de l'occurrence pour une occurrence modifiée à part
	Title    string `json:"title"`
	Start    string `json:"start"`
	End      string `json:"end"`
	AllDay   bool   `json:"all_day"`
	Repeat   string `json:"repeat"`   // "", daily, weekly, monthly, yearly, custom (règle venue d'ailleurs, gardée)
	Reminder *int   `json:"reminder"` // minutes avant le début (négatif : après, « le jour même à 9 h »), nil : aucun
	Place    string `json:"place"`
	Notes    string `json:"notes"`
	Birthday bool   `json:"birthday"`
}

// Occurrence : une date d'un rendez-vous dans la période demandée (At et To : début et fin de cette date).
type Occurrence struct {
	Event
	At  string `json:"at"`
	To  string `json:"to"`
	Age int    `json:"age,omitempty"` // anniversaire : âge atteint ce jour-là
}

const (
	dayFmt  = "2006-01-02"
	timeFmt = "2006-01-02T15:04"
	kindKey = "X-CRAZYFOX-KIND"
)

// ev : rendez-vous lu dans le fichier (c : son composant, réécrit seulement s'il est modifié).
type ev struct {
	c        *component
	uid      string
	start    stamp
	end      time.Time
	allDay   bool
	rule     *rule
	rawRule  bool // RRULE présente mais pas comprise : seule la première date s'affiche
	exdates  map[int64]bool
	recur    *stamp // RECURRENCE-ID : occurrence d'une série modifiée à part
	title    string
	place    string
	notes    string
	reminder *int
	birthday bool
}

func (e *ev) id() string {
	if e.recur != nil {
		return e.uid + "/" + e.recur.T.In(time.Local).Format("20060102T150405")
	}
	return e.uid
}

func (e *ev) dur() time.Duration { return e.end.Sub(e.start.T) }

// readEvent : nil si le VEVENT n'a pas de début lisible.
func readEvent(c *component) *ev {
	ds, ok := c.get("DTSTART")
	if !ok {
		return nil
	}
	st, ok := parseStamp(ds)
	if !ok {
		return nil
	}
	e := &ev{c: c, start: st, allDay: st.Kind == "date", exdates: map[int64]bool{}}
	if l, ok := c.get("UID"); ok {
		e.uid = l.Value
	}
	if de, ok := c.get("DTEND"); ok {
		if s, ok := parseStamp(de); ok {
			e.end = s.T
		}
	} else if du, ok := c.get("DURATION"); ok {
		if d, ok := parseDuration(du.Value); ok {
			e.end = st.T.Add(d)
			if e.allDay {
				e.end = st.T.AddDate(0, 0, int(d/(24*time.Hour)))
			}
		}
	}
	if e.end.IsZero() || e.end.Before(st.T) {
		e.end = st.T
		if e.allDay {
			e.end = st.T.AddDate(0, 0, 1)
		}
	}
	if e.allDay && !e.end.After(st.T) {
		e.end = st.T.AddDate(0, 0, 1)
	}
	if rr, ok := c.get("RRULE"); ok {
		e.rule = parseRule(rr.Value, st.Loc)
		e.rawRule = e.rule == nil
	}
	for _, x := range c.all("EXDATE") {
		for _, v := range strings.Split(x.Value, ",") {
			if s, ok := parseStamp(line{Value: v, Params: x.Params}); ok {
				e.exdates[s.T.Unix()] = true
			}
		}
	}
	if r, ok := c.get("RECURRENCE-ID"); ok {
		if s, ok := parseStamp(r); ok {
			e.recur = &s
		}
	}
	if l, ok := c.get("SUMMARY"); ok {
		e.title = unescape(l.Value)
	}
	if l, ok := c.get("LOCATION"); ok {
		e.place = unescape(l.Value)
	}
	if l, ok := c.get("DESCRIPTION"); ok {
		e.notes = unescape(l.Value)
	}
	if l, ok := c.get(kindKey); ok && strings.EqualFold(l.Value, "birthday") {
		e.birthday = true
	}
	for _, a := range c.Subs {
		if a.Kind != "VALARM" {
			continue
		}
		tr, ok := a.get("TRIGGER")
		if !ok || tr.Params["VALUE"] == "DATE-TIME" || strings.EqualFold(tr.Params["RELATED"], "END") {
			continue
		}
		if d, ok := parseDuration(tr.Value); ok {
			m := int(-d / time.Minute)
			e.reminder = &m
			break
		}
	}
	return e
}

func (e *ev) event() Event {
	out := Event{ID: e.id(), Title: e.title, AllDay: e.allDay, Place: e.place, Notes: e.notes,
		Reminder: e.reminder, Birthday: e.birthday}
	out.Start, out.End = span(e.start.T, e.end, e.allDay)
	switch {
	case e.rawRule:
		out.Repeat = "custom"
	case e.rule != nil:
		out.Repeat = e.rule.simple(e.start.T)
	}
	return out
}

// span : début et fin affichés (journée entière : dernier jour compris).
func span(start, end time.Time, allDay bool) (string, string) {
	if allDay {
		last := end.AddDate(0, 0, -1)
		if last.Before(start) {
			last = start
		}
		return start.Format(dayFmt), last.Format(dayFmt)
	}
	return start.In(time.Local).Format(timeFmt), end.In(time.Local).Format(timeFmt)
}

// starts : débuts des occurrences qui touchent [from, to).
func (e *ev) starts(from, to time.Time) []time.Time {
	if e.rule == nil {
		if e.start.T.Before(to) && (e.end.After(from) || (e.start.T.Equal(e.end) && !e.start.T.Before(from))) {
			return []time.Time{e.start.T}
		}
		return nil
	}
	all := e.rule.expand(e.start.T, e.dur(), from, to, 5000)
	out := all[:0]
	for _, t := range all {
		if !e.exdates[t.Unix()] {
			out = append(out, t)
		}
	}
	return out
}

// occurrences : toutes les dates de tous les rendez-vous qui touchent [from, to), dans l'ordre.
func occurrences(events []*ev, from, to time.Time) []Occurrence {
	// Occurrences modifiées à part : retirées de leur série (elles s'affichent elles-mêmes).
	moved := map[string]bool{}
	for _, e := range events {
		if e.recur != nil {
			moved[e.uid+"|"+strconv.FormatInt(e.recur.T.Unix(), 10)] = true
		}
	}
	out := []Occurrence{}
	for _, e := range events {
		base := e.event()
		for _, t := range e.starts(from, to) {
			if e.recur == nil && e.rule != nil && moved[e.uid+"|"+strconv.FormatInt(t.Unix(), 10)] {
				continue
			}
			end := t.Add(e.dur())
			if e.allDay {
				end = t.AddDate(0, 0, int(e.end.Sub(e.start.T).Hours()/24+0.5))
			}
			o := Occurrence{Event: base}
			o.At, o.To = span(t, end, e.allDay)
			if e.birthday && t.Year() > e.start.T.Year() {
				o.Age = t.Year() - e.start.T.Year()
			}
			out = append(out, o)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].At[:10] != out[j].At[:10] {
			return out[i].At < out[j].At
		}
		if out[i].AllDay != out[j].AllDay { // journées entières en tête du jour
			return out[i].AllDay
		}
		return out[i].At < out[j].At
	})
	return out
}

func newUID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b) + "@crazyfox"
}

// checkEvent : formulaire lisible ; renvoie début et fin (fin exclue pour une journée entière).
func checkEvent(in Event) (time.Time, time.Time, bool) {
	if !utf8.ValidString(in.Title+in.Place+in.Notes) || len(in.Title) > 500 || len(in.Place) > 500 || len(in.Notes) > 20000 {
		return time.Time{}, time.Time{}, false
	}
	if strings.TrimSpace(in.Title) == "" {
		return time.Time{}, time.Time{}, false
	}
	switch in.Repeat {
	case "", "daily", "weekly", "monthly", "yearly", "custom":
	default:
		return time.Time{}, time.Time{}, false
	}
	if in.Reminder != nil && (*in.Reminder < -1440 || *in.Reminder > 40320) {
		return time.Time{}, time.Time{}, false
	}
	layout := timeFmt
	if in.AllDay {
		layout = dayFmt
	}
	start, err := time.ParseInLocation(layout, in.Start, time.Local)
	if err != nil {
		return time.Time{}, time.Time{}, false
	}
	end, err := time.ParseInLocation(layout, in.End, time.Local)
	if err != nil || end.Before(start) {
		end = start
	}
	if in.AllDay {
		end = end.AddDate(0, 0, 1)
	}
	if start.Year() < 1800 || start.Year() > 2200 {
		return time.Time{}, time.Time{}, false
	}
	return start, end, true
}

// apply : formulaire écrit dans le composant (heures flottantes : l'heure locale de l'ordinateur).
// Une règle venue d'ailleurs (« custom ») est gardée telle quelle.
func apply(c *component, in Event, start, end time.Time, now time.Time) {
	text := func(name, v string) {
		if v = strings.TrimSpace(v); v == "" {
			c.del(name)
		} else {
			c.set(line{Name: name, Params: map[string]string{}, Value: escape(v)})
		}
	}
	text("SUMMARY", in.Title)
	text("LOCATION", in.Place)
	text("DESCRIPTION", in.Notes)
	stampOf := func(name string, t time.Time) line {
		if in.AllDay {
			return line{Name: name, Params: map[string]string{"VALUE": "DATE"}, Value: t.Format("20060102")}
		}
		return line{Name: name, Params: map[string]string{}, Value: t.Format("20060102T150405")}
	}
	old := readEvent(c)
	c.set(stampOf("DTSTART", start))
	c.del("DURATION")
	c.set(stampOf("DTEND", end))
	if in.Repeat != "custom" {
		c.del("RRULE")
		if in.Repeat != "" {
			c.set(line{Name: "RRULE", Params: map[string]string{}, Value: "FREQ=" + strings.ToUpper(in.Repeat)})
		}
	}
	// Début déplacé ou passé en journée entière : les dates exclues de l'ancienne série ne valent plus.
	if old != nil && (!old.start.T.Equal(start) || old.allDay != in.AllDay) {
		c.del("EXDATE")
	}
	if in.Birthday {
		c.set(line{Name: kindKey, Params: map[string]string{}, Value: "birthday"})
	} else {
		c.del(kindKey)
	}
	if old == nil || !sameReminder(old.reminder, in.Reminder) {
		subs := c.Subs[:0]
		for _, s := range c.Subs {
			if s.Kind != "VALARM" {
				subs = append(subs, s)
			}
		}
		c.Subs = subs
		if in.Reminder != nil {
			c.Subs = append(c.Subs, &component{Kind: "VALARM", Props: []line{
				{Name: "ACTION", Params: map[string]string{}, Value: "DISPLAY"},
				{Name: "DESCRIPTION", Params: map[string]string{}, Value: escape(in.Title)},
				{Name: "TRIGGER", Params: map[string]string{}, Value: formatDuration(-*in.Reminder)},
			}})
		}
	}
	utc := now.UTC().Format("20060102T150405Z")
	c.set(line{Name: "DTSTAMP", Params: map[string]string{}, Value: utc})
	c.set(line{Name: "LAST-MODIFIED", Params: map[string]string{}, Value: utc})
	seq := 0
	if l, ok := c.get("SEQUENCE"); ok {
		seq, _ = strconv.Atoi(l.Value)
	}
	c.set(line{Name: "SEQUENCE", Params: map[string]string{}, Value: strconv.Itoa(seq + 1)})
}

func sameReminder(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
