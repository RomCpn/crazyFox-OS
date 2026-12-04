package net

import (
	"bufio"
	"context"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/events"
	"crazyfox/foxd/internal/osutil"
)

// NM lit l'état avec nmcli ; la connexion avec mot de passe passe par D-Bus
// (un mot de passe en argument de commande serait visible dans la liste des processus).
type NM struct{}

func nmcli(args ...string) ([]string, error) {
	out, err := osutil.Output("nmcli", append([]string{"-t", "-e", "yes"}, args...)...)
	if err != nil {
		return nil, api.ErrUnavailable
	}
	var lines []string
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if l != "" {
			lines = append(lines, l)
		}
	}
	return lines, nil
}

// fields découpe une ligne « a:b\:c:d » (mode terse, « : » échappé).
func fields(line string) []string {
	var out []string
	var cur strings.Builder
	esc := false
	for _, r := range line {
		switch {
		case esc:
			cur.WriteRune(r)
			esc = false
		case r == '\\':
			esc = true
		case r == ':':
			out = append(out, cur.String())
			cur.Reset()
		default:
			cur.WriteRune(r)
		}
	}
	return append(out, cur.String())
}

func (NM) State() (State, error) {
	if st, ok := dbusStateHook(); ok {
		return st, nil
	}
	// Secours (D-Bus indisponible) : lecture par nmcli.
	st := State{Kind: "none"}
	devs, err := nmcli("-f", "TYPE,STATE,CONNECTION", "device")
	if err != nil {
		return st, err
	}
	for _, l := range devs {
		f := fields(l)
		if len(f) < 3 {
			continue
		}
		switch {
		case f[0] == "wifi":
			st.WifiAvailable = true
			if strings.HasPrefix(f[1], "connecting") {
				st.Connecting = true
			}
			if f[1] == "connected" {
				st.Kind, st.SSID = "wifi", f[2]
			}
		case f[0] == "ethernet" && f[1] == "connected" && st.Kind == "none":
			st.Kind = "ethernet"
		}
	}
	if radio, err := nmcli("radio", "wifi"); err == nil && len(radio) > 0 {
		st.WifiEnabled = radio[0] == "enabled"
	}
	st.Radios, st.Airplane = airplane()
	if vpns, err := (NM{}).VPNs(); err == nil {
		st.HasVPN = len(vpns) > 0
		for _, v := range vpns {
			if v.Active {
				st.VPN = v.Name
			}
		}
	}
	if c, err := nmcli("-f", "CONNECTIVITY", "general"); err == nil && len(c) > 0 {
		st.Portal = strings.TrimSpace(c[0]) == "portal"
	}
	if st.Kind == "wifi" {
		if nets, err := nmcli("-f", "IN-USE,SIGNAL", "device", "wifi", "list", "--rescan", "no"); err == nil {
			for _, l := range nets {
				if f := fields(l); len(f) >= 2 && f[0] == "*" {
					st.Signal, _ = strconv.Atoi(f[1])
				}
			}
		}
	}
	return st, nil
}

func (NM) Networks(rescan bool) ([]Network, error) {
	// Sans nouveau scan : réponse immédiate (dernière liste connue). Le shell relance ensuite un scan.
	mode := "no"
	if rescan {
		mode = "yes"
	}
	lines, err := nmcli("-f", "IN-USE,SSID,SIGNAL,SECURITY", "device", "wifi", "list", "--rescan", mode)
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}
	if conns, err := nmcli("-f", "NAME,TYPE", "connection", "show"); err == nil {
		for _, l := range conns {
			if f := fields(l); len(f) >= 2 && f[1] == "802-11-wireless" {
				known[f[0]] = true
			}
		}
	}
	best := map[string]Network{}
	var order []string
	for _, l := range lines {
		f := fields(l)
		if len(f) < 4 || f[1] == "" {
			continue // réseau masqué
		}
		n := Network{SSID: f[1], Active: f[0] == "*", Security: security(f[3]), Known: known[f[1]]}
		n.Signal, _ = strconv.Atoi(f[2])
		prev, seen := best[n.SSID]
		if !seen {
			order = append(order, n.SSID)
		}
		if !seen || n.Signal > prev.Signal || n.Active {
			n.Active = n.Active || prev.Active
			best[n.SSID] = n
		}
	}
	out := make([]Network, 0, len(order))
	for _, s := range order {
		out = append(out, best[s])
	}
	return out, nil
}

func security(s string) string {
	switch {
	case s == "" || s == "--":
		return ""
	case strings.Contains(s, "802.1X"):
		return "enterprise"
	case strings.Contains(s, "WPA3") || strings.Contains(s, "SAE"):
		return "wpa3"
	default:
		return "wpa"
	}
}

func (NM) SetWifi(on bool) error {
	state := "off"
	if on {
		state = "on"
	}
	_, err := nmcli("radio", "wifi", state)
	return err
}

func (n NM) Connect(req ConnectRequest) error {
	// Réseau déjà connu : on réactive simplement son profil.
	if req.Password == "" && req.EAP == nil && !req.Hidden {
		if _, err := nmcli("connection", "up", "id", req.SSID); err == nil {
			return nil
		}
	}
	return addAndActivate(req)
}

// wifiSettings construit le profil NetworkManager correspondant à la demande.
func wifiSettings(req ConnectRequest) map[string]map[string]dbus.Variant {
	settings := map[string]map[string]dbus.Variant{
		"connection": {"id": dbus.MakeVariant(req.SSID), "type": dbus.MakeVariant("802-11-wireless")},
		"802-11-wireless": {
			"ssid": dbus.MakeVariant([]byte(req.SSID)), "mode": dbus.MakeVariant("infrastructure"),
			"hidden": dbus.MakeVariant(req.Hidden),
		},
	}
	sec := func(kv map[string]dbus.Variant) { settings["802-11-wireless-security"] = kv }
	switch req.Security {
	case "wpa":
		sec(map[string]dbus.Variant{"key-mgmt": dbus.MakeVariant("wpa-psk"), "psk": dbus.MakeVariant(req.Password)})
	case "wpa3":
		sec(map[string]dbus.Variant{"key-mgmt": dbus.MakeVariant("sae"), "psk": dbus.MakeVariant(req.Password)})
	case "enterprise":
		sec(map[string]dbus.Variant{"key-mgmt": dbus.MakeVariant("wpa-eap")})
		e := req.EAP
		x := map[string]dbus.Variant{
			"eap":         dbus.MakeVariant([]string{e.Method}),
			"identity":    dbus.MakeVariant(e.Identity),
			"password":    dbus.MakeVariant(req.Password),
			"phase2-auth": dbus.MakeVariant(e.Phase2),
		}
		if e.Anonymous != "" {
			x["anonymous-identity"] = dbus.MakeVariant(e.Anonymous)
		}
		if e.CA == "system" {
			x["system-ca-certs"] = dbus.MakeVariant(true)
			if e.Domain != "" {
				x["domain-suffix-match"] = dbus.MakeVariant(e.Domain)
			}
		}
		settings["802-1x"] = x
	}
	return settings
}

func (NM) Disconnect() error {
	devs, err := nmcli("-f", "DEVICE,TYPE,STATE", "device")
	if err != nil {
		return err
	}
	for _, l := range devs {
		if f := fields(l); len(f) >= 3 && f[1] == "wifi" && f[2] == "connected" {
			_, err = nmcli("device", "disconnect", f[0])
		}
	}
	return err
}

func (NM) SetAirplane(on bool) error { return setAirplane(on) }

func (NM) Forget(ssid string) error {
	_, err := nmcli("connection", "delete", "id", ssid)
	return err
}

// Watch suit « nmcli monitor » : chaque ligne signale un changement.
func (NM) Watch(ctx context.Context, changed func()) {
	go watchStrength(ctx, changed)
	events.Restart(ctx, func() {
		cmd := exec.CommandContext(ctx, "nmcli", "monitor")
		out, err := cmd.StdoutPipe()
		if err == nil && cmd.Start() == nil {
			sc := bufio.NewScanner(out)
			for sc.Scan() {
				changed()
			}
			_ = cmd.Wait()
		}
	})
}

// addAndActivate crée et active un profil Wi-Fi via D-Bus (secret jamais exposé).
func addAndActivate(req ConnectRequest) error {
	conn, err := dbus.SystemBus()
	if err != nil {
		return api.ErrUnavailable
	}
	nm := conn.Object("org.freedesktop.NetworkManager", "/org/freedesktop/NetworkManager")
	var devices []dbus.ObjectPath
	if err := nm.Call("org.freedesktop.NetworkManager.GetDevices", 0).Store(&devices); err != nil {
		return api.ErrUnavailable
	}
	var wifi dbus.ObjectPath
	for _, d := range devices {
		v, err := conn.Object("org.freedesktop.NetworkManager", d).GetProperty("org.freedesktop.NetworkManager.Device.DeviceType")
		if err == nil && v.Value() == uint32(2) { // NM_DEVICE_TYPE_WIFI
			wifi = d
			break
		}
	}
	if wifi == "" {
		return api.ErrUnavailable
	}
	settings := wifiSettings(req)
	var path, active dbus.ObjectPath
	call := nm.Call("org.freedesktop.NetworkManager.AddAndActivateConnection", 0, settings, wifi, dbus.ObjectPath("/"))
	if err := call.Store(&path, &active); err != nil {
		return api.NewError(400, "wifi_failed")
	}
	// L'activation se poursuit en arrière-plan : on attend son issue. En cas d'échec
	// (mauvais mot de passe…), le profil créé est supprimé pour ne pas garder un réseau « connu » inutilisable.
	if waitActivated(conn, active, 40*time.Second) {
		return nil
	}
	_ = conn.Object("org.freedesktop.NetworkManager", path).Call("org.freedesktop.NetworkManager.Settings.Connection.Delete", 0).Err
	return api.NewError(400, "wifi_failed")
}

// waitActivated suit l'état de la connexion active : 2 = activée, 4 = désactivée (échec).
func waitActivated(conn *dbus.Conn, active dbus.ObjectPath, timeout time.Duration) bool {
	obj := conn.Object("org.freedesktop.NetworkManager", active)
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		v, err := obj.GetProperty("org.freedesktop.NetworkManager.Connection.Active.State")
		if err != nil {
			return false // l'objet a disparu : activation abandonnée
		}
		switch v.Value() {
		case uint32(2):
			return true
		case uint32(4):
			return false
		}
		time.Sleep(500 * time.Millisecond)
	}
	return false
}
