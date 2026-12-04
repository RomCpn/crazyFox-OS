package copytorrents

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Vérification des noms du dossier de destination pour Jellyfin. Chaque dossier du premier niveau est une
// bibliothèque : films, séries ou autre (choix de l'utilisateur, deviné d'après le nom). Les corrections
// sûres sont proposées (étiquettes de site et remplacements de l'utilisateur, définition d'image en tête
// du nom, caractères refusés par Windows, sous-titre au nom de sa vidéo quand sa langue est connue) ; le
// reste est seulement signalé. Les doubles espaces et autres détails sans effet sur Jellyfin sont laissés.

// Genres de bibliothèque.
const (
	KindMovies = "movies"
	KindShows  = "shows"
	KindOther  = "other"
)

// Problèmes. Les six premiers ont une correction (Issue.Name).
const (
	PbClean     = "clean"      // étiquette de site, remplacement de l'utilisateur
	PbGroup     = "group"      // étiquette d'équipe en tête du nom (« [LapouX] Monster 01 »)
	PbRes       = "res"        // définition d'image en tête du nom (« 1280x720 - Titre »)
	PbEpNum     = "epnum"      // épisode numéroté sans saison (« Monster 01 » : « Monster S01E01 »)
	PbChars     = "chars"      // caractère refusé par Windows, espace ou point en fin de nom
	PbSub       = "sub"        // sous-titre de langue connue qui ne commence pas par le nom de la vidéo
	PbTaken     = "taken"      // correction impossible : le nouveau nom est déjà pris
	PbEncoding  = "encoding"   // nom mal encodé (pas en UTF-8)
	PbPartial   = "partial"    // téléchargement inachevé
	PbYear      = "year"       // film sans année
	PbEpInMovie = "ep_movie"   // épisode dans une bibliothèque de films
	PbEpisode   = "episode"    // épisode sans numéro reconnu
	PbLoose     = "loose"      // épisode posé à la racine d'une bibliothèque de séries
	PbSeason    = "season"     // dossier de série nommé avec sa saison (« Renards S01 »)
	PbSeasonDir = "season_dir" // sous-dossier de série sans numéro de saison (« Monster 01-34 »)
)

// Issue : un fichier ou un dossier à revoir. Name : nouveau nom proposé (dernier niveau), vide si le
// problème est seulement signalé.
type Issue struct {
	Path  string   `json:"path"`
	Dir   bool     `json:"dir,omitempty"`
	Name  string   `json:"name,omitempty"`
	Codes []string `json:"codes"`
}

// Library : dossier du premier niveau et son genre.
type Library struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Guessed bool   `json:"guessed"` // genre deviné, pas encore choisi
}

// Report : bilan de la vérification.
type Report struct {
	Videos    int       `json:"videos"` // vidéos vérifiées
	Libraries []Library `json:"libraries"`
	Issues    []Issue   `json:"issues"`
	Time      int64     `json:"time"`
}

var (
	videoExt = map[string]bool{".mkv": true, ".mp4": true, ".avi": true, ".m4v": true, ".mov": true, ".wmv": true,
		".mpg": true, ".mpeg": true, ".ts": true, ".m2ts": true, ".webm": true, ".flv": true, ".ogv": true,
		".vob": true, ".divx": true, ".3gp": true}
	subExt = map[string]bool{".srt": true, ".ass": true, ".ssa": true, ".vtt": true, ".sub": true, ".idx": true, ".sup": true}

	showsRe  = regexp.MustCompile(`(?i)s[eé]rie|series|\btv\b|show|anim[eé]s?\b|manga`)
	moviesRe = regexp.MustCompile(`(?i)film|movie|cin[eé]ma`)
	yearRe   = regexp.MustCompile(`(?:^|[\s._(\[-])(?:19|20)\d\d(?:$|[\s._)\]-])`)
	// Repères d'épisode lus par Jellyfin : S01E02, 1x02, Episode 2, « Série - 02 » (numérotation absolue),
	// « 02 - Titre » dans un dossier de saison.
	episodeRe = regexp.MustCompile(`(?i)s\d{1,4}[\s._-]*e\d{1,4}|(?:^|[^a-z0-9])\d{1,2}x\d{2,3}(?:[^0-9]|$)|(?:^|[^a-z])(?:e|ep|episode|épisode)[\s._-]?\d{1,4}(?:[^0-9]|$)|\s-\s\d{1,4}(?:[^0-9]|$)|^\d{1,3}(?:[\s._-]|$)`)
	sxeRe     = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])s\d{1,2}[\s._-]*e\d{1,3}(?:[^0-9]|$)`)
	// Saison dans le nom du dossier de la série : « Renards S01 », « Renards Saison 2 », « Intégrale ».
	seasonRe = regexp.MustCompile(`(?i)(?:^|[\s._-])s\d{1,2}(?:e\d+)?(?:$|[\s._-])|\bsaisons?\s*\d|\bseasons?\s*\d|int[eé]grale|\bcomplete\b`)
	// Bonus rangés à part par Jellyfin : jamais vérifiés comme films ou épisodes.
	extrasRe = regexp.MustCompile(`(?i)^(extras?|featurettes?|behind the scenes|deleted scenes|trailers?|samples?|interviews?|scenes|shorts|bonus|other|clips)$`)
	sampleRe = regexp.MustCompile(`(?i)(?:^|[\s._-])(sample|trailer|featurette)(?:$|[\s._-])`)
	// Étiquette entre crochets en tête du nom (équipe de diffusion) : le nom se range mal par ordre
	// alphabétique.
	groupRe = regexp.MustCompile(`^\[[^\[\]]+\][\s._-]*`)
	// Numéro de saison d'un dossier : « Saison 1 », « Season 01 », « Ajin S1 [BDRIP] », « Show.S02.MULTi ».
	seasonNumRe = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:s|saison|season)[\s._-]?(\d{1,2})(?:$|[^0-9a-z]|e\d)`)
	specialsRe  = regexp.MustCompile(`(?i)^(?:specials?|sp[eé]ciaux)$`)
	// Numéro d'épisode seul (« Monster.01.-.Titre », « Shaun 01 », « Episode 2 ») ; « 1x02 » est compris de
	// Jellyfin et laissé.
	absRe = regexp.MustCompile(`(?i)(^|[\s._-])((?:e|ep|episode|épisode)[\s._-]?)?(\d{1,3})($|[\s._-])`)
	// Saison et épisode séparés (« S01.EP02 ») : réunis en « S01E02 ».
	splitSxERe = regexp.MustCompile(`(?i)(^|[\s._-])s(\d{1,2})[\s._-]+(?:e|ep|episode|épisode)[\s._-]?(\d{1,3})($|[\s._-])`)
	xRe        = regexp.MustCompile(`(?:^|[^0-9])\d{1,2}x\d{2,3}(?:[^0-9]|$)`)
	notEpWord  = regexp.MustCompile(`(?i)(?:part|partie|vol|volume|oav|ova|ending|opening|op|ed|film|movie|tome|chapitre|chapter|cd|disc|dvd|h|x|aac|ac3|dts|ddp|dd|bit|bits)[\s._-]*$`)
	// Définition d'image en tête du nom : « 1280x720 - Titre », « 1080p Titre ».
	resRe = regexp.MustCompile(`(?i)^\d{3,4}x\d{3,4}[\s._-]+|^\d{3,4}[pi][\s._-]+`)
	// Mentions d'un sous-titre gardées après la langue (« Film.fr.forced.srt »).
	subFlagRe = regexp.MustCompile(`(?i)^(?:forced|sdh|cc|hi|default)$`)
	subSepRe  = regexp.MustCompile(`[\s._-]+`)
)

// subLangs : langue d'un sous-titre d'après le dernier mot de son nom (« -French », « _Fra », « .eng »),
// écrite comme Jellyfin la lit. Mot inconnu : pas de correction proposée.
var subLangs = map[string]string{
	"fr": "fr", "fre": "fr", "fra": "fr", "french": "fr", "francais": "fr", "français": "fr", "vf": "fr",
	"vff": "fr", "vfq": "fr", "vostfr": "fr",
	"en": "en", "eng": "en", "english": "en", "anglais": "en",
	"es": "es", "spa": "es", "spanish": "es", "espagnol": "es", "español": "es",
	"de": "de", "ger": "de", "deu": "de", "german": "de", "allemand": "de",
	"it": "it", "ita": "it", "italian": "it", "italien": "it",
	"pt": "pt", "por": "pt", "portuguese": "pt",
	"nl": "nl", "dut": "nl", "nld": "nl", "dutch": "nl",
	"ja": "ja", "jpn": "ja", "japanese": "ja", "japonais": "ja",
}

// GuessKind : genre d'une bibliothèque d'après son nom (« SERIES ANIMATION » : séries).
func GuessKind(name string) string {
	switch {
	case showsRe.MatchString(name):
		return KindShows
	case moviesRe.MatchString(name):
		return KindMovies
	}
	return KindOther
}

// winReplacer : caractères refusés par Windows (partage du dossier, téléchargement depuis Jellyfin).
var winReplacer = strings.NewReplacer(": ", " - ", ":", "-", `"`, "'", "?", "", "*", "", "<", "", ">", "", "|", "-", `\`, "-")

// fixChars : nom sans caractère refusé par Windows ni de contrôle, sans espace ni point en fin de nom. Les
// espaces laissés par un caractère retiré sont repris ; le reste du nom (doubles espaces compris) ne change
// pas.
func fixChars(name string, dir bool) string {
	out := name
	if strings.ContainsAny(name, `:"?*<>|\`) || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		out = strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return -1
			}
			return r
		}, winReplacer.Replace(name))
		if ext := path.Ext(out); !dir && ext != "" && ext != out {
			out = strings.TrimRight(strings.TrimSuffix(out, ext), " .") + ext
		}
		out = spacesRe.ReplaceAllString(out, " ")
	}
	out = strings.TrimRight(out, " .")
	if out == "" || strings.HasPrefix(out, ".") || out == path.Ext(out) {
		return name
	}
	return out
}

// fixGroup : nom sans étiquette entre crochets en tête (« [LapouX].Monster.01.mkv » : « Monster.01.mkv »).
func fixGroup(name string) string {
	out := groupRe.ReplaceAllString(name, "")
	if out == "" || strings.HasPrefix(out, ".") || "."+out == path.Ext(name) {
		return name
	}
	return out
}

// seasonOf : numéro de saison d'un dossier (0 pour les spéciaux), -1 s'il n'en a pas.
func seasonOf(dir string) int {
	if specialsRe.MatchString(dir) {
		return 0
	}
	m := seasonNumRe.FindStringSubmatch(dir)
	if m == nil {
		return -1
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

// epNumName : name avec « SxxEyy » à la place de son numéro d'épisode seul, vide si aucun numéro sûr.
func epNumName(name string, season int, series string) string {
	st := stem(name)
	if m := splitSxERe.FindStringSubmatchIndex(st); m != nil {
		sn, _ := strconv.Atoi(st[m[4]:m[5]])
		en, _ := strconv.Atoi(st[m[6]:m[7]])
		return st[:m[3]] + fmt.Sprintf("S%02dE%02d", sn, en) + st[m[7]:] + path.Ext(name)
	}
	inTitle := map[string]bool{} // nombres du nom de la série (« Cyber City Oedo 808 »)
	for _, w := range subSepRe.Split(series, -1) {
		inTitle[strings.TrimLeft(w, "0")] = true
	}
	digit := func(i int) bool { return i >= 0 && i < len(st) && st[i] >= '0' && st[i] <= '9' }
	for _, m := range absRe.FindAllStringSubmatchIndex(st, -1) {
		pre, numStart, numEnd := m[4], m[6], m[7]
		if pre < 0 && notEpWord.MatchString(st[:numStart]) {
			continue // « Partie 1 », « Ending 1 »…
		}
		if (st[numStart-min(numStart, 1):numStart] == "." && digit(numStart-2)) || (numEnd+1 < len(st) && st[numEnd] == '.' && digit(numEnd+1)) {
			continue // « 5.1 », « 2.0 » : son, pas épisode
		}
		if pre < 0 && numEnd+1 < len(st) && st[numEnd] == ' ' && unicode.IsLetter([]rune(st[numEnd+1:])[0]) {
			continue // « 28 jours plus tard » : nombre du titre, pas épisode
		}
		n, _ := strconv.Atoi(st[numStart:numEnd])
		if n == 0 || (pre < 0 && inTitle[strings.TrimLeft(st[numStart:numEnd], "0")]) {
			continue
		}
		start := numStart
		if pre >= 0 {
			start = pre // « Episode 2 » : « S01E02 »
		}
		return st[:start] + fmt.Sprintf("S%02dE%02d", season, n) + st[numEnd:] + path.Ext(name)
	}
	return ""
}

// fixRes : nom sans définition d'image en tête (« 1280x720 - Titre.mp4 » : « Titre.mp4 »).
func fixRes(name string) string {
	out := resRe.ReplaceAllString(name, "")
	if out == "" || strings.HasPrefix(out, ".") || "."+out == path.Ext(name) {
		return name
	}
	return out
}

func stem(name string) string { return strings.TrimSuffix(name, path.Ext(name)) }

func isVideo(name string) bool { return videoExt[strings.ToLower(path.Ext(name))] }

// subName : nom du sous-titre sub pour la vidéo video, avec sa langue et ses mentions (« .forced ») :
// « Film (2010).fr.srt ». Vide si la langue n'est pas reconnue : le renommer la ferait perdre.
func subName(sub, video string) string {
	words := subSepRe.Split(strings.ToLower(stem(sub)), -1)
	var flags []string
	for len(words) > 1 && subFlagRe.MatchString(words[len(words)-1]) {
		flags = append([]string{words[len(words)-1]}, flags...)
		words = words[:len(words)-1]
	}
	lang := subLangs[strings.TrimRight(words[len(words)-1], "0123456789")]
	if lang == "" {
		return ""
	}
	return stem(video) + "." + strings.Join(append([]string{lang}, flags...), ".") + path.Ext(sub)
}

// Audit vérifie les noms de entries (chemins relatifs au dossier de destination).
func Audit(entries []Entry, c Config) Report {
	r := Report{Libraries: []Library{}, Issues: []Issue{}}
	kinds := map[string]string{}
	for _, e := range entries {
		if e.Dir && !strings.Contains(e.Path, "/") {
			k, ok := c.Kinds[e.Path]
			if !ok {
				k = GuessKind(e.Path)
			}
			kinds[e.Path] = k
			r.Libraries = append(r.Libraries, Library{Name: e.Path, Kind: k, Guessed: !ok})
		}
	}
	sort.Slice(r.Libraries, func(i, j int) bool { return r.Libraries[i].Name < r.Libraries[j].Name })

	issues := map[string]*Issue{}
	add := func(e Entry, code string) *Issue {
		is := issues[e.Path]
		if is == nil {
			is = &Issue{Path: e.Path, Dir: e.Dir}
			issues[e.Path] = is
		}
		is.Codes = append(is.Codes, code)
		return is
	}

	// Premier passage : noms nettoyés (étiquettes, remplacements, caractères), jamais les bibliothèques.
	final := map[string]string{} // chemin : nom proposé
	byDir := map[string][]Entry{}
	for _, e := range entries {
		dir, name := path.Split(e.Path)
		dir = strings.TrimSuffix(dir, "/")
		byDir[dir] = append(byDir[dir], e)
		if !utf8.ValidString(name) {
			add(e, PbEncoding)
			continue
		}
		if !e.Dir && excluded(name) {
			add(e, PbPartial)
		}
		if dir == "" && e.Dir {
			continue
		}
		cleaned := cleanName(name, c)
		grouped := fixGroup(cleaned)
		res := fixRes(grouped)
		fixed := fixChars(res, e.Dir)
		if cleaned != name {
			add(e, PbClean)
		}
		if grouped != cleaned {
			add(e, PbGroup)
		}
		if res != grouped {
			add(e, PbRes)
		}
		if fixed != res {
			add(e, PbChars)
		}
		if fixed != name {
			final[e.Path] = fixed
		}
	}
	nameOf := func(e Entry) string {
		if n, ok := final[e.Path]; ok {
			return n
		}
		return path.Base(e.Path)
	}

	// Sous-titres : au nom de la vidéo quand leur dossier n'en a qu'une.
	for _, list := range byDir {
		var videos []Entry
		for _, e := range list {
			if !e.Dir && isVideo(e.Path) && utf8.ValidString(e.Path) && !sampleRe.MatchString(stem(path.Base(e.Path))) {
				videos = append(videos, e)
			}
		}
		if len(videos) != 1 {
			continue
		}
		vname := nameOf(videos[0])
		for _, e := range list {
			n := nameOf(e)
			if e.Dir || !subExt[strings.ToLower(path.Ext(n))] || !utf8.ValidString(e.Path) ||
				strings.HasPrefix(strings.ToLower(n), strings.ToLower(stem(vname))+".") {
				continue
			}
			if sn := subName(n, vname); sn != "" {
				add(e, PbSub)
				final[e.Path] = sn
			}
		}
	}

	// Séries : épisodes numérotés sans saison. La saison est celle du dossier (« Saison 2 »), ou 1 quand la
	// série n'a ni dossier de saison ni épisode en SxxEyy.
	numbered := map[string]bool{} // série : a des dossiers de saison ou des épisodes en SxxEyy
	for _, e := range entries {
		parts := strings.Split(e.Path, "/")
		if len(parts) < 3 || kinds[parts[0]] != KindShows {
			continue
		}
		if (e.Dir && seasonOf(parts[len(parts)-1]) > 0) || (!e.Dir && isVideo(e.Path) && sxeRe.MatchString(path.Base(e.Path))) {
			numbered[parts[0]+"/"+parts[1]] = true
		}
	}
	epFixed := map[string]bool{}
	for _, e := range entries {
		parts := strings.Split(e.Path, "/")
		if e.Dir || len(parts) < 3 || kinds[parts[0]] != KindShows || !isVideo(e.Path) || !utf8.ValidString(e.Path) {
			continue
		}
		n := nameOf(e)
		if sxeRe.MatchString(n) || xRe.MatchString(n) || sampleRe.MatchString(stem(n)) || slices.ContainsFunc(parts[2:len(parts)-1], extrasRe.MatchString) {
			continue
		}
		season := -1
		if len(parts) >= 4 {
			season = seasonOf(parts[len(parts)-2])
		}
		if season < 0 && !numbered[parts[0]+"/"+parts[1]] {
			season = 1
		}
		if season < 0 {
			continue
		}
		if nn := epNumName(n, season, parts[1]); nn != "" {
			add(e, PbEpNum)
			final[e.Path] = nn
			epFixed[e.Path] = true
		}
	}

	// Noms déjà pris dans le même dossier (par un autre fichier, ou deux corrections identiques) :
	// correction retirée.
	for _, list := range byDir {
		count := map[string]int{}
		for _, e := range list {
			count[strings.ToLower(nameOf(e))]++
		}
		for _, e := range list {
			if n, ok := final[e.Path]; ok && count[strings.ToLower(n)] > 1 {
				delete(final, e.Path)
				add(e, PbTaken)
			}
		}
	}

	// Films et séries.
	for _, e := range entries {
		if e.Dir || !isVideo(e.Path) || !utf8.ValidString(e.Path) {
			continue
		}
		parts := strings.Split(e.Path, "/")
		if len(parts) < 2 {
			continue // à la racine : hors des bibliothèques
		}
		inExtras := false
		for _, p := range parts[1 : len(parts)-1] {
			inExtras = inExtras || extrasRe.MatchString(p)
		}
		name := nameOf(e)
		if inExtras || sampleRe.MatchString(stem(name)) {
			continue
		}
		r.Videos++
		switch kinds[parts[0]] {
		case KindMovies:
			if sxeRe.MatchString(name) {
				add(e, PbEpInMovie)
				continue
			}
			year := yearRe.MatchString(stem(name))
			for _, p := range parts[1 : len(parts)-1] {
				year = year || yearRe.MatchString(p)
			}
			if !year {
				add(e, PbYear)
			}
		case KindShows:
			if len(parts) == 2 {
				add(e, PbLoose)
			} else if !epFixed[e.Path] && !episodeRe.MatchString(stem(name)) {
				add(e, PbEpisode)
			}
		}
	}
	// Dossiers de série nommés avec la saison (un seul signalement par dossier), et sous-dossiers de série
	// sans numéro de saison qui contiennent des vidéos (Jellyfin en fait une saison à part).
	hasVideo := map[string]bool{}
	for _, e := range entries {
		if !e.Dir && isVideo(e.Path) {
			hasVideo[path.Dir(e.Path)] = true
		}
	}
	for _, e := range entries {
		parts := strings.Split(e.Path, "/")
		if !e.Dir || kinds[parts[0]] != KindShows {
			continue
		}
		if len(parts) == 2 && seasonRe.MatchString(nameOf(e)) {
			add(e, PbSeason)
		}
		if len(parts) == 3 && hasVideo[e.Path] && seasonOf(nameOf(e)) < 0 && !extrasRe.MatchString(nameOf(e)) {
			add(e, PbSeasonDir)
		}
	}

	for p, is := range issues {
		is.Name = final[p]
		r.Issues = append(r.Issues, *is)
	}
	sort.Slice(r.Issues, func(i, j int) bool { return r.Issues[i].Path < r.Issues[j].Path })
	return r
}

// renameOrder : renommages acceptés (proposés par le dernier bilan), du plus profond au moins profond :
// le chemin d'un fichier reste juste quand son dossier change de nom après lui.
func renameOrder(r *Report, picks []Rename) []Rename {
	want := map[string]string{}
	for _, is := range r.Issues {
		if is.Name != "" {
			want[is.Path] = is.Name
		}
	}
	var out []Rename
	seen := map[string]bool{}
	for _, p := range picks {
		if n, ok := want[p.Path]; ok && n == p.Name && !seen[p.Path] {
			seen[p.Path] = true
			out = append(out, p)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return strings.Count(out[i].Path, "/") > strings.Count(out[j].Path, "/")
	})
	return out
}
