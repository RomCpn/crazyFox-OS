package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// voice : une voix proposée à speech-dispatcher (un locuteur d'un modèle Piper).
type voice struct {
	Name    string // « Jessica » : nom montré dans les listes de voix
	Lang    string // « fr-FR »
	Model   string // chemin du modèle .onnx
	Speaker int    // locuteur dans le modèle (modèles à plusieurs voix)
	Rate    int    // fréquence d'échantillonnage
}

// modelConfig : partie utile du .onnx.json de Piper.
type modelConfig struct {
	Audio struct {
		SampleRate int `json:"sample_rate"`
	} `json:"audio"`
	Language struct {
		Code string `json:"code"`
	} `json:"language"`
	SpeakerIDMap map[string]int `json:"speaker_id_map"`
}

// findVoices lit les modèles de dir (fr_FR-upmc-medium.onnx et son .onnx.json), triés par langue puis par
// numéro de locuteur : la première voix d'une langue est celle par défaut.
func findVoices(dir string) []voice {
	models, _ := filepath.Glob(filepath.Join(dir, "*.onnx"))
	sort.Strings(models)
	var out []voice
	for _, m := range models {
		b, err := os.ReadFile(m + ".json")
		if err != nil {
			continue
		}
		var c modelConfig
		if json.Unmarshal(b, &c) != nil || c.Language.Code == "" {
			continue
		}
		lang := strings.ReplaceAll(c.Language.Code, "_", "-")
		rate := c.Audio.SampleRate
		if rate == 0 {
			rate = 22050
		}
		if len(c.SpeakerIDMap) == 0 { // une seule voix : nom tiré du fichier (en_GB-cori-medium → Cori)
			parts := strings.Split(strings.TrimSuffix(filepath.Base(m), ".onnx"), "-")
			name := m
			if len(parts) >= 2 {
				name = parts[1]
			}
			out = append(out, voice{Name: title(name), Lang: lang, Model: m, Rate: rate})
			continue
		}
		var speakers []voice
		for name, id := range c.SpeakerIDMap {
			speakers = append(speakers, voice{Name: title(name), Lang: lang, Model: m, Speaker: id, Rate: rate})
		}
		sort.Slice(speakers, func(i, j int) bool { return speakers[i].Speaker < speakers[j].Speaker })
		out = append(out, speakers...)
	}
	return out
}

func title(s string) string {
	s = strings.ReplaceAll(s, "_", " ")
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// pick choisit la voix d'une langue (« fr », « fr-FR ») : celle nommée par le client ou les réglages de
// CrazyFox si elle parle cette langue, sinon la première. Aucune voix : nil (espeak-ng prend le relais).
func pick(voices []voice, lang string, names ...string) *voice {
	var first *voice
	for i := range voices {
		v := &voices[i]
		if !sameLang(v.Lang, lang) {
			continue
		}
		if first == nil {
			first = v
		}
		for _, n := range names {
			if n != "" && strings.EqualFold(n, v.Name) {
				return v
			}
		}
	}
	return first
}

// sameLang : « fr » et « fr-FR » désignent la même langue ; « fr-CA » demande d'abord le français.
func sameLang(have, want string) bool {
	if want == "" {
		want = "fr"
	}
	h, _, _ := strings.Cut(strings.ToLower(have), "-")
	w, _, _ := strings.Cut(strings.ToLower(strings.ReplaceAll(want, "_", "-")), "-")
	return h == w
}

// preferred : voix choisie dans Réglages > Accessibilité (~/.config/crazyfox/settings.json, « reader_voice »).
func preferred(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var s struct {
		ReaderVoice string `json:"reader_voice"`
	}
	_ = json.Unmarshal(b, &s)
	return s.ReaderVoice
}
