package i18n

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// Textes produits par foxd lui-même (notifications) : mêmes fichiers et même syntaxe que l'interface
// (shell/core/i18n.js) : « {paramètre} », pluriel { one, other } choisi selon params["count"]. Une langue
// ajoutée (un fichier <code>.json) traduit donc aussi les notifications, et i18n-check les vérifie.

var (
	dictMu sync.Mutex
	dicts  = map[string]map[string]any{} // langue → clés (lues une fois)
	param  = regexp.MustCompile(`\{(\w+)\}`)
)

func (m *Module) dict(lang string) map[string]any {
	dictMu.Lock()
	defer dictMu.Unlock()
	if d, ok := dicts[lang]; ok {
		return d
	}
	d := map[string]any{}
	if codeRe.MatchString(lang) {
		if b, err := os.ReadFile(filepath.Join(m.dir, lang+".json")); err == nil {
			_ = json.Unmarshal(b, &d)
		}
	}
	dicts[lang] = d
	return d
}

// plural : catégorie de pluriel (règles d'Intl.PluralRules pour les langues de CrazyFox : en français,
// 0 et 1 sont au singulier ; l'espagnol suit l'anglais, sa catégorie « many » des millions retombe sur « other »).
func plural(lang string, n float64) string {
	if strings.HasPrefix(lang, "fr") {
		if n >= 0 && n < 2 {
			return "one"
		}
		return "other"
	}
	if n == 1 {
		return "one"
	}
	return "other"
}

// T : texte de key dans la langue lang (sinon sa langue de repli, puis l'anglais), paramètres remplacés.
func (m *Module) T(lang, key string, params map[string]any) string {
	v, ok := m.dict(lang)[key]
	if !ok {
		fb := "en"
		if meta, ok := m.dict(lang)["meta"].(map[string]any); ok {
			if f, ok := meta["fallback"].(string); ok && f != "" {
				fb = f
			}
		}
		if v, ok = m.dict(fb)[key]; !ok {
			return key
		}
	}
	s, isText := v.(string)
	if obj, ok := v.(map[string]any); ok {
		n := 0.0
		switch c := params["count"].(type) {
		case int:
			n = float64(c)
		case int64:
			n = float64(c)
		case float64:
			n = c
		}
		if s, ok = obj[plural(lang, n)].(string); !ok {
			s, _ = obj["other"].(string)
		}
		isText = true
	}
	if !isText {
		return key
	}
	return param.ReplaceAllStringFunc(s, func(p string) string {
		name := p[1 : len(p)-1]
		switch v := params[name].(type) {
		case nil:
			return p
		case string:
			return v
		case int:
			return strconv.Itoa(v)
		case int64:
			return strconv.FormatInt(v, 10)
		default:
			b, _ := json.Marshal(v)
			return string(b)
		}
	})
}

// Decimal : nombre avec une décimale, au séparateur de la langue (virgule sauf en anglais).
func Decimal(lang string, v float64) string {
	s := strconv.FormatFloat(v, 'f', 1, 64)
	if !strings.HasPrefix(lang, "en") {
		s = strings.Replace(s, ".", ",", 1)
	}
	return s
}
