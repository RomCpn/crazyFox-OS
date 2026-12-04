package library

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Serveur de test : metalink + fichier avec reprise (Range) ; la première connexion est coupée à mi-chemin.
func TestHTTPFetcherResumeAndVerify(t *testing.T) {
	content := bytes.Repeat([]byte("ZIM-données-"), 50000)
	content[0], content[1], content[2], content[3] = 0x5A, 0x49, 0x4D, 0x04
	sum := sha256.Sum256(content)
	name := "test_fr_all_nopic_2026-04.zim"
	cut := true
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/zim/" + name + ".meta4":
			fmt.Fprintf(w, `<metalink><file name="%s"><size>%d</size><hash type="sha-256">%s</hash><url>%s/zim/%s</url></file></metalink>`,
				name, len(content), hex.EncodeToString(sum[:]), "https://mirror.invalid", name)
		case "/zim/" + name:
			if cut && r.Header.Get("Range") == "" {
				cut = false
				w.Header().Set("Content-Length", fmt.Sprint(len(content)))
				w.WriteHeader(http.StatusOK)
				w.Write(content[:len(content)/2])
				return // connexion coupée
			}
			http.ServeContent(w, r, name, time.Now(), bytes.NewReader(content))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	fetch := HTTPFetcher(srv.Client())
	d := &Download{URL: srv.URL + "/zim/" + name + ".meta4", Source: "opds"}
	if _, err := fetch(context.Background(), d, dir, func(int64, int64, bool) {}); err == nil {
		t.Fatal("la coupure aurait dû interrompre le premier essai")
	}
	part := filepath.Join(dir, ".partial", name+".part")
	if st, err := os.Stat(part); err != nil || st.Size() != int64(len(content)/2) {
		t.Fatalf("fichier partiel : %v", err)
	}
	file, err := fetch(context.Background(), d, dir, func(int64, int64, bool) {})
	if err != nil || file != name {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(dir, name))
	if !bytes.Equal(got, content) {
		t.Fatal("contenu différent après reprise")
	}
	if _, err := os.Stat(part); err == nil {
		t.Fatal("fichier partiel resté")
	}
}

func TestHTTPFetcherBadChecksum(t *testing.T) {
	name := "bad_fr_all_maxi_2026-01.zim"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/"+name+".meta4" {
			fmt.Fprintf(w, `<metalink><file name="%s"><size>5</size><hash type="sha-256">%064d</hash></file></metalink>`, name, 0)
			return
		}
		w.Write([]byte("abcde"))
	}))
	defer srv.Close()
	dir := t.TempDir()
	_, err := HTTPFetcher(srv.Client())(context.Background(), &Download{URL: srv.URL + "/" + name + ".meta4"}, dir, func(int64, int64, bool) {})
	if err != ErrChecksum {
		t.Fatalf("attendu : somme incorrecte, obtenu %v", err)
	}
	if files, _ := filepath.Glob(filepath.Join(dir, "*.zim")); len(files) != 0 {
		t.Fatal("fichier corrompu installé")
	}
}
