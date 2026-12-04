package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"

	"crazyfox/foxd/internal/helper"
	"crazyfox/foxd/internal/osutil"
)

const (
	actionUsers = "org.crazyfox.helper.users"
	adminGroup  = helper.AdminGroup
)

var userName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,30}$`)

// Groupes donnés à chaque compte (s'ils existent) : son, vidéo, périphériques.
// users : écriture dans la bibliothèque partagée (/var/lib/crazyfox/zim).
// Pas « lpadmin » (gestion des imprimantes de CUPS : ajout de pilotes, files) : réservé aux administrateurs
// (adminGroups) ; tout compte imprime et choisit son imprimante par défaut sans lui.
// Pas « input » : il permet de lire les frappes de toutes les sessions (l'accessibilité du clavier
// passe par le service système crazyfox-accessx).
var defaultGroups = []string{"audio", "video", "plugdev", "users"}

// adminGroups : groupes des administrateurs, donnés et retirés ensemble.
var adminGroups = []string{adminGroup, "lpadmin"}

// validPassword : 128 caractères au plus, sans saut de ligne ni caractère nul (chpasswd et fscrypt
// lisent une valeur par ligne : un saut de ligne ajouterait une ligne, par exemple « root:… »).
func validPassword(p string) bool {
	return len(p) <= 128 && !strings.ContainsAny(p, "\n\r\x00")
}

// validFullName : nom affiché (champ GECOS : ni « : » ni « , »).
func validFullName(n string) bool {
	return len(n) <= 100 && !strings.ContainsAny(n, ":,\n\r\x00")
}

// lastAdmin : ce compte est le seul administrateur (vérifié sous h.mu, après l'autorisation).
func lastAdmin(name string) bool {
	admins := helper.Admins()
	return len(admins) == 1 && admins[0] == name
}

// regular : compte humain (UID ≥ 1000, pas « nobody »).
func regular(name string) (*user.User, bool) {
	u, err := user.Lookup(name)
	if err != nil {
		return nil, false
	}
	uid, _ := strconv.Atoi(u.Uid)
	return u, helper.HumanUID(uid)
}

// callerName : utilisateur à l'origine de l'appel D-Bus.
func (h *Helper) callerName(sender dbus.Sender) string {
	var uid uint32
	if err := h.conn.BusObject().Call("org.freedesktop.DBus.GetConnectionUnixUser", 0, string(sender)).Store(&uid); err != nil {
		return ""
	}
	u, err := user.LookupId(strconv.Itoa(int(uid)))
	if err != nil {
		return ""
	}
	return u.Username
}

func groupExists(group string) bool {
	return osutil.Run("getent", "group", group) == nil
}

// setPassword : par chpasswd (entrée standard, jamais en argument) ; vide = compte sans mot de passe.
func setPassword(name, password string) error {
	if password == "" {
		return run("passwd", "-d", name)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "chpasswd")
	cmd.Stdin = strings.NewReader(name + ":" + password + "\n")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("chpasswd : %v %s", err, out)
	}
	return nil
}

// checkPassword : vérifie un mot de passe avec unix_chkpwd (l'outil de PAM), exécuté sous
// l'identité de l'utilisateur ; le mot de passe passe par l'entrée standard.
func checkPassword(u *user.User, password string) bool {
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/sbin/unix_chkpwd", u.Username, "nullok")
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid)}}
	cmd.Stdin = strings.NewReader(password + "\x00")
	return cmd.Run() == nil
}

// CreateUser : nouveau compte (mot de passe facultatif). Avec encrypt, le dossier personnel
// est chiffré (mot de passe obligatoire) et la clé de récupération est renvoyée, une seule fois.
func (h *Helper) CreateUser(sender dbus.Sender, name, fullName, password string, admin, encrypt bool) (string, *dbus.Error) {
	if !userName.MatchString(name) || !validFullName(fullName) || !validPassword(password) {
		return "", invalid("user")
	}
	if encrypt && password == "" {
		return "", invalid("encrypt_needs_password")
	}
	if _, err := user.Lookup(name); err == nil {
		return "", invalid("exists")
	}
	done, derr := h.begin(sender, actionUsers)
	if derr != nil {
		return "", derr
	}
	defer done()
	// Pare-feu rechargé ensuite : les services locaux du nouveau compte (Bibliothèque, Kolibri) lui sont réservés.
	defer func() { _ = reloadFirewall() }()
	if encrypt {
		key, err := h.createEncrypted(name, fullName, password, admin)
		if err != nil {
			_ = run("userdel", "-r", name)
			cleanupStale(name)
			return "", failed(err)
		}
		return key, nil
	}
	if err := run("useradd", "-m", "-s", "/bin/bash", "-c", fullName, "-G", strings.Join(groups(admin), ","), name); err != nil {
		return "", failed(err)
	}
	if err := setPassword(name, password); err != nil {
		_ = run("userdel", "-r", name)
		return "", failed(err)
	}
	return "", nil
}

func groups(admin bool) []string {
	var gs []string
	for _, g := range defaultGroups {
		if groupExists(g) {
			gs = append(gs, g)
		}
	}
	if admin {
		for _, g := range adminGroups {
			if groupExists(g) {
				gs = append(gs, g)
			}
		}
	}
	return gs
}

// createEncrypted : compte sans dossier, dossier vide chiffré, puis fichiers de départ (/etc/skel).
func (h *Helper) createEncrypted(name, fullName, password string, admin bool) (string, error) {
	if err := ensureFscrypt(); err != nil {
		return "", err
	}
	// Module PAM de fscrypt activé d'abord : sans lui, le dossier ne se déverrouillerait pas à la connexion.
	if err := setFscryptPAM(true); err != nil {
		return "", err
	}
	cleanupStale(name)
	if err := run("useradd", "-M", "-s", "/bin/bash", "-c", fullName, "-G", strings.Join(groups(admin), ","), name); err != nil {
		return "", err
	}
	cleanupStale(name) // l'UID attribué a pu servir à un ancien compte chiffré
	u, err := user.Lookup(name)
	if err != nil {
		return "", err
	}
	home := u.HomeDir
	if err := os.Mkdir(home, 0o700); err != nil {
		return "", err
	}
	if err := run("chown", name+":"+name, home); err != nil {
		return "", err
	}
	if err := setPassword(name, password); err != nil {
		return "", err
	}
	key, err := encryptHome(name, home, password)
	if err != nil {
		return "", err
	}
	_ = run("cp", "-rT", "/etc/skel", home)
	_ = run("chown", "-R", name+":"+name, home)
	_, _ = fscrypt(nil, "lock", home, "--user="+name, "--quiet") // déverrouillé à la première connexion
	return key, nil
}

// DeleteUser : impossible de supprimer son propre compte ou le dernier administrateur.
func (h *Helper) DeleteUser(sender dbus.Sender, name string, removeHome bool) *dbus.Error {
	if _, ok := regular(name); !ok || name == h.callerName(sender) {
		return invalid("user")
	}
	done, derr := h.begin(sender, actionUsers)
	if derr != nil {
		return derr
	}
	defer done()
	u, ok := regular(name) // relu sous verrou : une suppression simultanée a pu passer avant
	if !ok {
		return invalid("user")
	}
	if lastAdmin(name) {
		return invalid("last_admin")
	}
	ids, encrypted := encryptionOf(name, u.HomeDir)
	args := []string{name}
	if removeHome {
		args = []string{"-r", name}
	}
	if encrypted {
		defer forgetEncryption(ids)
	}
	if err := run("userdel", args...); err != nil {
		return failed(err)
	}
	if encrypted {
		syncFscryptPAM() // dernier compte chiffré supprimé : module PAM de fscrypt désactivé
	}
	_ = h.setAutologinLocked("", name)
	_ = reloadFirewall() // ports locaux du compte supprimé libérés
	return nil
}

// SetPassword : pour son propre compte, le mot de passe actuel est exigé.
func (h *Helper) SetPassword(sender dbus.Sender, name, current, password string) *dbus.Error {
	u, ok := regular(name)
	if !ok || !validPassword(password) || !validPassword(current) {
		return invalid("user")
	}
	self := name == h.callerName(sender)
	if self && !checkPassword(u, current) {
		return dbus.NewError(helper.ErrWrongPassword, nil)
	}
	_, encrypted := encryptionOf(name, u.HomeDir)
	if encrypted && password == "" {
		return invalid("encrypt_needs_password")
	}
	// Dossier chiffré d'un autre compte : seul le propriétaire (ou la clé de récupération) peut changer le mot de passe.
	if encrypted && !self {
		return invalid("encrypted_needs_recovery")
	}
	done, derr := h.begin(sender, actionUsers)
	if derr != nil {
		return derr
	}
	defer done()
	if err := setPassword(name, password); err != nil {
		return failed(err)
	}
	if encrypted {
		if err := syncLoginProtector(name, u.HomeDir, current, password); err != nil {
			_ = setPassword(name, current) // on revient à l'ancien mot de passe : le dossier reste accessible
			return failed(err)
		}
	}
	return nil
}

// RecoverPassword : nouveau mot de passe d'un compte chiffré, avec sa clé de récupération.
func (h *Helper) RecoverPassword(sender dbus.Sender, name, key, password string) *dbus.Error {
	u, ok := regular(name)
	if !ok || password == "" || !validPassword(password) || len(key) > 64 || strings.ContainsAny(key, "\n\r\x00") {
		return invalid("user")
	}
	done, derr := h.begin(sender, actionUsers)
	if derr != nil {
		return derr
	}
	defer done()
	if err := resetWithRecovery(name, u.HomeDir, strings.ToUpper(strings.TrimSpace(key)), password); err != nil {
		if err == errWrongKey {
			return dbus.NewError(helper.ErrWrongRecoveryKey, nil)
		}
		return failed(err)
	}
	return nil
}

func (h *Helper) SetAdmin(sender dbus.Sender, name string, admin bool) *dbus.Error {
	if _, ok := regular(name); !ok {
		return invalid("user")
	}
	done, derr := h.begin(sender, actionUsers)
	if derr != nil {
		return derr
	}
	defer done()
	if !admin && lastAdmin(name) {
		return invalid("last_admin")
	}
	op := "-a"
	if !admin {
		op = "-d"
	}
	if err := run("gpasswd", op, name, adminGroup); err != nil {
		return failed(err)
	}
	if groupExists("lpadmin") {
		_ = run("gpasswd", op, name, "lpadmin") // déjà membre ou non : sans importance
	}
	return nil
}

func (h *Helper) SetFullName(sender dbus.Sender, name, fullName string) *dbus.Error {
	if _, ok := regular(name); !ok || !validFullName(fullName) {
		return invalid("user")
	}
	done, derr := h.begin(sender, actionUsers)
	if derr != nil {
		return derr
	}
	defer done()
	if err := run("usermod", "-c", fullName, name); err != nil {
		return failed(err)
	}
	return nil
}

// SetupFirstAccount : nom affiché et mot de passe du compte provisoire (helper.FirstAccountFile), choisis
// dans l'accueil (en AZERTY : l'installeur Debian ne sait taper qu'en QWERTY), puis fin de la connexion
// automatique. Seul ce compte, depuis sa propre session, peut le faire, et une seule fois.
func (h *Helper) SetupFirstAccount(sender dbus.Sender, fullName, password string) *dbus.Error {
	b, err := os.ReadFile(helper.FirstAccountFile)
	name := strings.TrimSpace(string(b))
	if err != nil || name == "" || name != h.callerName(sender) {
		return invalid("no_first_account")
	}
	if _, ok := regular(name); !ok || password == "" || !validPassword(password) ||
		strings.TrimSpace(fullName) == "" || !validFullName(fullName) {
		return invalid("user")
	}
	done, derr := h.begin(sender, actionUsers)
	if derr != nil {
		return derr
	}
	defer done()
	if err := setPassword(name, password); err != nil {
		return failed(err)
	}
	if err := run("usermod", "-c", strings.TrimSpace(fullName), name); err != nil {
		return failed(err)
	}
	if err := h.setAutologinLocked("", name); err != nil {
		return failed(err)
	}
	if err := os.Remove(helper.FirstAccountFile); err != nil {
		return failed(err)
	}
	return nil
}

// SetAutologin : connexion automatique pour ce compte ("" : désactivée).
func (h *Helper) SetAutologin(sender dbus.Sender, name string) *dbus.Error {
	if name != "" {
		u, ok := regular(name)
		if !ok {
			return invalid("user")
		}
		if _, encrypted := encryptionOf(name, u.HomeDir); encrypted {
			return invalid("encrypted_autologin")
		}
	}
	done, derr := h.begin(sender, actionUsers)
	if derr != nil {
		return derr
	}
	defer done()
	if err := h.setAutologinLocked(name, ""); err != nil {
		return failed(err)
	}
	return nil
}

// setAutologinLocked réécrit la section [initial_session] de greetd.
// onlyIf : ne modifie que si la connexion automatique visait ce compte (suppression).
func (h *Helper) setAutologinLocked(name, onlyIf string) error {
	b, err := os.ReadFile(helper.GreetdConfig)
	if err != nil {
		return err
	}
	out, ok := withAutologin(string(b), name, onlyIf)
	if !ok {
		return nil
	}
	return osutil.WriteFile(helper.GreetdConfig, []byte(out), 0o644)
}

var sectionRe = regexp.MustCompile(`(?m)^\[initial_session\]\s*$`)

// withAutologin remplace la section [initial_session] (reconnue seulement en début de ligne).
// onlyIf : ne rien changer si la connexion automatique ne visait pas ce compte.
func withAutologin(text, name, onlyIf string) (string, bool) {
	head, tail := text, ""
	if loc := sectionRe.FindStringIndex(text); loc != nil {
		head, tail = text[:loc[0]], text[loc[0]:]
	}
	if onlyIf != "" && !strings.Contains(tail, `user = "`+onlyIf+`"`) {
		return text, false
	}
	out := strings.TrimRight(head, "\n") + "\n"
	if name != "" {
		out += "\n[initial_session]\ncommand = \"crazyfox-session\"\nuser = \"" + name + "\"\n"
	}
	return out, true
}

// SetAvatar : photo d'un compte (PNG carrée préparée par Réglages > Comptes ; vide = retirer). Son propre
// compte : sans mot de passe administrateur ; celui d'un autre : autorisation « comptes ».
func (h *Helper) SetAvatar(sender dbus.Sender, name string, png []byte) *dbus.Error {
	if _, ok := regular(name); !ok {
		return invalid("user")
	}
	if len(png) > 0 && (len(png) > 512*1024 || !bytes.HasPrefix(png, []byte("\x89PNG\r\n\x1a\n"))) {
		return invalid("avatar")
	}
	if name != h.callerName(sender) {
		done, derr := h.begin(sender, actionUsers)
		if derr != nil {
			return derr
		}
		defer done()
	}
	path := filepath.Join(helper.AvatarDir, name)
	if len(png) == 0 {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return failed(err)
		}
		h.accountsIcon(name, "")
		return nil
	}
	if err := os.MkdirAll(helper.AvatarDir, 0o755); err != nil {
		return failed(err)
	}
	if err := osutil.WriteFile(path, png, 0o644); err != nil {
		return failed(err)
	}
	h.accountsIcon(name, path)
	return nil
}

// accountsIcon : la photo est aussi déclarée au service des comptes (accountsservice), qui la donne à
// l'écran de verrouillage (module userinfo de gtklock). Sans ce service, rien à faire.
func (h *Helper) accountsIcon(name, path string) {
	accounts := h.conn.Object("org.freedesktop.Accounts", "/org/freedesktop/Accounts")
	var user dbus.ObjectPath
	if err := accounts.Call("org.freedesktop.Accounts.FindUserByName", 0, name).Store(&user); err != nil {
		return
	}
	if err := h.conn.Object("org.freedesktop.Accounts", user).Call("org.freedesktop.Accounts.User.SetIconFile", 0, path).Err; err != nil {
		log.Printf("photo de %s (accountsservice) : %v", name, err)
	}
}

// PasswordlessAdmins : administrateurs au mot de passe vide (champ vide dans /etc/shadow). Quand un compte
// standard demande une action, l'agent polkit de foxd valide la demande pour eux sans rien afficher
// (mot de passe vide, accepté par PAM avec nullok). Ouvert aux comptes humains ; ne révèle que des noms
// d'administrateurs.
func (h *Helper) PasswordlessAdmins(sender dbus.Sender) ([]string, *dbus.Error) {
	if _, ok := regular(h.callerName(sender)); !ok {
		return nil, dbus.NewError(helper.ErrNotAuthorized, nil)
	}
	var out []string
	for _, name := range helper.Admins() {
		if f, ok := shadowField(shadowFile, name); ok && f == "" {
			out = append(out, name)
		}
	}
	if out == nil {
		out = []string{}
	}
	return out, nil
}

const shadowFile = "/etc/shadow"

// OwnPasswordEmpty : le compte qui appelle n'a pas de mot de passe (champ vide dans /etc/shadow). L'écran de
// verrouillage n'affiche alors qu'un bouton « Déverrouiller », comme l'écran de connexion. Répond seulement
// pour l'appelant lui-même : aucune information sur les autres comptes.
func (h *Helper) OwnPasswordEmpty(sender dbus.Sender) (bool, *dbus.Error) {
	name := h.callerName(sender)
	if _, ok := regular(name); !ok {
		return false, dbus.NewError(helper.ErrNotAuthorized, nil)
	}
	f, ok := shadowField(shadowFile, name)
	return ok && f == "", nil
}

// noPasswordAdmin : administrateur sans mot de passe utilisable, vide ou verrouillé sans mot de passe
// (« ! » : compte provisoire créé par l'installeur), ou compte de la session live. Un « ! » devant un mot
// de passe le garde.
func noPasswordAdmin(name string) bool {
	if name == "" || !slices.Contains(helper.Admins(), name) {
		return false
	}
	// Session live : le compte a un mot de passe fixé par live-config, que personne ne connaît ; rien n'y
	// est conservé après l'arrêt.
	if _, err := os.Stat(helper.LiveMedium); err == nil {
		return true
	}
	f, ok := shadowField(shadowFile, name)
	f = strings.TrimLeft(f, "!")
	return ok && (f == "" || f == "*")
}

// shadowField : champ du mot de passe de ce compte dans /etc/shadow.
func shadowField(shadow, name string) (string, bool) {
	f, err := os.Open(shadow)
	if err != nil {
		return "", false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if p := strings.Split(sc.Text(), ":"); len(p) > 1 && p[0] == name {
			return p[1], true
		}
	}
	return "", false
}
