// Package i18n liste les langues disponibles : un fichier <code>.json = une langue. Le français et l'anglais
// sont toujours là ; les autres langues ont un pack (application du catalogue, ex. lang-es : locale du système,
// traductions des applications) à ajouter, et une voix facultative pour le lecteur d'écran.
package i18n

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/bus"
)

type Language struct {
	Code         string `json:"code"`
	Name         string `json:"name"`
	EnglishName  string `json:"english_name"`
	Dir          string `json:"dir"`
	SystemLocale string `json:"system_locale,omitempty"`
	Pack         string `json:"pack,omitempty"`  // application du catalogue qui ajoute la langue ; vide : toujours là
	Voice        string `json:"voice,omitempty"` // application du catalogue : voix du lecteur d'écran
	Installed    bool   `json:"installed"`       // pack présent (paquet crazyfox-l10n-<code>), ou langue sans pack
}

// dpkgInfo : fichiers de dpkg, un <paquet>.list par paquet installé.
var dpkgInfo = "/var/lib/dpkg/info"

var codeRe = regexp.MustCompile(`^[a-z]{2,3}(-[A-Z]{2})?$`)

type Module struct {
	dir   string
	once  sync.Once
	langs []Language // lues une fois : les traductions ne changent qu'avec une mise à jour (foxd relancé)
}

func New(dir string) *Module { return &Module{dir: dir} }

func (m *Module) Name() string                          { return "i18n" }
func (m *Module) Start(ctx context.Context, b *bus.Bus) {}

func (m *Module) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/i18n/languages", func(w http.ResponseWriter, r *http.Request) {
		api.OK(w, m.List())
	})
}

func (m *Module) List() []Language {
	m.once.Do(func() { m.langs = m.read() })
	langs := slices.Clone(m.langs)
	for i, l := range langs { // un pack s'ajoute ou se retire sans relancer foxd
		_, err := os.Stat(filepath.Join(dpkgInfo, "crazyfox-l10n-"+l.Code+".list"))
		langs[i].Installed = l.Pack == "" || err == nil
	}
	return langs
}

func (m *Module) read() []Language {
	files, _ := filepath.Glob(filepath.Join(m.dir, "*.json"))
	langs := []Language{}
	for _, f := range files {
		code := strings.TrimSuffix(filepath.Base(f), ".json")
		if !codeRe.MatchString(code) {
			continue
		}
		var file struct {
			Meta Language `json:"meta"`
		}
		b, err := os.ReadFile(f)
		if err != nil || json.Unmarshal(b, &file) != nil {
			continue
		}
		l := file.Meta
		l.Code = code
		if l.Name == "" {
			l.Name = code
		}
		if l.Dir != "rtl" {
			l.Dir = "ltr"
		}
		langs = append(langs, l)
	}
	sort.Slice(langs, func(i, j int) bool { return langs[i].Name < langs[j].Name })
	return langs
}

func (m *Module) Codes() []string {
	var codes []string
	for _, l := range m.List() {
		codes = append(codes, l.Code)
	}
	return codes
}
