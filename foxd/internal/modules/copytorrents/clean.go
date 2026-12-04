package copytorrents

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"crazyfox/foxd/internal/api"
)

// Rule : remplacement choisi par l'utilisateur dans les noms à l'arrivée (texte exact).
type Rule struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Étiquette de site : bloc entre crochets qui contient un nom de domaine, ajouté par le site d'où vient
// le torrent (« [ www.site.com ] Nom.du.film.mkv »). Liste de domaines fermée : « [FRENCH.HDTV] » n'en est
// pas une.
var (
	tagRe     = regexp.MustCompile(`\[[^\[\]]*\]`)
	siteRe    = regexp.MustCompile(`(?i)\b(?:www\.[a-z0-9-]+(?:\.[a-z0-9-]+)*|[a-z0-9-]+(?:\.[a-z0-9-]+)*\.(?:com|net|org|info|biz|io|co|cc|to|tv|me|fr|be|ch|ca|eu|uk|de|nl|ru|se|nu|ws|la|li|lol|top|xyz|site|online|club|vip|pro|live|link|world|zone|one|cam|pw|ac|sx|mx|si|bz|ph|lu|mn|ag|fm|gg|ninja|win|bid|stream|watch|tech|space|website|fun|icu|today))\b`)
	spacesRe  = regexp.MustCompile(`\s{2,}`)
	dotsRe    = regexp.MustCompile(`\.\s+\.`)
	dotSepRe  = regexp.MustCompile(`\.\s+([-_])`)                             // « x264.[site]-French » : « x264-French »
	extRe     = regexp.MustCompile(`[\s._-]*\s[\s._-]*(\.[A-Za-z0-9]{1,5})$`) // « Nom - .mkv » : « Nom.mkv »
	onlyExtRe = regexp.MustCompile(`^\.*(\.[A-Za-z0-9]{1,5})?$`)
)

func siteTag(tag string) bool { return siteRe.MatchString(tag) }

// cleanName : nom à l'arrivée d'un fichier ou d'un dossier. Remplacements de l'utilisateur, puis étiquettes
// de site retirées (sauf celles gardées), puis espaces et séparateurs laissés autour. Un nom qui deviendrait
// vide ou caché reste tel quel.
func cleanName(name string, c Config) string {
	out := name
	for _, r := range c.Rules {
		if r.From != "" {
			out = strings.ReplaceAll(out, r.From, r.To)
		}
	}
	out = tagRe.ReplaceAllStringFunc(out, func(tag string) string {
		if siteTag(tag) && !slices.Contains(c.Keep, tag) {
			return " "
		}
		return tag
	})
	if out == name {
		return name
	}
	out = spacesRe.ReplaceAllString(out, " ")
	out = dotsRe.ReplaceAllString(out, ".")
	out = dotSepRe.ReplaceAllString(out, "$1")
	out = extRe.ReplaceAllString(out, "$1")
	out = strings.TrimRight(strings.Trim(out, " -_"), ". ") // « Film.[site] » : « Film »
	if onlyExtRe.MatchString(out) {                         // plus qu'une extension
		return name
	}
	out = strings.TrimLeft(out, ".")
	if out == "" {
		return name
	}
	return out
}

// CleanPath : chemin relatif à l'arrivée, chaque niveau nettoyé (dossier d'une série compris).
func CleanPath(rel string, c Config) string {
	parts := strings.Split(rel, "/")
	for i, p := range parts {
		parts[i] = cleanName(p, c)
	}
	return strings.Join(parts, "/")
}

// Tags : étiquettes de site trouvées dans ces chemins, gardées comprises (la fenêtre des remplacements).
func Tags(paths []string) []string {
	seen := map[string]bool{}
	for _, p := range paths {
		for _, tag := range tagRe.FindAllString(p, -1) {
			if siteTag(tag) {
				seen[tag] = true
			}
		}
	}
	out := make([]string, 0, len(seen))
	for t := range seen {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

// validNames : remplacements et étiquettes gardées sans « / » (un nom resterait un seul niveau) ni saut de
// ligne, en nombre et longueur raisonnables.
func validNames(c Config) error {
	bad := api.NewError(http.StatusBadRequest, "ct_bad_rule")
	ok := func(s string) bool { return len(s) <= 200 && !strings.ContainsAny(s, "/\n\r\x00") }
	if len(c.Rules) > 100 || len(c.Keep) > 200 {
		return bad
	}
	for _, r := range c.Rules {
		if r.From == "" || !ok(r.From) || !ok(r.To) {
			return bad
		}
	}
	for _, k := range c.Keep {
		if !ok(k) {
			return bad
		}
	}
	return nil
}

// stage : dossier caché dans le dossier des torrents où chaque fichier envoyé apparaît sous son nom à
// l'arrivée. Lien physique : aucune donnée copiée, et le fichier d'origine garde son nom (le client torrent
// continue de le partager). Sur un autre système de fichiers, lien symbolique, suivi par rsync (-L).
type stage struct {
	dir     string
	symlink bool
	orig    map[string]string // chemin à l'arrivée : chemin d'origine
}

const stagePrefix = ".crazyfox-envoi-"

func newStage(src string) (*stage, error) {
	dir, err := os.MkdirTemp(src, stagePrefix)
	if err != nil {
		return nil, err
	}
	return &stage{dir: dir, orig: map[string]string{}}, nil
}

func (s *stage) add(src, rel, dest string) error {
	to := filepath.Join(s.dir, dest)
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	from := filepath.Join(src, rel)
	if err := os.Link(from, to); err != nil {
		if err := os.Symlink(from, to); err != nil {
			return err
		}
		s.symlink = true
	}
	s.orig[dest] = rel
	return nil
}

func (s *stage) args() []string {
	if s.symlink {
		return []string{"-L"}
	}
	return nil
}

func (s *stage) root() string { return s.dir + "/" }

// remove : le dossier et ses liens, jamais les fichiers d'origine.
func (s *stage) remove() { _ = os.RemoveAll(s.dir) }

// removeStages : dossiers d'envoi laissés par un arrêt brutal de foxd.
func removeStages(src string) {
	old, _ := filepath.Glob(filepath.Join(src, stagePrefix+"*"))
	for _, d := range old {
		_ = os.RemoveAll(d)
	}
}
