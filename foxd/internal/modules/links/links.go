// Package links : raccourcis personnels du bureau (nom, adresse, icône). La liste est dans les réglages
// (settings.Links) ; ce module ouvre un raccourci et garde son icône : logo du site, cherché une fois à
// l'enregistrement, ou image choisie par l'utilisateur.
package links

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/appscope"
	"crazyfox/foxd/internal/bus"
	"crazyfox/foxd/internal/modules/settings"
	"crazyfox/foxd/internal/osutil"
)

const maxIcon = api.MaxUpload // 1 Mo

type Module struct {
	dir    string                 // icônes : un fichier par raccourci, nommé par son identifiant
	links  func() []settings.Link // raccourcis enregistrés
	client *http.Client
}

func New(configDir string, links func() []settings.Link) *Module {
	return &Module{dir: filepath.Join(configDir, "links"), links: links, client: &http.Client{Timeout: 8 * time.Second}}
}

func (m *Module) Name() string                          { return "links" }
func (m *Module) Start(ctx context.Context, b *bus.Bus) {}

func (m *Module) find(id string) (settings.Link, bool) {
	for _, l := range m.links() {
		if l.ID == id {
			return l, true
		}
	}
	return settings.Link{}, false
}

func (m *Module) Routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/links/open", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			ID string `json:"id"`
		}
		if err := api.Decode(r, &b); err != nil {
			api.Fail(w, err)
			return
		}
		l, ok := m.find(b.ID)
		if !ok || !settings.ValidTarget(l.Target) {
			api.Fail(w, api.NewError(http.StatusNotFound, "link_not_found"))
			return
		}
		if err := appscope.Open(l.Target); err != nil {
			log.Printf("links : ouverture de %s : %v", l.Target, err)
			api.Fail(w, api.NewError(http.StatusInternalServerError, "link_open_failed"))
			return
		}
		api.OK(w, nil)
	})
	// Icône d'un raccourci (logo du site ou image) : jamais de SVG (un document qui exécuterait du script
	// sous l'adresse de foxd), type imposé, aucune exécution même ouverte directement.
	mux.HandleFunc("GET /api/links/icon/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !settings.ValidLinkID(id) {
			api.Fail(w, api.NewError(http.StatusNotFound, "link_not_found"))
			return
		}
		b, err := os.ReadFile(filepath.Join(m.dir, id))
		if err != nil {
			api.Fail(w, api.NewError(http.StatusNotFound, "link_not_found"))
			return
		}
		w.Header().Set("Content-Type", imageType(b))
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "sandbox")
		w.Header().Set("Cache-Control", "max-age=31536000, immutable") // l'adresse change avec la version
		_, _ = w.Write(b)
	})
	// Enregistre l'icône d'un raccourci (avant ou après l'enregistrement du raccourci lui-même) : logo du
	// site de url, ou image envoyée (base64). Renvoie la valeur du réglage icon.
	mux.HandleFunc("POST /api/links/icon", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			ID   string `json:"id"`
			URL  string `json:"url"`
			Data string `json:"data"`
		}
		if err := api.DecodeLimit(r, &b, 2*api.MaxUpload); err != nil {
			api.Fail(w, err)
			return
		}
		if !settings.ValidLinkID(b.ID) {
			api.Fail(w, api.ErrBadRequest)
			return
		}
		kind, img := "image", []byte(nil)
		if b.URL != "" {
			kind = "site"
			var err error
			if img, err = m.siteIcon(r.Context(), b.URL); err != nil {
				log.Printf("links : logo de %s : %v", b.URL, err)
				api.Fail(w, api.NewError(http.StatusNotFound, "link_no_logo"))
				return
			}
		} else {
			raw, err := base64.StdEncoding.DecodeString(b.Data)
			if err != nil || len(raw) > maxIcon || imageType(raw) == "" {
				api.Fail(w, api.NewError(http.StatusBadRequest, "link_bad_image"))
				return
			}
			img = raw
		}
		if err := osutil.WriteFile(filepath.Join(m.dir, b.ID), img, 0o600); err != nil {
			api.Fail(w, err)
			return
		}
		m.prune(b.ID)
		api.OK(w, map[string]string{"icon": kind + ":" + strconv.FormatInt(time.Now().UnixMilli(), 10)})
	})
}

// prune retire les icônes des raccourcis supprimés (sauf keep, peut-être pas encore enregistré).
func (m *Module) prune(keep string) {
	used := map[string]bool{keep: true}
	for _, l := range m.links() {
		used[l.ID] = true
	}
	entries, _ := os.ReadDir(m.dir)
	for _, e := range entries {
		if !used[e.Name()] {
			_ = os.Remove(filepath.Join(m.dir, e.Name()))
		}
	}
}

// imageType : type d'une image affichable comme icône (PNG, JPEG, GIF, WebP, ICO), "" sinon.
func imageType(b []byte) string {
	switch t := http.DetectContentType(b); t {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "image/x-icon", "image/vnd.microsoft.icon":
		return t
	}
	return ""
}

var (
	reLink = regexp.MustCompile(`(?is)<link\b[^>]*>`)
	reAttr = regexp.MustCompile(`(?is)\b(rel|href|sizes)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
)

// iconLinks : icônes déclarées par une page, la meilleure d'abord (apple-touch-icon, plus grande, puis
// icon) ; les SVG sont écartés.
func iconLinks(page string, base *url.URL) []string {
	type cand struct {
		href  string
		score int
	}
	var out []cand
	for _, tag := range reLink.FindAllString(page, 64) {
		a := map[string]string{}
		for _, m := range reAttr.FindAllStringSubmatch(tag, -1) {
			a[strings.ToLower(m[1])] = m[2] + m[3] + m[4]
		}
		rel := " " + strings.ToLower(a["rel"]) + " "
		if a["href"] == "" || !strings.Contains(rel, "icon") || strings.Contains(rel, "mask-icon") {
			continue
		}
		u, err := base.Parse(strings.TrimSpace(a["href"]))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || strings.HasSuffix(strings.ToLower(u.Path), ".svg") {
			continue
		}
		score := 1
		if strings.Contains(rel, "apple-touch-icon") {
			score = 1000
		}
		if n, err := strconv.Atoi(strings.SplitN(strings.ToLower(a["sizes"]), "x", 2)[0]); err == nil && n > score {
			score = n
		}
		out = append(out, cand{u.String(), score})
	}
	for i := 1; i < len(out); i++ { // tri stable par score décroissant (quelques éléments)
		for j := i; j > 0 && out[j].score > out[j-1].score; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	hrefs := make([]string, len(out))
	for i, c := range out {
		hrefs[i] = c.href
	}
	return hrefs
}

func (m *Module) get(ctx context.Context, u string, limit int64) ([]byte, *url.URL, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", "CrazyFox")
	res, err := m.client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("%s : %s", u, res.Status)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, nil, err
	}
	if int64(len(b)) > limit {
		return nil, nil, fmt.Errorf("%s : trop gros", u)
	}
	return b, res.Request.URL, nil
}

// siteIcon : logo d'un site web, d'après sa page (après redirections), sinon /favicon.ico.
func (m *Module) siteIcon(ctx context.Context, target string) ([]byte, error) {
	u, err := url.Parse(target)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("pas une adresse web")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var cands []string
	if page, final, err := m.get(ctx, u.String(), 512<<10); err == nil {
		cands = iconLinks(string(page), final)
		cands = cands[:min(len(cands), 4)]
	}
	cands = append(cands, (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: "/favicon.ico"}).String())
	for _, c := range cands {
		if b, _, err := m.get(ctx, c, maxIcon); err == nil && imageType(b) != "" {
			return b, nil
		}
	}
	return nil, errors.New("aucune icône trouvée")
}
