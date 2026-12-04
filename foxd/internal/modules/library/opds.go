package library

import (
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"crazyfox/foxd/internal/osutil"
)

// Entry : un contenu du catalogue OPDS de Kiwix.
type Entry struct {
	ID       string `json:"id"` // uuid
	Name     string `json:"name"`
	Flavour  string `json:"flavour"`
	Title    string `json:"title"`
	Summary  string `json:"summary"`
	Lang     string `json:"lang"`
	Category string `json:"category"`
	Date     string `json:"date"` // AAAA-MM-JJ
	Size     int64  `json:"size"` // octets
	Articles int    `json:"articles"`
	URL      string `json:"-"` // .zim.meta4
	Icon     string `json:"-"`
	// État calculé par rapport à la bibliothèque locale.
	State string `json:"state"` // "", installed, update, queued
}

type opdsFeed struct {
	Entries []struct {
		ID       string `xml:"id"`
		Title    string `xml:"title"`
		Updated  string `xml:"updated"`
		Summary  string `xml:"summary"`
		Language string `xml:"language"`
		Name     string `xml:"name"`
		Flavour  string `xml:"flavour"`
		Category string `xml:"category"`
		Articles int    `xml:"articleCount"`
		Links    []struct {
			Rel    string `xml:"rel,attr"`
			Type   string `xml:"type,attr"`
			Href   string `xml:"href,attr"`
			Length int64  `xml:"length,attr"`
		} `xml:"link"`
	} `xml:"entry"`
}

// ParseOPDS lit un flux OPDS v2 de Kiwix ; base sert à compléter les liens relatifs (vignettes).
func ParseOPDS(data []byte, base string) ([]Entry, error) {
	var f opdsFeed
	if err := xml.Unmarshal(data, &f); err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(f.Entries))
	for _, e := range f.Entries {
		en := Entry{ID: strings.TrimPrefix(e.ID, "urn:uuid:"), Name: e.Name, Flavour: e.Flavour, Title: e.Title,
			Summary: e.Summary, Lang: e.Language, Category: e.Category, Articles: e.Articles}
		if len(e.Updated) >= 10 {
			en.Date = e.Updated[:10]
		}
		for _, l := range e.Links {
			switch {
			case l.Type == "application/x-zim":
				en.URL, en.Size = l.Href, l.Length
			case l.Rel == "http://opds-spec.org/image/thumbnail":
				en.Icon = l.Href
				if strings.HasPrefix(l.Href, "/") {
					en.Icon = base + l.Href
				}
			}
		}
		if en.Category == "" {
			en.Category = categoryOf(en.Name)
		}
		if en.URL != "" && en.Name != "" {
			out = append(out, en)
		}
	}
	return out, nil
}

// categoryOf déduit la catégorie du nom Kiwix (wikipedia_fr_top → wikipedia).
func categoryOf(name string) string {
	switch {
	case strings.Contains(name, "stackexchange"), strings.Contains(name, "stackoverflow"):
		return "stack_exchange"
	}
	prefix, _, _ := strings.Cut(name, "_")
	switch prefix {
	case "wikipedia", "wiktionary", "wikivoyage", "wikibooks", "wikiquote", "wikisource", "wikiversity", "wikinews", "vikidia", "gutenberg", "ted", "phet", "wikihow":
		return prefix
	}
	return "other"
}

// Lang3 : code ISO 639-3 utilisé par Kiwix pour une langue de l'interface.
func Lang3(lang string) string {
	m := map[string]string{"fr": "fra", "en": "eng", "de": "deu", "es": "spa", "it": "ita", "pt": "por", "nl": "nld",
		"ar": "ara", "ru": "rus", "pl": "pol", "tr": "tur", "zh": "zho", "ja": "jpn", "uk": "ukr", "ro": "ron", "br": "bre", "oc": "oci", "ca": "cat"}
	if l := m[lang]; l != "" {
		return l
	}
	return "eng"
}

// OPDS : catalogue en ligne avec cache local (fonctionne hors ligne avec la dernière version).
type OPDS struct {
	Base   string // https://opds.library.kiwix.org
	Cache  string
	Client *http.Client
	MaxAge time.Duration
}

func (o OPDS) path(lang3 string) string { return filepath.Join(o.Cache, "opds-"+lang3+".xml") }

// Entries renvoie le catalogue d'une langue ; offline vaut vrai si le cache a servi faute de réseau.
func (o OPDS) Entries(lang3 string, force bool) (entries []Entry, offline bool, err error) {
	p := o.path(lang3)
	if st, serr := os.Stat(p); serr == nil && !force && time.Since(st.ModTime()) < o.MaxAge {
		if data, rerr := os.ReadFile(p); rerr == nil {
			e, perr := ParseOPDS(data, o.Base)
			return e, false, perr
		}
	}
	data, ferr := o.fetch(lang3)
	if ferr != nil {
		cached, rerr := os.ReadFile(p)
		if rerr != nil {
			return nil, true, ferr
		}
		e, perr := ParseOPDS(cached, o.Base)
		return e, true, perr
	}
	e, perr := ParseOPDS(data, o.Base)
	if perr != nil {
		return nil, false, perr
	}
	_ = os.MkdirAll(o.Cache, 0o755)
	_ = osutil.WriteFile(p, data, 0o644)
	return e, false, nil
}

func (o OPDS) fetch(lang3 string) ([]byte, error) {
	resp, err := o.Client.Get(fmt.Sprintf("%s/catalog/v2/entries?lang=%s&count=5000", o.Base, lang3))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("catalogue Kiwix : %s", resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 64<<20))
}

// Meta4 : fichier, taille, somme SHA-256 et miroirs d'un téléchargement (metalink).
type Meta4 struct {
	Name   string
	Size   int64
	SHA256 string
	URLs   []string
}

func ParseMeta4(data []byte) (Meta4, error) {
	var m struct {
		File struct {
			Name   string `xml:"name,attr"`
			Size   int64  `xml:"size"`
			Hashes []struct {
				Type  string `xml:"type,attr"`
				Value string `xml:",chardata"`
			} `xml:"hash"`
			URLs []struct {
				Priority int    `xml:"priority,attr"`
				Value    string `xml:",chardata"`
			} `xml:"url"`
		} `xml:"file"`
	}
	if err := xml.Unmarshal(data, &m); err != nil {
		return Meta4{}, err
	}
	out := Meta4{Name: m.File.Name, Size: m.File.Size}
	for _, h := range m.File.Hashes {
		if h.Type == "sha-256" {
			out.SHA256 = strings.TrimSpace(h.Value)
		}
	}
	for _, u := range m.File.URLs {
		if v := strings.TrimSpace(u.Value); strings.HasPrefix(v, "https://") {
			out.URLs = append(out.URLs, v)
		}
	}
	if !validFile(out.Name) || out.Size <= 0 || len(out.SHA256) != 64 {
		return Meta4{}, fmt.Errorf("metalink incomplet")
	}
	return out, nil
}

// validFile : simple nom de fichier .zim (jamais de chemin).
func validFile(name string) bool {
	return strings.HasSuffix(name, ".zim") && !strings.ContainsAny(name, "/\\") && !strings.HasPrefix(name, ".") && len(name) < 200
}
