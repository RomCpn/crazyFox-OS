// Package api expose les modules de foxd en JSON, et les événements en SSE.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"syscall"
	"time"

	"crazyfox/foxd/internal/bus"
)

// Module est implémenté par chaque domaine (power, audio, settings…).
type Module interface {
	Name() string
	Routes(mux *http.ServeMux)
	Start(ctx context.Context, b *bus.Bus)
}

// Error porte une clé de traduction : c'est le shell qui affiche le texte.
type Error struct {
	Status int    `json:"-"`
	Code   string `json:"code"`
	Key    string `json:"message_key"`
}

func (e *Error) Error() string { return e.Code }

func NewError(status int, code string) *Error {
	return &Error{Status: status, Code: code, Key: "errors." + code}
}

var (
	ErrBadRequest  = NewError(http.StatusBadRequest, "bad_request")
	ErrUnavailable = NewError(http.StatusServiceUnavailable, "unavailable")
)

func OK(w http.ResponseWriter, data any) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "data": data})
}

func Fail(w http.ResponseWriter, err error) {
	var e *Error
	if !errors.As(err, &e) {
		log.Printf("erreur interne : %v", err)
		e = NewError(http.StatusInternalServerError, "internal")
	}
	writeJSON(w, e.Status, map[string]any{"ok": false, "error": e})
}

// Decode lit un corps JSON (limité à 64 ko) et refuse les champs inconnus.
func Decode(r *http.Request, v any) error { return DecodeLimit(r, v, 64<<10) }

// MaxUpload : routes qui reçoivent un fichier en base64 (photo d'un compte, profil VPN).
const MaxUpload = 1 << 20

// ErrTooLarge : corps de requête au-delà de la limite de la route.
var ErrTooLarge = NewError(http.StatusRequestEntityTooLarge, "too_large")

// DecodeLimit : comme Decode, avec une limite propre à la route.
func DecodeLimit(r *http.Request, v any, limit int64) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, limit))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return ErrTooLarge
		}
		return ErrBadRequest
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// NewHandler assemble les routes des modules et le flux d'événements.
func NewHandler(b *bus.Bus, mods []Module) http.Handler {
	mux := http.NewServeMux()
	for _, m := range mods {
		m.Routes(mux)
	}
	mux.HandleFunc("GET /api/events", events(b))
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		Fail(w, NewError(http.StatusNotFound, "not_found"))
	})
	return mux
}

func events(b *bus.Bus) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			Fail(w, ErrUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-store")
		ch := b.Subscribe()
		defer b.Unsubscribe(ch)

		fmt.Fprint(w, ": crazyfox\n\n")
		flusher.Flush()
		// Commentaire de vie : garde-fou seulement (foxshell n'a pas de délai d'inactivité, et une déconnexion
		// sur la socket Unix annule aussitôt r.Context()). Toutes les 25 s, il réveillait chaque flux ouvert
		// (une par vue) pour rien.
		ping := time.NewTicker(5 * time.Minute)
		defer ping.Stop()
		for {
			select {
			case <-r.Context().Done():
				return
			case <-ping.C:
				fmt.Fprint(w, ": ping\n\n")
			case ev, ok := <-ch:
				if !ok {
					return
				}
				data, err := json.Marshal(ev.Data)
				if err != nil {
					continue
				}
				fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, data)
			}
			flusher.Flush()
		}
	}
}

// NotMineError : refus de supprimer un fichier d'un dossier partagé (livres, modèles, bit sticky) ; s'il
// appartient à un autre compte, l'erreur le dit (errors.shared_not_owner), sinon fallback.
func NotMineError(path string, fallback error) error {
	if fi, err := os.Lstat(path); err == nil {
		if st, ok := fi.Sys().(*syscall.Stat_t); ok && st.Uid != uint32(os.Getuid()) {
			return NewError(http.StatusForbidden, "shared_not_owner")
		}
	}
	return fallback
}
