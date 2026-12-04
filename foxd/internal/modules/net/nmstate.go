package net

import (
	"context"
	"slices"
	"sync"

	"github.com/godbus/dbus/v5"
)

// État du réseau lu par D-Bus (NetworkManager) : aucun processus lancé, contrairement aux 5 à 6 nmcli
// (plus un par VPN) de l'ancienne lecture, qui reste en secours. Sur un vieux PC à disque dur, chaque nmcli
// coûtait un chargement de programme ; l'état est relu à chaque événement de NetworkManager.

const (
	nmDest      = "org.freedesktop.NetworkManager"
	nmPath      = "/org/freedesktop/NetworkManager"
	nmDeviceEth = 1
	nmDeviceWif = 2
)

// vpnProfiles : profils VPN (OpenVPN, WireGuard) enregistrés, mémorisés tant que la liste des profils ne
// change pas (un appel par profil sinon).
var vpnProfiles struct {
	sync.Mutex
	paths []dbus.ObjectPath
	has   bool
}

func getAll(conn *dbus.Conn, path dbus.ObjectPath, iface string) map[string]dbus.Variant {
	var props map[string]dbus.Variant
	if err := conn.Object(nmDest, path).Call("org.freedesktop.DBus.Properties.GetAll", 0, iface).Store(&props); err != nil {
		return nil
	}
	return props
}

// activeAP : point d'accès utilisé et force arrondie publiée (posés par dbusState, lus par watchStrength).
var activeAP struct {
	sync.Mutex
	path dbus.ObjectPath
	step int
}

func asUint(v dbus.Variant) uint32 { u, _ := v.Value().(uint32); return u }
func asString(v dbus.Variant) string {
	s, _ := v.Value().(string)
	return s
}
func asPath(v dbus.Variant) dbus.ObjectPath {
	p, _ := v.Value().(dbus.ObjectPath)
	return p
}

// signalStep : force du signal arrondie à 10 près : ses petites variations ne republient pas l'état
// (chaque publication est relue par toutes les vues du shell).
func signalStep(s int) int { return min(100, (s+5)/10*10) }

// dbusStateHook : remplacé dans les tests.
var dbusStateHook = dbusState

func dbusState() (State, bool) {
	conn, err := dbus.SystemBus()
	if err != nil {
		return State{}, false
	}
	nm := getAll(conn, nmPath, "org.freedesktop.NetworkManager")
	if nm == nil {
		return State{}, false
	}
	st := State{Kind: "none"}
	var ap dbus.ObjectPath
	st.WifiEnabled, _ = nm["WirelessEnabled"].Value().(bool)
	st.Portal = asUint(nm["Connectivity"]) == 2 // NM_CONNECTIVITY_PORTAL
	devices, _ := nm["Devices"].Value().([]dbus.ObjectPath)
	for _, d := range devices {
		dev := getAll(conn, d, "org.freedesktop.NetworkManager.Device")
		if dev == nil {
			continue
		}
		state := asUint(dev["State"]) // 100 : activé ; 40 à 90 : connexion en cours
		switch asUint(dev["DeviceType"]) {
		case nmDeviceWif:
			st.WifiAvailable = true
			if state >= 40 && state < 100 {
				st.Connecting = true
			}
			if state == 100 {
				st.Kind = "wifi"
				if ac := getAll(conn, asPath(dev["ActiveConnection"]), "org.freedesktop.NetworkManager.Connection.Active"); ac != nil {
					st.SSID = asString(ac["Id"])
				}
				w := getAll(conn, d, "org.freedesktop.NetworkManager.Device.Wireless")
				ap = asPath(w["ActiveAccessPoint"])
				if props := getAll(conn, ap, "org.freedesktop.NetworkManager.AccessPoint"); props != nil {
					s, _ := props["Strength"].Value().(byte)
					st.Signal = signalStep(int(s))
				}
			}
		case nmDeviceEth:
			if state == 100 && st.Kind == "none" {
				st.Kind = "ethernet"
			}
		}
	}
	active, _ := nm["ActiveConnections"].Value().([]dbus.ObjectPath)
	for _, a := range active {
		ac := getAll(conn, a, "org.freedesktop.NetworkManager.Connection.Active")
		if t := asString(ac["Type"]); (t == "vpn" || t == "wireguard") && asUint(ac["State"]) == 2 {
			st.VPN = asString(ac["Id"])
		}
	}
	activeAP.Lock()
	activeAP.path, activeAP.step = ap, st.Signal
	activeAP.Unlock()
	st.HasVPN = hasVPNProfile(conn)
	st.Radios, st.Airplane = airplane()
	return st, true
}

// hasVPNProfile : au moins un profil OpenVPN ou WireGuard enregistré (visible par ce compte).
func hasVPNProfile(conn *dbus.Conn) bool {
	var paths []dbus.ObjectPath
	if err := conn.Object(nmDest, nmPath+"/Settings").Call("org.freedesktop.NetworkManager.Settings.ListConnections", 0).Store(&paths); err != nil {
		return false
	}
	vpnProfiles.Lock()
	defer vpnProfiles.Unlock()
	if slices.Equal(paths, vpnProfiles.paths) {
		return vpnProfiles.has
	}
	has := false
	for _, p := range paths {
		var s map[string]map[string]dbus.Variant
		if conn.Object(nmDest, p).Call("org.freedesktop.NetworkManager.Settings.Connection.GetSettings", 0).Store(&s) != nil {
			continue
		}
		if t := asString(s["connection"]["type"]); t == "wireguard" || t == "vpn" {
			has = true
			break
		}
	}
	vpnProfiles.paths, vpnProfiles.has = paths, has
	return has
}

// watchStrength : force du signal des points d'accès (signal D-Bus PropertiesChanged). NetworkManager la
// publie toutes les 6 s environ, pour chaque point d'accès du voisinage : l'état n'est relu que si le signal
// concerne le point d'accès utilisé et que sa force arrondie a changé (avant, chaque signal relançait la
// lecture complète, une dizaine d'appels D-Bus, et réveillait foxd au repos).
func watchStrength(ctx context.Context, changed func()) {
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		return
	}
	defer conn.Close()
	if err := conn.AddMatchSignal(dbus.WithMatchSender(nmDest), dbus.WithMatchInterface("org.freedesktop.DBus.Properties"),
		dbus.WithMatchMember("PropertiesChanged"), dbus.WithMatchPathNamespace(nmPath+"/AccessPoint"),
		dbus.WithMatchArg(0, "org.freedesktop.NetworkManager.AccessPoint")); err != nil {
		return
	}
	ch := make(chan *dbus.Signal, 16)
	conn.Signal(ch)
	for {
		select {
		case <-ctx.Done():
			return
		case sig := <-ch:
			if sig == nil || len(sig.Body) < 2 {
				continue
			}
			if props, ok := sig.Body[1].(map[string]dbus.Variant); ok {
				if s, ok := props["Strength"].Value().(byte); ok && strengthChanged(sig.Path, s) {
					changed()
				}
			}
		}
	}
}

// strengthChanged : la force s du point d'accès path change la force arrondie publiée (point d'accès utilisé
// seulement).
func strengthChanged(path dbus.ObjectPath, s byte) bool {
	activeAP.Lock()
	defer activeAP.Unlock()
	return path != "" && path == activeAP.path && signalStep(int(s)) != activeAP.step
}
