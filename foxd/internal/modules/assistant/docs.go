package assistant

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"
)

// Source « Mes documents » (cochée à la demande, jamais d'office) : recherche des mots de la question dans
// les documents de l'utilisateur (Documents, Bureau, dossier Partagé), sans index ni base : les fichiers
// sont lus au moment de la question, dans des limites de nombre, de taille et de temps. Rien ne sort de
// l'ordinateur. Formats : texte (.txt, .md, .csv…), OpenDocument (.odt, .ods, .odp), Word (.docx), PDF si
// pdftotext (poppler-utils) est installé.

// Documents : dossiers où chercher.
type Documents struct {
	Dirs []string
}

const (
	docMaxFiles = 3000
	docMaxSize  = 20 << 20 // fichiers plus gros ignorés
	docBudget   = 6 * time.Second
	docExcerpt  = 1500 // caractères gardés autour des mots trouvés
)

var docText = map[string]bool{".txt": true, ".md": true, ".csv": true, ".log": true, ".html": true, ".htm": true, ".json": true, ".xml": true, ".srt": true}

var tagRe = regexp.MustCompile(`<[^>]+>`)

// Search : les n documents qui contiennent le plus de mots de la question, avec un extrait.
func (d Documents) Search(ctx context.Context, keywords string, n int) []Source {
	words := fold(keywords)
	terms := strings.Fields(words)
	if len(terms) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, docBudget)
	defer cancel()
	type hit struct {
		path, text string
		score      int
	}
	var hits []hit
	seen := 0
	for _, root := range d.Dirs {
		_ = filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
			if ctx.Err() != nil || seen >= docMaxFiles {
				return filepath.SkipAll
			}
			if err != nil {
				return nil
			}
			if strings.HasPrefix(e.Name(), ".") && p != root {
				if e.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			// Fichiers ordinaires seulement : un lien (vers /dev/zero) ou un tube nommé déposé dans Partagé par
			// un autre compte bloquerait la recherche ou remplirait la mémoire.
			if !e.Type().IsRegular() {
				return nil
			}
			if !indexed(p) {
				return nil
			}
			if info, err := e.Info(); err != nil || info.Size() > docMaxSize {
				return nil
			}
			seen++
			text := extract(ctx, p, strings.ToLower(filepath.Ext(p)))
			if text == "" {
				return nil
			}
			ft := fold(text) + " " + fold(filepath.Base(p))
			score := 0
			for _, t := range terms {
				if c := strings.Count(ft, t); c > 0 {
					score += 10 + min(c, 10) // chaque mot présent compte plus que ses répétitions
				}
			}
			if score > 0 {
				hits = append(hits, hit{p, text, score})
			}
			return nil
		})
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	var out []Source
	for _, h := range hits[:min(n, len(hits))] {
		rel := h.path
		for _, root := range d.Dirs {
			if r, err := filepath.Rel(filepath.Dir(root), h.path); err == nil && !strings.HasPrefix(r, "..") {
				rel = r
				break
			}
		}
		out = append(out, Source{Kind: "doc", Title: filepath.Base(h.path), From: filepath.Dir(rel), URL: h.path, Text: excerpt(h.text, terms)})
	}
	return out
}

// indexed : document d'un format lu par la recherche.
func indexed(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return docText[ext] || ext == ".odt" || ext == ".ods" || ext == ".odp" || ext == ".docx" || ext == ".pdf"
}

// Allowed : le fichier est un document de l'un des dossiers fouillés (pour l'ouvrir depuis une réponse) :
// format lu par la recherche, fichier ordinaire et non un lien, ni caché. Jamais un lanceur (.desktop), un
// script ou un lien déposé par un autre compte dans Partagé, que l'ouverture exécuterait.
func (d Documents) Allowed(path string) bool {
	path = filepath.Clean(path)
	if !filepath.IsAbs(path) || !indexed(path) {
		return false
	}
	if fi, err := os.Lstat(path); err != nil || !fi.Mode().IsRegular() {
		return false
	}
	for _, root := range d.Dirs {
		r, err := filepath.Rel(root, path)
		if err != nil || strings.HasPrefix(r, "..") || r == "." {
			continue
		}
		hidden := false
		for _, part := range strings.Split(r, string(os.PathSeparator)) {
			hidden = hidden || strings.HasPrefix(part, ".")
		}
		// Chemin réel toujours sous la racine (un lien « Partagé/x -> /etc » donnerait un chemin
		// lexicalement dedans) ; la racine elle-même peut être un lien (Documents sur un autre disque).
		realDir, err1 := filepath.EvalSymlinks(filepath.Dir(path))
		realRoot, err2 := filepath.EvalSymlinks(root)
		if rr, err := filepath.Rel(realRoot, realDir); !hidden && err1 == nil && err2 == nil && err == nil && !strings.HasPrefix(rr, "..") {
			return true
		}
	}
	return false
}

// sansAccent : lettres accentuées courantes ramenées à leur lettre de base, une pour une (les positions
// restent alignées entre le texte et sa forme repliée).
var sansAccent = strings.NewReplacer("à", "a", "â", "a", "ä", "a", "á", "a", "ã", "a", "é", "e", "è", "e", "ê", "e", "ë", "e",
	"î", "i", "ï", "i", "í", "i", "ô", "o", "ö", "o", "ó", "o", "õ", "o", "ù", "u", "û", "u", "ü", "u", "ú", "u", "ç", "c", "ñ", "n", "ÿ", "y")

// fold : minuscules sans accents (« Réunion » et « reunion » se trouvent l'un l'autre).
func fold(s string) string { return sansAccent.Replace(strings.ToLower(s)) }

// excerpt : passage d'environ 1 500 caractères autour du premier mot trouvé.
func excerpt(text string, terms []string) string {
	text = strings.Join(strings.Fields(text), " ")
	r := []rune(text)
	f := []rune(fold(text))
	at := -1
	for _, t := range terms {
		if i := strings.Index(string(f), t); i >= 0 {
			at = len([]rune(string(f)[:i]))
			break
		}
	}
	start := max(0, at-docExcerpt/3)
	end := min(len(r), start+docExcerpt)
	if len(f) != len(r) { // lettre dont la minuscule change de longueur (rare) : début du texte
		start, end = 0, min(len(r), docExcerpt)
	}
	return string(r[start:end])
}

// extract : texte d'un document (vide si illisible).
func extract(ctx context.Context, path, ext string) string {
	switch {
	case docText[ext]:
		b, err := readLimited(path)
		if err != nil {
			return ""
		}
		if ext == ".html" || ext == ".htm" || ext == ".xml" {
			return tagRe.ReplaceAllString(string(b), " ")
		}
		return string(b)
	case ext == ".odt" || ext == ".ods" || ext == ".odp":
		return zipXML(path, "content.xml")
	case ext == ".docx":
		return zipXML(path, "word/document.xml")
	case ext == ".pdf":
		if _, err := exec.LookPath("pdftotext"); err != nil {
			return ""
		}
		cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		out, _ := exec.CommandContext(cctx, "pdftotext", "-l", "30", "-q", path, "-").Output()
		return string(out)
	}
	return ""
}

// readLimited : contenu d'un fichier ordinaire, sans suivre de lien ni bloquer sur un tube, docMaxSize au plus.
func readLimited(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return nil, os.ErrInvalid
	}
	return io.ReadAll(io.LimitReader(f, docMaxSize))
}

// zipXML : texte d'un fichier XML d'une archive (OpenDocument, Word), balises retirées.
func zipXML(path, name string) string {
	z, err := zip.OpenReader(path)
	if err != nil {
		return ""
	}
	defer z.Close()
	for _, f := range z.File {
		if f.Name != name {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return ""
		}
		defer rc.Close()
		b, _ := io.ReadAll(io.LimitReader(rc, 8<<20))
		// Fin de paragraphe et de cellule : un espace, sinon les mots se collent.
		b = bytes.ReplaceAll(b, []byte("</"), []byte(" </"))
		return tagRe.ReplaceAllString(string(b), "")
	}
	return ""
}

// UserDocuments : dossiers fouillés pour la source « Mes documents » : Documents et Bureau (noms de
// user-dirs.dirs, donnés par userDir) et le dossier Partagé.
func UserDocuments(userDir func(key string) string, shared string) Documents {
	var dirs []string
	for _, k := range []string{"XDG_DOCUMENTS_DIR", "XDG_DESKTOP_DIR"} {
		if d := userDir(k); d != "" {
			dirs = append(dirs, d)
		}
	}
	return Documents{Dirs: append(dirs, shared)}
}

// DemoDocuments : simulation : dossier de démonstration, avec deux documents.
func DemoDocuments(dir string) Documents {
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, "Réunion du conseil.txt"), []byte("Réunion du conseil du 12 octobre : le budget de la fête du quartier est voté (450 €). Prochaine réunion le 9 novembre à 18 h, salle des fêtes."), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "Recette du gâteau.txt"), []byte("Gâteau au yaourt : 1 pot de yaourt, 2 pots de sucre, 3 pots de farine, 3 œufs, un demi-pot d'huile. 35 minutes à 180 °C."), 0o644)
	return Documents{Dirs: []string{dir}}
}
