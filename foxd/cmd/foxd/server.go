package main

// Serveurs de foxd : socket Unix de la session, et port de développement (simulation seulement).

import (
	"errors"
	"log"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func serve(ln net.Listener, h http.Handler) *http.Server {
	s := &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := s.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()
	return s
}

// listenUnix crée un socket accessible uniquement par l'utilisateur.
func listenUnix(path string) (net.Listener, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	_ = os.Remove(path) // socket laissé par une instance précédente
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	return ln, os.Chmod(path, 0o600)
}

func listenLoopback(addr string) (net.Listener, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return nil, errors.New("seule une adresse de bouclage (127.0.0.1) est autorisée")
	}
	return net.Listen("tcp", addr)
}

// devHandler sert le shell et l'API pour un navigateur classique.
// Les requêtes d'écriture venant d'une autre origine sont refusées (protection CSRF).
func devHandler(shellDir, addr string, apiHandler http.Handler) http.Handler {
	_ = mime.AddExtensionType(".webp", "image/webp")
	_ = mime.AddExtensionType(".mjs", "text/javascript")
	files := http.FileServer(http.Dir(shellDir))
	origin := "http://" + addr
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Nom d'hôte vérifié : une page web ne peut pas atteindre ce port en faisant pointer son propre
		// domaine vers 127.0.0.1 (DNS rebinding).
		if r.Host != addr {
			http.Error(w, "hôte refusé", http.StatusForbidden)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-cache")
			files.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodGet {
			if o := r.Header.Get("Origin"); o != "" && o != origin {
				http.Error(w, "origine refusée", http.StatusForbidden)
				return
			}
			if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
				http.Error(w, "JSON attendu", http.StatusUnsupportedMediaType)
				return
			}
		}
		apiHandler.ServeHTTP(w, r)
	})
}
