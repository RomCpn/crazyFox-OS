package catalog

import (
	"crypto/ed25519"
	"encoding/base64"
	"os"
	"strings"
	"testing"
)

func TestShippedCatalogs(t *testing.T) {
	for _, f := range []string{"../../../catalog/apps.json", "../../../catalog/zim-selections.json", "../../../catalog/models.json"} {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		sig, err := os.ReadFile(f + ".sig")
		if err != nil {
			t.Fatal(err)
		}
		if err := Verify(data, sig); err != nil {
			t.Fatalf("%s : %v (relancer sign-catalog)", f, err)
		}
	}
	data, _ := os.ReadFile("../../../catalog/apps.json")
	c, err := ParseApps(data)
	if err != nil {
		t.Fatal(err)
	}
	if c.Find("libreoffice") == nil || c.Find("absent") != nil {
		t.Fatal("Find")
	}
}

func TestSignature(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	k := base64.StdEncoding.EncodeToString(pub)
	data := []byte(`{"version":1}`)
	sig := []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(priv, data)) + "\n")
	if err := VerifyWith(k, data, sig); err != nil {
		t.Fatal(err)
	}
	if VerifyWith(k, []byte(`{"version":2}`), sig) == nil {
		t.Fatal("catalogue modifié accepté")
	}
	if VerifyWith(k, data, []byte("pas du base64")) == nil {
		t.Fatal("signature illisible acceptée")
	}
}

func TestRejectsDangerousEntries(t *testing.T) {
	bad := []string{
		`{"apps":[{"id":"x","method":"apt","packages":["-o=APT::X"]}]}`,
		`{"apps":[{"id":"x","method":"apt","packages":["vlc; rm"]}]}`,
		`{"apps":[{"id":"x","method":"deb-url","packages":["x"],"url":"http://a/x.deb","sha256":"` + strings.Repeat("a", 64) + `"}]}`,
		`{"apps":[{"id":"x","method":"flatpak","remote":"flathub","remote_url":"https://a","ref":"--system"}]}`,
		`{"apps":[{"id":"X Y","method":"apt","packages":["vlc"]}]}`,
		`{"apps":[{"id":"x","method":"script","packages":["vlc"]}]}`,
		`{"apps":[{"id":"x","method":"apt","packages":["vlc"]}],"packs":[{"id":"p","apps":["y"]}]}`,
	}
	for _, b := range bad {
		if _, err := ParseApps([]byte(b)); err == nil {
			t.Errorf("accepté : %s", b)
		}
	}
}

func TestReadVerified(t *testing.T) {
	data, _ := os.ReadFile("../../../catalog/models.json")
	sig, _ := os.ReadFile("../../../catalog/models.json.sig")
	path := t.TempDir() + "/models.json"
	os.WriteFile(path, data, 0o644)
	os.WriteFile(path+".sig", sig, 0o644)
	if got, err := ReadVerified(path); err != nil || string(got) != string(data) {
		t.Fatalf("catalogue signé refusé : %v", err)
	}
	os.WriteFile(path, append(data, ' '), 0o644) // modifié : taille différente, le cache ne sert plus
	if _, err := ReadVerified(path); err == nil {
		t.Fatal("catalogue modifié accepté")
	}
}
