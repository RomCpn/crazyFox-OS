// Package assistant : assistant IA local (llama.cpp), avec sources hors ligne et en ligne.
//
// La recherche est faite par foxd AVANT la génération (ZIM, Wikipédia, web selon les sources choisies) :
// les petits modèles n'appellent pas d'outils de manière fiable, mais citent bien des extraits numérotés.
package assistant

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/bus"
	"crazyfox/foxd/internal/catalog"
	"crazyfox/foxd/internal/download"
	"crazyfox/foxd/internal/osutil"
	"crazyfox/foxd/internal/sysinfo"
	"crazyfox/foxd/internal/textutil"
)

type Config struct {
	ModelsDir string   // /var/lib/crazyfox/models (partagé entre les comptes)
	Catalogs  []string // models.json signé (cache puis paquet)
	DataDir   string   // ~/.local/share/crazyfox/assistant (conversations)
	Settings  string   // ~/.config/crazyfox/assistant.json
	Prompts   string   // /usr/share/crazyfox/ai/prompts
	Engine    Engine
	Library   Library
	Retriever Retrieval
	// Documents : source « Mes documents » (dossiers de l'utilisateur) ; OpenDoc ouvre un document cité.
	Documents Documents
	OpenDoc   func(path string) error
	Lang      func() string
	Hardware  func() Hardware
	Fetch     func(ctx context.Context, urls []string, part string, size int64, sha string, progress download.Progress) error
	Installed bool // moteur présent (paquet crazyfox-llama)
	// Speaker lit les réponses à voix haute (option) ; ReaderOn : lecteur d'écran actif (il lit déjà les
	// réponses, l'assistant se tait alors).
	Speaker  Speaker
	ReaderOn func() bool
}

type Hardware struct {
	RAMMB int  `json:"ram_mb"`
	Cores int  `json:"cores"`
	AVX   bool `json:"avx"`
	AVX2  bool `json:"avx2"`
}

// DetectHardware lit /proc/meminfo et /proc/cpuinfo.
func DetectHardware(ramMB int) Hardware {
	return Hardware{RAMMB: ramMB, Cores: runtime.NumCPU(), AVX: sysinfo.CPUFlag("avx"), AVX2: sysinfo.CPUFlag("avx2")}
}

// Recommend : modèle conseillé selon la mémoire et le processeur ("" : assistant déconseillé).
func Recommend(h Hardware) string {
	switch {
	case h.RAMMB >= 7500 && h.AVX2:
		return "qwen3.5-4b"
	case h.RAMMB >= 3800 && h.AVX:
		return "qwen3.5-2b"
	case h.RAMMB >= 2800:
		return "qwen3.5-0.8b"
	}
	return ""
}

type Settings struct {
	Model   string             `json:"model"`
	Searx   string             `json:"searx"`           // adresse du moteur SearXNG (recherche web)
	IdleMin int                `json:"idle_min"`        // arrêt du moteur après inactivité
	Speak   bool               `json:"speak,omitempty"` // lire les réponses à voix haute
	TPS     map[string]float64 `json:"tps,omitempty"`   // vitesse mesurée par modèle
}

type ModelView struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Summary   string  `json:"summary"`
	Size      int64   `json:"size"`
	MinRAMMB  int     `json:"min_ram_mb"`
	CPU       string  `json:"cpu"`
	License   string  `json:"license"`
	Installed bool    `json:"installed"`
	Fits      bool    `json:"fits"` // mémoire et processeur suffisants
	TPS       float64 `json:"tps,omitempty"`
}

type DownloadView struct {
	ID    string `json:"id"`
	Got   int64  `json:"got"`
	Size  int64  `json:"size"`
	State string `json:"state"` // downloading, verifying, error
	Error string `json:"error,omitempty"`
}

type State struct {
	Hardware    Hardware      `json:"hardware"`
	Recommended string        `json:"recommended"`
	EngineReady bool          `json:"engine_installed"`
	Models      []ModelView   `json:"models"`
	Model       string        `json:"model"` // modèle choisi (installé)
	Engine      EngineState   `json:"engine"`
	Download    *DownloadView `json:"download"`
	Busy        string        `json:"busy"` // conversation en cours de réponse
	Searx       string        `json:"searx"`
	IdleMin     int           `json:"idle_min"`
	Writable    bool          `json:"writable"`
	Speech      SpeechState   `json:"speech"`
}

// SpeechState : lecture à voix haute des réponses.
type SpeechState struct {
	Enabled   bool `json:"enabled"`   // option choisie
	Available bool `json:"available"` // speech-dispatcher installé
	Reader    bool `json:"reader"`    // lecteur d'écran actif : c'est lui qui lit
	Speaking  bool `json:"speaking"`
}

type Turn struct {
	Role    string   `json:"role"` // user, assistant
	Content string   `json:"content"`
	Sources []Source `json:"sources,omitempty"`
	Time    int64    `json:"time"`
	TPS     float64  `json:"tps,omitempty"`
	Stopped bool     `json:"stopped,omitempty"`
	Error   string   `json:"error,omitempty"`
}

type Conversation struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Updated int64  `json:"updated"`
	Turns   []Turn `json:"turns"`
}

type Module struct {
	cfg Config
	bus *bus.Bus

	mu       sync.Mutex
	settings Settings
	dl       *DownloadView
	dlCancel context.CancelFunc
	busy     string
	stop     context.CancelFunc
	speaking bool
}

func New(cfg Config) *Module {
	m := &Module{cfg: cfg, settings: Settings{IdleMin: 10}}
	if b, err := os.ReadFile(cfg.Settings); err == nil {
		_ = json.Unmarshal(b, &m.settings)
	}
	if m.settings.IdleMin <= 0 {
		m.settings.IdleMin = 10
	}
	return m
}

func (m *Module) Name() string { return "assistant" }

func (m *Module) saveSettings() {
	m.mu.Lock()
	b, _ := json.MarshalIndent(m.settings, "", "  ")
	m.mu.Unlock()
	_ = osutil.WriteFile(m.cfg.Settings, b, 0o600)
}

func (m *Module) models() []catalog.Model {
	var best *catalog.Models
	for _, dir := range m.cfg.Catalogs {
		data, err := catalog.ReadVerified(filepath.Join(dir, "models.json"))
		if err != nil {
			continue
		}
		if c, err := catalog.ParseModels(data); err == nil && (best == nil || c.Version > best.Version) {
			best = c
		}
	}
	if best == nil {
		return nil
	}
	return best.Models
}

func (m *Module) findModel(id string) *catalog.Model {
	for _, x := range m.models() {
		if x.ID == id {
			return &x
		}
	}
	return nil
}

func (m *Module) installed(x catalog.Model) bool {
	st, err := os.Stat(filepath.Join(m.cfg.ModelsDir, x.File))
	return err == nil && st.Size() == x.Size
}

func fits(h Hardware, x catalog.Model) bool {
	cpu := x.CPU == "any" || (x.CPU == "avx" && h.AVX) || (x.CPU == "avx2" && h.AVX2)
	return cpu && h.RAMMB >= x.MinRAMMB-200
}

func (m *Module) State() State {
	h := m.cfg.Hardware()
	lang := m.cfg.Lang()
	m.mu.Lock()
	set := m.settings
	busy := m.busy
	speaking := m.speaking
	var dl *DownloadView
	if m.dl != nil { // copié sous verrou : la progression l'écrit pendant le téléchargement
		d := *m.dl
		dl = &d
	}
	m.mu.Unlock()
	st := State{Hardware: h, Recommended: Recommend(h), EngineReady: m.cfg.Installed, Models: []ModelView{},
		Engine: m.cfg.Engine.State(), Busy: busy, Searx: set.Searx, IdleMin: set.IdleMin, Writable: osutil.Writable(m.cfg.ModelsDir),
		Download: dl, Speech: SpeechState{Enabled: set.Speak, Speaking: speaking,
			Available: m.cfg.Speaker != nil && m.cfg.Speaker.Available(), Reader: m.cfg.ReaderOn != nil && m.cfg.ReaderOn()}}
	for _, x := range m.models() {
		v := ModelView{ID: x.ID, Name: x.Name.In(lang), Summary: x.Summary.In(lang), Size: x.Size, MinRAMMB: x.MinRAMMB,
			CPU: x.CPU, License: x.License, Installed: m.installed(x), Fits: fits(h, x), TPS: set.TPS[x.ID]}
		st.Models = append(st.Models, v)
		if v.Installed && (set.Model == x.ID || st.Model == "") {
			st.Model = x.ID
		}
	}
	return st
}

func (m *Module) changed() {
	if m.bus != nil {
		m.bus.Publish("assistant.changed", m.State())
	}
}

// download : téléchargement d'un modèle (un seul à la fois), vérifié par SHA-256.
func (m *Module) download(id string) error {
	x := m.findModel(id)
	if x == nil {
		return api.NewError(http.StatusNotFound, "not_found")
	}
	if !osutil.Writable(m.cfg.ModelsDir) {
		return api.NewError(http.StatusForbidden, "library_not_writable")
	}
	// Reprise : seule la part qui reste à recevoir compte (comme dans la Bibliothèque) ; avant, la taille
	// entière était exigée et une reprise pouvait être refusée faute de place alors qu'elle suffisait.
	have := int64(0)
	if st, err := os.Stat(filepath.Join(m.cfg.ModelsDir, ".partial", x.File+".part")); err == nil {
		have = st.Size()
	}
	if free := sysinfo.FreeBytes(m.cfg.ModelsDir); free > 0 && free < x.Size-have+(1<<30) {
		return api.NewError(http.StatusBadRequest, "library_no_space")
	}
	m.mu.Lock()
	if m.dl != nil && m.dl.State != "error" {
		m.mu.Unlock()
		return api.NewError(http.StatusConflict, "busy")
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.dl, m.dlCancel = &DownloadView{ID: id, Size: x.Size, State: "downloading"}, cancel
	m.mu.Unlock()
	go func() {
		part := filepath.Join(m.cfg.ModelsDir, ".partial", x.File+".part")
		_ = os.MkdirAll(filepath.Dir(part), 0o2775)
		err := m.cfg.Fetch(ctx, []string{x.URL}, part, x.Size, x.SHA256, func(got, total int64, verifying bool) {
			m.mu.Lock()
			if m.dl != nil {
				m.dl.Got = got
				if verifying {
					m.dl.State = "verifying"
				}
				d := *m.dl
				m.mu.Unlock()
				m.bus.Publish("assistant.download", d)
				return
			}
			m.mu.Unlock()
		})
		if err == nil {
			final := filepath.Join(m.cfg.ModelsDir, x.File)
			if err = os.Rename(part, final); err == nil {
				_ = os.Chmod(final, 0o644) // lisible par tous les comptes, modifiable par aucun autre
			}
		}
		m.mu.Lock()
		switch {
		case err == nil:
			m.dl = nil
			if m.settings.Model == "" || !m.installedID(m.settings.Model) {
				m.settings.Model = id
			}
		case ctx.Err() != nil:
			m.dl = nil // annulé
		default:
			code := "library_download_failed"
			if errors.Is(err, download.ErrChecksum) {
				code = "library_checksum"
			}
			m.dl.State, m.dl.Error = "error", code
			log.Printf("assistant : téléchargement de %s : %v", id, err)
		}
		m.mu.Unlock()
		m.saveSettings()
		m.changed()
	}()
	return nil
}

func (m *Module) installedID(id string) bool {
	x := m.findModel(id)
	return x != nil && m.installed(*x)
}

// Conversations : un fichier JSON par conversation, dans le dossier personnel (chiffré s'il l'est).
func (m *Module) convPath(id string) (string, bool) {
	if len(id) != 16 || strings.Trim(id, "0123456789abcdef") != "" {
		return "", false
	}
	return filepath.Join(m.cfg.DataDir, "conversations", id+".json"), true
}

func (m *Module) load(id string) (*Conversation, error) {
	p, ok := m.convPath(id)
	if !ok {
		return nil, api.NewError(http.StatusNotFound, "not_found")
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, api.NewError(http.StatusNotFound, "not_found")
	}
	var c Conversation
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

func (m *Module) save(c *Conversation) {
	p, _ := m.convPath(c.ID)
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	b, _ := json.Marshal(c)
	_ = osutil.WriteFile(p, b, 0o600)
}

func (m *Module) list() []Conversation {
	files, _ := filepath.Glob(filepath.Join(m.cfg.DataDir, "conversations", "*.json"))
	out := []Conversation{}
	for _, f := range files {
		if c, err := m.load(strings.TrimSuffix(filepath.Base(f), ".json")); err == nil {
			out = append(out, Conversation{ID: c.ID, Title: c.Title, Updated: c.Updated})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Updated > out[j].Updated })
	return out
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

type Sources struct {
	ZIM  bool `json:"zim"`
	Wiki bool `json:"wiki"`
	Web  bool `json:"web"`
	Docs bool `json:"docs"` // mes documents (à la demande)
}

// ask démarre une réponse en arrière-plan ; la progression part sur le bus (assistant.*).
func (m *Module) ask(convID, message string, src Sources) (*Conversation, error) {
	message = strings.TrimSpace(message)
	if message == "" || len(message) > 4000 {
		return nil, api.ErrBadRequest
	}
	st := m.State()
	if st.Model == "" {
		return nil, api.NewError(http.StatusBadRequest, "assistant_no_model")
	}
	x := m.findModel(st.Model)
	var c *Conversation
	if convID != "" {
		var err error
		if c, err = m.load(convID); err != nil {
			return nil, err
		}
	} else {
		c = &Conversation{ID: newID(), Title: textutil.Cut(message, 60)}
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.mu.Lock()
	if m.busy != "" {
		m.mu.Unlock()
		cancel()
		return nil, api.NewError(http.StatusConflict, "busy")
	}
	m.busy, m.stop = c.ID, cancel
	m.mu.Unlock()
	m.stopSpeech() // nouvelle question : la lecture de la réponse précédente s'arrête
	c.Turns = append(c.Turns, Turn{Role: "user", Content: message, Time: time.Now().UnixMilli()})
	c.Updated = time.Now().UnixMilli()
	m.save(c)
	go m.answer(ctx, c, x, src)
	return c, nil
}

func (m *Module) status(conv, phase string) {
	m.bus.Publish("assistant.status", map[string]string{"conversation": conv, "phase": phase})
}

func (m *Module) answer(ctx context.Context, c *Conversation, x *catalog.Model, src Sources) {
	defer func() {
		m.mu.Lock()
		m.busy, m.stop = "", nil
		m.mu.Unlock()
		m.changed()
	}()
	lang := m.cfg.Lang()
	question := c.Turns[len(c.Turns)-1].Content
	sources := m.gather(ctx, c.ID, lang, question, src)

	// Un seul message « system », en tête : les modèles de conversation (Qwen…) refusent les autres.
	system := m.prompt(lang)
	if len(sources) > 0 {
		var b strings.Builder
		b.WriteString(system)
		b.WriteString(map[bool]string{true: "\n\nExtraits trouvés (cite-les avec leur numéro, ex. [1]) :\n", false: "\n\nExcerpts found (cite them by number, e.g. [1]):\n"}[lang == "fr"])
		for _, s := range sources {
			fmt.Fprintf(&b, "\n[%d] %s - %s\n%s\n", s.N, s.Title, s.From, s.Text)
		}
		system = b.String()
	}
	msgs := []Message{{Role: "system", Content: system}}
	// Historique : les 6 derniers tours (la mémoire des petits modèles est courte).
	hist := c.Turns
	if len(hist) > 7 {
		hist = hist[len(hist)-7:]
	}
	for _, t := range hist {
		if t.Content != "" {
			msgs = append(msgs, Message{Role: t.Role, Content: t.Content})
		}
	}
	m.status(c.ID, "thinking")
	model := filepath.Join(m.cfg.ModelsDir, x.File)
	voice := m.voice(lang)
	var res Result
	err := m.trusted(ctx, model, *x, func() { m.status(c.ID, "loading") })
	if err == nil {
		res, err = m.cfg.Engine.Chat(ctx, model, msgs, 700, func() { m.status(c.ID, "loading") }, func(d string) {
			m.bus.Publish("assistant.delta", map[string]string{"conversation": c.ID, "text": d})
			voice.add(d)
		})
	}
	if err == nil && ctx.Err() == nil {
		voice.finish()
	}
	turn := Turn{Role: "assistant", Content: strings.TrimSpace(res.Text), Sources: sources, Time: time.Now().UnixMilli(), TPS: res.TPS}
	switch {
	case ctx.Err() != nil:
		turn.Stopped = true
	case errors.Is(err, errUntrusted):
		log.Printf("assistant : %v", err)
		turn.Error = "assistant_model_untrusted"
	case err != nil:
		log.Printf("assistant : %v", err)
		turn.Error = "assistant_engine"
	case turn.Content == "":
		log.Print("assistant : réponse vide du modèle")
		turn.Error = "assistant_engine"
	}
	// Seules les sources réellement citées sont gardées (toutes si le modèle n'en cite aucune).
	turn.Sources = cited(turn.Content, sources)
	c.Turns = append(c.Turns, turn)
	c.Updated = time.Now().UnixMilli()
	m.save(c)
	if res.TPS > 0 {
		m.mu.Lock()
		if m.settings.TPS == nil {
			m.settings.TPS = map[string]float64{}
		}
		m.settings.TPS[x.ID] = res.TPS
		m.mu.Unlock()
		m.saveSettings()
	}
	m.bus.Publish("assistant.done", map[string]any{"conversation": c.ID, "turn": turn})
}

func cited(text string, sources []Source) []Source {
	var out []Source
	for _, s := range sources {
		if strings.Contains(text, fmt.Sprintf("[%d]", s.N)) {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return sources
	}
	return out
}

// gather : extraits des sources choisies (ZIM, Wikipédia en ligne, web), numérotés.
func (m *Module) gather(ctx context.Context, conv, lang, question string, src Sources) []Source {
	if !src.ZIM && !src.Wiki && !src.Web && !src.Docs {
		return nil
	}
	m.status(conv, "searching")
	keywords := textutil.Keywords(question)
	sctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var all []Source
	if src.ZIM && m.cfg.Library != nil {
		hits := m.cfg.Library.SearchResults(sctx, keywords, 3)
		// Rien avec tous les mots : on essaie les mots un par un, du plus long au plus court.
		if len(hits) == 0 {
			words := strings.Fields(keywords)
			sort.Slice(words, func(i, j int) bool { return len([]rune(words[i])) > len([]rune(words[j])) })
			for _, w := range words {
				if hits = m.cfg.Library.SearchResults(sctx, w, 3); len(hits) > 0 || len(words) == 1 {
					break
				}
			}
		}
		for _, h := range hits {
			if title, text, err := m.cfg.Library.Article(sctx, h.URL); err == nil && text != "" {
				if title == "" {
					title = h.Title
				}
				all = append(all, Source{Kind: "zim", Title: title, From: h.Book, URL: h.URL, Text: text})
			}
		}
	}
	if src.Docs && len(m.cfg.Documents.Dirs) > 0 {
		all = append(all, m.cfg.Documents.Search(sctx, keywords, 3)...)
	}
	if src.Wiki {
		if s, err := m.cfg.Retriever.Wikipedia(sctx, lang, question, 2); err == nil {
			all = append(all, s...)
		} else {
			log.Printf("assistant : Wikipédia : %v", err)
		}
	}
	if src.Web {
		m.mu.Lock()
		searx := m.settings.Searx
		m.mu.Unlock()
		if s, err := m.cfg.Retriever.Web(sctx, searx, lang, question, 3); err == nil {
			all = append(all, s...)
		} else {
			log.Printf("assistant : web : %v", err)
		}
	}
	for i := range all {
		all[i].N = i + 1
	}
	return all
}

func (m *Module) prompt(lang string) string {
	for _, l := range []string{lang, "en"} {
		if b, err := os.ReadFile(filepath.Join(m.cfg.Prompts, l+".md")); err == nil {
			return strings.ReplaceAll(string(b), "{date}", time.Now().Format("2006-01-02"))
		}
	}
	return "You are a helpful assistant. Answer in the user's language."
}

func (m *Module) Routes(mux *http.ServeMux) {
	ok := func(w http.ResponseWriter) { api.OK(w, m.State()) }
	decode := func(w http.ResponseWriter, r *http.Request, v any) bool {
		if err := api.Decode(r, v); err != nil {
			api.Fail(w, err)
			return false
		}
		return true
	}
	mux.HandleFunc("GET /api/assistant", func(w http.ResponseWriter, r *http.Request) { ok(w) })
	mux.HandleFunc("POST /api/assistant/model/download", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ ID string }
		if !decode(w, r, &b) {
			return
		}
		if err := m.download(b.ID); err != nil {
			api.Fail(w, err)
			return
		}
		ok(w)
	})
	mux.HandleFunc("POST /api/assistant/model/cancel", func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		if m.dlCancel != nil {
			m.dlCancel()
		}
		if m.dl != nil && m.dl.State == "error" {
			m.dl = nil
		}
		m.mu.Unlock()
		m.changed()
		ok(w)
	})
	mux.HandleFunc("POST /api/assistant/model/select", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ ID string }
		if !decode(w, r, &b) {
			return
		}
		if !m.installedID(b.ID) {
			api.Fail(w, api.NewError(http.StatusNotFound, "not_found"))
			return
		}
		m.mu.Lock()
		m.settings.Model = b.ID
		m.mu.Unlock()
		m.saveSettings()
		m.cfg.Engine.Stop() // le prochain message chargera le nouveau modèle
		m.changed()
		ok(w)
	})
	mux.HandleFunc("POST /api/assistant/model/delete", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ ID string }
		if !decode(w, r, &b) {
			return
		}
		x := m.findModel(b.ID)
		if x == nil {
			api.Fail(w, api.NewError(http.StatusNotFound, "not_found"))
			return
		}
		if st := m.cfg.Engine.State(); strings.HasSuffix(st.Model, "/"+x.File) {
			m.cfg.Engine.Stop()
		}
		if err := os.Remove(filepath.Join(m.cfg.ModelsDir, x.File)); err != nil {
			api.Fail(w, api.NotMineError(filepath.Join(m.cfg.ModelsDir, x.File), api.NewError(http.StatusForbidden, "library_not_writable")))
			return
		}
		m.changed()
		ok(w)
	})
	mux.HandleFunc("POST /api/assistant/settings", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Searx   *string `json:"searx"`
			IdleMin *int    `json:"idle_min"`
			Speak   *bool   `json:"speak"`
		}
		if !decode(w, r, &b) {
			return
		}
		m.mu.Lock()
		if b.Searx != nil {
			s := strings.TrimSpace(*b.Searx)
			if s != "" && !strings.HasPrefix(s, "https://") && !strings.HasPrefix(s, "http://") {
				m.mu.Unlock()
				api.Fail(w, api.NewError(http.StatusBadRequest, "assistant_bad_url"))
				return
			}
			m.settings.Searx = s
		}
		if b.IdleMin != nil && *b.IdleMin >= 1 && *b.IdleMin <= 240 {
			m.settings.IdleMin = *b.IdleMin
			if l, isLlama := m.cfg.Engine.(*Llama); isLlama {
				l.mu.Lock()
				l.Idle = time.Duration(*b.IdleMin) * time.Minute
				l.mu.Unlock()
			}
		}
		if b.Speak != nil {
			m.settings.Speak = *b.Speak
		}
		m.mu.Unlock()
		m.saveSettings()
		if b.Speak != nil && !*b.Speak {
			m.stopSpeech()
		}
		ok(w)
	})
	mux.HandleFunc("GET /api/assistant/conversations", func(w http.ResponseWriter, r *http.Request) { api.OK(w, m.list()) })
	mux.HandleFunc("GET /api/assistant/conversations/{id}", func(w http.ResponseWriter, r *http.Request) {
		c, err := m.load(r.PathValue("id"))
		if err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, c)
	})
	mux.HandleFunc("POST /api/assistant/conversations/delete", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ ID string }
		if !decode(w, r, &b) {
			return
		}
		if b.ID == "*" { // tout l'historique
			for _, c := range m.list() {
				p, _ := m.convPath(c.ID)
				os.Remove(p)
			}
		} else if p, valid := m.convPath(b.ID); valid {
			os.Remove(p)
		}
		api.OK(w, m.list())
	})
	mux.HandleFunc("POST /api/assistant/ask", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Conversation string  `json:"conversation"`
			Message      string  `json:"message"`
			Sources      Sources `json:"sources"`
		}
		if !decode(w, r, &b) {
			return
		}
		c, err := m.ask(b.Conversation, b.Message, b.Sources)
		if err != nil {
			api.Fail(w, err)
			return
		}
		m.bus.Publish("assistant.started", map[string]any{"conversation": c.ID, "title": c.Title})
		api.OK(w, c)
	})
	// Document cité dans une réponse (source « Mes documents ») : ouvert avec son application, seulement s'il
	// est dans les dossiers fouillés.
	mux.HandleFunc("POST /api/assistant/open-doc", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Path string `json:"path"`
		}
		if !decode(w, r, &b) {
			return
		}
		if !m.cfg.Documents.Allowed(b.Path) || m.cfg.OpenDoc == nil {
			api.Fail(w, api.ErrBadRequest)
			return
		}
		if err := m.cfg.OpenDoc(b.Path); err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, nil)
	})
	mux.HandleFunc("POST /api/assistant/stop", func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		if m.stop != nil {
			m.stop()
		}
		m.mu.Unlock()
		m.stopSpeech()
		ok(w)
	})
	// Arrêter la lecture à voix haute (la réponse continue de s'écrire).
	mux.HandleFunc("POST /api/assistant/speech/stop", func(w http.ResponseWriter, r *http.Request) {
		m.stopSpeech()
		api.OK(w, nil)
	})
}

func (m *Module) Start(ctx context.Context, b *bus.Bus) {
	m.bus = b
	if m.cfg.Speaker != nil {
		m.cfg.Speaker.Watch(func(on bool) {
			m.mu.Lock()
			same := m.speaking == on
			m.speaking = on
			m.mu.Unlock()
			if !same {
				b.Publish("assistant.speech", map[string]bool{"speaking": on})
			}
		})
	}
	if l, isLlama := m.cfg.Engine.(*Llama); isLlama {
		l.Idle = time.Duration(m.settings.IdleMin) * time.Minute
		go l.Reap(ctx)
	}
	// État du moteur (mémoire utilisée) : publié tant qu'il tourne ; arrêté, plus aucun réveil jusqu'au
	// prochain lancement (llama-server).
	go func() {
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		last := ""
		l, isLlama := m.cfg.Engine.(*Llama)
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				st := m.cfg.Engine.State()
				key := fmt.Sprintf("%s|%d", st.State, st.RSSMB/10)
				if key != last {
					last = key
					b.Publish("assistant.engine", st)
				}
				if isLlama {
					if started := l.Started(); !l.Running() {
						select {
						case <-ctx.Done():
							return
						case <-started:
						}
					}
				}
			}
		}
	}()
}

var errUntrusted = errors.New("modèle déposé par un autre compte, différent de celui du catalogue")

// verified : modèle d'un autre compte déjà vérifié (inode, date de changement non falsifiable, taille).
type verified struct {
	Ino   uint64 `json:"ino"`
	Ctime int64  `json:"ctime"`
	Size  int64  `json:"size"`
}

// trusted : le modèle peut être chargé. Téléchargé par ce compte (vérifié à la fin du téléchargement) :
// oui. Déposé par un autre compte du dossier partagé : sa somme SHA-256 est comparée à celle du catalogue
// avant le premier chargement (un fichier piégé viserait l'analyseur de llama-server), puis retenue tant
// que le fichier ne change pas (le bit sticky et les droits 0644 empêchent les autres de le remplacer).
func (m *Module) trusted(ctx context.Context, path string, x catalog.Model, onCheck func()) error {
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return fmt.Errorf("%w : %s", errUntrusted, path)
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || st.Uid == uint32(os.Getuid()) || st.Uid == 0 {
		return nil
	}
	cache := filepath.Join(m.cfg.DataDir, "verified-models.json")
	seen := map[string]verified{}
	if b, err := os.ReadFile(cache); err == nil {
		_ = json.Unmarshal(b, &seen)
	}
	now := verified{Ino: st.Ino, Ctime: st.Ctim.Nano(), Size: fi.Size()}
	if seen[x.File] == now {
		return nil
	}
	if onCheck != nil {
		onCheck()
	}
	sum, err := download.SHA256File(ctx, path)
	if err != nil {
		return err
	}
	if !strings.EqualFold(sum, x.SHA256) {
		return fmt.Errorf("%w : %s", errUntrusted, path)
	}
	seen[x.File] = now
	if b, err := json.Marshal(seen); err == nil {
		_ = os.MkdirAll(m.cfg.DataDir, 0o700)
		_ = osutil.WriteFile(cache, b, 0o600)
	}
	return nil
}
