package calendar

import (
	"sort"
	"time"
)

// Holiday : jour férié (Key : clé de traduction agenda.holiday_<key>), calculé, jamais enregistré.
type Holiday struct {
	Date string `json:"date"`
	Key  string `json:"key"`
}

// easter : dimanche de Pâques (calendrier grégorien, algorithme de Meeus).
func easter(y int) time.Time {
	a, b, c := y%19, y/100, y%100
	d, e := b/4, b%4
	f := (b + 8) / 25
	g := (b - f + 1) / 3
	h := (19*a + b - d - g + 15) % 30
	i, k := c/4, c%4
	l := (32 + 2*e + 2*i - h - k) % 7
	m := (a + 11*h + 22*l) / 451
	month := (h + l - 7*m + 114) / 31
	day := (h+l-7*m+114)%31 + 1
	return time.Date(y, time.Month(month), day, 0, 0, 0, 0, time.Local)
}

// holidays : jours fériés de France entre from et to (dates locales, to exclu). region vide : aucun.
func holidays(region string, from, to time.Time) []Holiday {
	out := []Holiday{}
	if region != "fr" {
		return out
	}
	for y := from.Year(); y <= to.Year(); y++ {
		e := easter(y)
		day := func(m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.Local) }
		for _, h := range []struct {
			t   time.Time
			key string
		}{
			{day(1, 1), "new_year"}, {e.AddDate(0, 0, 1), "easter_monday"}, {day(5, 1), "labour"},
			{day(5, 8), "victory"}, {e.AddDate(0, 0, 39), "ascension"}, {e.AddDate(0, 0, 50), "whit_monday"},
			{day(7, 14), "national"}, {day(8, 15), "assumption"}, {day(11, 1), "all_saints"},
			{day(11, 11), "armistice"}, {day(12, 25), "christmas"},
		} {
			if !h.t.Before(from) && h.t.Before(to) {
				out = append(out, Holiday{Date: h.t.Format("2006-01-02"), Key: h.key})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out
}
