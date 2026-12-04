// Package diag : rapport de diagnostic (Réglages > À propos), anonymisé avant d'être enregistré.
package diag

import (
	"regexp"
	"sort"
	"strings"
)

var (
	macRe   = regexp.MustCompile(`(?i)\b([0-9a-f]{2}[:-]){5}[0-9a-f]{2}\b`)
	ipv4Re  = regexp.MustCompile(`\b(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})\b`)
	ipv6Re  = regexp.MustCompile(`(?i)[0-9a-f]{0,4}(?::[0-9a-f]{0,4}){2,7}`)
	emailRe = regexp.MustCompile(`[\w.+-]+@[\w-]+\.[\w.-]+`)
	unitRe  = regexp.MustCompile(`\.(service|socket|target|mount|timer|path|slice|scope|device|swap)$`)
)

// Anonymizer remplace les données personnelles connues (noms de comptes, nom de l'ordinateur, réseaux Wi-Fi)
// et celles qui se reconnaissent à leur forme (adresses MAC, IP, courriels).
type Anonymizer struct {
	words []string
	repl  map[string]string
}

// Noms qui ne sont pas personnels : le compte par défaut porte le nom du produit (masqué dans /home seulement).
var product = map[string]bool{"crazyfox": true}

// Add : mot à masquer (ignoré s'il est trop court pour ne pas abîmer le texte), et son remplaçant.
func (a *Anonymizer) Add(word, replacement string) {
	word = strings.TrimSpace(word)
	if len([]rune(word)) < 3 {
		return
	}
	if product[strings.ToLower(word)] {
		word, replacement = "/home/"+word, "/home/"+replacement
	}
	if a.repl == nil {
		a.repl = map[string]string{}
	}
	if _, seen := a.repl[word]; !seen {
		a.words = append(a.words, word)
	}
	a.repl[word] = replacement
}

func (a *Anonymizer) Clean(s string) string {
	// Les plus longs d'abord (« Jean Dupont » avant « jean »).
	words := append([]string(nil), a.words...)
	sort.Slice(words, func(i, j int) bool { return len(words[i]) > len(words[j]) })
	for _, w := range words {
		s = replaceFold(s, w, a.repl[w])
	}
	s = emailRe.ReplaceAllStringFunc(s, func(m string) string {
		if unitRe.MatchString(m) { // unités systemd (user@1000.service, getty@tty1.service) : pas des courriels
			return m
		}
		return "courriel@masqué"
	})
	s = macRe.ReplaceAllString(s, "xx:xx:xx:xx:xx:xx")
	s = ipv4Re.ReplaceAllStringFunc(s, func(ip string) string {
		if strings.HasPrefix(ip, "127.") || ip == "0.0.0.0" {
			return ip
		}
		return "x.x.x.x"
	})
	s = replaceIPv6(s)
	return s
}

// replaceFold remplace old, sans tenir compte de la casse, là où c'est un mot entier : pas collé à une lettre,
// un chiffre, « _ », « - » ou « . » (« jean » masqué dans « /home/jean/ » ou « user jean », pas dans « jeans »).
func replaceFold(s, old, repl string) string {
	if old == "" {
		return s
	}
	re := regexp.MustCompile(`(?i)(^|[^\pL\pN_.-])` + regexp.QuoteMeta(old) + `($|[^\pL\pN_.-])`)
	repl = strings.ReplaceAll(repl, "$", "$$")
	for i := 0; i < 2; i++ { // deux passes : occurrences séparées d'un seul caractère
		s = re.ReplaceAllString(s, "${1}"+repl+"${2}")
	}
	return s
}

// replaceIPv6 : adresses IPv6 entières (pas collées à un mot : « glib::Error » n'en est pas une).
func replaceIPv6(s string) string {
	var out strings.Builder
	last := 0
	for _, loc := range ipv6Re.FindAllStringIndex(s, -1) {
		ip := s[loc[0]:loc[1]]
		groups := 0
		for _, g := range strings.Split(ip, ":") {
			if g != "" {
				groups++
			}
		}
		glued := (loc[0] > 0 && isWord(s[loc[0]-1])) || (loc[1] < len(s) && isWord(s[loc[1]]))
		// Heures (12:34:56), chemins de code : pas des adresses.
		if glued || groups < 2 || (!strings.Contains(ip, "::") && strings.Count(ip, ":") < 7) {
			continue
		}
		out.WriteString(s[last:loc[0]])
		out.WriteString("x:x::x")
		last = loc[1]
	}
	out.WriteString(s[last:])
	return out.String()
}

func isWord(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}
