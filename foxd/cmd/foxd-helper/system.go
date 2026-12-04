package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"

	"crazyfox/foxd/internal/diag"
	"crazyfox/foxd/internal/helper"
	"crazyfox/foxd/internal/osutil"
)

const (
	actionSystem = "org.crazyfox.helper.system"
	// actionSession : sans mot de passe, mais seulement depuis une session locale et active (pas en SSH,
	// pas depuis une session en arrière-plan) : accessibilité de l'écran de connexion et du clavier,
	// journal du diagnostic, recherche des mises à jour.
	actionSession = "org.crazyfox.helper.session"
)

var (
	lidActions = []string{"suspend", "lock", "ignore", "poweroff", "hibernate"}
	xkbName    = regexp.MustCompile(`^[a-z0-9_-]{0,32}$`)
	localeName = regexp.MustCompile(`^[a-z]{2,3}_[A-Z]{2}\.UTF-8$`)
)

// runTimeout : délai maximal des actions de run (comptes, services, réglages). Large (suppression d'un compte
// et de son dossier personnel sur un disque dur), mais une commande bloquée ne fige plus le helper root.
const runTimeout = 10 * time.Minute

func run(name string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %v : %v : %s", name, args, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// SetPowerKeys : comportement du capot (sur batterie / sur secteur) et du bouton d'alimentation.
func (h *Helper) SetPowerKeys(sender dbus.Sender, lidBattery, lidAC, powerKey string) *dbus.Error {
	for _, v := range []string{lidBattery, lidAC} {
		if !slices.Contains(lidActions, v) {
			return invalid("action")
		}
	}
	// « ask » (par défaut) : logind ignore le bouton, labwc ouvre le menu d'extinction (XF86PowerOff).
	if powerKey != "ask" && !slices.Contains(lidActions, powerKey) {
		return invalid("action")
	}
	done, derr := h.begin(sender, actionSystem)
	if derr != nil {
		return derr
	}
	defer done()
	conf := PowerKeysConf(lidBattery, lidAC, powerKey)
	if err := os.MkdirAll("/etc/systemd/logind.conf.d", 0o755); err != nil {
		return failed(err)
	}
	if err := osutil.WriteFile(helper.LogindConf, []byte(conf), 0o644); err != nil {
		return failed(err)
	}
	if err := run("systemctl", "reload", "systemd-logind"); err != nil {
		return failed(err)
	}
	return nil
}

// PowerKeysConf : configuration de logind. « ask » s'écrit HandlePowerKey=ignore et une marque lue par foxd
// (sysconf), qui distingue « Demander » de « Ne rien faire ».
func PowerKeysConf(lidBattery, lidAC, powerKey string) string {
	handle, mark := powerKey, ""
	if powerKey == "ask" {
		handle, mark = "ignore", "# crazyfox-power-key=ask\n"
	}
	return fmt.Sprintf("# Géré par CrazyFox (Réglages > Énergie)\n%s[Login]\nHandleLidSwitch=%s\nHandleLidSwitchExternalPower=%s\nHandleLidSwitchDocked=ignore\nHandlePowerKey=%s\n",
		mark, lidBattery, lidAC, handle)
}

// SetKeyboard : disposition du clavier pour tout le système (écran de connexion, console). Plusieurs
// dispositions possibles, en listes (« fr,us » et « ,intl ») : bascule par Super+Espace.
func (h *Helper) SetKeyboard(sender dbus.Sender, layout, variant string) *dbus.Error {
	layouts, variants := strings.Split(layout, ","), strings.Split(variant, ",")
	if len(layouts) > 4 || len(variants) > len(layouts) {
		return invalid("layout")
	}
	for len(variants) < len(layouts) {
		variants = append(variants, "")
	}
	for i, l := range layouts {
		if l == "" || !xkbName.MatchString(l) || !xkbName.MatchString(variants[i]) || !knownLayout(l, variants[i]) {
			return invalid("layout")
		}
	}
	done, derr := h.begin(sender, actionSystem)
	if derr != nil {
		return derr
	}
	defer done()
	options := ""
	if len(layouts) > 1 {
		options = "grp:win_space_toggle"
	}
	// Fichier standard de Debian (console, écran de connexion) ; systemd-localed n'est pas utilisé.
	conf := fmt.Sprintf("# Géré par CrazyFox (Réglages > Clavier)\nXKBMODEL=\"pc105\"\nXKBLAYOUT=\"%s\"\nXKBVARIANT=\"%s\"\nXKBOPTIONS=\"%s\"\nBACKSPACE=\"guess\"\n",
		strings.Join(layouts, ","), strings.Join(variants, ","), options)
	if err := osutil.WriteFile(helper.KeyboardFile, []byte(conf), 0o644); err != nil {
		return failed(err)
	}
	if _, err := exec.LookPath("setupcon"); err == nil {
		_ = run("setupcon", "--force", "--save") // console texte (si console-setup est installé)
	}
	return nil
}

// knownLayout vérifie la disposition dans la liste xkb (/usr/share/X11/xkb/rules/evdev.lst).
func knownLayout(layout, variant string) bool {
	f, err := os.Open("/usr/share/X11/xkb/rules/evdev.lst")
	if err != nil {
		return false
	}
	defer f.Close()
	section := ""
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "! ") {
			section = strings.TrimPrefix(line, "! ")
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		if section == "layout" && variant == "" && fields[0] == layout {
			return true
		}
		if section == "variant" && fields[0] == variant && fields[1] == layout+":" {
			return true
		}
	}
	return false
}

// SetLocale : langue du système (génère la locale si nécessaire).
func (h *Helper) SetLocale(sender dbus.Sender, lang string) *dbus.Error {
	if !localeName.MatchString(lang) || !supportedLocale(lang) {
		return invalid("locale")
	}
	done, derr := h.begin(sender, actionSystem)
	if derr != nil {
		return derr
	}
	defer done()
	if aptRunning() == "system-install" { // l'installeur recopie /etc/default/locale
		return invalid("busy")
	}
	if err := enableLocale(lang); err != nil {
		return failed(err)
	}
	if err := run("update-locale", "LANG="+lang); err != nil { // écrit /etc/default/locale
		return failed(err)
	}
	return nil
}

func supportedLocale(lang string) bool {
	b, err := os.ReadFile("/usr/share/i18n/SUPPORTED")
	return err == nil && strings.Contains("\n"+string(b), "\n"+lang+" UTF-8")
}

// enableLocale décommente la locale dans /etc/locale.gen puis lance locale-gen si elle manque.
func enableLocale(lang string) error {
	if out, _ := osutil.Output("locale", "-a"); strings.Contains(strings.ToLower(string(out)), strings.ToLower(strings.ReplaceAll(lang, "UTF-8", "utf8"))) {
		return nil
	}
	b, err := os.ReadFile("/etc/locale.gen")
	if err != nil {
		return err
	}
	lines := strings.Split(string(b), "\n")
	found := false
	for i, l := range lines {
		if strings.TrimSpace(strings.TrimPrefix(l, "#")) == lang+" UTF-8" {
			lines[i], found = lang+" UTF-8", true
		}
	}
	if !found {
		lines = append(lines, lang+" UTF-8")
	}
	if err := osutil.WriteFile("/etc/locale.gen", []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		return err
	}
	return run("locale-gen")
}

// SetTimezone : fuseau horaire (doit exister dans /usr/share/zoneinfo).
func (h *Helper) SetTimezone(sender dbus.Sender, tz string) *dbus.Error {
	clean := filepath.Clean(tz)
	if tz == "" || clean != tz || strings.HasPrefix(tz, "/") || strings.Contains(tz, "..") {
		return invalid("timezone")
	}
	if st, err := os.Stat(filepath.Join("/usr/share/zoneinfo", tz)); err != nil || st.IsDir() {
		return invalid("timezone")
	}
	done, derr := h.begin(sender, actionSystem)
	if derr != nil {
		return derr
	}
	defer done()
	if err := run("timedatectl", "set-timezone", tz); err != nil {
		return failed(err)
	}
	return nil
}

// Installeur de la clé (session live seulement) : son noyau est chargé par kexec puis démarré à la place
// du système, sans repasser par le BIOS ni le menu de démarrage. Mêmes paramètres que l'entrée
// « Start installer » de l'ISO : l'installation reste automatique (preseed de l'initrd). speech : lecteur
// d'écran actif dans la session, l'installeur parle aussi (synthèse vocale speakup de Debian, avec l'initrd
// graphique : le seul qui contienne speakup et espeakup ; mêmes paramètres que l'entrée « s » de l'ISO).
func (h *Helper) StartInstaller(sender dbus.Sender, speech bool) *dbus.Error {
	dir, cmdline := helper.LiveMedium+"/install", "vga=788 locale=fr_FR.UTF-8 keymap=fr --- quiet"
	if speech {
		dir, cmdline = helper.LiveMedium+"/install/gtk", "vga=788 locale=fr_FR.UTF-8 keymap=fr speakup.synth=soft --- quiet"
	}
	kernel, initrd := dir+"/vmlinuz", dir+"/initrd.gz"
	for _, f := range []string{kernel, initrd} {
		if _, err := os.Stat(f); err != nil {
			return invalid("not_live")
		}
	}
	done, derr := h.begin(sender, actionSystem)
	if derr != nil {
		return derr
	}
	defer done()
	// -s (kexec_file_load) d'abord : seul accepté avec Secure Boot (le noyau Debian de l'installeur est signé).
	args := []string{kernel, "--initrd=" + initrd, "--append=" + cmdline}
	if err := run("kexec", append([]string{"-s", "-l"}, args...)...); err != nil {
		if err2 := run("kexec", append([]string{"-l"}, args...)...); err2 != nil {
			return failed(fmt.Errorf("%v ; %v", err, err2))
		}
	}
	if err := run("systemctl", "kexec"); err != nil {
		return failed(err)
	}
	return nil
}

// SetLoginScreenReader suit le réglage « Lecteur d'écran » d'un compte, pour que l'écran de connexion
// parle aussi. Sans mot de passe (une personne aveugle ne doit pas buter sur une demande qu'elle ne peut
// pas lire), mais seulement pour un compte humain, depuis sa session active.
func (h *Helper) SetLoginScreenReader(sender dbus.Sender, on bool) *dbus.Error {
	if err := h.sessionCaller(sender); err != nil {
		return err
	}
	if !on {
		if err := os.Remove(helper.LoginReaderFlag); err != nil && !os.IsNotExist(err) {
			return failed(err)
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(helper.LoginReaderFlag), 0o755); err != nil {
		return failed(err)
	}
	if err := os.WriteFile(helper.LoginReaderFlag, nil, 0o644); err != nil {
		return failed(err)
	}
	return nil
}

// SetLoginLook : l'écran de connexion prend le thème, l'accent et la taille du texte du compte (sinon
// toujours sombre et orange). Sans mot de passe, comme le lecteur d'écran (session active).
func (h *Helper) SetLoginLook(sender dbus.Sender, theme, accent string, textScale float64) *dbus.Error {
	if err := h.sessionCaller(sender); err != nil {
		return err
	}
	look := helper.LoginLook{Theme: theme, Accent: accent, TextScale: textScale}
	if !look.Valid() {
		return invalid("look")
	}
	b, _ := json.Marshal(look)
	if err := os.MkdirAll(filepath.Dir(helper.LoginLookFile), 0o755); err != nil {
		return failed(err)
	}
	if err := osutil.WriteFile(helper.LoginLookFile, b, 0o644); err != nil {
		return failed(err)
	}
	return nil
}

// CleanPackageCache : supprime les paquets de mise à jour déjà téléchargés (apt-get clean) ; ils seront
// retéléchargés au besoin.
func (h *Helper) CleanPackageCache(sender dbus.Sender) *dbus.Error {
	done, derr := h.begin(sender, actionSystem)
	if derr != nil {
		return derr
	}
	defer done()
	if aptRunning() != "" {
		return invalid("busy")
	}
	if err := run("apt-get", "clean"); err != nil {
		return failed(err)
	}
	return nil
}

// DiagnosticJournal : erreurs du journal système depuis le démarrage, anonymisées, pour le rapport de
// diagnostic (Réglages > À propos). Réservé aux comptes humains ; le journal brut reste lisible par root seul.
func (h *Helper) DiagnosticJournal(sender dbus.Sender) (string, *dbus.Error) {
	if err := h.sessionCaller(sender); err != nil {
		return "", err
	}
	out, err := osutil.Combined("journalctl", "-b", "-p", "err", "-n", "300", "--no-pager")
	if err != nil && len(out) == 0 {
		return "", failed(err)
	}
	return diag.Standard().Clean(string(out)), nil
}

var accessxDelays = []int32{0, 300, 500, 1000}

// SetAccessX : touches rémanentes, touches lentes et anti-rebond (service crazyfox-accessx), selon les
// réglages d'accessibilité du compte. Sans mot de passe, comme le lecteur d'écran (session active).
func (h *Helper) SetAccessX(sender dbus.Sender, sticky bool, slowMS, bounceMS int32) *dbus.Error {
	if err := h.sessionCaller(sender); err != nil {
		return err
	}
	if !slices.Contains(accessxDelays, slowMS) || !slices.Contains(accessxDelays, bounceMS) {
		return invalid("accessx")
	}
	b, _ := json.Marshal(map[string]any{"sticky": sticky, "slow_ms": slowMS, "bounce_ms": bounceMS})
	if err := os.MkdirAll(filepath.Dir(helper.AccessxConfig), 0o755); err != nil {
		return failed(err)
	}
	if err := osutil.WriteFile(helper.AccessxConfig, b, 0o644); err != nil {
		return failed(err)
	}
	// Redémarrage : relit les réglages (le service s'arrête seul si rien n'est activé).
	if err := run("systemctl", "restart", "crazyfox-accessx.service"); err != nil {
		return failed(err)
	}
	return nil
}

// sessionCaller : compte humain, dans une session locale et active (action « session » de polkit).
func (h *Helper) sessionCaller(sender dbus.Sender) *dbus.Error {
	if _, ok := regular(h.callerName(sender)); !ok {
		return dbus.NewError(helper.ErrNotAuthorized, nil)
	}
	return h.authorize(sender, actionSession)
}
