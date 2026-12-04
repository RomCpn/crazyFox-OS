// Package xdg : dossiers standard de l'utilisateur (spécification XDG), au même endroit pour tous les
// modules. Les dossiers personnels (Téléchargements, Documents, Vidéos…) sont lus dans user-dirs.dirs, sans
// lancer xdg-user-dir ; les replis sont les mêmes partout.
package xdg

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

func home() string {
	h, err := os.UserHomeDir()
	if err != nil {
		return os.Getenv("HOME")
	}
	return h
}

func env(name, fallback string) string {
	if d := os.Getenv(name); filepath.IsAbs(d) {
		return d
	}
	return filepath.Join(home(), fallback)
}

// DataHome : ~/.local/share (XDG_DATA_HOME).
func DataHome() string { return env("XDG_DATA_HOME", ".local/share") }

// ConfigHome : ~/.config (XDG_CONFIG_HOME).
func ConfigHome() string { return env("XDG_CONFIG_HOME", ".config") }

// CacheHome : ~/.cache (XDG_CACHE_HOME).
func CacheHome() string { return env("XDG_CACHE_HOME", ".cache") }

// UserDirs lit configHome/user-dirs.dirs (XDG_DOCUMENTS_DIR="$HOME/Documents"…, écrit par
// xdg-user-dirs-update) ; un dossier égal au dossier personnel (dossier non défini) est ignoré.
func UserDirs(configHome, home string) map[string]string {
	f, err := os.Open(filepath.Join(configHome, "user-dirs.dirs"))
	if err != nil {
		return nil
	}
	defer f.Close()
	out := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), "=")
		if !ok || strings.HasPrefix(k, "#") {
			continue
		}
		v = strings.ReplaceAll(strings.Trim(v, `"`), "$HOME", home)
		if filepath.IsAbs(v) && filepath.Clean(v) != filepath.Clean(home) {
			out[k] = v
		}
	}
	return out
}

// UserDir : dossier personnel key (XDG_DOWNLOAD_DIR…) du compte, ou fallback (sous le dossier personnel).
func UserDir(key, fallback string) string {
	h := home()
	if d := UserDirs(ConfigHome(), h)[key]; d != "" {
		return d
	}
	return filepath.Join(h, fallback)
}

// Downloads, Documents, Pictures, Videos : dossiers personnels du compte (noms dans sa langue).
func Downloads() string { return UserDir("XDG_DOWNLOAD_DIR", "Téléchargements") }
func Documents() string { return UserDir("XDG_DOCUMENTS_DIR", "Documents") }
func Pictures() string  { return UserDir("XDG_PICTURES_DIR", "Images") }
func Videos() string    { return UserDir("XDG_VIDEOS_DIR", "Vidéos") }
