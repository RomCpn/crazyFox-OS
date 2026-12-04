package calendar

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func day(s string) time.Time {
	t, _ := time.ParseInLocation(dayFmt, s, time.Local)
	return t
}

func newTest(t *testing.T) *Module {
	t.Helper()
	dir := t.TempDir()
	m := New(filepath.Join(dir, "Agenda", "agenda.ics"), filepath.Join(dir, "calendar.json"))
	m.Sleep = false
	m.mu.Lock()
	m.loadLocked()
	m.mu.Unlock()
	return m
}

// Fichier exporté par Google : fuseau, lignes repliées, texte échappé, propriétés inconnues gardées.
const google = "BEGIN:VCALENDAR\r\nPRODID:-//Google Inc//Google Calendar 70.9054//EN\r\nVERSION:2.0\r\n" +
	"BEGIN:VTIMEZONE\r\nTZID:Europe/Paris\r\nX-LIC-LOCATION:Europe/Paris\r\nEND:VTIMEZONE\r\n" +
	"BEGIN:VEVENT\r\nDTSTART;TZID=Europe/Paris:20261023T140000\r\nDTEND;TZID=Europe/Paris:20261023T150000\r\n" +
	"UID:abc@google.com\r\nSUMMARY:Dentiste\\, Dr Martin\r\nDESCRIPTION:Apporter la carte\\nVitale avec un très long texte qui dé\r\n" +
	" passe la ligne\r\nX-GOOGLE-CONFERENCE:https://meet\r\n" +
	"BEGIN:VALARM\r\nACTION:DISPLAY\r\nTRIGGER:-PT30M\r\nEND:VALARM\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"

func TestParseWrite(t *testing.T) {
	roots, err := parse([]byte(google))
	if err != nil {
		t.Fatal(err)
	}
	var e *ev
	for _, c := range roots[0].Subs {
		if c.Kind == "VEVENT" {
			e = readEvent(c)
		}
	}
	got := e.event()
	if got.Title != "Dentiste, Dr Martin" || got.Notes != "Apporter la carte\nVitale avec un très long texte qui dépasse la ligne" {
		t.Fatalf("texte : %q / %q", got.Title, got.Notes)
	}
	if got.Reminder == nil || *got.Reminder != 30 {
		t.Fatalf("rappel : %v", got.Reminder)
	}
	paris, _ := time.LoadLocation("Europe/Paris")
	if want := time.Date(2026, 10, 23, 14, 0, 0, 0, paris); !e.start.T.Equal(want) {
		t.Fatalf("début : %v", e.start.T)
	}
	out := string(write(roots))
	for _, want := range []string{"X-GOOGLE-CONFERENCE:https://meet\r\n", "X-LIC-LOCATION:Europe/Paris", "SUMMARY:Dentiste\\, Dr Martin\r\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q perdu :\n%s", want, out)
		}
	}
	for _, l := range strings.Split(out, "\r\n") {
		if len(l) > 75 {
			t.Errorf("ligne trop longue : %q", l)
		}
	}
	again, _ := parse([]byte(out))
	if string(write(again)) != out {
		t.Error("relu puis réécrit : fichier différent")
	}
}

func starts(t *testing.T, rrule, dtstart, from, to string) []string {
	t.Helper()
	st, _ := parseStamp(line{Value: dtstart, Params: map[string]string{}})
	r := parseRule(rrule, st.Loc)
	if r == nil {
		t.Fatalf("règle refusée : %s", rrule)
	}
	var out []string
	for _, x := range r.expand(st.T, 0, day(from), day(to), 100) {
		out = append(out, x.Format("2006-01-02 Mon"))
	}
	return out
}

func TestExpand(t *testing.T) {
	for _, c := range []struct{ rule, start, from, to, want string }{
		{"FREQ=WEEKLY;BYDAY=MO,TH", "20261019T090000", "2026-10-19", "2026-11-01", "2026-10-19 Mon,2026-10-22 Thu,2026-10-26 Mon,2026-10-29 Thu"},
		{"FREQ=WEEKLY;INTERVAL=2", "20261021T090000", "2026-10-01", "2026-11-20", "2026-10-21 Wed,2026-11-04 Wed,2026-11-18 Wed"},
		{"FREQ=MONTHLY", "20260131", "2026-01-01", "2026-06-01", "2026-01-31 Sat,2026-03-31 Tue,2026-05-31 Sun"},
		{"FREQ=MONTHLY;BYDAY=2TU", "20261013", "2026-10-01", "2027-01-01", "2026-10-13 Tue,2026-11-10 Tue,2026-12-08 Tue"},
		{"FREQ=MONTHLY;BYDAY=-1FR;COUNT=2", "20261030", "2026-01-01", "2027-06-01", "2026-10-30 Fri,2026-11-27 Fri"},
		{"FREQ=YEARLY", "19520229", "2027-01-01", "2029-01-01", "2028-02-29 Tue"},
		{"FREQ=YEARLY;BYMONTH=5;BYDAY=-1SU", "20260531", "2027-01-01", "2028-01-01", "2027-05-30 Sun"},
		{"FREQ=DAILY;UNTIL=20261025", "20261023T080000", "2026-10-01", "2026-11-01", "2026-10-23 Fri,2026-10-24 Sat,2026-10-25 Sun"},
		{"FREQ=DAILY;INTERVAL=3", "20200101T080000", "2026-10-23", "2026-10-28", "2026-10-23 Fri,2026-10-26 Mon"},
	} {
		if got := strings.Join(starts(t, c.rule, c.start, c.from, c.to), ","); got != c.want {
			t.Errorf("%s depuis %s : %s, attendu %s", c.rule, c.start, got, c.want)
		}
	}
	if parseRule("FREQ=MONTHLY;BYSETPOS=-1;BYDAY=MO,TU", time.Local) != nil {
		t.Error("BYSETPOS accepté")
	}
}

func TestHolidays(t *testing.T) {
	got := holidays("fr", day("2026-01-01"), day("2027-01-01"))
	if len(got) != 11 {
		t.Fatalf("%d jours fériés", len(got))
	}
	want := map[string]string{"easter_monday": "2026-04-06", "ascension": "2026-05-14", "whit_monday": "2026-05-25"}
	for _, h := range got {
		if w, ok := want[h.Key]; ok && w != h.Date {
			t.Errorf("%s : %s, attendu %s", h.Key, h.Date, w)
		}
	}
	if len(holidays("none", day("2026-01-01"), day("2027-01-01"))) != 0 {
		t.Error("jours fériés sans région")
	}
}

func rem(n int) *int { return &n }

func TestSaveDelete(t *testing.T) {
	m := newTest(t)
	e, err := m.Save(Event{Title: "Yoga", Start: "2026-10-20T18:00", End: "2026-10-20T19:00", Repeat: "weekly", Reminder: rem(15)})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(m.path)
	for _, want := range []string{"RRULE:FREQ=WEEKLY", "DTSTART:20261020T180000", "TRIGGER:-PT15M", "SUMMARY:Yoga"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("%q absent :\n%s", want, b)
		}
	}
	occ, _ := m.Range(day("2026-10-01"), day("2026-11-01"))
	if len(occ) != 2 || occ[0].At != "2026-10-20T18:00" || occ[1].At != "2026-10-27T18:00" {
		t.Fatalf("occurrences : %+v", occ)
	}
	// Une seule date supprimée, puis toute la série.
	if err := m.Delete(e.ID, "2026-10-27T18:00"); err != nil {
		t.Fatal(err)
	}
	if occ, _ = m.Range(day("2026-10-01"), day("2026-11-01")); len(occ) != 1 {
		t.Fatalf("après suppression d'une date : %d", len(occ))
	}
	if err := m.Delete(e.ID, ""); err != nil {
		t.Fatal(err)
	}
	if occ, _ = m.Range(day("2026-10-01"), day("2026-11-01")); len(occ) != 0 {
		t.Fatal("série encore là")
	}
	if _, err := m.Save(Event{Title: " "}); err == nil {
		t.Error("rendez-vous sans titre accepté")
	}
}

func TestBirthday(t *testing.T) {
	m := newTest(t)
	if _, err := m.Save(Event{Title: "Mamie", Start: "1950-10-25T10:00", Birthday: true}); err != nil {
		t.Fatal(err)
	}
	occ, _ := m.Range(day("2026-10-01"), day("2026-11-01"))
	if len(occ) != 1 || occ[0].Age != 76 || !occ[0].AllDay || occ[0].At != "2026-10-25" || occ[0].To != "2026-10-25" {
		t.Fatalf("anniversaire : %+v", occ)
	}
}

func TestImport(t *testing.T) {
	m := newTest(t)
	if _, _, err := m.Import([]byte("pas un agenda")); err == nil {
		t.Error("fichier quelconque accepté")
	}
	added, updated, err := m.Import([]byte(google))
	if err != nil || added != 1 || updated != 0 {
		t.Fatalf("import : %d %d %v", added, updated, err)
	}
	if added, updated, _ = m.Import([]byte(google)); added != 0 || updated != 1 {
		t.Fatalf("réimport : %d ajoutés, %d remplacés", added, updated)
	}
	if strings.Count(string(m.Export()), "BEGIN:VTIMEZONE") != 1 {
		t.Error("fuseau en double")
	}
	// Occurrence modifiée à part (RECURRENCE-ID) : retirée de sa série, montrée à sa nouvelle heure.
	series := "BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nUID:s1\r\nDTSTART:20261019T090000\r\nRRULE:FREQ=DAILY;COUNT=3\r\nSUMMARY:Café\r\nEND:VEVENT\r\n" +
		"BEGIN:VEVENT\r\nUID:s1\r\nRECURRENCE-ID:20261020T090000\r\nDTSTART:20261020T110000\r\nSUMMARY:Café tard\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	if _, _, err := m.Import([]byte(series)); err != nil {
		t.Fatal(err)
	}
	occ, _ := m.Range(day("2026-10-19"), day("2026-10-22"))
	var got []string
	for _, o := range occ {
		got = append(got, o.At+" "+o.Title)
	}
	if strings.Join(got, ",") != "2026-10-19T09:00 Café,2026-10-20T11:00 Café tard,2026-10-21T09:00 Café" {
		t.Fatalf("série avec une date déplacée : %v", got)
	}
}

func TestReminders(t *testing.T) {
	m := newTest(t)
	now := time.Date(2026, 10, 23, 13, 50, 0, 0, time.Local)
	m.now = func() time.Time { return now }
	var shown []string
	m.Notify = func(o Occurrence) { shown = append(shown, o.Title) }
	m.Save(Event{Title: "Dentiste", Start: "2026-10-23T14:00", End: "2026-10-23T15:00", Reminder: rem(15)})
	m.Save(Event{Title: "Passé", Start: "2026-10-23T09:00", End: "2026-10-23T10:00", Reminder: rem(15)})
	m.Save(Event{Title: "Plus tard", Start: "2026-10-23T18:00", End: "2026-10-23T19:00", Reminder: rem(30)})
	m.arm()
	m.arm() // déjà montré : pas deux fois
	if strings.Join(shown, ",") != "Dentiste" {
		t.Fatalf("rappels montrés : %v", shown)
	}
	m.mu.Lock()
	m.timer.Stop()
	m.mu.Unlock()
}
