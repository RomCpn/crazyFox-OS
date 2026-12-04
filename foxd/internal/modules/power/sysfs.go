package power

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"crazyfox/foxd/internal/osutil"
)

// Sysfs lit /sys/class/power_supply. Phase 1 : passer par UPower (D-Bus).
type Sysfs struct{ Root string }

func NewSysfs() *Sysfs { return &Sysfs{Root: "/sys/class/power_supply"} }

func (s *Sysfs) Battery() (Battery, error) {
	bat := Battery{State: "unknown", OnAC: true}
	entries, _ := os.ReadDir(s.Root)
	for _, e := range entries {
		dir := filepath.Join(s.Root, e.Name())
		switch read(dir, "type") {
		case "Mains":
			bat.OnAC = read(dir, "online") == "1"
		case "Battery":
			if bat.Present || read(dir, "scope") == "Device" {
				continue // première batterie système seulement
			}
			bat.Present = true
			bat.Percent, _ = strconv.Atoi(read(dir, "capacity"))
			bat.State = strings.ToLower(read(dir, "status"))
			if bat.State == "not charging" {
				bat.State = "full"
			}
			bat.MinutesLeft = minutesLeft(dir, bat.State)
		}
	}
	return bat, nil
}

func minutesLeft(dir, state string) int {
	now, full, rate := readInt(dir, "energy_now"), readInt(dir, "energy_full"), readInt(dir, "power_now")
	if now == 0 { // certaines batteries exposent des charges (µAh) plutôt que des énergies
		now, full, rate = readInt(dir, "charge_now"), readInt(dir, "charge_full"), readInt(dir, "current_now")
	}
	if rate <= 0 {
		return 0
	}
	switch state {
	case "discharging":
		return now * 60 / rate
	case "charging":
		return (full - now) * 60 / rate
	}
	return 0
}

// Do passe par systemd/logind : polkit autorise ces actions à l'utilisateur de la session active.
func (s *Sysfs) Do(action string) error {
	switch action {
	case "lock":
		return osutil.Run("loginctl", "lock-session")
	case "logout":
		// foxd est un service systemd de l'utilisateur : XDG_SESSION_ID y est absent, et un identifiant
		// vide faisait échouer la commande sans rien dire. « auto » : la session graphique de l'utilisateur.
		id := os.Getenv("XDG_SESSION_ID")
		if id == "" {
			id = "auto"
		}
		return osutil.Run("loginctl", "terminate-session", id)
	case "reboot", "poweroff":
		// --no-wall : sans lui, « The system will reboot now! » s'écrivait sur la console de la session,
		// visible un instant à l'extinction.
		return osutil.Run("systemctl", action, "--no-wall")
	default:
		return osutil.Run("systemctl", action)
	}
}

func read(dir, name string) string {
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func readInt(dir, name string) int {
	n, _ := strconv.Atoi(read(dir, name))
	return n
}
