package calendar

import (
	"sort"
	"strconv"
	"strings"
	"time"
)

// rule : règle de répétition (RRULE) comprise ici. Parties gérées : FREQ, INTERVAL, COUNT, UNTIL, BYDAY
// (jours de la semaine ; « 2TU », « -1FR » en mensuel et annuel), BYMONTHDAY, BYMONTH, WKST. Une règle avec
// d'autres parties (BYSETPOS, BYHOUR…) n'est pas devinée : seule la première date s'affiche.
type rule struct {
	Freq     string // DAILY, WEEKLY, MONTHLY, YEARLY
	Interval int
	Count    int
	Until    time.Time
	ByDay    []byday
	ByMonthD []int
	ByMonth  []int
}

type byday struct {
	N   int // 0 : chaque ; 2 : le deuxième ; -1 : le dernier
	Day time.Weekday
}

var weekdays = map[string]time.Weekday{"SU": time.Sunday, "MO": time.Monday, "TU": time.Tuesday, "WE": time.Wednesday,
	"TH": time.Thursday, "FR": time.Friday, "SA": time.Saturday}

// parseRule : nil si la règle n'est pas comprise (ou absente).
func parseRule(v string, loc *time.Location) *rule {
	r := &rule{Interval: 1}
	for _, part := range strings.Split(v, ";") {
		k, val, _ := strings.Cut(part, "=")
		switch strings.ToUpper(k) {
		case "FREQ":
			r.Freq = strings.ToUpper(val)
		case "INTERVAL":
			n, err := strconv.Atoi(val)
			if err != nil || n < 1 {
				return nil
			}
			r.Interval = n
		case "COUNT":
			n, err := strconv.Atoi(val)
			if err != nil || n < 1 {
				return nil
			}
			r.Count = n
		case "UNTIL":
			l := line{Value: val, Params: map[string]string{}}
			s, ok := parseStamp(l)
			if !ok {
				return nil
			}
			r.Until = s.T
			if s.Kind == "date" { // jusqu'au jour compris
				r.Until = s.T.AddDate(0, 0, 1).Add(-time.Second)
			} else if s.Kind == "floating" {
				r.Until, _ = time.ParseInLocation("20060102T150405", val, loc)
			}
		case "BYDAY":
			for _, d := range strings.Split(val, ",") {
				d = strings.ToUpper(strings.TrimSpace(d))
				if len(d) < 2 {
					return nil
				}
				wd, ok := weekdays[d[len(d)-2:]]
				if !ok {
					return nil
				}
				n := 0
				if num := d[:len(d)-2]; num != "" {
					var err error
					if n, err = strconv.Atoi(strings.TrimPrefix(num, "+")); err != nil || n == 0 {
						return nil
					}
				}
				r.ByDay = append(r.ByDay, byday{N: n, Day: wd})
			}
		case "BYMONTHDAY":
			for _, d := range strings.Split(val, ",") {
				n, err := strconv.Atoi(d)
				if err != nil || n == 0 || n < -31 || n > 31 {
					return nil
				}
				r.ByMonthD = append(r.ByMonthD, n)
			}
		case "BYMONTH":
			for _, d := range strings.Split(val, ",") {
				n, err := strconv.Atoi(d)
				if err != nil || n < 1 || n > 12 {
					return nil
				}
				r.ByMonth = append(r.ByMonth, n)
			}
		case "WKST", "":
		default:
			return nil
		}
	}
	switch r.Freq {
	case "DAILY", "WEEKLY", "MONTHLY", "YEARLY":
	default:
		return nil
	}
	for _, d := range r.ByDay { // « le 2e mardi » : seulement par mois ou par année
		if d.N != 0 && r.Freq != "MONTHLY" && r.Freq != "YEARLY" {
			return nil
		}
	}
	// « BYDAY=20MO » en annuel (20e lundi de l'année) : non géré.
	if r.Freq == "YEARLY" && len(r.ByDay) > 0 && len(r.ByMonth) == 0 {
		return nil
	}
	if r.Freq == "DAILY" && (len(r.ByDay) > 0 || len(r.ByMonthD) > 0) {
		return nil
	}
	return r
}

// simple : forme proposée par le formulaire (« weekly »…), « custom » pour toute autre règle.
func (r *rule) simple(start time.Time) string {
	if r == nil {
		return ""
	}
	plain := r.Interval == 1 && r.Count == 0 && r.Until.IsZero() && len(r.ByMonthD) == 0 && len(r.ByMonth) == 0
	switch {
	case plain && len(r.ByDay) == 0:
		return strings.ToLower(r.Freq)
	case plain && r.Freq == "WEEKLY" && len(r.ByDay) == 1 && r.ByDay[0] == byday{Day: start.Weekday()}:
		return "weekly"
	}
	return "custom"
}

// lastDay : nombre de jours du mois.
func lastDay(y int, m time.Month, loc *time.Location) int {
	return time.Date(y, m+1, 0, 0, 0, 0, 0, loc).Day()
}

// nthWeekday : jours du mois qui tombent un jour d (tous si n = 0, le n-ième, ou le n-ième depuis la fin).
func nthWeekday(y int, m time.Month, d byday, loc *time.Location) []int {
	var days []int
	for day := 1; day <= lastDay(y, m, loc); day++ {
		if time.Date(y, m, day, 12, 0, 0, 0, loc).Weekday() == d.Day {
			days = append(days, day)
		}
	}
	switch {
	case d.N == 0:
		return days
	case d.N > 0 && d.N <= len(days):
		return days[d.N-1 : d.N]
	case d.N < 0 && -d.N <= len(days):
		return days[len(days)+d.N : len(days)+d.N+1]
	}
	return nil
}

// monthDays : jours d'un mois donnés par la règle (sinon le jour de start ; un 31 saute les mois plus courts).
func (r *rule) monthDays(y int, m time.Month, start time.Time) []int {
	loc := start.Location()
	var days []int
	for _, n := range r.ByMonthD {
		last := lastDay(y, m, loc)
		if n < 0 {
			n = last + 1 + n
		}
		if n >= 1 && n <= last {
			days = append(days, n)
		}
	}
	for _, d := range r.ByDay {
		days = append(days, nthWeekday(y, m, d, loc)...)
	}
	if len(r.ByMonthD) == 0 && len(r.ByDay) == 0 && start.Day() <= lastDay(y, m, loc) {
		days = append(days, start.Day())
	}
	sort.Ints(days)
	return days
}

// expand : débuts des occurrences entre from et to (from compris, to exclu), en partant de start.
// dur : durée d'une occurrence (une occurrence commencée avant from mais pas finie est gardée).
func (r *rule) expand(start time.Time, dur time.Duration, from, to time.Time, max int) []time.Time {
	loc := start.Location()
	h, mi, s := start.Clock()
	at := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, h, mi, s, 0, loc) }
	var out []time.Time
	n := 0 // occurrences comptées depuis start (COUNT)
	done := false
	emit := func(t time.Time) {
		if done || t.Before(start) {
			return
		}
		if (!r.Until.IsZero() && t.After(r.Until)) || (r.Count > 0 && n >= r.Count) || !t.Before(to) {
			done = true
			return
		}
		n++
		if t.Add(dur).After(from) || t.Equal(from) {
			out = append(out, t)
			if len(out) >= max {
				done = true
			}
		}
	}
	// Sans COUNT, les périodes d'avant from sont sautées (une répétition quotidienne depuis des années).
	skip := func(period time.Duration) int {
		if r.Count > 0 || !from.After(start) {
			return 0
		}
		k := int(from.Sub(start)/period)/r.Interval - 1
		return max0(k)
	}
	switch r.Freq {
	case "DAILY":
		for k := skip(24 * time.Hour); !done && k < 200000; k++ {
			d := start.AddDate(0, 0, k*r.Interval)
			if len(r.ByMonth) == 0 || containsInt(r.ByMonth, int(d.Month())) {
				emit(at(d.Year(), d.Month(), d.Day()))
			}
		}
	case "WEEKLY":
		// Semaine commençant le lundi (WKST par défaut des agendas courants).
		offset := (int(start.Weekday()) + 6) % 7
		monday := time.Date(start.Year(), start.Month(), start.Day()-offset, 12, 0, 0, 0, loc)
		days := r.ByDay
		if len(days) == 0 {
			days = []byday{{Day: start.Weekday()}}
		}
		order := make([]int, 0, len(days))
		for _, d := range days {
			order = append(order, (int(d.Day)+6)%7)
		}
		sort.Ints(order)
		for k := skip(7 * 24 * time.Hour); !done && k < 50000; k++ {
			w := monday.AddDate(0, 0, 7*k*r.Interval)
			for _, o := range order {
				d := w.AddDate(0, 0, o)
				emit(at(d.Year(), d.Month(), d.Day()))
			}
		}
	case "MONTHLY":
		for k := 0; !done && k < 12000; k++ {
			first := time.Date(start.Year(), start.Month()+time.Month(k*r.Interval), 1, 12, 0, 0, 0, loc)
			if len(r.ByMonth) > 0 && !containsInt(r.ByMonth, int(first.Month())) {
				continue
			}
			for _, d := range r.monthDays(first.Year(), first.Month(), start) {
				emit(at(first.Year(), first.Month(), d))
			}
		}
	case "YEARLY":
		for k := 0; !done && k < 1000; k++ {
			y := start.Year() + k*r.Interval
			months := r.ByMonth
			if len(months) == 0 {
				months = []int{int(start.Month())}
			}
			sort.Ints(months)
			for _, m := range months {
				for _, d := range r.monthDays(y, time.Month(m), start) {
					emit(at(y, time.Month(m), d))
				}
			}
		}
	}
	return out
}

func max0(k int) int {
	if k < 0 {
		return 0
	}
	return k
}

func containsInt(list []int, v int) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
