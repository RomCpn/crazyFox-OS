package main

import (
	"html"
	"regexp"
	"strings"
	"unicode/utf8"
)

// mark : repère SSML (<mark/>) et sa place dans le texte du morceau (octet).
type mark struct {
	name string
	pos  int
}

// segment : un morceau de texte dit d'un seul tenant, avec les repères qu'il contient.
type segment struct {
	text  string
	marks []mark
}

var (
	reMark = regexp.MustCompile(`<mark\s+name\s*=\s*["']([^"']*)["']\s*/?>`)
	reTag  = regexp.MustCompile(`<[^>]*>`)
	reWS   = regexp.MustCompile(`\s+`)
)

// maxSegment : au-delà, une phrase est coupée à une virgule ou à un espace. Piper ne rend le son d'une ligne
// qu'une fois toute la ligne calculée : des morceaux courts font parler plus tôt et arrêtent plus vite.
const maxSegment = 160

// segments découpe le SSML de speech-dispatcher en phrases. Orca place un repère avant chaque mot : les
// repères ne coupent pas le texte (un mot par appel de Piper hachait la voix), ils gardent leur place.
func segments(ssml string) []segment {
	var b strings.Builder
	var marks []mark
	add := func(s string) {
		if s = plain(s); s != "" {
			if b.Len() > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(s)
		}
	}
	rest := ssml
	for {
		loc := reMark.FindStringSubmatchIndex(rest)
		if loc == nil {
			add(rest)
			break
		}
		add(rest[:loc[0]])
		pos := b.Len()
		if pos > 0 {
			pos++ // le repère précède le mot suivant, après l'espace qui l'en sépare
		}
		marks = append(marks, mark{name: rest[loc[2]:loc[3]], pos: pos})
		rest = rest[loc[1]:]
	}
	text := b.String()
	sp := spans(text)
	var out []segment
	for _, r := range sp {
		out = append(out, segment{text: text[r[0]:r[1]]})
	}
	if len(out) == 0 {
		if len(marks) == 0 {
			return nil
		}
		return []segment{{marks: marks}}
	}
	// Chaque repère va au morceau qui le contient (avant le premier : au début, après le dernier : à la fin).
	k := 0
	for _, m := range marks {
		for k+1 < len(sp) && m.pos >= sp[k+1][0] {
			k++
		}
		m.pos = max(0, min(m.pos-sp[k][0], sp[k][1]-sp[k][0]))
		out[k].marks = append(out[k].marks, m)
	}
	return out
}

// plain : texte sans balises ni entités, espaces réduits.
func plain(s string) string {
	s = reTag.ReplaceAllString(s, " ")
	return strings.TrimSpace(reWS.ReplaceAllString(html.UnescapeString(s), " "))
}

// sentences : texte des morceaux de s.
func sentences(s string) []string {
	var out []string
	for _, sp := range spans(s) {
		out = append(out, s[sp[0]:sp[1]])
	}
	return out
}

// spans coupe s après . ! ? … suivis d'un espace, puis coupe encore les phrases trop longues ; rend les
// bornes (octets) des morceaux, espaces de bord exclus.
func spans(s string) [][2]int {
	var out [][2]int
	start := 0
	for i, r := range s {
		if strings.ContainsRune(".!?…", r) {
			end := i + utf8.RuneLen(r)
			if end == len(s) || s[end] == ' ' {
				out = split(s, start, end, out)
				start = end
			}
		}
	}
	return split(s, start, len(s), out)
}

func split(s string, start, end int, out [][2]int) [][2]int {
	trim := func() {
		for start < end && s[start] == ' ' {
			start++
		}
		for end > start && s[end-1] == ' ' {
			end--
		}
	}
	trim()
	for end-start > maxSegment {
		part := s[start : start+maxSegment]
		cut := strings.LastIndexAny(part, ",;:")
		if cut < maxSegment/3 {
			cut = strings.LastIndex(part, " ")
		}
		if cut <= 0 {
			cut = maxSegment
			for !utf8.RuneStart(s[start+cut]) {
				cut--
			}
		} else {
			cut++
		}
		e := start + cut
		for e > start && s[e-1] == ' ' {
			e--
		}
		out = append(out, [2]int{start, e})
		start += cut
		trim()
	}
	if end > start {
		out = append(out, [2]int{start, end})
	}
	return out
}
