// Package textutil : texte lisible extrait d'une page HTML (articles ZIM, pages web).
package textutil

import (
	"html"
	"regexp"
	"strings"
)

var (
	dropBlocks = blocks("script", "style", "noscript", "table", "sup", "figure", "nav", "header", "footer", "aside", "form", "svg", "math")
	paragraph  = regexp.MustCompile(`(?is)<(?:p|li|h[1-4])\b[^>]*>(.*?)</\s*(?:p|li|h[1-4])\s*>`)
	tags       = regexp.MustCompile(`(?s)<[^>]+>`)
	spaces     = regexp.MustCompile(`\s+`)
	refs       = regexp.MustCompile(`\[\d+\]|\[réf\. nécessaire\]|\[citation needed\]`)
	titleRe    = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
)

// blocks : éléments retirés avec leur contenu (RE2 n'a pas de références arrière : un motif par balise).
func blocks(names ...string) []*regexp.Regexp {
	var res []*regexp.Regexp
	for _, n := range names {
		res = append(res, regexp.MustCompile(`(?is)<`+n+`\b[^>]*>.*?</\s*`+n+`\s*>`))
	}
	return res
}

// Text renvoie le texte des paragraphes (au plus max caractères, coupé sur une phrase si possible).
func Text(page string, max int) string {
	for _, re := range dropBlocks {
		page = re.ReplaceAllString(page, " ")
	}
	var b strings.Builder
	for _, m := range paragraph.FindAllStringSubmatch(page, -1) {
		t := Clean(m[1])
		if len([]rune(t)) < 25 { // menus, légendes, liens isolés
			continue
		}
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString(t)
		if b.Len() > max*2 {
			break
		}
	}
	return Cut(b.String(), max)
}

// Clean : balises retirées, entités décodées, espaces normalisés, appels de note supprimés.
func Clean(s string) string {
	s = html.UnescapeString(tags.ReplaceAllString(s, " "))
	s = refs.ReplaceAllString(s, "")
	return strings.TrimSpace(spaces.ReplaceAllString(s, " "))
}

// Title : contenu de la balise <title>.
func Title(page string) string {
	if m := titleRe.FindStringSubmatch(page); m != nil {
		return Clean(m[1])
	}
	return ""
}

// Cut tronque à max caractères, de préférence après la dernière phrase complète.
func Cut(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	cut := string(r[:max])
	if i := strings.LastIndexAny(cut, ".!?"); i > max/2 {
		return cut[:i+1]
	}
	return cut + "…"
}

var stopwords = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`le la les un une des du de d l au aux et ou en à a est sont été être que qui quoi quel quelle quels
		quelles comment pourquoi quand où combien ce cette ces se sa son ses leur leurs pour par sur dans avec sans plus moins
		très il elle ils elles on nous vous je tu me te mon ma mes ne pas y dit dis peux peut faire fait the a an of to in on
		is are was were be what which who why how when where does do did can could would should with for from about and or
		explique expliquer explain tell me please stp svp dire donner donne`) {
		stopwords[w] = true
	}
}

// Keywords : mots significatifs d'une question (pour la recherche plein texte).
func Keywords(q string) string {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(q), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r > 127 || r == '-')
	}) {
		w = strings.TrimPrefix(strings.TrimPrefix(w, "l'"), "d'")
		// « reculent-ils », « explique-moi » : le pronom collé est retiré.
		for _, suffix := range []string{"-t-il", "-t-elle", "-t-on", "-ils", "-elles", "-il", "-elle", "-on", "-moi", "-nous", "-vous", "-toi", "-je", "-tu"} {
			if strings.HasSuffix(w, suffix) && len(w) > len(suffix)+1 {
				w = strings.TrimSuffix(w, suffix)
				break
			}
		}
		if len([]rune(w)) > 1 && !stopwords[w] {
			out = append(out, w)
		}
	}
	if len(out) == 0 {
		return q
	}
	return strings.Join(out, " ")
}
