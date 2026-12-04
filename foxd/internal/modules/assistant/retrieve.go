package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"

	"crazyfox/foxd/internal/textutil"
)

// Source : un extrait donné au modèle, cité dans la réponse par son numéro.
type Source struct {
	N     int    `json:"n"`
	Kind  string `json:"kind"` // zim, wiki, web
	Title string `json:"title"`
	From  string `json:"from"` // contenu ZIM, « Wikipédia », nom du site
	URL   string `json:"url"`
	Text  string `json:"-"`
}

// Library : recherche dans les contenus hors ligne (module library).
type Library interface {
	SearchResults(ctx context.Context, q string, n int) []LibraryHit
	Article(ctx context.Context, url string) (title, text string, err error)
}

type LibraryHit struct{ Book, Title, URL string }

// Retrieval : sources en ligne (remplacées en simulation).
type Retrieval interface {
	Wikipedia(ctx context.Context, lang, q string, n int) ([]Source, error)
	Web(ctx context.Context, searx, lang, q string, n int) ([]Source, error)
}

// Retriever : sources externes (Wikipédia en ligne, moteur SearXNG).
type Retriever struct {
	Client *http.Client
}

func (r Retriever) get(ctx context.Context, u string, limit int64) ([]byte, error) {
	return r.fetch(ctx, r.Client, u, limit)
}

func (r Retriever) fetch(ctx context.Context, client *http.Client, u string, limit int64) ([]byte, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	req.Header.Set("User-Agent", "CrazyFox-Assistant/1.0 (+https://crazyfox.alchimiedupixel.fr/crazyfox-os/)")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s : %s", u, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

// Wikipedia : recherche puis extraits en texte brut (API de MediaWiki).
func (r Retriever) Wikipedia(ctx context.Context, lang, q string, n int) ([]Source, error) {
	host := fmt.Sprintf("https://%s.wikipedia.org", lang)
	data, err := r.get(ctx, host+"/w/rest.php/v1/search/page?limit="+fmt.Sprint(n)+"&q="+url.QueryEscape(q), 1<<20)
	if err != nil {
		return nil, err
	}
	var found struct {
		Pages []struct {
			Key   string `json:"key"`
			Title string `json:"title"`
		} `json:"pages"`
	}
	if err := json.Unmarshal(data, &found); err != nil {
		return nil, err
	}
	var titles []string
	for _, p := range found.Pages {
		titles = append(titles, p.Title)
	}
	if len(titles) == 0 {
		return nil, nil
	}
	data, err = r.get(ctx, host+"/w/api.php?action=query&format=json&formatversion=2&prop=extracts&explaintext=1&exchars=1500&redirects=1&titles="+
		url.QueryEscape(strings.Join(titles, "|")), 2<<20)
	if err != nil {
		return nil, err
	}
	var ex struct {
		Query struct {
			Pages []struct {
				Title   string `json:"title"`
				Extract string `json:"extract"`
			} `json:"pages"`
		} `json:"query"`
	}
	if err := json.Unmarshal(data, &ex); err != nil {
		return nil, err
	}
	text := map[string]string{}
	for _, p := range ex.Query.Pages {
		text[p.Title] = p.Extract
	}
	var out []Source
	for _, t := range titles {
		if s := strings.TrimSpace(text[t]); s != "" {
			out = append(out, Source{Kind: "wiki", Title: t, From: "Wikipédia", Text: textutil.Cut(s, 1500),
				URL: host + "/wiki/" + url.PathEscape(strings.ReplaceAll(t, " ", "_"))})
		}
	}
	return out, nil
}

// Web : moteur SearXNG (format JSON), puis lecture des premières pages trouvées.
func (r Retriever) Web(ctx context.Context, searx, lang, q string, n int) ([]Source, error) {
	if searx == "" {
		return nil, errNoSearx
	}
	data, err := r.get(ctx, strings.TrimRight(searx, "/")+"/search?format=json&safesearch=1&language="+lang+"&q="+url.QueryEscape(q), 2<<20)
	if err != nil {
		return nil, err
	}
	var res struct {
		Results []struct {
			Title   string `json:"title"`
			URL     string `json:"url"`
			Content string `json:"content"`
		} `json:"results"`
	}
	if err := json.Unmarshal(data, &res); err != nil {
		return nil, fmt.Errorf("SearXNG : réponse JSON attendue (format json activé ?)")
	}
	var out []Source
	for _, x := range res.Results {
		if len(out) >= n {
			break
		}
		if !strings.HasPrefix(x.URL, "https://") && !strings.HasPrefix(x.URL, "http://") {
			continue
		}
		u, _ := url.Parse(x.URL)
		out = append(out, Source{Kind: "web", Title: textutil.Clean(x.Title), From: u.Hostname(), URL: x.URL, Text: textutil.Clean(x.Content)})
	}
	// Lecture des pages (en parallèle, 8 s au plus) : le résumé du moteur sert si la page est illisible.
	var wg sync.WaitGroup
	rctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	for i := range out {
		wg.Add(1)
		go func(s *Source) {
			defer wg.Done()
			if page, err := r.fetch(rctx, publicClient, s.URL, 2<<20); err == nil {
				if t := textutil.Text(string(page), 1500); len(t) > len(s.Text) {
					s.Text = t
				}
			}
		}(&out[i])
	}
	wg.Wait()
	return out, nil
}

var errNoSearx = fmt.Errorf("no_searx")

// publicClient : lecture des pages trouvées par SearXNG, seulement sur Internet. Une adresse de l'ordinateur
// ou du réseau local (box, imprimante, NAS, services sur 127.0.0.1), donnée par un moteur piégé ou par une
// redirection, est refusée : vérifiée après la résolution DNS, à chaque connexion, redirections comprises.
// Le moteur SearXNG lui-même peut être sur le réseau local (choisi dans les réglages).
var publicClient = &http.Client{
	Timeout: 10 * time.Second,
	Transport: &http.Transport{
		DialContext: (&net.Dialer{Timeout: 5 * time.Second, Control: func(network, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			if ip, err := netip.ParseAddr(host); err != nil || !publicIP(ip) {
				return fmt.Errorf("adresse refusée : %s", host)
			}
			return nil
		}}).DialContext,
		TLSHandshakeTimeout: 5 * time.Second,
	},
}

// cgnat : 100.64.0.0/10 (adresses partagées des opérateurs, Tailscale).
var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// publicIP : adresse joignable sur Internet (ni bouclage, ni privée, ni lien local, ni CGNAT, ni multidiffusion).
func publicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && !cgnat.Contains(ip)
}
