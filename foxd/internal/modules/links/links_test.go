package links

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"crazyfox/foxd/internal/modules/settings"
)

var png = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
var ico = []byte("\x00\x00\x01\x00\x01\x00\x10\x10")

func TestIconLinks(t *testing.T) {
	base, _ := url.Parse("http://192.168.1.50:8096/web/")
	page := `<link rel="manifest" href="manifest.json">
<link rel="shortcut icon" href="favicon.ico">
<link rel="mask-icon" href="mask.svg">
<link rel=icon type="image/svg+xml" href="/logo.svg">
<link href="x.css" rel="stylesheet">
<LINK REL="icon" SIZES="32x32" HREF='/i32.png'>
<link rel="apple-touch-icon" sizes="180x180" href="touchicon.png">`
	want := []string{"http://192.168.1.50:8096/web/touchicon.png", "http://192.168.1.50:8096/i32.png", "http://192.168.1.50:8096/web/favicon.ico"}
	if got := iconLinks(page, base); !reflect.DeepEqual(got, want) {
		t.Fatalf("iconLinks = %q", got)
	}
}

func TestSiteIcon(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/web/", http.StatusFound) })
	mux.HandleFunc("/web/", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<link rel="icon" href="absent.png"><link rel="shortcut icon" href="evil.svg"><link rel="icon" sizes="16x16" href="f.ico">`))
	})
	mux.HandleFunc("/web/f.ico", func(w http.ResponseWriter, r *http.Request) { w.Write(ico) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	m := New(t.TempDir(), func() []settings.Link { return nil })
	b, err := m.siteIcon(context.Background(), srv.URL+"/#!/home.html")
	if err != nil || !bytes.Equal(b, ico) {
		t.Fatalf("siteIcon = %q, %v", b, err)
	}
	// Sans icône déclarée : /favicon.ico ; une page HTML n'est pas une icône.
	bare := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("<html>rien</html>")) }))
	defer bare.Close()
	if _, err := m.siteIcon(context.Background(), bare.URL); err == nil {
		t.Fatal("une page HTML acceptée comme icône")
	}
	if _, err := m.siteIcon(context.Background(), "file:///etc/passwd"); err == nil {
		t.Fatal("adresse non web acceptée")
	}
}

func call(t *testing.T, mux *http.ServeMux, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var b []byte
	if body != nil {
		b, _ = json.Marshal(body)
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(method, path, bytes.NewReader(b)))
	return w
}

func TestRoutes(t *testing.T) {
	dir := t.TempDir()
	links := []settings.Link{{ID: "link-a", Name: "A", Target: "http://exemple.org"}}
	m := New(dir, func() []settings.Link { return links })
	mux := http.NewServeMux()
	m.Routes(mux)

	// Image envoyée : enregistrée, servie avec son type, sans exécution possible.
	w := call(t, mux, "POST", "/api/links/icon", map[string]string{"id": "link-a", "data": base64.StdEncoding.EncodeToString(png)})
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"icon":"image:`) {
		t.Fatalf("envoi : %d %s", w.Code, w.Body)
	}
	w = call(t, mux, "GET", "/api/links/icon/link-a", nil)
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || w.Header().Get("Content-Security-Policy") != "sandbox" {
		t.Fatalf("icône : %d %v", w.Code, w.Header())
	}
	// SVG ou autre fichier : refusé.
	svg := base64.StdEncoding.EncodeToString([]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`))
	if w := call(t, mux, "POST", "/api/links/icon", map[string]string{"id": "link-a", "data": svg}); w.Code != 400 {
		t.Fatalf("SVG accepté : %d", w.Code)
	}
	// Identifiant hors du format : ni écriture ni lecture hors du dossier.
	if w := call(t, mux, "POST", "/api/links/icon", map[string]string{"id": "../x", "data": base64.StdEncoding.EncodeToString(png)}); w.Code != 400 {
		t.Fatalf("identifiant accepté : %d", w.Code)
	}
	if w := call(t, mux, "GET", "/api/links/icon/..%2Fsettings.json", nil); w.Code != 404 {
		t.Fatalf("lecture hors du dossier : %d", w.Code)
	}
	// Raccourci supprimé : son icône part à l'enregistrement suivant.
	links = nil
	call(t, mux, "POST", "/api/links/icon", map[string]string{"id": "link-b", "data": base64.StdEncoding.EncodeToString(png)})
	if _, err := os.Stat(filepath.Join(dir, "links", "link-a")); !os.IsNotExist(err) {
		t.Fatal("icône d'un raccourci supprimé gardée")
	}
	// Ouverture : seulement un raccourci enregistré.
	if w := call(t, mux, "POST", "/api/links/open", map[string]string{"id": "link-z"}); w.Code != 404 {
		t.Fatalf("raccourci inconnu ouvert : %d", w.Code)
	}
}
