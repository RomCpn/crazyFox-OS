package copytorrents

import (
	"context"
	"encoding/json"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/osutil"
)

// Registre des envois (~/.config/crazyfox/copy-torrents-sent.json) : fichiers du dossier des torrents
// déjà arrivés au PC de destination, avec leur taille. Un fichier inscrit n'est plus proposé, même si
// là-bas il a été renommé ou déplacé depuis (Noms pour Jellyfin, ou un autre outil de rangement). Un
// registre par PC de destination ; un fichier retéléchargé avec une autre taille est proposé de nouveau.
type sentFile struct {
	Targets map[string]map[string]int64 `json:"targets"` // compte@adresse:dossier : chemin relatif : taille
}

// minMatch : taille au-dessous de laquelle une taille identique ne dit rien (sous-titres, .nfo).
var minMatch int64 = 50 << 20

func sentKey(c Config) string { return c.User + "@" + c.Host + ":" + c.Dest }

func (m *Module) loadSent() sentFile {
	s := sentFile{}
	if m.p.Sent != "" {
		if b, err := os.ReadFile(m.p.Sent); err == nil {
			_ = json.Unmarshal(b, &s)
		}
	}
	if s.Targets == nil {
		s.Targets = map[string]map[string]int64{}
	}
	return s
}

// updateSent inscrit add (chemin : taille) dans le registre de c. keep non nil : les fichiers absents du
// dossier des torrents en sont retirés (le registre ne grossit pas sans fin). Écrit seulement si besoin.
func (m *Module) updateSent(c Config, add map[string]int64, keep map[string]int64) {
	if m.p.Sent == "" {
		return
	}
	m.sentMu.Lock()
	defer m.sentMu.Unlock()
	s := m.loadSent()
	k := sentKey(c)
	reg := s.Targets[k]
	if reg == nil {
		reg = map[string]int64{}
	}
	changed := false
	if keep != nil {
		for p := range reg {
			if _, ok := keep[p]; !ok {
				delete(reg, p)
				changed = true
			}
		}
	}
	for p, size := range add {
		if old, ok := reg[p]; !ok || old != size {
			reg[p] = size
			changed = true
		}
	}
	if !changed {
		return
	}
	s.Targets[k] = reg
	if err := osutil.WriteJSON(m.p.Sent, s, 0o644); err != nil {
		log.Printf("utilitaire torrent : registre des envois : %v", err)
	}
}

// sentFor : registre du PC de destination de c.
func (m *Module) sentFor(c Config) map[string]int64 {
	m.sentMu.Lock()
	defer m.sentMu.Unlock()
	return m.loadSent().Targets[sentKey(c)]
}

// snapshot : fichiers ordinaires du dossier des torrents et leur taille (sans les exclus de la copie).
func snapshot(src string) map[string]int64 {
	out := map[string]int64{}
	_ = filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == src {
			return nil
		}
		if excluded(d.Name()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() {
			if fi, err := d.Info(); err == nil {
				rel, _ := filepath.Rel(src, path)
				out[rel] = fi.Size()
			}
		}
		return nil
	})
	return out
}

// withRegistry retire de files ceux du registre (même taille) et inscrit ceux du relevé before qui sont
// déjà au PC de destination (absents de files, même taille qu'au relevé) : envoyés avant le registre, ou
// par une autre copie. Le relevé précède l'essai à blanc : un torrent fini entre les deux n'y est pas.
func (m *Module) withRegistry(c Config, files []File, before map[string]int64) []File {
	reg := m.sentFor(c)
	proposed := map[string]bool{}
	for _, f := range files {
		proposed[f.Path] = true
	}
	present := map[string]int64{}
	for p, size := range before {
		if !proposed[p] {
			present[p] = size
		}
	}
	m.updateSent(c, present, before)
	return slices.DeleteFunc(files, func(f File) bool {
		size, ok := reg[f.Path]
		return ok && size == f.Size
	})
}

// withMatches : pour chaque fichier proposé assez gros, un fichier du PC de destination de la même taille
// au octet près (Found) : sans doute le même, renommé là-bas avant le registre. Jamais décidé ici : la
// page le décoche et propose de l'inscrire. Liste impossible (commande du PC de destination d'avant) :
// rien.
func (m *Module) withMatches(ctx context.Context, c Config, files []File) []File {
	if !slices.ContainsFunc(files, func(f File) bool { return f.Size >= minMatch }) {
		return files
	}
	entries, err := m.listRemote(ctx, c)
	if err != nil {
		log.Printf("utilitaire torrent : liste du PC de destination pour les tailles : %v", err)
		return files
	}
	bySize := map[int64]string{}
	for _, e := range entries {
		if !e.Dir && e.Size >= minMatch {
			if old, ok := bySize[e.Size]; !ok || e.Path < old {
				bySize[e.Size] = e.Path
			}
		}
	}
	for i, f := range files {
		if f.Size >= minMatch {
			files[i].Found = bySize[f.Size]
		}
	}
	return files
}

// markSent inscrit au registre des fichiers choisis dans la page (« déjà là-bas ») : seulement des
// fichiers ordinaires du dossier des torrents, avec leur taille actuelle.
func (m *Module) markSent(paths []string) error {
	m.mu.Lock()
	c := m.cfg
	m.mu.Unlock()
	if c.Host == "" || c.User == "" || c.Dest == "" {
		return api.NewError(http.StatusBadRequest, "ct_no_host")
	}
	add := map[string]int64{}
	for _, p := range paths {
		clean := filepath.Clean(p)
		if p == "" || filepath.IsAbs(p) || clean != p || clean == ".." || strings.HasPrefix(clean, "../") {
			return api.NewError(http.StatusBadRequest, "ct_bad_path")
		}
		if excluded(filepath.Base(p)) {
			continue
		}
		if m.mock {
			if i := slices.IndexFunc(mockFiles(), func(f File) bool { return f.Path == p }); i >= 0 {
				add[p] = mockFiles()[i].Size
			}
			continue
		}
		fi, err := os.Lstat(filepath.Join(c.Source, p))
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		add[p] = fi.Size()
	}
	m.updateSent(c, add, nil)
	return nil
}
