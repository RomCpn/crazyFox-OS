// Package settings : préférences de l'utilisateur (thème, langue, mascotte…).
package settings

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/bus"
	"crazyfox/foxd/internal/helper"
	"crazyfox/foxd/internal/osutil"
)

type Settings struct {
	Theme string `json:"theme"` // auto, light, dark, contrast
	// Thème d'avant le contraste élevé, rétabli quand on le quitte (case des Réglages > Accessibilité).
	ThemeBefore  string   `json:"theme_before,omitempty"`
	Accent       string   `json:"accent"` // fox, forest, ocean, berry, slate, violet
	Lang         string   `json:"lang"`
	ReduceMotion bool     `json:"reduce_motion"`
	TextScale    float64  `json:"text_scale"` // 1.0 → 2.0
	Density      string   `json:"density"`    // compact, normal, large (espacements et taille des cibles)
	Pinned       []string `json:"pinned"`     // applications épinglées au dock (identifiants .desktop)
	Desktop      []string `json:"desktop"`    // raccourcis posés sur le bureau (identifiants .desktop)
	// Ordre choisi des applications dans le menu (glisser-déposer) ; les autres suivent, par ordre alphabétique.
	AppOrder []string `json:"app_order"`
	// Place de chaque raccourci : [colonne depuis la droite, ligne depuis le haut] dans la grille du bureau.
	DesktopPos map[string][2]int `json:"desktop_pos"`
	// Raccourcis personnels (adresse web, dossier ou fichier), posés sur le bureau par leur identifiant.
	Links       []Link `json:"links"`
	DND         bool   `json:"dnd"`          // ne pas déranger
	NotifySound bool   `json:"notify_sound"` // son à chaque notification
	// Durée d'affichage d'une bulle de notification, en secondes (0 : jusqu'à ce qu'on la ferme).
	NotifySeconds int       `json:"notify_seconds"`
	Render        string    `json:"render"` // auto, soft (mode léger forcé), gpu — lu par crazyfox-session
	Idle          Idle      `json:"idle"`   // inactivité : écran, verrouillage, veille
	Input         Input     `json:"input"`  // souris et pavé tactile
	ScreenReader  bool      `json:"screen_reader"`
	ReaderVoice   string    `json:"reader_voice"` // voix française du lecteur d'écran : jessica, pierre (lu par sd_crazyfox)
	LargeCursor   bool      `json:"large_cursor"` // curseur 48 px (labwc : à la prochaine session)
	Magnifier     Magnifier `json:"magnifier"`    // loupe d'écran (labwc)
	Keys          Keys      `json:"keys"`         // touches rémanentes, lentes, anti-rebond
	OSK           bool      `json:"osk"`          // clavier visuel (écrans tactiles)
	WelcomeDone   bool      `json:"welcome_done"` // accueil du premier démarrage terminé
	Wallpaper     string    `json:"wallpaper"`    // default, color:#rrggbb, image:<version> (fichier choisi, voir module wallpaper)

	// Calculé : thème réellement affiché (« auto » → clair le jour, sombre le soir).
	EffectiveTheme string `json:"effective_theme"`
}

func Defaults() Settings {
	// Sombre au premier démarrage, dans la continuité de l'écran de démarrage ; l'accueil permet d'en changer.
	return Settings{Theme: "dark", Accent: "fox", Lang: "fr", TextScale: 1, Density: "normal", Render: "auto", Wallpaper: "default",
		ReaderVoice: "jessica",
		NotifySound: false, NotifySeconds: 10,
		Pinned:  []string{"crazyfox-settings", "firefox-esr", "firefox", "thunar", "crazyfox-store", "crazyfox-library", "foot"},
		Desktop: []string{}, DesktopPos: map[string][2]int{}, Links: []Link{},
		Idle:  Idle{ScreenAC: 600, ScreenBattery: 300, SuspendAC: 0, SuspendBattery: 900, Lock: true},
		Input: Input{Tap: true, NaturalScroll: true}, Magnifier: Magnifier{Fullscreen: true, Scale: 2}}
}

// Keys : aides au clavier (service crazyfox-accessx) ; délais en millisecondes, 0 = désactivé.
type Keys struct {
	Sticky   bool `json:"sticky"`
	SlowMS   int  `json:"slow_ms"`
	BounceMS int  `json:"bounce_ms"`
}

var keyDelays = []int{0, 300, 500, 1000}

// Idle : délais en secondes (0 = jamais), différents sur secteur et sur batterie.
type Idle struct {
	ScreenAC       int  `json:"screen_ac"`
	ScreenBattery  int  `json:"screen_battery"`
	SuspendAC      int  `json:"suspend_ac"`
	SuspendBattery int  `json:"suspend_battery"`
	Lock           bool `json:"lock"` // verrouiller quand l'écran s'éteint et avant la veille
}

var idleDelays = []int{0, 60, 120, 300, 600, 900, 1800, 3600}

func (i Idle) valid() bool {
	for _, v := range []int{i.ScreenAC, i.ScreenBattery, i.SuspendAC, i.SuspendBattery} {
		if !slices.Contains(idleDelays, v) {
			return false
		}
	}
	return true
}

// Applier répercute les réglages hors du shell (barre de titre, applications GTK…).
type Applier interface {
	Apply(s Settings)
}

// effective : thème auto = sombre de 19 h à 7 h.
// untilSwitch : durée jusqu'à la prochaine bascule du thème « auto » (7 h ou 19 h).
func untilSwitch(now time.Time) time.Duration {
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	for _, h := range []int{7, 19, 31} {
		if at := day.Add(time.Duration(h) * time.Hour); at.After(now) {
			return at.Sub(now)
		}
	}
	return time.Hour
}

func effective(theme string, now time.Time) string {
	if theme != "auto" {
		return theme
	}
	if h := now.Hour(); h >= 19 || h < 7 {
		return "dark"
	}
	return "light"
}

// Patch : seuls les champs présents dans la requête sont modifiés.
type Patch struct {
	Theme         *string            `json:"theme"`
	Accent        *string            `json:"accent"`
	Lang          *string            `json:"lang"`
	ReduceMotion  *bool              `json:"reduce_motion"`
	TextScale     *float64           `json:"text_scale"`
	Density       *string            `json:"density"`
	Pinned        *[]string          `json:"pinned"`
	Desktop       *[]string          `json:"desktop"`
	AppOrder      *[]string          `json:"app_order"`
	DesktopPos    *map[string][2]int `json:"desktop_pos"`
	Links         *[]Link            `json:"links"`
	DND           *bool              `json:"dnd"`
	NotifySound   *bool              `json:"notify_sound"`
	NotifySeconds *int               `json:"notify_seconds"`
	Render        *string            `json:"render"`
	Idle          *Idle              `json:"idle"`
	Input         *Input             `json:"input"`
	Magnifier     *Magnifier         `json:"magnifier"`
	Keys          *Keys              `json:"keys"`
	OSK           *bool              `json:"osk"`
	ScreenReader  *bool              `json:"screen_reader"`
	ReaderVoice   *string            `json:"reader_voice"`
	LargeCursor   *bool              `json:"large_cursor"`
	WelcomeDone   *bool              `json:"welcome_done"`
	Wallpaper     *string            `json:"wallpaper"`
}

var colorRe = regexp.MustCompile(`^(color:#[0-9a-f]{6}|image:[0-9]{1,20})$`)

// validWallpaper : fond par défaut, couleur unie ou image choisie.
func validWallpaper(w string) bool {
	return w == "default" || colorRe.MatchString(w)
}

var (
	themes  = []string{"auto", "light", "dark", "contrast"}
	renders = []string{"auto", "soft", "gpu"}
	accents = []string{"fox", "forest", "ocean", "berry", "slate", "violet"}
	// Durées proposées pour les bulles de notification (0 : jusqu'à ce qu'on la ferme).
	notifySeconds = []int{5, 10, 20, 30, 0}
)

type Module struct {
	mu        sync.Mutex
	path      string
	cur       Settings
	languages func() []string
	applier   Applier
	bus       *bus.Bus
	now       func() time.Time
	themeKick chan struct{} // réglages changés : le calcul de la prochaine bascule du thème est refait
}

// Cmdline : ligne de commande du noyau ; LoginReaderFlag : lecteur d'écran de l'écran de connexion
// (foxd-helper). Modifiables pour les tests.
var (
	Cmdline         = "/proc/cmdline"
	LoginReaderFlag = helper.LoginReaderFlag
)

func bootFlag(path, flag string) bool {
	b, err := os.ReadFile(path)
	return err == nil && slices.Contains(strings.Fields(string(b)), flag)
}

// New charge le fichier de réglages ; languages liste les langues disponibles.
func New(path string, languages func() []string, applier Applier) *Module {
	m := &Module{path: path, cur: Defaults(), languages: languages, applier: applier, now: time.Now, themeKick: make(chan struct{}, 1)}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &m.cur)
	} else if _, err := os.Stat(LoginReaderFlag); err == nil {
		m.cur.ScreenReader = true // nouveau compte sur un système où le lecteur d'écran sert déjà (installation vocale…)
	}
	if bootFlag(Cmdline, "crazyfox.screen-reader") { // entrée « lecteur d'écran » du menu de démarrage de la clé
		m.cur.ScreenReader = true
	}
	m.cur.EffectiveTheme = effective(m.cur.Theme, m.now())
	return m
}

func (m *Module) Name() string { return "settings" }

// Current renvoie les réglages actuels (lecture par les autres modules).
func (m *Module) Current() Settings {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cur
}

// Lang renvoie la langue courante (utilisée par les autres modules).
func (m *Module) Lang() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cur.Lang
}

// Start applique les réglages au démarrage et fait basculer le thème « auto » à l'heure dite.
func (m *Module) Start(ctx context.Context, b *bus.Bus) {
	m.bus = b
	m.mu.Lock()
	cur := m.cur
	m.mu.Unlock()
	go m.applier.Apply(cur)
	go m.watchKeys(ctx)
	// Thème « auto » : réveil à la prochaine bascule (7 h ou 19 h), au plus tard 30 min après (une sortie de
	// veille, pendant laquelle les minuteurs ne s'écoulent pas, est rattrapée) ; un changement de réglage
	// relance le calcul. Avant : vérification chaque minute, même hors du mode « auto ».
	go func() {
		for {
			m.mu.Lock()
			auto := m.cur.Theme == "auto"
			m.mu.Unlock()
			wait := 30 * time.Minute
			if auto {
				wait = min(wait, untilSwitch(m.now())+time.Second)
			}
			t := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				t.Stop()
				return
			case <-m.themeKick:
				t.Stop()
				continue
			case <-t.C:
				m.mu.Lock()
				eff := effective(m.cur.Theme, m.now())
				changed := eff != m.cur.EffectiveTheme
				m.cur.EffectiveTheme = eff
				cur := m.cur
				m.mu.Unlock()
				if changed {
					b.Publish("settings.changed", cur)
					m.applier.Apply(cur)
				}
			}
		}
	}()
}

func (m *Module) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/settings", func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		api.OK(w, m.cur)
	})
	mux.HandleFunc("POST /api/settings", func(w http.ResponseWriter, r *http.Request) {
		var p Patch
		if err := api.Decode(r, &p); err != nil {
			api.Fail(w, err)
			return
		}
		s, err := m.apply(p)
		if err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, s)
	})
}

// Set modifie des réglages depuis un autre module (ex. fond d'écran choisi).
func (m *Module) Set(p Patch) (Settings, error) { return m.apply(p) }

func (m *Module) apply(p Patch) (Settings, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if p.Theme != nil {
		defer func() {
			select {
			case m.themeKick <- struct{}{}:
			default:
			}
		}()
	}
	next := m.cur
	if p.Theme != nil {
		if !slices.Contains(themes, *p.Theme) {
			return next, api.ErrBadRequest
		}
		if *p.Theme == "contrast" && next.Theme != "contrast" {
			next.ThemeBefore = next.Theme
		}
		next.Theme = *p.Theme
	}
	if p.Accent != nil {
		if !slices.Contains(accents, *p.Accent) {
			return next, api.ErrBadRequest
		}
		next.Accent = *p.Accent
	}
	if p.Lang != nil {
		if !slices.Contains(m.languages(), *p.Lang) {
			return next, api.ErrBadRequest
		}
		next.Lang = *p.Lang
	}
	if p.Wallpaper != nil {
		if !validWallpaper(*p.Wallpaper) {
			return next, api.ErrBadRequest
		}
		next.Wallpaper = *p.Wallpaper
	}
	if p.ReduceMotion != nil {
		next.ReduceMotion = *p.ReduceMotion
	}
	if p.TextScale != nil {
		if *p.TextScale < 1 || *p.TextScale > 2 {
			return next, api.ErrBadRequest
		}
		next.TextScale = *p.TextScale
	}
	if p.Density != nil {
		if *p.Density != "compact" && *p.Density != "normal" && *p.Density != "large" {
			return next, api.ErrBadRequest
		}
		next.Density = *p.Density
	}
	if p.Pinned != nil {
		if len(*p.Pinned) > 32 {
			return next, api.ErrBadRequest
		}
		next.Pinned = slices.Clone(*p.Pinned)
	}
	if p.AppOrder != nil {
		if len(*p.AppOrder) > 512 {
			return next, api.ErrBadRequest
		}
		next.AppOrder = slices.Clone(*p.AppOrder)
	}
	if p.Desktop != nil {
		if len(*p.Desktop) > 48 {
			return next, api.ErrBadRequest
		}
		next.Desktop = slices.Clone(*p.Desktop)
	}
	if p.DesktopPos != nil {
		if len(*p.DesktopPos) > 48 {
			return next, api.ErrBadRequest
		}
		for _, c := range *p.DesktopPos {
			if c[0] < 0 || c[1] < 0 || c[0] > 99 || c[1] > 99 {
				return next, api.ErrBadRequest
			}
		}
		next.DesktopPos = maps.Clone(*p.DesktopPos)
	}
	if p.Links != nil {
		if !validLinks(*p.Links) {
			return next, api.ErrBadRequest
		}
		next.Links = slices.Clone(*p.Links)
	}
	if p.DND != nil {
		next.DND = *p.DND
	}
	if p.NotifySound != nil {
		next.NotifySound = *p.NotifySound
	}
	if p.NotifySeconds != nil {
		if !slices.Contains(notifySeconds, *p.NotifySeconds) {
			return next, api.ErrBadRequest
		}
		next.NotifySeconds = *p.NotifySeconds
	}
	if p.Idle != nil {
		if !p.Idle.valid() {
			return next, api.ErrBadRequest
		}
		next.Idle = *p.Idle
	}
	if p.Input != nil {
		if !slices.Contains(speeds, p.Input.Speed) {
			return next, api.ErrBadRequest
		}
		next.Input = *p.Input
	}
	if p.ReaderVoice != nil {
		if !slices.Contains([]string{"jessica", "pierre"}, *p.ReaderVoice) {
			return next, api.ErrBadRequest
		}
		next.ReaderVoice = *p.ReaderVoice
	}
	if p.LargeCursor != nil {
		next.LargeCursor = *p.LargeCursor
	}
	if p.OSK != nil {
		next.OSK = *p.OSK
	}
	if p.Keys != nil {
		if !slices.Contains(keyDelays, p.Keys.SlowMS) || !slices.Contains(keyDelays, p.Keys.BounceMS) {
			return next, api.ErrBadRequest
		}
		next.Keys = *p.Keys
	}
	if p.Magnifier != nil {
		if !slices.Contains(magnifierScales, p.Magnifier.Scale) {
			return next, api.ErrBadRequest
		}
		next.Magnifier = *p.Magnifier
	}
	if p.ScreenReader != nil {
		next.ScreenReader = *p.ScreenReader
	}
	if p.WelcomeDone != nil {
		next.WelcomeDone = *p.WelcomeDone
	}
	if p.Render != nil {
		if !slices.Contains(renders, *p.Render) {
			return next, api.ErrBadRequest
		}
		next.Render = *p.Render
	}
	next.EffectiveTheme = effective(next.Theme, m.now())
	if err := m.save(next); err != nil {
		return m.cur, err
	}
	prev := m.cur
	m.cur = next
	if m.bus != nil {
		m.bus.Publish("settings.changed", next)
	}
	if prev.EffectiveTheme != next.EffectiveTheme || prev.TextScale != next.TextScale ||
		prev.ReduceMotion != next.ReduceMotion || prev.Accent != next.Accent || prev.Input != next.Input ||
		prev.ScreenReader != next.ScreenReader || prev.LargeCursor != next.LargeCursor || prev.Magnifier != next.Magnifier || prev.Keys != next.Keys || prev.OSK != next.OSK {
		go m.applier.Apply(next)
	}
	return next, nil
}

// save écrit dans un fichier temporaire puis renomme : jamais de fichier à moitié écrit.
func (m *Module) save(s Settings) error {
	return osutil.WriteJSON(m.path, s, 0o600)
}

// WithoutApps : modification qui retire des applications désinstallées des raccourcis du bureau (et de leur
// place) et des épingles de la barre ; faux si aucune n'y figurait.
func WithoutApps(s Settings, ids []string) (Patch, bool) {
	gone := map[string]bool{}
	for _, id := range ids {
		gone[id] = true
	}
	keep := func(l []string) ([]string, bool) {
		out := make([]string, 0, len(l))
		for _, id := range l {
			if !gone[id] {
				out = append(out, id)
			}
		}
		return out, len(out) != len(l)
	}
	pinned, p1 := keep(s.Pinned)
	desktop, p2 := keep(s.Desktop)
	order, p4 := keep(s.AppOrder)
	pos := map[string][2]int{}
	for id, c := range s.DesktopPos {
		if !gone[id] {
			pos[id] = c
		}
	}
	p3 := len(pos) != len(s.DesktopPos)
	if !p1 && !p2 && !p3 && !p4 {
		return Patch{}, false
	}
	return Patch{Pinned: &pinned, Desktop: &desktop, DesktopPos: &pos, AppOrder: &order}, true
}
