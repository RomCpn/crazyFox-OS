package storage

import (
	"context"
	"log"

	"crazyfox/foxd/internal/bus"
)

// Desktop : préparation du gestionnaire de fichiers pour ce compte (système réel seulement) : signets de
// Thunar (Téléchargements, Documents, Partagé), « Ordinateur » masqué et « Système de fichiers » selon le
// statut d'administrateur, modèles de documents relus à chaque installation ou désinstallation d'application.
type Desktop struct {
	ConfigHome, Home string
	Lang             func() string
	Admin            func() bool
	AppDirs          func() []string // dossiers « applications » (logiciels installés, pour les modèles)
}

func (d *Desktop) run(ctx context.Context, b *bus.Bus) {
	if err := EnsureBookmarks(d.ConfigHome, d.Home, d.Lang()); err != nil {
		log.Printf("signets de Thunar : %v", err)
	}
	if err := ThunarComputer(d.ConfigHome, d.Admin()); err != nil { // xfconfd démarré à la demande
		log.Printf("Thunar : entrées du système non réglées : %v", err)
	}
	templates := func() {
		if err := EnsureTemplates(d.ConfigHome, d.Home, d.Lang(), d.AppDirs()); err != nil {
			log.Printf("modèles de documents : %v", err)
		}
	}
	events := b.Subscribe()
	defer b.Unsubscribe(events)
	templates()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-events:
			if !ok {
				return
			}
			if ev.Type == "apps.changed" {
				templates()
			}
		}
	}
}
