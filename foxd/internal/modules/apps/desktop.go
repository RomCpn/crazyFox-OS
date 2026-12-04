// Package apps : applications installées (fichiers .desktop XDG), icônes et lancement.
package apps

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

type App struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	GenericName string   `json:"generic_name,omitempty"`
	Comment     string   `json:"comment,omitempty"`
	Keywords    []string `json:"keywords,omitempty"`
	Categories  []string `json:"categories,omitempty"`
	WMClass     string   `json:"wm_class,omitempty"`
	HasIcon     bool     `json:"has_icon"`

	exec     string
	mimes    []string // types de fichiers ouverts (MimeType)
	terminal bool
	icon     string
	path     string
}

// entry lit la section [Desktop Entry] ; les clés localisées sont gardées telles quelles (Name[fr]).
func parseFile(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	kv := map[string]string{}
	in := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] == '#' {
			continue
		}
		if line[0] == '[' {
			in = line == "[Desktop Entry]"
			continue
		}
		if !in {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			kv[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return kv, sc.Err()
}

// localized renvoie Key[fr_FR], Key[fr] ou Key, dans cet ordre.
func localized(kv map[string]string, key, locale string) string {
	if locale != "" {
		if v, ok := kv[key+"["+locale+"]"]; ok {
			return v
		}
		if base, _, ok := strings.Cut(locale, "_"); ok {
			if v, ok := kv[key+"["+base+"]"]; ok {
				return v
			}
		}
	}
	return kv[key]
}

func list(v string) []string {
	var out []string
	for _, s := range strings.Split(v, ";") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// toApp applique les règles de visibilité de la spécification XDG.
func toApp(id, path string, kv map[string]string, locale, desktop string) (App, bool) {
	if kv["Type"] != "Application" || kv["NoDisplay"] == "true" || kv["Hidden"] == "true" || kv["Exec"] == "" {
		return App{}, false
	}
	if only := list(kv["OnlyShowIn"]); len(only) > 0 && !contains(only, desktop) {
		return App{}, false
	}
	if contains(list(kv["NotShowIn"]), desktop) {
		return App{}, false
	}
	if try := kv["TryExec"]; try != "" && !inPath(try) {
		return App{}, false
	}
	return App{
		ID:          id,
		Name:        localized(kv, "Name", locale),
		GenericName: localized(kv, "GenericName", locale),
		Comment:     localized(kv, "Comment", locale),
		Keywords:    list(localized(kv, "Keywords", locale)),
		Categories:  list(kv["Categories"]),
		WMClass:     kv["StartupWMClass"],
		exec:        kv["Exec"],
		mimes:       list(kv["MimeType"]),
		terminal:    kv["Terminal"] == "true",
		icon:        kv["Icon"],
		path:        path,
	}, true
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

func inPath(cmd string) bool {
	if filepath.IsAbs(cmd) {
		_, err := os.Stat(cmd)
		return err == nil
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if st, err := os.Stat(filepath.Join(dir, cmd)); err == nil && !st.IsDir() {
			return true
		}
	}
	return false
}

// splitExec découpe la ligne Exec (guillemets et échappements de la spécification)
// et retire les codes de champ (%f, %U…) : on lance toujours sans fichier.
func splitExec(execLine string) []string {
	var args []string
	var cur strings.Builder
	inQuote, escaped, has := false, false, false
	for _, r := range execLine {
		switch {
		case escaped:
			cur.WriteRune(r)
			escaped = false
		case inQuote && r == '\\':
			escaped = true
		case r == '"':
			inQuote = !inQuote
			has = true
		case !inQuote && (r == ' ' || r == '\t'):
			if cur.Len() > 0 || has {
				args = append(args, cur.String())
				cur.Reset()
				has = false
			}
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 || has {
		args = append(args, cur.String())
	}
	out := args[:0]
	for _, a := range args {
		if len(a) == 2 && a[0] == '%' {
			continue // %f %F %u %U %i %c %k…
		}
		out = append(out, strings.ReplaceAll(a, "%%", "%"))
	}
	return out
}
