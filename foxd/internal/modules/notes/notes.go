// Package notes : les notes de l'outil Notes, rangées en fichiers texte dans Documents/Notes (et non dans
// la mémoire du navigateur) : visibles dans Thunar, ouvertes par Mousepad, emportées par la sauvegarde USB,
// trouvées par l'assistant (« Mes documents »). Le nom du fichier suit le titre (première ligne). Rien ne
// tourne au repos : le dossier est lu à l'ouverture de l'outil, chaque fichier écrit après une pause de frappe.
package notes

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/bus"
	"crazyfox/foxd/internal/osutil"
	"crazyfox/foxd/internal/xdg"
)

const (
	maxNote  = 1 << 20 // 1 Mo de texte par note
	maxNotes = 2000    // fichiers lus au plus
	titleMax = 60      // caractères du titre gardés dans le nom de fichier
)

// Note : une note (ID : nom du fichier, qui change avec le titre ; Modified : date du fichier en ms, sert
// aussi à reconnaître un fichier modifié ailleurs).
type Note struct {
	ID       string `json:"id"`
	Text     string `json:"text"`
	Modified int64  `json:"modified"`
	Conflict bool   `json:"conflict,omitempty"` // modifiée ailleurs : enregistrée à côté, sous un autre nom
}

type Module struct {
	mu  sync.Mutex
	dir string
	// Untitled : nom des notes sans titre (« Note », « Note (2) »…), dans la langue de l'utilisateur.
	Untitled func() string
	// OpenDir ouvre le dossier dans le gestionnaire de fichiers (posé par main).
	OpenDir func(dir string) error
	// DataHome : dossier de la corbeille (Trash) ; vide : celui de l'utilisateur (simulation : à part).
	DataHome string
}

// DefaultDir : dossier des notes du compte, Documents/Notes (dossier Documents de user-dirs.dirs, sinon
// ~/Documents).
func DefaultDir(documents, home string) string {
	if documents == "" || documents == home {
		documents = filepath.Join(home, "Documents")
	}
	return filepath.Join(documents, "Notes")
}

// New : notes rangées dans dir (Documents/Notes), créé au premier enregistrement.
func New(dir string) *Module { return &Module{dir: dir, Untitled: func() string { return "Note" }} }

func (m *Module) Name() string                          { return "notes" }
func (m *Module) Start(ctx context.Context, b *bus.Bus) {}

var (
	errMissing  = api.NewError(http.StatusNotFound, "note_missing")
	errTooLarge = api.NewError(http.StatusRequestEntityTooLarge, "note_too_large")
)

// noteExt : fichiers reconnus comme notes (les nouvelles sont en .txt).
func noteExt(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return ext == ".txt" || ext == ".md"
}

// path : fichier d'une note, nom simple seulement (ni chemin, ni fichier caché, ni lien).
func (m *Module) path(id string) (string, error) {
	if id == "" || id != filepath.Base(id) || strings.HasPrefix(id, ".") || !noteExt(id) || !utf8.ValidString(id) {
		return "", api.ErrBadRequest
	}
	p := filepath.Join(m.dir, id)
	if fi, err := os.Lstat(p); err == nil && !fi.Mode().IsRegular() {
		return "", api.ErrBadRequest
	}
	return p, nil
}

func modified(fi os.FileInfo) int64 { return fi.ModTime().UnixMilli() }

// List : toutes les notes du dossier (texte compris : la recherche se fait dans la page).
func (m *Module) List() ([]Note, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	entries, err := os.ReadDir(m.dir)
	if errors.Is(err, os.ErrNotExist) {
		return []Note{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []Note{}
	for _, e := range entries {
		if len(out) >= maxNotes {
			break
		}
		if !e.Type().IsRegular() || strings.HasPrefix(e.Name(), ".") || !noteExt(e.Name()) {
			continue
		}
		fi, err := e.Info()
		if err != nil || fi.Size() > maxNote {
			continue
		}
		b, err := os.ReadFile(filepath.Join(m.dir, e.Name()))
		if err != nil || !utf8.Valid(b) {
			continue
		}
		out = append(out, Note{ID: e.Name(), Text: string(b), Modified: modified(fi)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Modified > out[j].Modified })
	return out, nil
}

var (
	badChars = regexp.MustCompile(`[/\\:*?"<>|\x00-\x1f\x7f]`)
	suffixRe = regexp.MustCompile(`^[0-9]+\)$`)
)

// baseName : nom de fichier tiré du titre (première ligne non vide), sans extension.
func (m *Module) baseName(text string) string {
	title := ""
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			title = line
			break
		}
	}
	title = strings.Join(strings.Fields(badChars.ReplaceAllString(title, " ")), " ")
	title = strings.TrimLeft(title, ".")
	if r := []rune(title); len(r) > titleMax {
		title = strings.TrimSpace(string(r[:titleMax]))
	}
	if title == "" {
		title = m.Untitled()
	}
	return title
}

// fits : name est base.txt ou « base (n).txt » (le nom actuel convient encore, pas de renommage).
func fits(name, base string) bool {
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	if stem == base {
		return true
	}
	rest, ok := strings.CutPrefix(stem, base+" (")
	return ok && suffixRe.MatchString(rest)
}

// freeName : base.txt, ou « base (2).txt »… s'il est pris.
func (m *Module) freeName(base string) string {
	for i := 1; ; i++ {
		name := base + ".txt"
		if i > 1 {
			name = fmt.Sprintf("%s (%d).txt", base, i)
		}
		if _, err := os.Lstat(filepath.Join(m.dir, name)); errors.Is(err, os.ErrNotExist) {
			return name
		}
	}
}

// write : écriture atomique, date du fichier mise à mtime si non nulle (notes importées).
func (m *Module) write(name, text string, mtime time.Time) (Note, error) {
	if err := os.MkdirAll(m.dir, 0o755); err != nil {
		return Note{}, err
	}
	p := filepath.Join(m.dir, name)
	if err := osutil.WriteFile(p, []byte(text), 0o644); err != nil {
		return Note{}, err
	}
	if !mtime.IsZero() {
		_ = os.Chtimes(p, mtime, mtime)
	}
	fi, err := os.Stat(p)
	if err != nil {
		return Note{}, err
	}
	return Note{ID: name, Text: text, Modified: modified(fi)}, nil
}

func checkText(text string) error {
	if len(text) > maxNote {
		return errTooLarge
	}
	if !utf8.ValidString(text) {
		return api.ErrBadRequest
	}
	return nil
}

// Create : nouvelle note, nommée d'après son titre.
func (m *Module) Create(text string) (Note, error) {
	if err := checkText(text); err != nil {
		return Note{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.write(m.freeName(m.baseName(text)), text, time.Time{})
}

// Save : note modifiée. base : date du fichier connue de la page ; si le fichier a changé depuis (Mousepad,
// autre fenêtre), il n'est pas écrasé : la note est enregistrée à côté, sous un autre nom (Conflict). Le
// fichier est renommé quand le titre change ; disparu entre-temps, il est recréé.
func (m *Module) Save(id, text string, base int64) (Note, error) {
	if err := checkText(text); err != nil {
		return Note{}, err
	}
	p, err := m.path(id)
	if err != nil {
		return Note{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	want := m.baseName(text)
	fi, err := os.Stat(p)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return m.write(m.freeName(want), text, time.Time{})
	case err != nil:
		return Note{}, err
	case modified(fi) != base:
		n, err := m.write(m.freeName(want), text, time.Time{})
		n.Conflict = true
		return n, err
	}
	name := id // titre inchangé : même fichier (extension .md gardée pour une note créée ailleurs)
	if !fits(id, want) {
		name = m.freeName(want)
	}
	n, err := m.write(name, text, time.Time{})
	if err == nil && name != id {
		os.Remove(p)
	}
	return n, err
}

// Trash : note mise à la corbeille (spécification freedesktop : récupérable depuis Thunar).
func (m *Module) Trash(id string) error {
	p, err := m.path(id)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, err := os.Lstat(p); err != nil {
		return errMissing
	}
	return trash(p, m.DataHome)
}

// trash : déplacement dans ~/.local/share/Trash (même système de fichiers que le dossier personnel).
func trash(p, data string) error {
	if data == "" {
		data = xdg.DataHome()
	}
	files, info := filepath.Join(data, "Trash", "files"), filepath.Join(data, "Trash", "info")
	if err := os.MkdirAll(files, 0o700); err != nil {
		return err
	}
	if err := os.MkdirAll(info, 0o700); err != nil {
		return err
	}
	base := filepath.Base(p)
	stem, ext := strings.TrimSuffix(base, filepath.Ext(base)), filepath.Ext(base)
	for i := 1; i < 1000; i++ {
		name := base
		if i > 1 {
			name = fmt.Sprintf("%s.%d%s", stem, i, ext)
		}
		f, err := os.OpenFile(filepath.Join(info, name+".trashinfo"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return err
		}
		u := (&url.URL{Path: p}).EscapedPath()
		_, err = fmt.Fprintf(f, "[Trash Info]\nPath=%s\nDeletionDate=%s\n", u, time.Now().Format("2006-01-02T15:04:05"))
		f.Close()
		if err == nil {
			err = os.Rename(p, filepath.Join(files, name))
		}
		if err != nil {
			os.Remove(filepath.Join(info, name+".trashinfo"))
		}
		return err
	}
	return errors.New("corbeille : trop de fichiers du même nom")
}

// Legacy : note de l'ancienne version (mémoire du navigateur), à ranger en fichier.
type Legacy struct {
	Text     string `json:"text"`
	Modified int64  `json:"modified"`
}

// Import : notes de la mémoire du navigateur rangées en fichiers, avec leur date (une fois, à la mise à jour).
func (m *Module) Import(list []Legacy) ([]Note, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Note{}
	for _, l := range list {
		if strings.TrimSpace(l.Text) == "" || checkText(l.Text) != nil {
			continue
		}
		var mtime time.Time
		if l.Modified > 0 {
			mtime = time.UnixMilli(l.Modified)
		}
		n, err := m.write(m.freeName(m.baseName(l.Text)), l.Text, mtime)
		if err != nil {
			return out, err
		}
		out = append(out, n)
	}
	return out, nil
}

func (m *Module) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/notes", func(w http.ResponseWriter, r *http.Request) {
		list, err := m.List()
		if err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, map[string]any{"dir": m.dir, "notes": list})
	})
	mux.HandleFunc("POST /api/notes", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Text string `json:"text"`
		}
		if err := api.DecodeLimit(r, &req, 4*maxNote); err != nil {
			api.Fail(w, err)
			return
		}
		n, err := m.Create(req.Text)
		if err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, n)
	})
	mux.HandleFunc("POST /api/notes/save", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID       string `json:"id"`
			Text     string `json:"text"`
			Modified int64  `json:"modified"`
		}
		if err := api.DecodeLimit(r, &req, 4*maxNote); err != nil {
			api.Fail(w, err)
			return
		}
		n, err := m.Save(req.ID, req.Text, req.Modified)
		if err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, n)
	})
	mux.HandleFunc("POST /api/notes/trash", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID string `json:"id"`
		}
		if err := api.Decode(r, &req); err != nil {
			api.Fail(w, err)
			return
		}
		if err := m.Trash(req.ID); err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, nil)
	})
	mux.HandleFunc("POST /api/notes/import", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Notes []Legacy `json:"notes"`
		}
		if err := api.DecodeLimit(r, &req, 16*maxNote); err != nil {
			api.Fail(w, err)
			return
		}
		list, err := m.Import(req.Notes)
		if err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, list)
	})
	mux.HandleFunc("POST /api/notes/open-folder", func(w http.ResponseWriter, r *http.Request) {
		if err := os.MkdirAll(m.dir, 0o755); err != nil {
			api.Fail(w, err)
			return
		}
		if m.OpenDir != nil {
			if err := m.OpenDir(m.dir); err != nil {
				api.Fail(w, err)
				return
			}
		}
		api.OK(w, nil)
	})
}
