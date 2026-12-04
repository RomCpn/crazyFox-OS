package copytorrents

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/osutil"
)

// Clients torrent de la logithèque : exécutable, nom du processus (/proc/<pid>/comm, 15 caractères).
var clientDefs = []struct{ id, name, exe, comm string }{
	{"qbittorrent", "qBittorrent", "qbittorrent", "qbittorrent"},
	{"transmission", "Transmission", "transmission-gtk", "transmission-gt"},
}

// incompleteDir : téléchargements en cours, à côté du dossier copié (et non dedans) : seuls les torrents
// terminés y arrivent, déplacés par le client à la fin.
func incompleteDir(src string) string {
	return filepath.Join(filepath.Dir(src), ".torrents-en-cours")
}

func (m *Module) clients(c Config) []Client {
	var out []Client
	for _, d := range clientDefs {
		if !inPath(d.exe) && !m.mock {
			continue
		}
		cl := Client{ID: d.id, Name: d.name, Running: running(d.comm)}
		switch d.id {
		case "qbittorrent":
			cl.Set = qbtValue(m.qbtConf(), "BitTorrent", `Session\DefaultSavePath`) == c.Source
		case "transmission":
			s := readJSON(m.trConf())
			cl.Set = s["download-dir"] == c.Source
		}
		out = append(out, cl)
	}
	return out
}

func (m *Module) qbtConf() string {
	return filepath.Join(m.p.ConfigHome, "qBittorrent", "qBittorrent.conf")
}

func (m *Module) trConf() string {
	return filepath.Join(m.p.ConfigHome, "transmission", "settings.json")
}

// running : un processus de ce nom tourne pour l'utilisateur.
func running(comm string) bool {
	entries, _ := os.ReadDir("/proc")
	uid := os.Getuid()
	for _, e := range entries {
		if e.Name()[0] < '0' || e.Name()[0] > '9' {
			continue
		}
		fi, err := os.Stat("/proc/" + e.Name())
		if err != nil {
			continue
		}
		if st, ok := fi.Sys().(*syscall.Stat_t); err != nil || !ok || int(st.Uid) != uid {
			continue
		}
		if b, err := os.ReadFile("/proc/" + e.Name() + "/comm"); err == nil && strings.TrimSpace(string(b)) == comm {
			return true
		}
	}
	return false
}

// setupClient règle le client sur le dossier choisi : téléchargements terminés dans Source, en cours à
// côté, et, si la copie automatique est cochée, ce programme à la fin de chaque torrent. Le client doit
// être fermé : il réécrit ses réglages en quittant.
func (m *Module) setupClient(id string) error {
	m.mu.Lock()
	c := m.cfg
	m.mu.Unlock()
	for _, d := range clientDefs {
		if d.id != id {
			continue
		}
		if running(d.comm) {
			return api.NewError(http.StatusConflict, "ct_client_running")
		}
		if err := os.MkdirAll(c.Source, 0o755); err != nil {
			return err
		}
		var err error
		if id == "qbittorrent" {
			err = SetupQBittorrent(m.qbtConf(), c, m.p.Hook)
		} else {
			err = SetupTransmission(m.trConf(), c, m.p.Hook)
		}
		if err != nil {
			return err
		}
		m.publish()
		return nil
	}
	return api.NewError(http.StatusNotFound, "not_found")
}

// SetupQBittorrent écrit les réglages dans qBittorrent.conf (format QSettings), sans toucher au reste.
func SetupQBittorrent(path string, c Config, hook string) error {
	b, _ := os.ReadFile(path)
	ini := string(b)
	ini = setQt(ini, "BitTorrent", `Session\DefaultSavePath`, c.Source)
	ini = setQt(ini, "BitTorrent", `Session\TempPathEnabled`, "true")
	ini = setQt(ini, "BitTorrent", `Session\TempPath`, incompleteDir(c.Source))
	ini = setQt(ini, "BitTorrent", `Session\AddExtensionToIncompleteFiles`, "true")
	switch {
	case c.Auto:
		ini = setQt(ini, "AutoRun", "enabled", "true")
		ini = setQt(ini, "AutoRun", "program", hook)
	case qbtValue(ini, "AutoRun", "program") == hook: // le nôtre seulement
		ini = setQt(ini, "AutoRun", "enabled", "false")
	}
	return osutil.WriteFile(path, []byte(ini), 0o644)
}

// qtQuote : valeur QSettings ; entre guillemets si elle contient une virgule (sinon lue comme une liste).
func qtQuote(v string) string {
	if strings.ContainsAny(v, `,;"\`) || strings.TrimSpace(v) != v {
		return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(v) + `"`
	}
	return v
}

func qtUnquote(v string) string {
	if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
		return strings.NewReplacer(`\\`, `\`, `\"`, `"`).Replace(v[1 : len(v)-1])
	}
	return v
}

// qbtValue : valeur d'une clé du fichier (contenu ou chemin).
func qbtValue(iniOrPath, section, key string) string {
	ini := iniOrPath
	if !strings.Contains(ini, "\n") {
		b, _ := os.ReadFile(ini)
		ini = string(b)
	}
	cur := ""
	for _, l := range strings.Split(ini, "\n") {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
			cur = t[1 : len(t)-1]
			continue
		}
		if k, v, ok := strings.Cut(t, "="); ok && cur == section && k == key {
			return qtUnquote(v)
		}
	}
	return ""
}

// setQt remplace ou ajoute key=value dans [section] (créée à la fin si absente).
func setQt(ini, section, key, value string) string {
	lines := strings.Split(strings.TrimRight(ini, "\n"), "\n")
	if ini == "" {
		lines = nil
	}
	line := key + "=" + qtQuote(value)
	cur, end := "", -1
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
			cur = t[1 : len(t)-1]
			if cur == section {
				end = i
			}
			continue
		}
		if cur != section {
			continue
		}
		if t != "" {
			end = i
		}
		if k, _, ok := strings.Cut(t, "="); ok && k == key {
			lines[i] = line
			return strings.Join(lines, "\n") + "\n"
		}
	}
	if end < 0 {
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, "["+section+"]", line)
		return strings.Join(lines, "\n") + "\n"
	}
	lines = append(lines[:end+1], append([]string{line}, lines[end+1:]...)...)
	return strings.Join(lines, "\n") + "\n"
}

func readJSON(path string) map[string]any {
	s := map[string]any{}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	return s
}

// SetupTransmission écrit les réglages dans settings.json de transmission-gtk, sans toucher au reste.
func SetupTransmission(path string, c Config, hook string) error {
	s := readJSON(path)
	s["download-dir"] = c.Source
	s["incomplete-dir"] = incompleteDir(c.Source)
	s["incomplete-dir-enabled"] = true
	s["rename-partial-files"] = true // .part tant que le fichier n'est pas terminé
	switch {
	case c.Auto:
		s["script-torrent-done-enabled"] = true
		s["script-torrent-done-filename"] = hook
	case s["script-torrent-done-filename"] == hook:
		s["script-torrent-done-enabled"] = false
	}
	b, err := json.MarshalIndent(s, "", "    ")
	if err != nil {
		return err
	}
	return osutil.WriteFile(path, append(b, '\n'), 0o644)
}
