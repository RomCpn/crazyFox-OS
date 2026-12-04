package settings

import (
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Link : raccourci personnel du bureau. Target : adresse web, partage réseau, dossier ou fichier, ouvert par
// l'application par défaut. Icon : "" (initiale), "icon:<pictogramme>", "site:<version>" (logo du site) ou
// "image:<version>" (image choisie) ; les deux derniers sont des fichiers du module links.
type Link struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Target string `json:"target"`
	Icon   string `json:"icon"`
}

var (
	linkID   = regexp.MustCompile(`^link-[0-9a-z]{1,24}$`)
	linkIcon = regexp.MustCompile(`^(|icon:[a-z-]{1,32}|(site|image):[0-9]{1,20})$`)
)

// ValidLinkID : identifiant d'un raccourci personnel (aussi nom de fichier de son icône).
func ValidLinkID(id string) bool { return linkID.MatchString(id) }

// ValidTarget : adresse http(s), ftp, smb ou sftp avec un hôte, ou chemin absolu ; jamais de caractère de
// contrôle (l'adresse est passée telle quelle à xdg-open, sans shell).
func ValidTarget(t string) bool {
	if t == "" || len(t) > 2048 || !utf8.ValidString(t) || strings.IndexFunc(t, unicode.IsControl) >= 0 {
		return false
	}
	if strings.HasPrefix(t, "/") {
		return true
	}
	u, err := url.Parse(t)
	if err != nil || u.Host == "" {
		return false
	}
	switch u.Scheme {
	case "http", "https", "ftp", "smb", "sftp":
		return true
	}
	return false
}

func validLinks(l []Link) bool {
	if len(l) > 48 {
		return false
	}
	seen := map[string]bool{}
	for _, k := range l {
		n := utf8.RuneCountInString(k.Name)
		if !linkID.MatchString(k.ID) || seen[k.ID] || n == 0 || n > 64 || strings.TrimSpace(k.Name) != k.Name ||
			strings.IndexFunc(k.Name, unicode.IsControl) >= 0 || !ValidTarget(k.Target) || !linkIcon.MatchString(k.Icon) {
			return false
		}
		seen[k.ID] = true
	}
	return true
}
