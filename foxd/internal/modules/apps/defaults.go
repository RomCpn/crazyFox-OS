package apps

import (
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/osutil"
)

// Applications par défaut (Réglages > Applications) : une catégorie regroupe les types de fichiers qu'elle
// ouvre ; le premier sert à trouver l'application actuelle et les candidates. Le choix est écrit dans
// ~/.config/mimeapps.list (spécification XDG), lu par xdg-open, Thunar et Firefox.
type role struct {
	id    string
	mimes []string
}

var roles = []role{
	{"browser", []string{"x-scheme-handler/http", "x-scheme-handler/https", "text/html", "application/xhtml+xml"}},
	{"mail", []string{"x-scheme-handler/mailto"}},
	{"video", []string{"video/mp4", "video/x-matroska", "video/webm", "video/mpeg", "video/x-msvideo", "video/quicktime", "video/ogg"}},
	{"music", []string{"audio/mpeg", "audio/flac", "audio/ogg", "audio/x-vorbis+ogg", "audio/mp4", "audio/x-wav", "audio/aac"}},
	{"images", []string{"image/jpeg", "image/png", "image/gif", "image/webp", "image/bmp", "image/tiff", "image/svg+xml"}},
	{"pdf", []string{"application/pdf"}},
	{"text", []string{"text/plain", "text/x-log", "text/markdown", "text/csv", "application/x-shellscript"}},
	{"files", []string{"inode/directory"}},
}

type Choice struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	HasIcon bool   `json:"has_icon"`
}

type Default struct {
	Role       string   `json:"role"`
	Current    string   `json:"current"` // "" : aucune
	Candidates []Choice `json:"candidates"`
}

// Defaults : pour chaque catégorie, l'application actuelle et celles qui savent ouvrir ses fichiers.
func (m *Module) Defaults() []Default {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.refresh()
	files := m.mimeappsFiles()
	out := make([]Default, 0, len(roles))
	for _, r := range roles {
		d := Default{Role: r.id, Candidates: []Choice{}}
		for _, a := range m.apps {
			if handles(a, r) {
				d.Candidates = append(d.Candidates, Choice{a.ID, a.Name, a.HasIcon})
			}
		}
		sort.Slice(d.Candidates, func(i, j int) bool {
			return strings.ToLower(d.Candidates[i].Name) < strings.ToLower(d.Candidates[j].Name)
		})
		for _, f := range files {
			if id := m.installedDefault(f, "[Default Applications]", r.mimes[0]); id != "" {
				d.Current = id
				break
			}
		}
		// Sans choix explicite, xdg-open prend la première application associée (cache des types, par dossier).
		for _, dir := range m.dirs {
			if d.Current != "" {
				break
			}
			d.Current = m.installedDefault(filepath.Join(dir, "applications", "mimeinfo.cache"), "[MIME Cache]", r.mimes[0])
		}
		out = append(out, d)
	}
	return out
}

// SetDefault : l'application id ouvre désormais tous les types de la catégorie.
func (m *Module) SetDefault(roleID, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.refresh()
	var r *role
	for i := range roles {
		if roles[i].id == roleID {
			r = &roles[i]
		}
	}
	a, ok := m.apps[id]
	if r == nil || !ok || !handles(a, *r) {
		return api.ErrBadRequest
	}
	path := filepath.Join(m.ConfigHome, "mimeapps.list")
	b, _ := os.ReadFile(path)
	set := map[string]string{}
	for _, mime := range r.mimes {
		set[mime] = id + ".desktop;"
	}
	if err := os.MkdirAll(m.ConfigHome, 0o755); err != nil {
		return err
	}
	// Le fichier propre au bureau (crazyfox-mimeapps.list) passe avant mimeapps.list : on y retire ces types.
	own := filepath.Join(m.ConfigHome, strings.ToLower(m.desktop)+"-mimeapps.list")
	if ob, err := os.ReadFile(own); err == nil {
		unset := map[string]string{}
		for _, mime := range r.mimes {
			unset[mime] = ""
		}
		if err := osutil.WriteFile(own, []byte(setDefaults(string(ob), unset)), 0o644); err != nil {
			return err
		}
	}
	if err := osutil.WriteFile(path, []byte(setDefaults(string(b), set)), 0o644); err != nil {
		return api.NewError(http.StatusInternalServerError, "internal")
	}
	return nil
}

// handles : l'application déclare ouvrir au moins un type de la catégorie (le navigateur : http ou HTML).
func handles(a App, r role) bool {
	for _, mime := range a.mimes {
		for _, want := range r.mimes {
			if mime == want {
				return true
			}
		}
	}
	return false
}

// mimeappsFiles : fichiers dans l'ordre de priorité XDG (bureau d'abord, puis général ; utilisateur, puis système).
func (m *Module) mimeappsFiles() []string {
	desk := strings.ToLower(m.desktop) + "-mimeapps.list"
	var out []string
	for _, d := range append([]string{m.ConfigHome}, m.configDirs...) {
		out = append(out, filepath.Join(d, desk), filepath.Join(d, "mimeapps.list"))
	}
	for _, d := range m.dirs {
		out = append(out, filepath.Join(d, "applications", desk), filepath.Join(d, "applications", "mimeapps.list"))
	}
	return out
}

// installedDefault : première application installée indiquée pour mime dans la section donnée.
func (m *Module) installedDefault(path, want, mime string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	section := ""
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			section = line
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || section != want || strings.TrimSpace(k) != mime {
			continue
		}
		for _, d := range strings.Split(v, ";") {
			if id := strings.TrimSuffix(strings.TrimSpace(d), ".desktop"); id != "" {
				if _, ok := m.apps[id]; ok {
					return id
				}
			}
		}
	}
	return ""
}

// setDefaults réécrit [Default Applications] (valeur vide : clé retirée) en gardant le reste du fichier.
func setDefaults(content string, set map[string]string) string {
	lines := strings.Split(strings.TrimRight(content, "\n"), "\n")
	if content == "" {
		lines = nil
	}
	var out []string
	done := map[string]bool{}
	in, found := false, false
	flush := func() {
		keys := make([]string, 0, len(set))
		for k := range set {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if !done[k] && set[k] != "" {
				out = append(out, k+"="+set[k])
			}
			done[k] = true
		}
	}
	for _, line := range lines {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "[") {
			if in {
				flush()
			}
			in = t == "[Default Applications]"
			found = found || in
		} else if in {
			if k, _, ok := strings.Cut(t, "="); ok {
				if v, mine := set[strings.TrimSpace(k)]; mine {
					if !done[strings.TrimSpace(k)] && v != "" {
						out = append(out, strings.TrimSpace(k)+"="+v)
					}
					done[strings.TrimSpace(k)] = true
					continue
				}
			}
		}
		out = append(out, line)
	}
	if in {
		flush()
	}
	if !found {
		has := false
		for _, v := range set {
			has = has || v != ""
		}
		if has {
			if len(out) > 0 {
				out = append(out, "")
			}
			out = append(out, "[Default Applications]")
			flush()
		}
	}
	if len(out) == 0 {
		return ""
	}
	return strings.Join(out, "\n") + "\n"
}
