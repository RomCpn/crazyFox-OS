package catalog

import (
	"encoding/json"
	"testing"
)

// Dépôt apt d'un éditeur : accepté s'il est bien formé ; refusé s'il pourrait glisser une ligne dans le
// fichier de sources, s'il n'est pas en https ou si la clé manque.
func TestAptRepo(t *testing.T) {
	ok := AptRepo{Name: "kolibri", URL: "https://learningequality.github.io/kolibri-installer-debian/", Suite: "stable",
		Components: []string{"main"}, Key: "-----BEGIN PGP PUBLIC KEY BLOCK-----\n\nxsFNBGm\n-----END PGP PUBLIC KEY BLOCK-----"}
	parse := func(r AptRepo, services ...string) error {
		data, _ := json.Marshal(Apps{Version: 1, Apps: []App{{ID: "kolibri", Method: "apt", Packages: []string{"kolibri"}, AptRepo: &r, DisableServices: services}}})
		_, err := ParseApps(data)
		return err
	}
	if err := parse(ok, "kolibri"); err != nil {
		t.Fatal(err)
	}
	bad := map[string]func(r *AptRepo){
		"suite piégée":   func(r *AptRepo) { r.Suite = "stable\nURIs: http://x" },
		"http":           func(r *AptRepo) { r.URL = "http://example.org/" },
		"espace":         func(r *AptRepo) { r.URL = "https://a.org/ b" },
		"clé absente":    func(r *AptRepo) { r.Key = "" },
		"nom de fichier": func(r *AptRepo) { r.Name = "../../etc/x" },
		"composant vide": func(r *AptRepo) { r.Components = nil },
	}
	for name, f := range bad {
		r := ok
		f(&r)
		if parse(r) == nil {
			t.Errorf("%s : accepté", name)
		}
	}
	if parse(ok, "kolibri; rm -rf /") == nil {
		t.Error("service piégé accepté")
	}
}
