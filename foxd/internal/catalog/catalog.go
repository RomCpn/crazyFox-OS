// Package catalog : catalogues signés de CrazyFox (logithèque, sélections de contenus hors ligne).
//
// Chaque fichier JSON est accompagné d'une signature ed25519 (fichier .sig, en base64).
// La clé publique est intégrée aux binaires ; la clé privée ne quitte jamais la machine de publication.
package catalog

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

// PublicKey : clé de vérification des catalogues (voir cmd/sign-catalog).
const PublicKey = "yvxGJAUZB+sEfz9JRDaYFUfGhl6dyjebhqDUDoqcqvM="

var ErrSignature = errors.New("signature du catalogue invalide")

// Verify contrôle la signature (base64, éventuellement suivie d'un saut de ligne).
func Verify(data, sig []byte) error {
	return VerifyWith(PublicKey, data, sig)
}

func VerifyWith(pub string, data, sig []byte) error {
	k, err := base64.StdEncoding.DecodeString(pub)
	if err != nil || len(k) != ed25519.PublicKeySize {
		return fmt.Errorf("clé publique du catalogue invalide")
	}
	s, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sig)))
	if err != nil || !ed25519.Verify(ed25519.PublicKey(k), data, s) {
		return ErrSignature
	}
	return nil
}

type fileStamp struct {
	mod  time.Time
	size int64
}

type verifiedFile struct {
	data, sig fileStamp
	content   []byte
}

var (
	verifiedMu    sync.Mutex
	verifiedFiles = map[string]verifiedFile{}
)

func stamp(path string) (fileStamp, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return fileStamp{}, err
	}
	return fileStamp{fi.ModTime(), fi.Size()}, nil
}

// ReadVerified lit path et vérifie sa signature (path.sig). Le contenu vérifié est gardé tant que les deux
// fichiers ne changent pas : les catalogues consultés à chaque affichage ne sont ni relus ni revérifiés.
func ReadVerified(path string) ([]byte, error) {
	ds, err := stamp(path)
	if err != nil {
		return nil, err
	}
	ss, err := stamp(path + ".sig")
	if err != nil {
		return nil, err
	}
	verifiedMu.Lock()
	v, ok := verifiedFiles[path]
	verifiedMu.Unlock()
	if ok && v.data == ds && v.sig == ss {
		return v.content, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	sig, err := os.ReadFile(path + ".sig")
	if err != nil {
		return nil, err
	}
	if err := Verify(data, sig); err != nil {
		return nil, err
	}
	verifiedMu.Lock()
	verifiedFiles[path] = verifiedFile{ds, ss, data}
	verifiedMu.Unlock()
	return data, nil
}

// Text : texte traduit, { "fr": "…", "en": "…" }.
type Text map[string]string

// In renvoie le texte dans la langue demandée, sinon en anglais, sinon le premier venu.
func (t Text) In(lang string) string {
	if s := t[lang]; s != "" {
		return s
	}
	if s := t["en"]; s != "" {
		return s
	}
	for _, s := range t {
		return s
	}
	return ""
}

// App : une application de la logithèque.
type App struct {
	ID           string              `json:"id"`
	Name         Text                `json:"name"`
	Summary      Text                `json:"summary"`
	Category     string              `json:"category"`
	Method       string              `json:"method"` // apt, flatpak, deb-url
	Packages     []string            `json:"packages,omitempty"`
	L10n         map[string][]string `json:"l10n_packages,omitempty"`
	Recommends   bool                `json:"recommends,omitempty"` // apt : installer aussi les paquets recommandés
	Remote       string              `json:"remote,omitempty"`     // flatpak
	RemoteURL    string              `json:"remote_url,omitempty"`
	Ref          string              `json:"ref,omitempty"`
	URL          string              `json:"url,omitempty"` // deb-url
	SHA256       string              `json:"sha256,omitempty"`
	Desktop      string              `json:"desktop,omitempty"` // identifiant .desktop, pour « Ouvrir »
	SizeMB       int                 `json:"size_mb"`
	MinRAMMB     int                 `json:"min_ram_mb,omitempty"`
	Website      string              `json:"website,omitempty"`
	License      string              `json:"license,omitempty"`
	Preinstalled bool                `json:"preinstalled,omitempty"`
	// Tags : familles d'applications (« torrent » : client torrent, avec l'utilitaire torrent du shell).
	Tags []string `json:"tags,omitempty"`
	// Requires : paquets installés avec un .deb (deb-url). « @kernel-headers » = en-têtes du noyau
	// en service et des noyaux futurs (pilotes recompilés par DKMS).
	Requires []string `json:"requires,omitempty"`
	// Hardware : matériel qui a besoin de cette application (pilote) ; foxd le détecte et la propose.
	Hardware *Hardware `json:"hardware,omitempty"`
	// AptRepo : dépôt apt de l'éditeur (apt) ajouté avant l'installation, sa clé publique comprise dans le
	// catalogue signé (jamais téléchargée) ; retiré avec l'application.
	AptRepo *AptRepo `json:"apt_repo,omitempty"`
	// DisableServices : services système installés par le paquet et désactivés aussitôt (l'application est
	// lancée à la demande, pas à chaque démarrage : Kolibri).
	DisableServices []string `json:"disable_services,omitempty"`
}

// AptRepo : dépôt apt tiers (format deb822).
type AptRepo struct {
	Name       string   `json:"name"` // nom des fichiers : crazyfox-<name>.sources, .asc
	URL        string   `json:"url"`  // https
	Suite      string   `json:"suite"`
	Components []string `json:"components"`
	Key        string   `json:"key"` // clé publique OpenPGP en ASCII
}

var (
	repoName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,30}$`)
	repoWord = regexp.MustCompile(`^[A-Za-z0-9._-]{1,40}$`)
	// Jamais de « - » en tête : passé à systemctl, il serait lu comme une option.
	unitName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9@._-]{0,63}(\.(service|socket|timer))?$`)
)

// validRepo : dépôt utilisable sans risque dans un fichier de sources (aucun retour à la ligne glissé).
func validRepo(r *AptRepo) bool {
	if !repoName.MatchString(r.Name) || !strings.HasPrefix(r.URL, "https://") || strings.ContainsAny(r.URL, " \n\r\t") ||
		!repoWord.MatchString(r.Suite) || len(r.Components) == 0 ||
		!strings.HasPrefix(strings.TrimSpace(r.Key), "-----BEGIN PGP PUBLIC KEY BLOCK-----") {
		return false
	}
	for _, c := range r.Components {
		if !repoWord.MatchString(c) {
			return false
		}
	}
	return true
}

// Hardware : périphériques USB reconnus (fabricant entier ou fabricant:produit, en hexadécimal) et
// module du noyau qui doit être disponible pour qu'ils fonctionnent.
type Hardware struct {
	USBVendors []string `json:"usb_vendors,omitempty"`
	USBIDs     []string `json:"usb_ids,omitempty"`
	Module     string   `json:"module"`
}

// Pack : groupe d'applications installées en un clic.
type Pack struct {
	ID      string   `json:"id"`
	Name    Text     `json:"name"`
	Summary Text     `json:"summary"`
	Apps    []string `json:"apps"`
}

// Apps : le catalogue de la logithèque (catalog/apps.json).
type Apps struct {
	Version int    `json:"version"`
	Updated string `json:"updated"`
	Apps    []App  `json:"apps"`
	Packs   []Pack `json:"packs"`
}

var hex4 = regexp.MustCompile(`^[0-9a-f]{4}$`)

var validID = func(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '.' || c == '_') {
			return false
		}
	}
	return true
}

// validPackage : nom de paquet Debian (empêche toute option glissée dans la ligne de commande).
func validPackage(s string) bool {
	if s == "" || s[0] == '-' || len(s) > 100 {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '.' || c == '+') {
			return false
		}
	}
	return true
}

func validRef(s string) bool {
	if s == "" || s[0] == '-' {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("-._/", c)) {
			return false
		}
	}
	return true
}

// ParseApps lit et valide le catalogue (la signature est vérifiée à part).
func ParseApps(data []byte) (*Apps, error) {
	var c Apps
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, err
	}
	ids := map[string]bool{}
	for _, a := range c.Apps {
		if !validID(a.ID) || ids[a.ID] {
			return nil, fmt.Errorf("application %q : identifiant invalide ou en double", a.ID)
		}
		ids[a.ID] = true
		pkgs := append([]string{}, a.Packages...)
		for _, r := range a.Requires {
			if r != "@kernel-headers" {
				pkgs = append(pkgs, r)
			}
		}
		if h := a.Hardware; h != nil {
			if !validPackage(strings.ReplaceAll(h.Module, "_", "-")) {
				return nil, fmt.Errorf("application %q : module %q invalide", a.ID, h.Module)
			}
			for _, v := range h.USBVendors {
				if !hex4.MatchString(v) {
					return nil, fmt.Errorf("application %q : fabricant USB %q invalide", a.ID, v)
				}
			}
			for _, v := range h.USBIDs {
				if vp := strings.Split(v, ":"); len(vp) != 2 || !hex4.MatchString(vp[0]) || !hex4.MatchString(vp[1]) {
					return nil, fmt.Errorf("application %q : identifiant USB %q invalide", a.ID, v)
				}
			}
		}
		for _, l := range a.L10n {
			pkgs = append(pkgs, l...)
		}
		for _, p := range pkgs {
			if !validPackage(p) {
				return nil, fmt.Errorf("application %q : paquet %q invalide", a.ID, p)
			}
		}
		switch a.Method {
		case "apt":
			if len(a.Packages) == 0 {
				return nil, fmt.Errorf("application %q : aucun paquet", a.ID)
			}
			if a.AptRepo != nil && !validRepo(a.AptRepo) {
				return nil, fmt.Errorf("application %q : dépôt apt invalide", a.ID)
			}
			for _, s := range a.DisableServices {
				if !unitName.MatchString(s) {
					return nil, fmt.Errorf("application %q : service %q invalide", a.ID, s)
				}
			}
		case "flatpak":
			if !validRef(a.Ref) || !validID(a.Remote) || !strings.HasPrefix(a.RemoteURL, "https://") {
				return nil, fmt.Errorf("application %q : référence Flatpak invalide", a.ID)
			}
		case "deb-url":
			if !strings.HasPrefix(a.URL, "https://") || len(a.SHA256) != 64 || len(a.Packages) != 1 {
				return nil, fmt.Errorf("application %q : .deb sans adresse https, somme SHA-256 ou nom de paquet", a.ID)
			}
		default:
			return nil, fmt.Errorf("application %q : méthode %q inconnue", a.ID, a.Method)
		}
	}
	for _, p := range c.Packs {
		for _, id := range p.Apps {
			if !ids[id] {
				return nil, fmt.Errorf("pack %q : application %q absente", p.ID, id)
			}
		}
	}
	return &c, nil
}

// Find renvoie l'application id, ou nil.
func (c *Apps) Find(id string) *App {
	for i := range c.Apps {
		if c.Apps[i].ID == id {
			return &c.Apps[i]
		}
	}
	return nil
}

// Book : un contenu hors ligne désigné par son nom Kiwix (ex. wikipedia_fr_top) et sa variante.
type Book struct {
	Name    string `json:"name"`
	Flavour string `json:"flavour,omitempty"` // mini, nopic, maxi (vide : variante unique)
}

// Selection : ensemble de contenus proposés ensemble, pour une langue.
type Selection struct {
	ID      string `json:"id"`
	Lang    string `json:"lang"` // code ISO 639-3 de Kiwix : fra, eng
	Name    Text   `json:"name"`
	Summary Text   `json:"summary"`
	Books   []Book `json:"books"`
}

// Selections : catalog/zim-selections.json.
type Selections struct {
	Version    int         `json:"version"`
	Updated    string      `json:"updated"`
	Selections []Selection `json:"selections"`
}

func ParseSelections(data []byte) (*Selections, error) {
	var s Selections
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	for _, sel := range s.Selections {
		if !validID(sel.ID) || len(sel.Books) == 0 {
			return nil, fmt.Errorf("sélection %q invalide", sel.ID)
		}
	}
	return &s, nil
}

// Model : modèle de langage pour l'assistant (GGUF), vérifié par sa somme SHA-256.
type Model struct {
	ID       string `json:"id"`
	Name     Text   `json:"name"`
	Summary  Text   `json:"summary"`
	File     string `json:"file"`
	URL      string `json:"url"`
	SHA256   string `json:"sha256"`
	Size     int64  `json:"size"`
	MinRAMMB int    `json:"min_ram_mb"`
	CPU      string `json:"cpu"` // avx2, avx, any
	Ctx      int    `json:"ctx"`
	License  string `json:"license"`
}

// Models : catalog/models.json.
type Models struct {
	Version int     `json:"version"`
	Updated string  `json:"updated"`
	Models  []Model `json:"models"`
}

func ParseModels(data []byte) (*Models, error) {
	var m Models
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	for _, x := range m.Models {
		if !validID(x.ID) || !strings.HasPrefix(x.URL, "https://") || len(x.SHA256) != 64 || x.Size <= 0 ||
			!strings.HasSuffix(x.File, ".gguf") || strings.ContainsAny(x.File, "/\\") || strings.HasPrefix(x.File, ".") {
			return nil, fmt.Errorf("modèle %q invalide", x.ID)
		}
	}
	return &m, nil
}
