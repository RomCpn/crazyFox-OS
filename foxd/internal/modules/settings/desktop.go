package settings

import (
	"bytes"
	"fmt"
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"crazyfox/foxd/internal/helper"
	"crazyfox/foxd/internal/osutil"
)

// Dernière configuration appliquée : recharger labwc (SIGHUP) reconfigure toutes les surfaces
// et fait sauter le dock ; on ne le fait donc que si ce qui le concerne a changé (pas pour
// une couleur d'accent, un épinglage…).
var applied struct {
	sync.Mutex
	labwc, gtk string
	keys       *Keys
	look       helper.LoginLook
}

// Desktop applique les réglages à labwc (barre de titre) et aux applications GTK (gsettings).
type Desktop struct {
	LabwcDir string
	Reader   *Reader // lecteur d'écran (Orca), voir reader.go
	// Keys : aides au clavier appliquées par foxd-helper (service crazyfox-accessx), à chaque changement.
	Keys func(Keys) error
	// Look : apparence reprise par l'écran de connexion (foxd-helper), à chaque changement.
	Look func(helper.LoginLook) error
	OSK  *OSK // clavier visuel
}

type palette struct{ bg, bgInactive, text, textInactive, border string }

var palettes = map[string]palette{
	"light":    {"#f0ebe3", "#f6f3ee", "#1f1a16", "#5f564e", "#ddd4c8"},
	"dark":     {"#221e19", "#16130f", "#f3eee8", "#b8aea3", "#3d352d"},
	"contrast": {"#000000", "#000000", "#ffffff", "#e6e6e6", "#ffffff"},
}

func (d Desktop) Apply(s Settings) {
	theme := s.EffectiveTheme
	p, found := palettes[theme]
	if !found {
		p = palettes["light"]
	}
	dark := theme != "light"

	// labwc : couleurs des barres de titre et des menus, puis rechargement (SIGHUP).
	rc := strings.Join([]string{
		"window.active.title.bg.color: " + p.bg,
		"window.inactive.title.bg.color: " + p.bgInactive,
		"window.active.label.text.color: " + p.text,
		"window.inactive.label.text.color: " + p.textInactive,
		"window.active.border.color: " + p.border,
		"window.inactive.border.color: " + p.border,
		"window.active.button.unpressed.image.color: " + p.text,
		"window.inactive.button.unpressed.image.color: " + p.textInactive,
		"menu.items.bg.color: " + p.bg,
		"menu.items.text.color: " + p.text,
		"menu.items.active.bg.color: " + p.border,
		"menu.items.active.text.color: " + p.text,
		"osd.bg.color: " + p.bg,
		"osd.label.text.color: " + p.text,
		"osd.border.color: " + p.border,
	}, "\n") + "\n"
	if d.OSK != nil {
		d.OSK.Set(s.OSK, dark)
	}
	if d.Keys != nil {
		applied.Lock()
		changed := applied.keys == nil || *applied.keys != s.Keys
		k := s.Keys
		applied.keys = &k
		applied.Unlock()
		if changed {
			if err := d.Keys(s.Keys); err != nil {
				log.Printf("aides au clavier : %v", err)
			}
		}
	}
	if d.Look != nil {
		look := helper.LoginLook{Theme: theme, Accent: s.Accent, TextScale: s.TextScale}
		applied.Lock()
		changed := applied.look != look
		applied.look = look
		applied.Unlock()
		if changed && look.Valid() {
			if err := d.Look(look); err != nil {
				log.Printf("apparence de l'écran de connexion : %v", err)
			}
		}
	}
	labwcRC := LabwcRC(s.Input, s.Magnifier)
	gtkKey := fmt.Sprint(theme, s.TextScale, s.ReduceMotion, s.ScreenReader, s.LargeCursor)
	// Ouverture de session : les réglages du bureau sont presque toujours déjà en place. labwc n'est rechargé
	// que si ses fichiers changent vraiment, et les réglages GTK (sept gsettings) ne sont réappliqués que s'ils
	// diffèrent de ceux de la session précédente (gtkKeyFile).
	gtkKeyFile := filepath.Join(filepath.Dir(d.LabwcDir), "crazyfox", "gtk-applied")
	applied.Lock()
	first := applied.gtk == "" && applied.labwc == ""
	labwcChanged := applied.labwc != rc+string(labwcRC)
	gtkChanged := applied.gtk != gtkKey
	applied.labwc, applied.gtk = rc+string(labwcRC), gtkKey
	applied.Unlock()
	if labwcChanged {
		if err := os.MkdirAll(d.LabwcDir, 0o755); err == nil {
			w1 := writeIfChanged(filepath.Join(d.LabwcDir, "themerc-override"), []byte(rc))
			w2 := writeIfChanged(filepath.Join(d.LabwcDir, "rc.xml"), labwcRC)
			if w1 || w2 {
				run("pkill", "-HUP", "-x", "labwc")
			}
		}
	}
	// Terminal (foot) : taille du texte des Réglages, à chaque application (fichier relu, réécrit s'il change).
	setFoot(filepath.Join(filepath.Dir(d.LabwcDir), "foot", "foot.ini"), s.TextScale)
	if first && gtkChanged {
		if b, err := os.ReadFile(gtkKeyFile); err == nil && string(b) == gtkKey {
			gtkChanged = false
		}
	}
	if !gtkChanged {
		if first { // lecteur d'écran : toujours réglé à l'ouverture de session
			if d.Reader != nil {
				d.Reader.Set(s.ScreenReader)
			} else {
				setScreenReaderPref(s.ScreenReader)
			}
		}
		return
	}
	defer func() {
		_ = osutil.WriteFile(gtkKeyFile, []byte(gtkKey), 0o644)
	}()

	// Applications GTK : thème, taille du texte (accessibilité), animations.
	// adw-gtk3 (third_party, paquet crazyfox-session) : applications GTK3 au style de libadwaita.
	scheme, gtkTheme := "default", "Adwaita"
	if dark {
		scheme, gtkTheme = "prefer-dark", "Adwaita-dark"
	}
	if _, err := os.Stat("/usr/share/themes/adw-gtk3"); err == nil {
		gtkTheme = map[bool]string{false: "adw-gtk3", true: "adw-gtk3-dark"}[dark]
	}
	const iface = "org.gnome.desktop.interface"
	run("gsettings", "set", iface, "color-scheme", scheme)
	run("gsettings", "set", iface, "gtk-theme", gtkTheme)
	// Thème d'icônes CrazyFox (paquet crazyfox-session) : Adwaita, avec des icônes d'emplacements lisibles en
	// thème sombre (Thunar : « Récent » et « Ordinateur » n'avaient plus d'icône en couleur dans Adwaita 48).
	icons := "Adwaita"
	if _, err := os.Stat("/usr/share/icons/CrazyFox/index.theme"); err == nil {
		icons = "CrazyFox"
	}
	run("gsettings", "set", iface, "icon-theme", icons)
	// Sous X11 (XWayland), sans démon XSETTINGS, GTK lit settings.ini au lieu de gsettings : c'est le cas
	// des applications Qt (qBittorrent), qui prennent leurs couleurs dans le thème GTK (60-crazyfox-qt.conf).
	setINI(filepath.Join(filepath.Dir(d.LabwcDir), "gtk-3.0", "settings.ini"), map[string]string{
		"gtk-theme-name": gtkTheme, "gtk-application-prefer-dark-theme": fmt.Sprint(dark), "gtk-icon-theme-name": icons})
	run("gsettings", "set", iface, "text-scaling-factor", strconv.FormatFloat(s.TextScale, 'f', 2, 64))
	run("gsettings", "set", iface, "enable-animations", fmt.Sprint(!s.ReduceMotion))
	// Grand curseur : tout de suite dans les applications GTK ; labwc (qui dessine le curseur) ne lit son
	// environnement qu'au démarrage, d'où la prise en compte à la prochaine ouverture de session.
	size := 24
	if s.LargeCursor {
		size = 48
	}
	run("gsettings", "set", iface, "cursor-size", strconv.Itoa(size))
	setEnv(filepath.Join(d.LabwcDir, "environment"), map[string]string{"XCURSOR_THEME": "Adwaita", "XCURSOR_SIZE": strconv.Itoa(size)})
	if d.Reader != nil {
		d.Reader.Set(s.ScreenReader)
	} else {
		setScreenReaderPref(s.ScreenReader)
	}
}

func run(name string, args ...string) {
	if _, err := exec.LookPath(name); err != nil {
		return
	}
	if out, err := osutil.Combined(name, args...); err != nil && name != "pkill" {
		log.Printf("%s %v : %v %s", name, args, err, out)
	}
}

// Nop : ne touche à rien (mode simulation, tests).
type Nop struct{}

func (Nop) Apply(Settings) {}

// setINI remplace (ou ajoute) des clés de la section [Settings] d'un settings.ini de GTK, sans toucher aux
// autres lignes.
func setINI(path string, keys map[string]string) {
	b, _ := os.ReadFile(path)
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(b) == 0 {
		lines = []string{"[Settings]"}
	}
	done := map[string]bool{}
	section, end := "", -1
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "[") {
			if section = t; t == "[Settings]" {
				end = i
			}
			continue
		}
		if section != "[Settings]" {
			continue
		}
		end = i
		k, _, ok := strings.Cut(t, "=")
		if v, mine := keys[strings.TrimSpace(k)]; ok && mine {
			lines[i] = strings.TrimSpace(k) + "=" + v
			done[strings.TrimSpace(k)] = true
		}
	}
	if end < 0 { // pas de section [Settings] : ajoutée à la fin
		lines = append(lines, "[Settings]")
		end = len(lines) - 1
	}
	var add []string
	for _, k := range []string{"gtk-theme-name", "gtk-application-prefer-dark-theme", "gtk-icon-theme-name"} {
		if v, ok := keys[k]; ok && !done[k] {
			add = append(add, k+"="+v)
		}
	}
	lines = append(lines[:end+1], append(add, lines[end+1:]...)...)
	_ = osutil.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
}

// setEnv remplace (ou ajoute) des variables dans un fichier d'environnement de labwc (CLÉ=valeur).
// writeIfChanged : écrit le fichier seulement si son contenu diffère ; vrai s'il a été écrit.
// footMark : première ligne du foot.ini écrit par CrazyFox ; un fichier sans elle est celui de l'utilisateur,
// jamais touché.
const footMark = "# Écrit par CrazyFox (Réglages > Accessibilité > Taille du texte). Retirez cette ligne pour garder vos réglages."

// setFoot : police de foot à 11 points (8 par défaut, trop petit) multipliés par la taille du texte.
func setFoot(path string, scale float64) {
	if b, err := os.ReadFile(path); err == nil && !strings.HasPrefix(string(b), footMark+"\n") {
		return
	}
	if scale < 1 {
		scale = 1
	}
	size := strconv.FormatFloat(math.Round(11*scale*2)/2, 'f', -1, 64)
	writeIfChanged(path, []byte(footMark+"\n[main]\nfont=monospace:size="+size+"\n"))
}

func writeIfChanged(path string, data []byte) bool {
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) {
		return false
	}
	return osutil.WriteFile(path, data, 0o644) == nil
}

func setEnv(path string, vars map[string]string) {
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var out []string
	for _, l := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
		k, _, _ := strings.Cut(l, "=")
		if _, ok := vars[k]; !ok {
			out = append(out, l)
		}
	}
	for _, k := range []string{"XCURSOR_THEME", "XCURSOR_SIZE"} {
		if v, ok := vars[k]; ok {
			out = append(out, k+"="+v)
		}
	}
	_ = osutil.WriteFile(path, []byte(strings.Join(out, "\n")+"\n"), 0o644)
}
