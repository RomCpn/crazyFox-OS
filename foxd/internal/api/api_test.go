package api_test

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/bus"
	"crazyfox/foxd/internal/modules/audio"
	"crazyfox/foxd/internal/modules/i18n"
	"crazyfox/foxd/internal/modules/power"
	"crazyfox/foxd/internal/modules/settings"
)

func newServer(t *testing.T) *httptest.Server {
	t.Helper()
	dir := t.TempDir()
	i18nDir := filepath.Join(dir, "i18n")
	os.Mkdir(i18nDir, 0o755)
	os.WriteFile(filepath.Join(i18nDir, "fr.json"), []byte(`{"meta":{"name":"Français"}}`), 0o644)
	os.WriteFile(filepath.Join(i18nDir, "en.json"), []byte(`{"meta":{"name":"English"}}`), 0o644)

	langs := i18n.New(i18nDir)
	mods := []api.Module{
		langs,
		settings.New(filepath.Join(dir, "settings.json"), langs.Codes, settings.Nop{}),
		power.New(power.NewMock(), &power.MockProfiles{}, time.Hour),
		audio.New(audio.NewMock(), time.Hour),
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	b := bus.New()
	for _, m := range mods {
		m.Start(ctx, b)
	}
	srv := httptest.NewServer(api.NewHandler(b, mods))
	t.Cleanup(srv.Close)
	return srv
}

type reply struct {
	OK    bool            `json:"ok"`
	Data  json.RawMessage `json:"data"`
	Error *api.Error      `json:"error"`
}

func call(t *testing.T, srv *httptest.Server, method, path, body string) (int, reply) {
	t.Helper()
	req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var r reply
	json.NewDecoder(res.Body).Decode(&r)
	return res.StatusCode, r
}

func TestBattery(t *testing.T) {
	srv := newServer(t)
	code, r := call(t, srv, "GET", "/api/power/battery", "")
	var bat power.Battery
	json.Unmarshal(r.Data, &bat)
	if code != 200 || !r.OK || !bat.Present || bat.Percent <= 0 {
		t.Fatalf("batterie inattendue : %d %+v", code, bat)
	}
}

func TestUnknownPowerAction(t *testing.T) {
	srv := newServer(t)
	if code, _ := call(t, srv, "POST", "/api/power/format-disk", "{}"); code != 404 {
		t.Fatalf("action inconnue acceptée : %d", code)
	}
}

func TestVolumeValidation(t *testing.T) {
	srv := newServer(t)
	if code, r := call(t, srv, "POST", "/api/audio/volume", `{"value":1.5}`); code != 400 || r.Error.Key != "errors.bad_request" {
		t.Fatalf("volume hors limites accepté : %d %+v", code, r)
	}
	code, r := call(t, srv, "POST", "/api/audio/volume", `{"value":0.3}`)
	var st audio.State
	json.Unmarshal(r.Data, &st)
	if code != 200 || st.Volume != 0.3 {
		t.Fatalf("volume non appliqué : %d %+v", code, st)
	}
	call(t, srv, "POST", "/api/audio/mute", `{"muted":true}`)
	_, r = call(t, srv, "POST", "/api/audio/volume", `{"step":0.05}`)
	json.Unmarshal(r.Data, &st)
	if st.Volume != 0.35 || st.Muted {
		t.Fatalf("pas relatif : %+v (attendu 0.35, son rétabli)", st)
	}
	if code, _ := call(t, srv, "POST", "/api/audio/volume", `{"value":0.3,"step":0.1}`); code != 400 {
		t.Fatal("value et step ensemble doivent être refusés")
	}
}

func TestSettings(t *testing.T) {
	srv := newServer(t)
	if code, _ := call(t, srv, "POST", "/api/settings", `{"lang":"xx"}`); code != 400 {
		t.Fatal("langue inexistante acceptée")
	}
	if code, _ := call(t, srv, "POST", "/api/settings", `{"inconnu":1}`); code != 400 {
		t.Fatal("champ inconnu accepté")
	}
	code, r := call(t, srv, "POST", "/api/settings", `{"theme":"dark","lang":"en"}`)
	var s settings.Settings
	json.Unmarshal(r.Data, &s)
	if code != 200 || s.Theme != "dark" || s.Lang != "en" || s.Accent != "fox" {
		t.Fatalf("réglages inattendus : %d %+v", code, s)
	}
}

func TestEvents(t *testing.T) {
	srv := newServer(t)
	res, err := http.Get(srv.URL + "/api/events")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	sc := bufio.NewScanner(res.Body)
	sc.Scan() // commentaire d'ouverture : l'abonnement est actif
	go func() {
		req, _ := http.NewRequest("POST", srv.URL+"/api/audio/mute", strings.NewReader(`{"muted":true}`))
		if res, err := http.DefaultClient.Do(req); err == nil {
			res.Body.Close()
		}
	}()
	for sc.Scan() {
		if sc.Text() == "event: audio.state" {
			sc.Scan()
			if !strings.Contains(sc.Text(), `"muted":true`) {
				t.Fatalf("données inattendues : %s", sc.Text())
			}
			return
		}
	}
	t.Fatal("événement audio.state non reçu")
}
