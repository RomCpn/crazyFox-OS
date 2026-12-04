package i18n

import (
	"os"
	"path/filepath"
	"testing"
)

func TestT(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "fr.json"), []byte(`{"meta":{"fallback":"en"},"a":"Bonjour {name}","n":{"one":"{count} fichier","other":"{count} fichiers"}}`), 0o644)
	os.WriteFile(filepath.Join(dir, "en.json"), []byte(`{"meta":{},"a":"Hello {name}","n":{"one":"{count} file","other":"{count} files"},"seul":"only in English"}`), 0o644)
	m := New(dir)
	dicts = map[string]map[string]any{}
	for _, c := range []struct {
		lang, key, want string
		p               map[string]any
	}{
		{"fr", "a", "Bonjour Léa", map[string]any{"name": "Léa"}},
		{"en", "a", "Hello Léa", map[string]any{"name": "Léa"}},
		{"fr", "n", "0 fichier", map[string]any{"count": 0}},
		{"fr", "n", "1 fichier", map[string]any{"count": 1}},
		{"fr", "n", "3 fichiers", map[string]any{"count": 3}},
		{"en", "n", "0 files", map[string]any{"count": 0}},
		{"en", "n", "1 file", map[string]any{"count": 1}},
		{"fr", "seul", "only in English", nil},
		{"fr", "absente", "absente", nil},
		{"fr", "a", "Bonjour {name}", nil},
	} {
		if got := m.T(c.lang, c.key, c.p); got != c.want {
			t.Errorf("%s %s : %q, attendu %q", c.lang, c.key, got, c.want)
		}
	}
	if Decimal("fr", 1.25) != "1,2" && Decimal("fr", 1.25) != "1,3" || Decimal("en", 2.5) != "2.5" {
		t.Error("Decimal")
	}
}

func TestList(t *testing.T) {
	dir, info := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(dir, "fr.json"), []byte(`{"meta":{"name":"Français","system_locale":"fr_FR.UTF-8"}}`), 0o644)
	os.WriteFile(filepath.Join(dir, "es.json"), []byte(`{"meta":{"name":"Español","pack":"lang-es","voice":"voice-es"}}`), 0o644)
	os.WriteFile(filepath.Join(dir, "x.txt"), nil, 0o644)
	dpkgInfo = info
	m := New(dir)
	installed := func() map[string]bool {
		out := map[string]bool{}
		for _, l := range m.List() {
			out[l.Code] = l.Installed
		}
		return out
	}
	if got := installed(); len(got) != 2 || !got["fr"] || got["es"] {
		t.Fatalf("%v", got)
	}
	// Pack installé ensuite : vu sans relancer foxd.
	os.WriteFile(filepath.Join(info, "crazyfox-l10n-es.list"), nil, 0o644)
	if got := installed(); !got["es"] {
		t.Fatalf("%v", got)
	}
	if l := m.List()[0]; l.Code != "es" || l.Pack != "lang-es" || l.Voice != "voice-es" || l.Dir != "ltr" {
		t.Fatalf("%+v", l)
	}
}
