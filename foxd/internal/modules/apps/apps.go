package apps

import (
	"context"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/appscope"
	"crazyfox/foxd/internal/bus"
	"crazyfox/foxd/internal/osutil"
	"crazyfox/foxd/internal/xdg"
)

// Entrées techniques à ne jamais proposer (doublons, utilitaires internes).
var hidden = map[string]bool{
	"footclient": true, "foot-server": true, "thunar-bulk-rename": true, "thunar-settings": true,
	"debian-xterm": true, "debian-uxterm": true, "display-im6.q16": true,
	// Paquet chocolate-doom (jeu Doom de la logithèque) : Heretic, Hexen et Strife demandent des données
	// payantes absentes de Debian, et le réglage du moteur se fait aussi depuis le jeu.
	"org.chocolate_doom.Heretic": true, "org.chocolate_doom.Hexen": true, "org.chocolate_doom.Strife": true,
	"org.chocolate_doom.Setup": true,
}

type Module struct {
	mu       sync.Mutex
	locale   func() string
	desktop  string
	dirs     []string // dossiers « share » (XDG_DATA_HOME puis XDG_DATA_DIRS)
	terminal []string // commande pour les applications Terminal=true
	apps     map[string]App
	stamp    string
	bus      *bus.Bus // pour « apps.changed » ; nil avant Start (tests)
	// OnRemoved : applications listées puis disparues (désinstallées), pour retirer leurs raccourcis du
	// bureau et leurs épingles. Appelé hors du verrou, facultatif.
	OnRemoved func(ids []string)
	launch    func(id string, args []string) (int, error)
	// pids : processus lancés par foxd → application (gestionnaire de tâches), avec leur date de début
	// relevée à la première lecture (0 avant) : un numéro réutilisé par un autre programme est écarté.
	pids map[int]launchedProc
	// Index du gestionnaire de tâches : programme et dossier → application, pour la liste lue à progStamp.
	byProg, byDir map[string]string
	progStamp     string
	// ConfigHome : dossier des réglages XDG de l'utilisateur (mimeapps.list) ; configDirs : ceux du système.
	ConfigHome string
	configDirs []string
	// launched : dernier lancement de chaque application, pour ignorer les clics répétés pendant qu'elle
	// démarre (quatre Steam lancés en 3 s se sont gênés à leur mise à jour : « Failed to unzip package »).
	launched map[string]time.Time
	now      func() time.Time
	// OnTorrent : client torrent lancé (nom affiché), pour prévenir s'il démarre hors d'un VPN. Facultatif.
	OnTorrent func(name string)
}

// relaunchGuard : délai pendant lequel un second lancement de la même application est ignoré.
const relaunchGuard = 5 * time.Second

// New : locale renvoie la langue courante (ex. « fr »).
func New(locale func() string) *Module {
	dataHome := xdg.DataHome()
	dataDirs := os.Getenv("XDG_DATA_DIRS")
	if dataDirs == "" {
		dataDirs = "/usr/local/share:/usr/share"
	}
	dirs := append([]string{dataHome}, filepath.SplitList(dataDirs)...)
	dirs = append(dirs, filepath.Join(dataHome, "flatpak/exports/share"), "/var/lib/flatpak/exports/share")
	configHome := xdg.ConfigHome()
	configDirs := os.Getenv("XDG_CONFIG_DIRS")
	if configDirs == "" {
		configDirs = "/etc/xdg"
	}
	return &Module{locale: locale, desktop: "CrazyFox", dirs: dirs, terminal: []string{"foot", "-e"}, launch: start,
		ConfigHome: configHome, configDirs: filepath.SplitList(configDirs)}
}

// NewMock lit les .desktop d'un dossier de démonstration et ne lance rien.
func NewMock(share string, locale func() string) *Module {
	m := New(locale)
	m.dirs = []string{share}
	m.launch = func(id string, args []string) (int, error) { log.Printf("[mock] lancement : %v", args); return 0, nil }
	return m
}

func (m *Module) Name() string { return "apps" }

// Start surveille les dossiers d'applications : une application installée (apt, Flatpak, .deb)
// ou retirée est signalée aux pages (« apps.changed »), qui rechargent la liste. Surveillance inotify des
// dossiers « applications » (rien au repos ; avant, relecture toutes les 10 s), et relecture à chaque
// demande de la liste (la logithèque la redemande dès la fin d'une opération). Un dossier existant
// impossible à surveiller : relecture toutes les 10 s, comme avant.
func (m *Module) Start(ctx context.Context, b *bus.Bus) {
	m.mu.Lock()
	m.bus = b
	dirs := append([]string{}, m.dirs...)
	m.mu.Unlock()
	poke := make(chan struct{}, 1)
	signal := func() {
		select {
		case poke <- struct{}{}:
		default:
		}
	}
	failed := make(chan struct{}, len(dirs))
	for _, d := range dirs {
		go func(dir string) {
			err := osutil.WatchDir(ctx, dir, func(n string) bool { return strings.HasSuffix(n, ".desktop") }, signal)
			// Dossier et parent absents (Flatpak pas encore installé) : rien à surveiller ; la logithèque
			// redemande la liste après chaque installation.
			if _, statErr := os.Stat(dir); err != nil && statErr == nil {
				failed <- struct{}{}
			}
		}(filepath.Join(d, "applications"))
	}
	go func() {
		var tick <-chan time.Time
		for {
			select {
			case <-ctx.Done():
				return
			case <-failed:
				if tick == nil {
					t := time.NewTicker(10 * time.Second)
					defer t.Stop()
					tick = t.C
				}
				continue
			case <-poke:
				time.Sleep(time.Second) // un paquet installe ou retire plusieurs fichiers : une seule relecture
			case <-tick:
			}
			m.mu.Lock()
			m.refresh()
			m.mu.Unlock()
		}
	}()
}

func (m *Module) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/apps", func(w http.ResponseWriter, r *http.Request) {
		list := m.List()
		api.OK(w, list)
	})
	mux.HandleFunc("GET /api/apps/icon/{id}", func(w http.ResponseWriter, r *http.Request) {
		path := m.iconPath(r.PathValue("id"))
		if path == "" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "max-age=86400")
		if strings.HasSuffix(path, ".svg") {
			w.Header().Set("Content-Type", "image/svg+xml")
		}
		http.ServeFile(w, r, path)
	})
	mux.HandleFunc("POST /api/apps/open-url", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			URL string `json:"url"`
		}
		if err := api.Decode(r, &body); err != nil {
			api.Fail(w, err)
			return
		}
		if err := m.openURL(body.URL); err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, nil)
	})
	mux.HandleFunc("GET /api/apps/defaults", func(w http.ResponseWriter, r *http.Request) {
		api.OK(w, m.Defaults())
	})
	mux.HandleFunc("POST /api/apps/defaults", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Role string `json:"role"`
			ID   string `json:"id"`
		}
		if err := api.Decode(r, &body); err != nil {
			api.Fail(w, err)
			return
		}
		if err := m.SetDefault(body.Role, body.ID); err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, m.Defaults())
	})
	mux.HandleFunc("POST /api/apps/launch", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ID string `json:"id"`
			// Repeat : lancement voulu même juste après un autre (raccourci clavier : deux terminaux de suite).
			Repeat bool `json:"repeat"`
		}
		if err := api.Decode(r, &body); err != nil {
			api.Fail(w, err)
			return
		}
		if err := m.launchApp(body.ID, body.Repeat); err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, nil)
	})
}

// openURL : adresse web ouverte dans le navigateur par défaut (lien d'une page du shell).
func (m *Module) openURL(u string) error {
	if !(strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://")) || strings.ContainsAny(u, " \n\r") || len(u) > 4096 {
		return api.ErrBadRequest
	}
	_, err := m.launch("xdg-open", []string{"xdg-open", u})
	return err
}

// List renvoie les applications triées par nom (rechargées si un dossier a changé).
func (m *Module) List() []App {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.refresh()
	out := make([]App, 0, len(m.apps))
	for _, a := range m.apps {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

func (m *Module) Launch(id string) error { return m.launchApp(id, false) }

// launchApp : repeat ignore la protection contre les clics répétés.
func (m *Module) launchApp(id string, repeat bool) error {
	m.mu.Lock()
	m.refresh()
	app, found := m.apps[id]
	m.mu.Unlock()
	if !found {
		// Application masquée ou absente (programme introuvable dans le PATH : TryExec) : noté pour les rapports.
		log.Printf("applications : %s introuvable ou masquée, lancement impossible", id)
		return api.NewError(http.StatusNotFound, "not_found")
	}
	args := splitExec(app.exec)
	if len(args) == 0 {
		return api.ErrBadRequest
	}
	torrent, isTorrent := torrentClients[filepath.Base(args[0])]
	if app.terminal {
		args = append(append([]string{}, m.terminal...), args...)
	}
	m.mu.Lock()
	now := time.Now()
	if m.now != nil {
		now = m.now()
	}
	if last, ok := m.launched[id]; ok && !repeat && now.Sub(last) < relaunchGuard {
		m.mu.Unlock()
		log.Printf("applications : %s déjà en cours de lancement, clic ignoré", id)
		return nil
	}
	if m.launched == nil {
		m.launched = map[string]time.Time{}
	}
	m.launched[id] = now
	m.mu.Unlock()
	if id == qbittorrentID {
		if err := seedQBittorrent(m.ConfigHome); err != nil {
			log.Printf("qBittorrent : port des pairs non réglé : %v", err)
		}
	}
	pid, err := m.launch(id, args)
	if err != nil {
		log.Printf("applications : lancement de %s impossible : %v", id, err)
		return err
	}
	m.noteLaunch(pid, id)
	if isTorrent && m.OnTorrent != nil {
		m.OnTorrent(torrent)
	}
	return nil
}

func (m *Module) iconPath(id string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.refresh()
	app, found := m.apps[id]
	if !found {
		return ""
	}
	return findIcon(app.icon, iconThemes, m.dirs)
}

// refresh relit les .desktop si la langue ou la date de modification d'un dossier a changé.
func (m *Module) refresh() {
	locale := m.locale()
	var stamp strings.Builder
	stamp.WriteString(locale)
	for _, d := range m.dirs {
		if st, err := os.Stat(filepath.Join(d, "applications")); err == nil {
			stamp.WriteString(st.ModTime().String())
		}
	}
	if stamp.String() == m.stamp && m.apps != nil {
		return
	}
	// Liste déjà lue une fois : le changement est signalé aux pages, quelle que soit la relecture qui
	// le trouve (avant, seule celle des 10 s le signalait : une relecture demandée entre-temps l'effaçait).
	if m.apps != nil && m.bus != nil {
		defer m.bus.Publish("apps.changed", nil)
	}
	old := m.apps
	defer func() {
		var gone []string
		for id := range old {
			if _, ok := m.apps[id]; !ok {
				gone = append(gone, id)
			}
		}
		if len(gone) > 0 && m.OnRemoved != nil {
			sort.Strings(gone)
			go m.OnRemoved(gone)
		}
	}()
	m.stamp = stamp.String()
	m.apps = map[string]App{}
	for _, d := range m.dirs {
		root := filepath.Join(d, "applications")
		_ = filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() || !strings.HasSuffix(path, ".desktop") {
				return nil
			}
			rel, _ := filepath.Rel(root, path)
			id := strings.TrimSuffix(strings.ReplaceAll(rel, string(filepath.Separator), "-"), ".desktop")
			if _, seen := m.apps[id]; seen || hidden[id] {
				return nil // le premier trouvé gagne (dossier utilisateur prioritaire)
			}
			kv, err := parseFile(path)
			if err != nil {
				return nil
			}
			if app, show := toApp(id, path, kv, locale, m.desktop); show {
				app.HasIcon = findIcon(app.icon, iconThemes, m.dirs) != ""
				m.apps[id] = app
			}
			return nil
		})
	}
}

// start lance le programme détaché de foxd (nouvelle session, sorties ignorées), dans son propre groupe
// systemd : il survit à un redémarrage de foxd.
func start(id string, args []string) (int, error) {
	home, _ := os.UserHomeDir()
	pid, err := appscope.Launch(home, id, args)
	if err != nil {
		log.Printf("lancement impossible %v : %v", args, err)
		return 0, api.ErrUnavailable
	}
	return pid, nil
}
