package main

import (
	"strings"
	"time"

	"crazyfox/foxd/internal/modules/backup"
	"crazyfox/foxd/internal/modules/calendar"
	"crazyfox/foxd/internal/modules/copytorrents"
	"crazyfox/foxd/internal/modules/i18n"
	netmod "crazyfox/foxd/internal/modules/net"
	"crazyfox/foxd/internal/modules/notify"
)

// Notifications de foxd. Textes dans les traductions de l'interface (clés notice.*, shell/i18n), lus par
// i18n.T : une langue ajoutée les traduit aussi, et i18n-check les vérifie.

// texts : traductions (posé par main).
var texts *i18n.Module

type params = map[string]any

func tr(lang, key string, p params) string { return texts.T(lang, key, p) }

// notice : notification de CrazyFox (actions : clé et clé de traduction du libellé, par paires).
func notice(lang string, urgency int, summary, body string, actions ...string) notify.Notification {
	n := notify.Notification{App: "CrazyFox", Urgency: urgency, Summary: summary, Body: body, Actions: []notify.Action{}}
	for i := 0; i+1 < len(actions); i += 2 {
		n.Actions = append(n.Actions, notify.Action{Key: actions[i], Label: tr(lang, actions[i+1], nil)})
	}
	return n
}

// sizeGB : taille en Go (« 1,5 Go », « 1.5 GB »), avec l'unité des traductions.
func sizeGB(lang string, bytes int64) string {
	return tr(lang, "units.gb", params{"n": i18n.Decimal(lang, float64(bytes)/1e9)})
}

// updatesNotice : mises à jour prêtes à être installées.
func updatesNotice(count int, lang string) notify.Notification {
	return notice(lang, 1, tr(lang, "notice.updates.summary", nil), tr(lang, "notice.updates.body", params{"count": count}))
}

// driverNotice : matériel branché sans pilote (clé Wi-Fi…) ; l'action ouvre la logithèque.
func driverNotice(name, lang string) notify.Notification {
	return notice(lang, 1, tr(lang, "notice.driver.summary", nil), tr(lang, "notice.driver.body", params{"name": name}),
		"open:store", "notice.driver.action")
}

// batteryNotice : batterie faible (level 5 : presque vide, veille dans une minute).
func batteryNotice(level, percent int, lang string) notify.Notification {
	if level == 5 {
		return notice(lang, 2, tr(lang, "notice.battery.critical_summary", nil), tr(lang, "notice.battery.critical_body", params{"percent": percent}))
	}
	return notice(lang, 1, tr(lang, "notice.battery.low_summary", nil), tr(lang, "notice.battery.low_body", params{"percent": percent}))
}

// portalNotice : réseau à page de connexion (hôtel, gare…).
func portalNotice(lang string) notify.Notification {
	return notice(lang, 1, tr(lang, "notice.portal.summary", nil), tr(lang, "notice.portal.body", nil))
}

// captureNotice : fin d'un enregistrement de l'écran (file : chemin affiché).
func captureNotice(saved bool, file, lang string) notify.Notification {
	if saved {
		return notice(lang, 1, tr(lang, "notice.capture.saved", nil), file)
	}
	return notice(lang, 1, tr(lang, "notice.capture.failed_summary", nil), tr(lang, "notice.capture.failed_body", nil))
}

// copyTorrentsNotice : bilan d'une copie de l'utilitaire torrent.
func copyTorrentsNotice(r copytorrents.Result, host, lang string) notify.Notification {
	if !r.OK {
		return notice(lang, 2, tr(lang, "notice.ct.failed_summary", params{"host": host}), tr(lang, "notice.ct.failed_body", nil),
			"open:copy-torrents", "notice.ct.action")
	}
	body := tr(lang, "notice.ct.done_body", params{"count": r.Copied, "size": sizeGB(lang, r.Bytes)})
	if r.Deleted > 0 {
		body += " " + tr(lang, "notice.ct.deleted", params{"count": r.Deleted})
	}
	return notice(lang, 1, tr(lang, "notice.ct.done_summary", params{"host": host}), body, "open:copy-torrents", "notice.ct.action")
}

// powerAfterNotice : extinction ou redémarrage prévu à la fin de l'installation en cours.
func powerAfterNotice(action, lang string) notify.Notification {
	key := "notice.power_after.poweroff"
	if action == "reboot" {
		key = "notice.power_after.reboot"
	}
	return notice(lang, 1, tr(lang, key, nil), tr(lang, "notice.power_after.body", nil))
}

// backupStartNotice : sauvegarde automatique commencée (disque de sauvegarde branché).
func backupStartNotice(label, lang string) notify.Notification {
	return notice(lang, 1, tr(lang, "notice.backup.start_summary", params{"label": label}), tr(lang, "notice.backup.start_body", nil),
		"open:settings#backup", "notice.backup.action")
}

// backupNotice : bilan d'une sauvegarde automatique.
func backupNotice(r backup.Result, label, lang string) notify.Notification {
	p := params{"label": label}
	switch {
	case r.OK && len(r.Skipped) > 0:
		return notice(lang, 1, tr(lang, "notice.backup.done_summary", p), tr(lang, "notice.backup.skipped_body", params{"count": len(r.Skipped)}),
			"open:settings#backup", "notice.backup.action")
	case r.OK:
		return notice(lang, 1, tr(lang, "notice.backup.done_summary", p), tr(lang, "notice.backup.done_body", nil),
			"open:settings#backup", "notice.backup.action")
	case r.Error == "backup_no_space":
		return notice(lang, 2, tr(lang, "notice.backup.full_summary", p),
			tr(lang, "notice.backup.full_body", params{"need": sizeGB(lang, r.Need), "free": sizeGB(lang, r.Free)}),
			"open:settings#backup", "notice.backup.action")
	}
	return notice(lang, 2, tr(lang, "notice.backup.failed_summary", p), tr(lang, "notice.backup.failed_body", nil),
		"open:settings#backup", "notice.backup.action")
}

// oomNotice : application fermée par systemd-oomd parce que la mémoire était saturée.
// id « assistant » : le modèle de l'assistant (llama-server), relancé à la question suivante.
func oomNotice(id, name, lang string) notify.Notification {
	if id == "assistant" {
		return notice(lang, 2, tr(lang, "notice.oom.assistant_summary", nil), tr(lang, "notice.oom.assistant_body", nil),
			"open:assistant", "notice.oom.assistant_action")
	}
	return notice(lang, 2, tr(lang, "notice.oom.app_summary", params{"name": name}), tr(lang, "notice.oom.app_body", nil),
		"open:tasks", "notice.oom.app_action")
}

// torrentNotice : client torrent lancé sans VPN connecté (VPN enregistré ou non).
func torrentNotice(name string, hasVPN bool, lang string) notify.Notification {
	body := "notice.torrent.body_connect"
	if !hasVPN {
		body = "notice.torrent.body_add"
	}
	return notice(lang, 1, tr(lang, "notice.torrent.summary", nil), tr(lang, body, params{"name": name}),
		"open:settings#vpn", "notice.torrent.action")
}

// vpnNotice : VPN connecté, connexion impossible ou perdue (avec la cause quand NetworkManager la donne,
// et les clients torrent fermés).
func vpnNotice(ev netmod.VPNEvent, closed []string, lang string) notify.Notification {
	reason := func() string {
		switch ev.Reason {
		case "auth", "timeout", "config":
			return tr(lang, "notice.vpn.reason_"+ev.Reason, nil)
		}
		return tr(lang, "notice.vpn.reason_other", nil)
	}
	switch ev.Event {
	case "connected":
		return notice(lang, 1, tr(lang, "notice.vpn.connected", nil), tr(lang, "notice.vpn.ok_body", params{"name": ev.Name}))
	case "lost":
		body := tr(lang, "notice.vpn.lost_body", params{"name": ev.Name})
		if ev.Reason != "" {
			body += " " + reason()
		}
		if len(closed) > 0 {
			body += " " + tr(lang, "notice.vpn.closed", params{"apps": strings.Join(closed, ", ")})
		}
		return notice(lang, 2, tr(lang, "notice.vpn.lost", nil), body)
	}
	return notice(lang, 1, tr(lang, "notice.vpn.failed", nil), tr(lang, "notice.vpn.failed_body", params{"name": ev.Name, "reason": reason()}))
}

// clock : heure dans la langue (« 14:00 », « 2:00 PM »).
func clock(lang string, t time.Time) string {
	if lang == "en" {
		return t.Format("3:04 PM")
	}
	return t.Format("15:04")
}

// agendaNotice : rappel d'un rendez-vous de l'agenda (aujourd'hui, demain, ou à une date).
func agendaNotice(o calendar.Occurrence, now time.Time, lang string) notify.Notification {
	layout := "2006-01-02T15:04"
	if o.AllDay {
		layout = "2006-01-02"
	}
	at, _ := time.ParseInLocation(layout, o.At, time.Local)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	days := int(time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, time.Local).Sub(today).Hours()/24 + 0.5)
	when := map[int]string{0: "today", 1: "tomorrow"}[days]
	p := params{"time": clock(lang, at), "date": at.Format(map[bool]string{true: "01/02", false: "02/01"}[lang == "en"])}
	if when == "" {
		when = "on"
	}
	if !o.AllDay {
		when += "_at"
	}
	body := tr(lang, "notice.agenda."+when, p)
	if o.Place != "" {
		body += " · " + o.Place
	}
	summary := o.Title
	if o.Birthday {
		summary = tr(lang, "notice.agenda.birthday", params{"name": o.Title})
		if o.Age > 0 {
			summary = tr(lang, "notice.agenda.birthday_age", params{"name": o.Title, "age": o.Age})
		}
	}
	return notice(lang, 1, summary, body, "open:agenda", "notice.agenda.action")
}
