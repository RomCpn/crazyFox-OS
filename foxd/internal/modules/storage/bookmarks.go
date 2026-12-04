package storage

import (
	"bytes"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"crazyfox/foxd/internal/osutil"
	"crazyfox/foxd/internal/xdg"
)

// Dossiers ajoutés aux emplacements de Thunar (panneau de gauche), dans cet ordre : clés de user-dirs.dirs.
// Pas « Public » : ce dossier sert au partage sur le réseau (outils de GNOME), que CrazyFox n'a pas ; il
// laissait croire à un dossier commun aux comptes.
var bookmarkDirs = []string{"XDG_DOWNLOAD_DIR", "XDG_DOCUMENTS_DIR"}

// bookmarksVersion : contenu de la marque. 2 (0.2.28) : Public retiré, Téléchargements avant Documents ;
// 3 (0.2.28) : dossier commun « Partagé ».
const bookmarksVersion = "3"

// SharedDir : dossier commun à tous les comptes (crazyfox-tmpfiles.conf), en signet nommé dans la langue.
var SharedDir = "/home/Partage"

var sharedLabel = map[string]string{"fr": "Partagé", "en": "Shared"}

// UserDir : dossier XDG de l'utilisateur (XDG_DOCUMENTS_DIR…), vide s'il n'est pas défini.
func UserDir(configHome, home, key string) string { return userDirs(configHome, home)[key] }

// userDirs : voir xdg.UserDirs.
func userDirs(configHome, home string) map[string]string { return xdg.UserDirs(configHome, home) }

// EnsureBookmarks ajoute Téléchargements, Documents (noms dans la langue du compte) et le dossier commun
// « Partagé » aux signets GTK (~/.config/gtk-3.0/bookmarks), que Thunar montre dans ses emplacements. Une
// seule fois par compte (marque dans ~/.config/crazyfox) : un signet retiré par l'utilisateur ne revient
// pas. Comptes créés avant la 0.2.28 : Public retiré, Téléchargements avant Documents, Partagé ajouté.
func EnsureBookmarks(configHome, home, lang string) error {
	mark := filepath.Join(configHome, "crazyfox", "bookmarks-added")
	if b, err := os.ReadFile(mark); err == nil {
		v := strings.TrimSpace(string(b))
		if v == bookmarksVersion {
			return nil
		}
		if v == "" { // marque d'avant la 0.2.28
			if err := migrateBookmarks(configHome, home); err != nil {
				return err
			}
		}
		if err := addShared(configHome, lang); err != nil {
			return err
		}
		return os.WriteFile(mark, []byte(bookmarksVersion+"\n"), 0o644)
	}
	dirs := userDirs(configHome, home)
	if dirs == nil {
		return nil // dossiers pas encore créés : au prochain démarrage
	}
	path := filepath.Join(configHome, "gtk-3.0", "bookmarks")
	old, _ := os.ReadFile(path)
	have := map[string]bool{}
	for _, l := range strings.Split(string(old), "\n") {
		if uri, _, _ := strings.Cut(l, " "); uri != "" {
			have[uri] = true
		}
	}
	var add bytes.Buffer
	for _, k := range bookmarkDirs {
		d, ok := dirs[k]
		if !ok {
			continue
		}
		if err := os.MkdirAll(d, 0o755); err != nil {
			continue
		}
		uri := (&url.URL{Scheme: "file", Path: d}).String()
		if !have[uri] {
			add.WriteString(uri + "\n")
		}
	}
	if add.Len() > 0 {
		if len(old) > 0 && !bytes.HasSuffix(old, []byte("\n")) {
			old = append(old, '\n')
		}
		if err := osutil.WriteFile(path, append(old, add.Bytes()...), 0o644); err != nil {
			return err
		}
	}
	if err := addShared(configHome, lang); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(mark), 0o755); err != nil {
		return err
	}
	return os.WriteFile(mark, []byte(bookmarksVersion+"\n"), 0o644)
}

// addShared : signet du dossier commun (s'il existe), à la fin des signets.
func addShared(configHome, lang string) error {
	if st, err := os.Stat(SharedDir); err != nil || !st.IsDir() {
		return nil
	}
	label := sharedLabel[lang]
	if label == "" {
		label = sharedLabel["fr"]
	}
	uri := (&url.URL{Scheme: "file", Path: SharedDir}).String()
	path := filepath.Join(configHome, "gtk-3.0", "bookmarks")
	old, _ := os.ReadFile(path)
	for _, l := range strings.Split(string(old), "\n") {
		if u, _, _ := strings.Cut(l, " "); u == uri {
			return nil
		}
	}
	if len(old) > 0 && !bytes.HasSuffix(old, []byte("\n")) {
		old = append(old, '\n')
	}
	return osutil.WriteFile(path, append(old, []byte(uri+" "+label+"\n")...), 0o644)
}

// migrateBookmarks : signets ajoutés par CrazyFox avant la 0.2.28 (Documents, Public, Téléchargements) :
// Public retiré ; si seuls Documents et Téléchargements restent, Téléchargements passe en premier. Les
// signets de l'utilisateur ne bougent pas.
func migrateBookmarks(configHome, home string) error {
	dirs := userDirs(configHome, home)
	if dirs == nil {
		return nil
	}
	uri := func(k string) string { return (&url.URL{Scheme: "file", Path: dirs[k]}).String() }
	path := filepath.Join(configHome, "gtk-3.0", "bookmarks")
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var lines []string
	for _, l := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
		if l != "" && (dirs["XDG_PUBLICSHARE_DIR"] == "" || l != uri("XDG_PUBLICSHARE_DIR")) {
			lines = append(lines, l)
		}
	}
	if len(lines) == 2 && lines[0] == uri("XDG_DOCUMENTS_DIR") && lines[1] == uri("XDG_DOWNLOAD_DIR") {
		lines[0], lines[1] = lines[1], lines[0]
	}
	out := strings.Join(lines, "\n")
	if out != "" {
		out += "\n"
	}
	if out == string(b) {
		return nil
	}
	return osutil.WriteFile(path, []byte(out), 0o644)
}
