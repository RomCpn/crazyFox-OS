package calendar

import (
	"os"
	"path/filepath"
	"time"

	"crazyfox/foxd/internal/osutil"
)

// Seed : agenda de démonstration (simulation), créé s'il n'existe pas encore, autour d'aujourd'hui.
func Seed(path string) {
	if _, err := os.Stat(path); err == nil {
		return
	}
	now := time.Now()
	d := func(days int) time.Time {
		return time.Date(now.Year(), now.Month(), now.Day()+days, 0, 0, 0, 0, time.Local)
	}
	at := func(days, h, m int) string { return d(days).Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute).Format(timeFmt) }
	fifteen, nine := 15, -540
	cal := emptyCalendar()
	for _, e := range []Event{
		{Title: "Dentiste", Start: at(0, 16, 30), End: at(0, 17, 0), Place: "Cabinet du Dr Martin", Reminder: &fifteen},
		{Title: "Yoga", Start: at(1, 18, 0), End: at(1, 19, 0), Repeat: "weekly", Place: "Salle des fêtes"},
		{Title: "Marché", Start: at(-2, 9, 0), End: at(-2, 11, 0), Repeat: "weekly"},
		{Title: "Mamie", Start: d(3).AddDate(-82, 0, 0).Format(dayFmt), AllDay: true, Birthday: true, Repeat: "yearly", Reminder: &nine},
		{Title: "Vacances chez Paul", Start: d(9).Format(dayFmt), End: d(12).Format(dayFmt), AllDay: true},
		{Title: "Payer le loyer", Start: d(5).Format(dayFmt), End: d(5).Format(dayFmt), AllDay: true, Repeat: "monthly", Notes: "Virement avant midi"},
	} {
		start, end, ok := checkEvent(e)
		if !ok {
			continue
		}
		c := &component{Kind: "VEVENT", Props: []line{{Name: "UID", Params: map[string]string{}, Value: newUID()}}}
		apply(c, e, start, end, now)
		cal.Subs = append(cal.Subs, c)
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	_ = osutil.WriteFile(path, write([]*component{cal}), 0o644)
}
