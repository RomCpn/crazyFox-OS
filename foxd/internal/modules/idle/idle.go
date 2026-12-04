// Package idle : inactivité (extinction de l'écran, verrouillage, mise en veille) avec swayidle,
// verrouillage avec gtklock aux couleurs du thème. La configuration suit les réglages
// et l'alimentation (délais différents sur secteur et sur batterie).
package idle

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"crazyfox/foxd/internal/bus"
	"crazyfox/foxd/internal/modules/settings"
	"crazyfox/foxd/internal/osutil"
	"crazyfox/foxd/internal/proc"
)

// Écran de verrouillage : gtklock (heure, vrai champ de mot de passe), disposition CrazyFox
// (LockUI) et style généré aux couleurs du thème et de l'accent.
const LockUI = "/usr/share/crazyfox/gtklock/crazyfox.ui"

// LockUINoPassword : même disposition sans champ de mot de passe (produite à la construction, voir Makefile),
// pour un compte sans mot de passe : un clic sur « Déverrouiller » suffit, comme à l'écran de connexion. Avec
// le champ, n'importe quelle saisie était acceptée (PAM, nullok) et faisait croire à un mot de passe.
const LockUINoPassword = "/usr/share/crazyfox/gtklock/crazyfox-nopass.ui"

// LockDir : dossier où sont écrits gtklock.ini et gtklock.css (celui de swayidle.conf).
var LockDir = "."

// border : bordure des champs (--border-strong) ; line : bordure discrète des cartes (--border).
type palette struct{ bg, surface, field, text, muted, border, danger, warning, line string }

var palettes = map[string]palette{
	"light":    {"#f6f3ee", "#ffffff", "#f0ebe3", "#1f1a16", "#5f564e", "#8a7f74", "#b3261e", "#8a5300", "#ddd4c8"},
	"dark":     {"#16130f", "#221e19", "#2d2721", "#f3eee8", "#b8aea3", "#8f8478", "#ff8a80", "#ffc266", "#3d352d"},
	"contrast": {"#000000", "#000000", "#1a1a1a", "#ffffff", "#e6e6e6", "#ffffff", "#ff9e9e", "#ffd27f", "#ffffff"},
}

// Accent et texte posé dessus, par thème (repris de shell/styles/themes).
var accents = map[string]map[string][2]string{
	"light": {"fox": {"#db6f00", "#1f1a16"}, "forest": {"#2a7d4f", "#ffffff"}, "ocean": {"#1a72ad", "#ffffff"},
		"berry": {"#c2417a", "#ffffff"}, "slate": {"#56677a", "#ffffff"}, "violet": {"#7a4cc2", "#ffffff"}},
	"dark": {"fox": {"#f28a1e", "#1a1009"}, "forest": {"#4cb57a", "#0b1a11"}, "ocean": {"#4aa8e8", "#06131d"},
		"berry": {"#e86aa2", "#1d0712"}, "slate": {"#9fb0c3", "#10161c"}, "violet": {"#b393f0", "#170c2b"}},
	"contrast": {"": {"#ffd400", "#000000"}},
}

// LockStyle : feuille de style GTK de l'écran de verrouillage.
func LockStyle(s settings.Settings) string {
	theme := s.EffectiveTheme
	p, ok := palettes[theme]
	if !ok {
		theme, p = "light", palettes["light"]
	}
	a, ok := accents[theme][s.Accent]
	if theme == "contrast" {
		a, ok = accents["contrast"][""], true
	}
	if !ok {
		a = accents[theme]["fox"]
	}
	return lockCSS(s, p, a)
}

// lockCSS : écran de verrouillage au graphisme de l'écran de connexion (shell/apps/greeter/greeter.css) :
// mêmes tailles (en rem, selon la taille du texte), espacements (selon la densité), rayons et ombre ; heure
// et date en haut à gauche, à la place et aux tailles de celles du bureau (marge --space-12).
// Le bureau et l'écran de connexion posent l'heure sur une ligne de hauteur 1 et la date sur une ligne de
// 1,5 ; GTK n'a pas d'interligne (boîte du texte : 1,21 fois la taille avec Inter) : les marges compensent.
// Contours de focus du champ et du bouton dessinés à l'intérieur : le révélateur de gtklock (body-revealer)
// rogne ce qui dépasse, et un contour extérieur n'en montrait qu'un liseré.
// Graisses : GTK 3 n'accepte que les centaines ; celles de WebKit avec les polices Inter installées
// (250 → 200, 550 → 600, 650 → 700).
func lockCSS(s settings.Settings, p palette, a [2]string) string {
	scale := s.TextScale
	if scale <= 0 {
		scale = 1
	}
	rem := 16 * scale
	sp := map[string][4]float64{ // --space-2, --space-3, --space-4, --space-6, --space-8 (tokens.css)
		"compact": {0.375, 0.5, 0.75, 1.125},
		"large":   {0.625, 1, 1.25, 1.875},
	}[s.Density]
	sp8 := map[string]float64{"compact": 1.5, "large": 2.5}[s.Density]
	if sp8 == 0 {
		sp, sp8 = [4]float64{0.5, 0.75, 1, 1.5}, 2
	}
	px := func(r float64) int { return int(r*rem + 0.5) }
	timeSize, dateSize := 5*rem, 1.25*rem
	sp12 := map[string]float64{"compact": 2.25, "large": 3.75}[s.Density] // --space-12 : marge du bureau
	if sp12 == 0 {
		sp12 = 3
	}
	top := max(0, sp12*rem-0.105*timeSize)
	dateTop := max(0, sp[0]*rem+0.145*dateSize-0.105*timeSize)
	target := px(2.75) // --target
	switch s.Density {
	case "compact":
		target = px(2.25)
	case "large":
		target = px(3.25)
	}
	return fmt.Sprintf(`/* Généré par foxd - écran de verrouillage (gtklock), graphisme de l'écran de connexion. */
* { font-family: Inter, sans-serif; text-shadow: none; -gtk-icon-shadow: none; transition: none; }
window { background: %[1]s; color: %[4]s; }
#time-box { margin: %[11]dpx 0 0 %[26]dpx; }
#clock-label { font-size: %[12]dpx; font-weight: 200; letter-spacing: %.1[27]fpx; color: %[4]s; }
#date-label { font-size: %[13]dpx; font-weight: 500; margin-top: %[14]dpx; color: %[4]s; }
#card { background: %[2]s; border: 1px solid %[9]s; border-radius: %[15]dpx; padding: %[16]dpx; min-width: %[17]dpx;
  margin: %[18]dpx; box-shadow: 0 8px 32px rgba(0, 0, 0, 0.18), 0 2px 6px rgba(0, 0, 0, 0.08); }
#info-box { margin-bottom: %[19]dpx; }
#user-image { margin-bottom: %[19]dpx; }
#user-name { font-size: %[13]dpx; font-weight: 700; color: %[4]s; }
#pass-box { margin-top: 0; }
#input-field { min-height: %[20]dpx; padding: 0 %[21]dpx; font-size: %[22]dpx; border-radius: %[23]dpx;
  background: %[2]s; color: %[4]s; border: 2px solid %[6]s; box-shadow: none; caret-color: %[4]s; }
#input-field:focus { border-color: %[10]s; box-shadow: inset 0 0 0 1px %[10]s; }
#input-field image { color: %[5]s; }
#unlock-button { min-height: %[20]dpx; min-width: %[20]dpx; padding: 0; border-radius: 999px; border: 1px solid %[10]s;
  box-shadow: none; background: %[10]s; color: %[24]s; }
#unlock-button:hover { background: shade(%[10]s, 0.92); }
#unlock-button:focus { border: 2px solid %[4]s; box-shadow: inset 0 0 0 2px %[2]s; }
#unlock-button image, #unlock-button label { color: %[24]s; }
#reveal-button { min-height: %[20]dpx; min-width: %[20]dpx; padding: 0; border-radius: 999px; border: 1px solid %[6]s;
  box-shadow: none; background: transparent; color: %[4]s; }
#reveal-button:hover { background: %[3]s; }
#reveal-button:checked { background: %[3]s; border-color: %[4]s; }
#reveal-button:focus { border: 2px solid %[10]s; box-shadow: inset 0 0 0 1px %[10]s; }
#reveal-button image { color: %[4]s; }
#unlock-label { margin: 0 %[19]dpx; font-size: %[22]dpx; font-weight: 600; }
#message-labels { margin-top: %[19]dpx; }
#error-label { color: %[7]s; font-weight: 600; }
#warning-label { color: %[8]s; font-weight: 600; }
#switch-button { min-height: %[20]dpx; padding: 0 %[19]dpx; margin-top: %[25]dpx; border-radius: 999px; background: transparent;
  box-shadow: none; border: 1px solid transparent; color: %[4]s; font-size: %[22]dpx; font-weight: 600; }
#switch-button:hover { background: %[3]s; }
#switch-button:focus { box-shadow: 0 0 0 2px %[2]s, 0 0 0 5px %[4]s; }
#switch-button label { color: %[4]s; }
#switch-confirm { color: %[4]s; }
`, p.bg, p.surface, p.field, p.text, p.muted, p.border, p.danger, p.warning, p.line, a[0],
		int(top+0.5), int(timeSize+0.5), int(dateSize+0.5), int(dateTop+0.5),
		px(1.375), px(sp[3]), px(26)-2*px(sp[3])-2, px(sp8), px(sp[2]), target, px(sp[1]), px(1),
		px(0.875), a[1], px(sp[1]), px(sp12), -0.03*timeSize)
}

// Modules de gtklock : nom et photo du compte verrouillé (Debian), bouton « Changer d'utilisateur » (CrazyFox).
var (
	UserInfoModule = "/usr/lib/x86_64-linux-gnu/gtklock/userinfo-module.so"
	SwitchModule   = "/usr/share/crazyfox/gtklock/crazyfox-switch.so"
)

// LockINI : configuration de gtklock (disposition, style, formats d'heure, module du compte s'il est installé).
func LockINI(layout string) string {
	ini := fmt.Sprintf("[main]\nlayout=%s\nstyle=%s\ntime-format=%%H:%%M\ndate-format=%%A %%-d %%B\nidle-hide=false\n",
		layout, filepath.Join(LockDir, "gtklock.css"))
	var mods []string
	for _, m := range []string{UserInfoModule, SwitchModule} {
		if _, err := os.Stat(m); err == nil {
			mods = append(mods, m)
		}
	}
	if len(mods) > 0 {
		ini += "modules=" + strings.Join(mods, ";") + "\n"
	}
	return ini
}

// Live : session live (clé USB). Jamais de verrouillage : le mot de passe du compte live (« live »)
// n'est connu de personne, on resterait bloqué sur l'écran de verrouillage.
var Live bool

// Config génère le fichier de swayidle.
func Config(s settings.Settings, onAC bool) string {
	if Live {
		s.Idle.Lock = false
	}
	screen, suspend := s.Idle.ScreenBattery, s.Idle.SuspendBattery
	if onAC {
		screen, suspend = s.Idle.ScreenAC, s.Idle.SuspendAC
	}
	lock := "gtklock -d -c " + filepath.Join(LockDir, "gtklock.ini")

	var b strings.Builder
	b.WriteString("# Généré par foxd (Réglages > Énergie) - ne pas modifier à la main.\n")
	if s.Idle.Lock {
		fmt.Fprintf(&b, "lock '%s'\nbefore-sleep 'loginctl lock-session'\n", lock)
	}
	if screen > 0 {
		if s.Idle.Lock {
			fmt.Fprintf(&b, "timeout %d 'loginctl lock-session'\n", screen)
		}
		fmt.Fprintf(&b, "timeout %d 'wlopm --off \"*\"' resume 'wlopm --on \"*\"'\n", screen+15)
	}
	if suspend > 0 {
		fmt.Fprintf(&b, "timeout %d 'systemctl suspend'\n", suspend)
	}
	b.WriteString("after-resume 'wlopm --on \"*\"'\n")
	return b.String()
}

// Runner démarre (ou redémarre) swayidle avec une configuration ; style et ini : ceux de l'écran de
// verrouillage (gtklock).
type Runner interface {
	Run(config, style, ini string)
	Stop()
}

type Module struct {
	settings func() settings.Settings
	onAC     func() bool
	runner   Runner
	mu       sync.Mutex
	last     string
	// recording : enregistrement de l'écran en cours (capture.state) ; ni extinction de l'écran ni mise en
	// veille pendant ce temps (écran éteint : wf-recorder ne peut plus copier l'image et s'arrête).
	recording bool
	// NoPassword : le compte de la session n'a pas de mot de passe (foxd-helper) ; nil : toujours un champ.
	NoPassword func() bool
}

func New(get func() settings.Settings, onAC func() bool, r Runner) *Module {
	return &Module{settings: get, onAC: onAC, runner: r}
}

func (m *Module) Name() string { return "idle" }

func (m *Module) Routes(*http.ServeMux) {}

func (m *Module) apply() {
	s := m.settings()
	m.mu.Lock()
	if m.recording {
		s.Idle.ScreenAC, s.Idle.ScreenBattery, s.Idle.SuspendAC, s.Idle.SuspendBattery = 0, 0, 0, 0
	}
	m.mu.Unlock()
	layout := LockUI
	if m.NoPassword != nil && m.NoPassword() {
		if _, err := os.Stat(LockUINoPassword); err == nil {
			layout = LockUINoPassword
		}
	}
	cfg, style, ini := Config(s, m.onAC()), LockStyle(s), LockINI(layout)
	m.mu.Lock()
	defer m.mu.Unlock()
	if cfg+style+ini == m.last {
		return
	}
	m.last = cfg + style + ini
	m.runner.Run(cfg, style, ini)
}

func (m *Module) Start(ctx context.Context, b *bus.Bus) {
	ch := b.Subscribe()
	go func() {
		defer b.Unsubscribe(ch)
		m.apply()
		for {
			select {
			case <-ctx.Done():
				m.runner.Stop()
				return
			case ev := <-ch:
				// users.changed : mot de passe défini ou retiré (écran de verrouillage avec ou sans champ).
				if ev.Type == "settings.changed" || ev.Type == "power.battery" || ev.Type == "users.changed" {
					m.apply()
				}
				if ev.Type == "capture.state" {
					m.setRecording(recordingOf(ev.Data))
				}
			}
		}
	}()
}

// recordingOf lit le champ « recording » de l'état publié par le module capture (sans en dépendre).
func recordingOf(data any) bool {
	b, err := json.Marshal(data)
	if err != nil {
		return false
	}
	var st struct {
		Recording bool `json:"recording"`
	}
	return json.Unmarshal(b, &st) == nil && st.Recording
}

func (m *Module) setRecording(on bool) {
	m.mu.Lock()
	changed := m.recording != on
	m.recording = on
	m.mu.Unlock()
	if changed {
		m.apply()
	}
}

// Swayidle : écrit la configuration et garde swayidle en marche (relancé s'il s'arrête).
type Swayidle struct {
	Path string // fichier de configuration écrit
	sup  proc.Supervisor
}

func (s *Swayidle) Run(config, style, ini string) {
	dir := filepath.Dir(s.Path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	_ = osutil.WriteFile(filepath.Join(dir, "gtklock.css"), []byte(style), 0o600)
	_ = osutil.WriteFile(filepath.Join(dir, "gtklock.ini"), []byte(ini), 0o600)
	if err := osutil.WriteFile(s.Path, []byte(config), 0o600); err != nil {
		return
	}
	s.sup.Name = "swayidle"
	s.sup.Start("swayidle", "-w", "-C", s.Path)
}

func (s *Swayidle) Stop() { s.sup.Stop() }

// Log : simulation (affiche la configuration).
type Log struct{}

func (Log) Run(config, _, _ string) { log.Printf("[mock] swayidle :\n%s", config) }
func (Log) Stop()                   {}
