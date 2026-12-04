package calendar

import (
	"bufio"
	"bytes"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Lecture et écriture du format iCalendar (RFC 5545), sans dépendance. Tout ce qui n'est pas compris
// (fuseaux VTIMEZONE, tâches, propriétés inconnues) est gardé tel quel : un fichier venu de Thunderbird ou
// d'un export Google ressort intact, seuls les rendez-vous modifiés ici sont réécrits.

// line : une propriété (« DTSTART;TZID=Europe/Paris:20261023T140000 »), lignes repliées déjà réunies.
type line struct {
	Name   string
	Params map[string]string
	Value  string
}

type component struct {
	Kind  string // VCALENDAR, VEVENT, VALARM…
	Props []line
	Subs  []*component
}

// get : valeur de la première propriété de ce nom.
func (c *component) get(name string) (line, bool) {
	for _, p := range c.Props {
		if p.Name == name {
			return p, true
		}
	}
	return line{}, false
}

func (c *component) all(name string) []line {
	var out []line
	for _, p := range c.Props {
		if p.Name == name {
			out = append(out, p)
		}
	}
	return out
}

// set : remplace toutes les propriétés de ce nom par celle-ci (ajoutée à la fin si absente).
func (c *component) set(l line) {
	c.del(l.Name)
	c.Props = append(c.Props, l)
}

func (c *component) del(name string) {
	out := c.Props[:0]
	for _, p := range c.Props {
		if p.Name != name {
			out = append(out, p)
		}
	}
	c.Props = out
}

// parse : fichier .ics (un ou plusieurs VCALENDAR) en composants.
func parse(b []byte) ([]*component, error) {
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	var lines []string
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 64*1024), 4<<20)
	for sc.Scan() {
		s := strings.TrimRight(sc.Text(), "\r")
		if (strings.HasPrefix(s, " ") || strings.HasPrefix(s, "\t")) && len(lines) > 0 {
			lines[len(lines)-1] += s[1:]
			continue
		}
		if strings.TrimSpace(s) != "" {
			lines = append(lines, s)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	var roots, stack []*component
	for _, s := range lines {
		l, ok := parseLine(s)
		if !ok {
			continue
		}
		switch l.Name {
		case "BEGIN":
			c := &component{Kind: strings.ToUpper(l.Value)}
			if len(stack) > 0 {
				top := stack[len(stack)-1]
				top.Subs = append(top.Subs, c)
			} else {
				roots = append(roots, c)
			}
			stack = append(stack, c)
		case "END":
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		default:
			if len(stack) > 0 {
				top := stack[len(stack)-1]
				top.Props = append(top.Props, l)
			}
		}
	}
	if len(roots) == 0 {
		return nil, fmt.Errorf("aucun calendrier")
	}
	return roots, nil
}

// parseLine : nom, paramètres (valeurs entre guillemets comprises) et valeur.
func parseLine(s string) (line, bool) {
	l := line{Params: map[string]string{}}
	i, quoted := 0, false
	for ; i < len(s); i++ {
		if s[i] == '"' {
			quoted = !quoted
		}
		if !quoted && s[i] == ':' {
			break
		}
	}
	if i == len(s) {
		return l, false
	}
	head, value := s[:i], s[i+1:]
	parts := splitQuoted(head, ';')
	l.Name = strings.ToUpper(parts[0])
	for _, p := range parts[1:] {
		k, v, _ := strings.Cut(p, "=")
		l.Params[strings.ToUpper(k)] = strings.Trim(v, `"`)
	}
	l.Value = value
	return l, l.Name != ""
}

func splitQuoted(s string, sep byte) []string {
	var out []string
	start, quoted := 0, false
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '"':
			quoted = !quoted
		case s[i] == sep && !quoted:
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}

// write : composants au format .ics (lignes repliées à 75 octets, fins de ligne CRLF).
func write(roots []*component) []byte {
	var b bytes.Buffer
	var emit func(c *component)
	emit = func(c *component) {
		fold(&b, "BEGIN:"+c.Kind)
		for _, p := range c.Props {
			fold(&b, p.String())
		}
		for _, s := range c.Subs {
			emit(s)
		}
		fold(&b, "END:"+c.Kind)
	}
	for _, r := range roots {
		emit(r)
	}
	return b.Bytes()
}

func (l line) String() string {
	var b strings.Builder
	b.WriteString(l.Name)
	keys := make([]string, 0, len(l.Params))
	for k := range l.Params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := l.Params[k]
		if strings.ContainsAny(v, ";:,") {
			v = `"` + v + `"`
		}
		b.WriteString(";" + k + "=" + v)
	}
	b.WriteString(":" + l.Value)
	return b.String()
}

func fold(b *bytes.Buffer, s string) {
	for len(s) > 75 {
		cut := 75
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		b.WriteString(s[:cut] + "\r\n ")
		s = s[cut:]
	}
	b.WriteString(s + "\r\n")
}

// Texte (SUMMARY, DESCRIPTION, LOCATION) : « \n », « \, », « \; », « \\ ».
func unescape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			switch s[i] {
			case 'n', 'N':
				b.WriteByte('\n')
			default:
				b.WriteByte(s[i])
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func escape(s string) string {
	s = strings.ReplaceAll(s, "\r", "")
	return strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\n", `\n`).Replace(s)
}

// stamp : date et heure de type DTSTART lues dans une propriété. kind : date, floating (heure locale),
// utc ou tzid ; loc : fuseau de l'heure (local pour une date ou une heure flottante).
type stamp struct {
	T    time.Time
	Kind string
	Loc  *time.Location
	TZID string
}

func parseStamp(l line) (stamp, bool) {
	v := l.Value
	if l.Params["VALUE"] == "DATE" || len(v) == 8 {
		t, err := time.ParseInLocation("20060102", v, time.Local)
		return stamp{T: t, Kind: "date", Loc: time.Local}, err == nil
	}
	if strings.HasSuffix(v, "Z") {
		t, err := time.Parse("20060102T150405Z", v)
		return stamp{T: t, Kind: "utc", Loc: time.UTC}, err == nil
	}
	loc, kind := time.Local, "floating"
	if tz := l.Params["TZID"]; tz != "" {
		kind = "tzid"
		if z, err := time.LoadLocation(strings.TrimPrefix(tz, "/")); err == nil {
			loc = z
		} // fuseau inconnu (noms Windows d'Outlook) : heure locale
	}
	t, err := time.ParseInLocation("20060102T150405", v, loc)
	return stamp{T: t, Kind: kind, Loc: loc, TZID: l.Params["TZID"]}, err == nil
}

// format : même forme que s (pour EXDATE et RECURRENCE-ID), à l'instant t.
func (s stamp) format(name string, t time.Time) line {
	l := line{Name: name, Params: map[string]string{}}
	switch s.Kind {
	case "date":
		l.Params["VALUE"] = "DATE"
		l.Value = t.In(time.Local).Format("20060102")
	case "utc":
		l.Value = t.UTC().Format("20060102T150405Z")
	case "tzid":
		l.Params["TZID"] = s.TZID
		l.Value = t.In(s.Loc).Format("20060102T150405")
	default:
		l.Value = t.In(time.Local).Format("20060102T150405")
	}
	return l
}

// parseDuration : durée RFC 5545 (« -PT15M », « P1D », « P1W », « PT1H30M »).
func parseDuration(s string) (time.Duration, bool) {
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimLeft(s, "+-")
	if !strings.HasPrefix(s, "P") {
		return 0, false
	}
	s = s[1:]
	var d time.Duration
	inTime := false
	num := ""
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			num += string(r)
		case r == 'T':
			inTime = true
		default:
			n, err := strconv.Atoi(num)
			if err != nil {
				return 0, false
			}
			num = ""
			unit := map[rune]time.Duration{'W': 7 * 24 * time.Hour, 'D': 24 * time.Hour}[r]
			if inTime {
				unit = map[rune]time.Duration{'H': time.Hour, 'M': time.Minute, 'S': time.Second}[r]
			}
			if unit == 0 {
				return 0, false
			}
			d += time.Duration(n) * unit
		}
	}
	if num != "" {
		return 0, false
	}
	if neg {
		d = -d
	}
	return d, true
}

// formatDuration : minutes en durée RFC 5545 (« -PT15M », « P1D », « PT9H »).
func formatDuration(min int) string {
	sign := ""
	if min < 0 {
		sign, min = "-", -min
	}
	if min == 0 {
		return "PT0M"
	}
	s := sign + "P"
	if d := min / 1440; d > 0 {
		s += strconv.Itoa(d) + "D"
		min %= 1440
	}
	if min > 0 {
		s += "T"
		if h := min / 60; h > 0 {
			s += strconv.Itoa(h) + "H"
		}
		if m := min % 60; m > 0 {
			s += strconv.Itoa(m) + "M"
		}
	}
	return s
}
