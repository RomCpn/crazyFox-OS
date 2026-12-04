package net

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"log"
	"os"
	osuser "os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/xdg"
)

// VPN : connexion VPN enregistrée dans NetworkManager (OpenVPN par son module, WireGuard intégré).
type VPN struct {
	UUID   string `json:"uuid"`
	Name   string `json:"name"`
	Kind   string `json:"kind"` // openvpn, wireguard, autre (vpn)
	Active bool   `json:"active"`
	User   string `json:"user,omitempty"`   // identifiant (OpenVPN)
	Server string `json:"server,omitempty"` // serveur (OpenVPN)
	// BlockLeaks : IPv6 coupé pendant la connexion et seuls les DNS du VPN utilisés (OpenVPN).
	BlockLeaks bool `json:"block_leaks"`
	// Missing : certificats ou clés introuvables (VPN importé avant la 0.2.24 : fichiers temporaires).
	Missing bool `json:"missing,omitempty"`
}

// VPNFile : fichier cité par un .ovpn (certificat, clé), envoyé avec lui.
type VPNFile struct {
	Name string `json:"name"`
	Data []byte `json:"data"` // base64 en JSON
}

// VPNImport : fichier de configuration fourni par l'utilisateur (.ovpn ou .conf, ou un .zip qui en contient un).
type VPNImport struct {
	Name       string    `json:"name"` // nom de la connexion (vide : celui du fichier)
	File       string    `json:"file"` // nom du fichier
	Data       []byte    `json:"data"` // contenu (base64 en JSON)
	Files      []VPNFile `json:"files"`
	User       string    `json:"user"`
	Password   string    `json:"password"`
	BlockLeaks bool      `json:"block_leaks"`
}

// VPNEdit : modification d'un VPN enregistré (mot de passe vide : inchangé).
type VPNEdit struct {
	Name       string `json:"name"`
	User       string `json:"user"`
	Password   string `json:"password"`
	BlockLeaks bool   `json:"block_leaks"`
}

// VPNEvent : connexion établie, échouée ou perdue (notification).
type VPNEvent struct {
	Name   string
	Event  string // connected, failed, lost
	Reason string // auth, timeout, config ou vide
}

const maxVPNFile = 256 << 10

func validName(s string, max int) bool {
	return len(s) <= max && !strings.ContainsAny(s, "/\\\x00\n\r")
}

func (v VPNImport) Validate() bool {
	if v.File == "" || !validName(v.File, 255) || !validName(v.Name, 64) || len(v.Data) == 0 || len(v.Data) > maxVPNFile {
		return false
	}
	if len(v.User) > 256 || len(v.Password) > 256 || len(v.Files) > 16 {
		return false
	}
	for _, f := range v.Files {
		if f.Name == "" || !validName(f.Name, 255) || len(f.Data) > maxVPNFile {
			return false
		}
	}
	return true
}

func (e VPNEdit) Validate() bool {
	return strings.TrimSpace(e.Name) != "" && validName(e.Name, 64) && len(e.User) <= 256 && len(e.Password) <= 256 &&
		!strings.ContainsAny(e.User+e.Password, "\n\r\x00")
}

// baseName : nom du fichier sans dossier (chemins Windows compris, fréquents dans les .ovpn).
func baseName(p string) string {
	return p[strings.LastIndexAny(p, `/\`)+1:]
}

// vpnConfig : fichier prêt pour « nmcli connection import ».
type vpnConfig struct {
	Kind, Base string // openvpn ou wireguard ; nom tiré du fichier
	Data       []byte
	User, Pass string   // lus dans le fichier cité par auth-user-pass
	Missing    []string // fichiers cités mais absents
}

// prepare : ouvre un .zip, reconnaît le type et intègre au .ovpn les fichiers qu'il cite. NetworkManager
// garde alors certificats et clés dans son propre dossier : un chemin vers un fichier envoyé ne survivrait
// pas à l'import (dossier temporaire).
func (v VPNImport) prepare() (vpnConfig, error) {
	files := map[string][]byte{}
	for _, f := range v.Files {
		files[baseName(f.Name)] = f.Data
	}
	name, data := baseName(v.File), v.Data
	if strings.HasSuffix(strings.ToLower(name), ".zip") {
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return vpnConfig{}, api.NewError(400, "vpn_bad_file")
		}
		var configs []string
		for _, e := range zr.File {
			if e.FileInfo().IsDir() || e.UncompressedSize64 > maxVPNFile || len(files) > 32 {
				continue
			}
			rc, err := e.Open()
			if err != nil {
				continue
			}
			b, err := io.ReadAll(io.LimitReader(rc, maxVPNFile))
			rc.Close()
			if err != nil {
				continue
			}
			n := baseName(e.Name)
			if strings.HasPrefix(n, ".") { // fichiers cachés (__MACOSX/._x.ovpn…)
				continue
			}
			files[n] = b
			if l := strings.ToLower(n); strings.HasSuffix(l, ".ovpn") || strings.HasSuffix(l, ".conf") {
				configs = append(configs, n)
			}
		}
		if len(configs) != 1 {
			return vpnConfig{}, api.NewError(400, "vpn_zip_count")
		}
		name, data = configs[0], files[configs[0]]
	}
	c := vpnConfig{Base: name}
	lower := strings.ToLower(name)
	switch {
	case strings.HasSuffix(lower, ".ovpn"):
		c.Kind = "openvpn"
	case strings.HasSuffix(lower, ".conf"): // .conf : WireGuard, ou OpenVPN (usage courant sous Linux)
		c.Kind = "openvpn"
		if bytes.Contains(bytes.ToLower(data), []byte("[interface]")) {
			c.Kind = "wireguard"
		}
	default:
		return vpnConfig{}, api.NewError(400, "vpn_bad_file")
	}
	c.Base = name[:len(name)-len(filepath.Ext(name))]
	if c.Kind == "wireguard" {
		c.Data = data
		return c, nil
	}
	c.Data, c.User, c.Pass, c.Missing = inlineOpenVPN(data, files)
	return c, nil
}

// Directives OpenVPN qui citent un fichier que NetworkManager sait reprendre intégré au .ovpn.
var inlineable = map[string]bool{"ca": true, "cert": true, "key": true, "tls-auth": true, "tls-crypt": true,
	"tls-crypt-v2": true, "extra-certs": true, "pkcs12": true}

// splitArgs : mots d'une ligne OpenVPN (guillemets permis).
func splitArgs(l string) []string {
	var out []string
	var cur strings.Builder
	quote, in := rune(0), false
	for _, r := range l {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			cur.WriteRune(r)
		case r == '"' || r == '\'':
			quote, in = r, true
		case r == ' ' || r == '\t':
			if in {
				out = append(out, cur.String())
				cur.Reset()
				in = false
			}
		default:
			cur.WriteRune(r)
			in = true
		}
	}
	if in {
		out = append(out, cur.String())
	}
	return out
}

// inlineOpenVPN remplace « ca ca.crt » par un bloc <ca>…</ca> (idem cert, key, tls-auth…) ; un fichier
// d'identifiants (auth-user-pass fichier) fournit identifiant et mot de passe.
func inlineOpenVPN(data []byte, files map[string][]byte) (out []byte, user, pass string, missing []string) {
	var b strings.Builder
	block := ""
	for _, raw := range strings.Split(string(data), "\n") {
		l := strings.TrimRight(raw, "\r")
		t := strings.TrimSpace(l)
		if block != "" { // contenu d'un bloc déjà intégré
			b.WriteString(l + "\n")
			if strings.EqualFold(t, "</"+block+">") {
				block = ""
			}
			continue
		}
		if strings.HasPrefix(t, "<") && strings.HasSuffix(t, ">") && !strings.HasPrefix(t, "</") {
			block = strings.ToLower(t[1 : len(t)-1])
			b.WriteString(l + "\n")
			continue
		}
		args := splitArgs(t)
		if len(args) < 2 || strings.HasPrefix(t, "#") || strings.HasPrefix(t, ";") || args[1] == "[inline]" {
			b.WriteString(l + "\n")
			continue
		}
		dir := strings.ToLower(args[0])
		if dir == "auth-user-pass" {
			if content, ok := files[baseName(args[1])]; ok {
				lines := strings.Split(strings.ReplaceAll(string(content), "\r", ""), "\n")
				user = strings.TrimSpace(lines[0])
				if len(lines) > 1 {
					pass = strings.TrimSpace(lines[1])
				}
			}
			b.WriteString("auth-user-pass\n")
			continue
		}
		if !inlineable[dir] {
			b.WriteString(l + "\n")
			continue
		}
		content, ok := files[baseName(args[1])]
		if !ok {
			missing = append(missing, baseName(args[1]))
			b.WriteString(l + "\n")
			continue
		}
		text := strings.TrimRight(strings.ReplaceAll(string(content), "\r", ""), "\n")
		if dir == "pkcs12" { // binaire : intégré en base64
			text = base64.StdEncoding.EncodeToString(content)
		}
		b.WriteString("<" + dir + ">\n" + text + "\n</" + dir + ">\n")
		if dir == "tls-auth" && len(args) > 2 {
			b.WriteString("key-direction " + args[2] + "\n")
		}
	}
	return []byte(b.String()), user, pass, missing
}

// vpnData : « clé = valeur, clé = valeur » (vpn.data, sortie de nmcli -e yes : « , » et « : » échappés).
func vpnData(s string) map[string]string {
	out := map[string]string{}
	var parts []string
	var cur strings.Builder
	esc := false
	for _, r := range s {
		switch {
		case esc:
			cur.WriteRune(r)
			esc = false
		case r == '\\':
			esc = true
		case r == ',':
			parts = append(parts, cur.String())
			cur.Reset()
		default:
			cur.WriteRune(r)
		}
	}
	parts = append(parts, cur.String())
	for _, p := range parts {
		if k, v, ok := strings.Cut(p, "="); ok {
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return out
}

// Clés de vpn.data qui désignent un fichier (certificats, clés).
var vpnFileKeys = []string{"ca", "cert", "key", "ta", "tls-crypt", "tls-crypt-v2", "extra-certs", "pkcs12"}

func missingFiles(data map[string]string) bool {
	for _, k := range vpnFileKeys {
		if p := data[k]; p != "" {
			if _, err := os.Stat(p); errors.Is(err, os.ErrNotExist) {
				return true
			}
		}
	}
	return false
}

func (NM) VPNs() ([]VPN, error) {
	lines, err := nmcli("-f", "NAME,UUID,TYPE,ACTIVE", "connection", "show")
	if err != nil {
		return nil, err
	}
	out := []VPN{}
	for _, l := range lines {
		f := fields(l)
		if len(f) < 4 || (f[2] != "vpn" && f[2] != "wireguard") {
			continue
		}
		v := VPN{UUID: f[1], Name: f[0], Kind: f[2], Active: f[3] == "yes"}
		if v.Kind == "wireguard" {
			if g, err := nmcli("-g", "ipv6.method", "connection", "show", "uuid", v.UUID); err == nil && len(g) > 0 {
				v.BlockLeaks = g[0] == "disabled"
			}
		}
		if v.Kind == "vpn" {
			// Une ligne par champ : type de service, données, méthode IPv6.
			if g, err := nmcli("-g", "vpn.service-type,vpn.data,ipv6.method", "connection", "show", "uuid", v.UUID); err == nil && len(g) >= 2 {
				if strings.HasSuffix(g[0], "openvpn") {
					v.Kind = "openvpn"
					data := vpnData(g[1])
					v.User, v.Missing = data["username"], missingFiles(data)
					v.Server, _, _ = strings.Cut(data["remote"], ",")
					v.BlockLeaks = len(g) > 2 && g[2] == "disabled"
				}
			}
		}
		out = append(out, v)
	}
	return out, nil
}

// uniqueName : « nom », sinon « nom 2 », « nom 3 »… (deux VPN de même nom partageraient leurs certificats).
func uniqueName(name string) string {
	taken := map[string]bool{}
	if lines, err := nmcli("-f", "NAME", "connection", "show"); err == nil {
		for _, l := range lines {
			taken[fields(l)[0]] = true
		}
	}
	out := name
	for i := 2; taken[out]; i++ {
		out = name + " " + strconv.Itoa(i)
	}
	return out
}

// ImportVPN : fichier écrit dans un dossier temporaire privé (nmcli veut un chemin, et la bonne extension
// pour WireGuard : le nom de l'interface vient du nom du fichier), puis réglages et identifiants par D-Bus.
func (NM) ImportVPN(v VPNImport) error {
	c, err := v.prepare()
	if err != nil {
		return err
	}
	if len(c.Missing) > 0 {
		return api.NewError(400, "vpn_missing_files")
	}
	dir, err := os.MkdirTemp("", "crazyfox-vpn-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	label := strings.TrimSpace(v.Name)
	if label == "" {
		label = c.Base
	}
	label = uniqueName(label)
	name := label              // OpenVPN : nom de la connexion, et des certificats que NetworkManager en extrait
	if c.Kind == "wireguard" { // nom d'interface : 15 caractères, lettres et chiffres
		clean := strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
				return r
			}
			return -1
		}, c.Base)
		if clean == "" {
			clean = "wg0"
		}
		name = clean[:min(len(clean), 15)]
	}
	ext := map[string]string{"openvpn": ".ovpn", "wireguard": ".conf"}[c.Kind]
	path := filepath.Join(dir, name+ext)
	if err := os.WriteFile(path, c.Data, 0o600); err != nil {
		return err
	}
	lines, err := nmcli("connection", "import", "type", c.Kind, "file", path)
	if err != nil {
		return api.NewError(400, "vpn_import_failed")
	}
	// « Connection 'x' (uuid) successfully added. »
	uuid := ""
	for _, l := range lines {
		if i, j := strings.LastIndex(l, "("), strings.LastIndex(l, ")"); i >= 0 && j > i {
			uuid = l[i+1 : j]
		}
	}
	if uuid == "" {
		return nil
	}
	// Jamais de connexion d'office : NetworkManager active aussitôt un WireGuard importé, et un VPN qui prend
	// tout le trafic sans qu'on l'ait demandé peut couper l'accès à Internet. On se connecte depuis les Réglages.
	_, _ = nmcli("connection", "modify", "uuid", uuid, "connection.autoconnect", "no")
	// Réservé au compte qui l'importe : les autres comptes de l'ordinateur ne voient pas cet abonnement et
	// ne peuvent pas s'en servir.
	if u, err := osuser.Current(); err == nil {
		_, _ = nmcli("connection", "modify", "uuid", uuid, "connection.permissions", "user:"+u.Username)
	}
	_, _ = nmcli("connection", "down", "uuid", uuid)
	user, pass := v.User, v.Password
	if user == "" && pass == "" {
		user, pass = c.User, c.Pass
	}
	return updateVPN(uuid, VPNEdit{Name: label, User: user, Password: pass, BlockLeaks: v.BlockLeaks})
}

func (NM) EditVPN(uuid string, e VPNEdit) error { return updateVPN(uuid, e) }

func vpnSettings(conn *dbus.Conn, uuid string) (dbus.BusObject, map[string]map[string]dbus.Variant, error) {
	var path dbus.ObjectPath
	if err := conn.Object("org.freedesktop.NetworkManager", "/org/freedesktop/NetworkManager/Settings").
		Call("org.freedesktop.NetworkManager.Settings.GetConnectionByUuid", 0, uuid).Store(&path); err != nil {
		return nil, nil, api.NewError(404, "vpn_not_found")
	}
	obj := conn.Object("org.freedesktop.NetworkManager", path)
	var settings map[string]map[string]dbus.Variant
	if err := obj.Call("org.freedesktop.NetworkManager.Settings.Connection.GetSettings", 0).Store(&settings); err != nil {
		return nil, nil, api.ErrUnavailable
	}
	return obj, settings, nil
}

// updateVPN : nom, identifiants (password-flags 0 : mot de passe gardé par NetworkManager, passé par D-Bus)
// et protection contre les fuites. Celle-ci, pour OpenVPN et WireGuard : IPv6 désactivé sur la connexion VPN, ce que
// le script crazyfox-vpn de NetworkManager traduit en blocage d'IPv6 hors du VPN tant qu'il est actif ;
// DNS du VPN seuls (priorité -1) quand il prend tout le trafic.
func updateVPN(uuid string, e VPNEdit) error {
	conn, err := dbus.SystemBus()
	if err != nil {
		return api.ErrUnavailable
	}
	obj, settings, err := vpnSettings(conn, uuid)
	if err != nil {
		return err
	}
	if c := settings["connection"]; c != nil && strings.TrimSpace(e.Name) != "" {
		c["id"] = dbus.MakeVariant(strings.TrimSpace(e.Name))
	}
	if vpn := settings["vpn"]; vpn != nil && strings.HasSuffix(variantString(vpn["service-type"]), "openvpn") {
		data := map[string]string{}
		if d, ok := vpn["data"].Value().(map[string]string); ok {
			data = d
		}
		if e.User != "" {
			data["username"] = e.User
		} else {
			delete(data, "username")
		}
		if e.Password != "" {
			data["password-flags"] = "0"
			vpn["secrets"] = dbus.MakeVariant(map[string]string{"password": e.Password})
		} else { // Update remplace tout : sans eux, les secrets enregistrés seraient perdus
			var secrets map[string]map[string]dbus.Variant
			if obj.Call("org.freedesktop.NetworkManager.Settings.Connection.GetSecrets", 0, "vpn").Store(&secrets) == nil {
				if s, ok := secrets["vpn"]["secrets"]; ok {
					vpn["secrets"] = s
				}
			}
		}
		vpn["data"] = dbus.MakeVariant(data)
	}
	_, openvpn := settings["vpn"]
	_, wireguard := settings["wireguard"]
	if openvpn && strings.HasSuffix(variantString(settings["vpn"]["service-type"]), "openvpn") || wireguard {
		ip4, ip6 := settings["ipv4"], settings["ipv6"]
		if ip4 == nil {
			ip4 = map[string]dbus.Variant{}
			settings["ipv4"] = ip4
		}
		if ip6 == nil {
			ip6 = map[string]dbus.Variant{}
			settings["ipv6"] = ip6
		}
		fullTunnel := true
		if nd, ok := ip4["never-default"].Value().(bool); ok && nd {
			fullTunnel = false
		}
		if wireguard { // tout le trafic : un pair autorisé pour 0.0.0.0/0
			fullTunnel = wgFullTunnel(settings["wireguard"])
		}
		if e.BlockLeaks {
			ip6["method"] = dbus.MakeVariant("disabled")
			delete(ip6, "address-data")
			delete(ip6, "route-data")
			if fullTunnel {
				ip4["dns-priority"] = dbus.MakeVariant(int32(-1))
			}
		} else {
			if variantString(ip6["method"]) == "disabled" {
				method := "auto"
				if wireguard { // NetworkManager refuse « auto » pour WireGuard : adresses du fichier, ou rien
					method = "ignore"
					if a, ok := ip6["address-data"].Value().([]map[string]dbus.Variant); ok && len(a) > 0 {
						method = "manual"
					}
				}
				ip6["method"] = dbus.MakeVariant(method)
			}
			if p, ok := ip4["dns-priority"].Value().(int32); ok && p == -1 {
				ip4["dns-priority"] = dbus.MakeVariant(int32(0))
			}
		}
	}
	// Les adresses lues par GetSettings sous leur ancienne forme sont refusées telles quelles par Update :
	// on les retire (« address-data » et « route-data », la forme actuelle, restent).
	for _, k := range []string{"ipv4", "ipv6"} {
		if ip := settings[k]; ip != nil {
			delete(ip, "addresses")
			delete(ip, "routes")
		}
	}
	if err := obj.Call("org.freedesktop.NetworkManager.Settings.Connection.Update", 0, settings).Err; err != nil {
		log.Printf("VPN : enregistrement refusé par NetworkManager : %v", err)
		return api.NewError(400, "vpn_save_failed")
	}
	return nil
}

// wgFullTunnel : un pair WireGuard accepte toutes les adresses IPv4 (le VPN prend tout le trafic).
func wgFullTunnel(wg map[string]dbus.Variant) bool {
	peers, _ := wg["peers"].Value().([]map[string]dbus.Variant)
	for _, p := range peers {
		ips, _ := p["allowed-ips"].Value().([]string)
		for _, ip := range ips {
			if strings.TrimSpace(ip) == "0.0.0.0/0" {
				return true
			}
		}
	}
	return false
}

func variantString(v dbus.Variant) string {
	s, _ := v.Value().(string)
	return s
}

// États et raisons d'une connexion active (NMActiveConnectionState, NMActiveConnectionStateReason).
const (
	acActivated   = 2
	acDeactivated = 4
	reasonUser    = 2 // déconnexion demandée
	reasonRemoved = 11
)

// vpnReason : cause d'un échec, pour le message. Un mot de passe refusé arrive en « no-secrets » (9) :
// le module OpenVPN redemande alors les identifiants, et aucun agent n'est là pour les fournir.
func vpnReason(r uint32) string {
	switch r {
	case 9, 10:
		return "auth"
	case 6, 7:
		return "timeout"
	case 4, 5, 8:
		return "config"
	}
	return ""
}

func reasonError(r uint32) error {
	if k := vpnReason(r); k != "" {
		return api.NewError(400, "vpn_failed_"+k)
	}
	return api.NewError(400, "vpn_failed")
}

const activeIface = "org.freedesktop.NetworkManager.Connection.Active"

// SetVPN : connexion par D-Bus pour connaître la cause d'un échec (identifiants, serveur muet, fichiers).
func (NM) SetVPN(uuid string, up bool) error {
	if !up {
		if _, err := nmcli("connection", "down", "uuid", uuid); err != nil {
			return api.NewError(400, "vpn_failed")
		}
		return nil
	}
	if vpns, err := (NM{}).VPNs(); err == nil {
		for _, v := range vpns {
			if v.UUID == uuid && v.Missing {
				return api.NewError(400, "vpn_missing_files")
			}
		}
	}
	conn, err := dbus.SystemBus()
	if err != nil {
		return api.ErrUnavailable
	}
	var path dbus.ObjectPath
	if err := conn.Object("org.freedesktop.NetworkManager", "/org/freedesktop/NetworkManager/Settings").
		Call("org.freedesktop.NetworkManager.Settings.GetConnectionByUuid", 0, uuid).Store(&path); err != nil {
		return api.NewError(404, "vpn_not_found")
	}
	match := []dbus.MatchOption{dbus.WithMatchInterface(activeIface), dbus.WithMatchMember("StateChanged")}
	if err := conn.AddMatchSignal(match...); err != nil {
		return api.ErrUnavailable
	}
	defer conn.RemoveMatchSignal(match...)
	ch := make(chan *dbus.Signal, 32)
	conn.Signal(ch)
	defer conn.RemoveSignal(ch)
	var active dbus.ObjectPath
	if err := conn.Object("org.freedesktop.NetworkManager", "/org/freedesktop/NetworkManager").
		Call("org.freedesktop.NetworkManager.ActivateConnection", 0, path, dbus.ObjectPath("/"), dbus.ObjectPath("/")).Store(&active); err != nil {
		return api.NewError(400, "vpn_failed")
	}
	timeout := time.After(100 * time.Second)
	for {
		select {
		case s := <-ch:
			if s == nil || s.Path != active || len(s.Body) < 2 {
				continue
			}
			state, _ := s.Body[0].(uint32)
			reason, _ := s.Body[1].(uint32)
			switch state {
			case acActivated:
				return nil
			case acDeactivated:
				return reasonError(reason)
			}
		case <-timeout:
			return api.NewError(400, "vpn_failed_timeout")
		}
	}
}

// DeleteVPN retire aussi les certificats que NetworkManager avait extraits du .ovpn (dossier de l'utilisateur).
func (NM) DeleteVPN(uuid string) error {
	var files []string
	if g, err := nmcli("-g", "vpn.data", "connection", "show", "uuid", uuid); err == nil && len(g) > 0 {
		data := vpnData(g[0])
		for _, k := range vpnFileKeys {
			files = append(files, data[k])
		}
	}
	if _, err := nmcli("connection", "delete", "uuid", uuid); err != nil {
		return err
	}
	certs := filepath.Join(dataHome(), "networkmanagement", "certificates") + string(filepath.Separator)
	for _, f := range files {
		if f != "" && strings.HasPrefix(filepath.Clean(f), certs) {
			_ = os.Remove(f)
		}
	}
	return nil
}

func dataHome() string { return xdg.DataHome() }

// WatchVPN suit les connexions actives (signal StateChanged de NetworkManager) et signale les VPN
// connectés, ceux qui n'ont pas pu se connecter et ceux perdus sans qu'on l'ait demandé.
func (NM) WatchVPN(ctx context.Context, report func(VPNEvent)) {
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		return
	}
	defer conn.Close()
	if err := conn.AddMatchSignal(dbus.WithMatchInterface(activeIface), dbus.WithMatchMember("StateChanged")); err != nil {
		return
	}
	ch := make(chan *dbus.Signal, 32)
	conn.Signal(ch)
	type info struct {
		name      string
		vpn       bool
		activated bool
	}
	seen := map[dbus.ObjectPath]*info{}
	describe := func(p dbus.ObjectPath) *info {
		obj := conn.Object("org.freedesktop.NetworkManager", p)
		typ, err1 := obj.GetProperty(activeIface + ".Type")
		id, err2 := obj.GetProperty(activeIface + ".Id")
		if err1 != nil || err2 != nil {
			return nil
		}
		t, _ := typ.Value().(string)
		n, _ := id.Value().(string)
		in := &info{name: n, vpn: t == "vpn" || t == "wireguard"}
		if st, err := obj.GetProperty(activeIface + ".State"); err == nil {
			in.activated = st.Value() == uint32(acActivated)
		}
		return in
	}
	// VPN déjà actifs au démarrage de foxd : leur perte sera signalée.
	if v, err := conn.Object("org.freedesktop.NetworkManager", "/org/freedesktop/NetworkManager").
		GetProperty("org.freedesktop.NetworkManager.ActiveConnections"); err == nil {
		paths, _ := v.Value().([]dbus.ObjectPath)
		for _, p := range paths {
			if in := describe(p); in != nil {
				seen[p] = in
			}
		}
	}
	go func() { <-ctx.Done(); conn.Close() }()
	for s := range ch {
		if len(s.Body) < 2 {
			continue
		}
		state, _ := s.Body[0].(uint32)
		reason, _ := s.Body[1].(uint32)
		in := seen[s.Path]
		if in == nil {
			if in = describe(s.Path); in == nil {
				continue
			}
			in.activated = false
			seen[s.Path] = in
		}
		switch state {
		case acActivated:
			if in.vpn && !in.activated {
				report(VPNEvent{Name: in.name, Event: "connected"})
			}
			in.activated = true
		case acDeactivated:
			delete(seen, s.Path)
			if !in.vpn || reason == reasonUser || reason == reasonRemoved {
				continue
			}
			ev := "failed"
			if in.activated {
				ev = "lost"
			}
			report(VPNEvent{Name: in.name, Event: ev, Reason: vpnReason(reason)})
		}
	}
}
