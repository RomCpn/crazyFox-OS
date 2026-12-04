package apps

import (
	"os/exec"
	"path/filepath"
	"strings"
)

// Reconnaissance des applications dans les processus, pour le gestionnaire de tâches : processus lancé
// par foxd (menu, barre, bureau), sinon programme de la ligne Exec d'un .desktop.

type launchedProc struct {
	id    string
	start uint64
}

// Programmes trop génériques pour désigner une application (Exec=python3 /usr/bin/outil…).
var genericPrograms = map[string]bool{
	"sh": true, "bash": true, "env": true, "python": true, "python3": true, "perl": true, "java": true,
	"flatpak": true, "sudo": true, "pkexec": true, "gtk-launch": true, "xdg-open": true, "wine": true, "mono": true,
}

func (m *Module) noteLaunch(pid int, id string) {
	if pid <= 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pids == nil {
		m.pids = map[int]launchedProc{}
	}
	// Liste bornée : les plus anciens lancements, sans doute terminés, n'ont plus d'intérêt.
	if len(m.pids) >= 128 {
		m.pids = map[int]launchedProc{}
	}
	m.pids[pid] = launchedProc{id: id}
}

// AppDirs : dossiers « applications » lus (fichiers .desktop).
func (m *Module) AppDirs() []string {
	out := make([]string, len(m.dirs))
	for i, d := range m.dirs {
		out[i] = filepath.Join(d, "applications")
	}
	return out
}

// NameOf : nom affiché d'une application (identifiant lui-même si elle est inconnue).
func (m *Module) NameOf(id string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.refresh()
	if a, ok := m.apps[id]; ok {
		return a.Name
	}
	return id
}

// Running : application reconnue dans un processus.
type Running struct {
	ID      string
	Name    string
	HasIcon bool
}

// Matcher renvoie une fonction de reconnaissance valable pour une lecture des processus (index des
// programmes construit une fois). scope : application du groupe systemd du processus (lancement par
// foxd, appscope), vide sinon ; start : date de début du processus (champ 22 de /proc/<pid>/stat) ;
// exe : programme réel (/proc/<pid>/exe) ; argv0 : premier mot de sa ligne de commande.
func (m *Module) Matcher() func(scope string, pid int, start uint64, exe, argv0 string) (Running, bool) {
	m.mu.Lock()
	m.refresh()
	// Index des programmes, refait seulement quand la liste des applications change (recherche dans le PATH).
	if m.progStamp != m.stamp {
		m.byProg, m.byDir = map[string]string{}, map[string]string{}
		// Même programme pour plusieurs entrées (mousepad, et « mousepad --preferences » pour ses réglages) :
		// l'entrée qui le lance sans option l'emporte, puis la première par ordre alphabétique.
		better := func(a, b App) bool {
			na, nb := len(splitExec(a.exec)), len(splitExec(b.exec))
			return na < nb || na == nb && a.ID < b.ID
		}
		for _, a := range m.apps {
			names, dir := programNames(a.exec)
			for _, p := range names {
				if cur, seen := m.byProg[p]; !seen || better(a, m.apps[cur]) {
					m.byProg[p] = a.ID
				}
			}
			if _, seen := m.byDir[dir]; dir != "" && !seen {
				m.byDir[dir] = a.ID
			}
		}
		m.progStamp = m.stamp
	}
	byProg, byDir, apps := m.byProg, m.byDir, m.apps
	m.mu.Unlock()
	run := func(a App) Running { return Running{ID: a.ID, Name: a.Name, HasIcon: a.HasIcon} }
	return func(scope string, pid int, start uint64, exe, argv0 string) (Running, bool) {
		m.mu.Lock()
		l, launched := m.pids[pid]
		if launched {
			switch {
			case l.start == 0:
				l.start = start
				m.pids[pid] = l
			case l.start != start: // numéro réutilisé par un autre processus
				delete(m.pids, pid)
				launched = false
			}
		}
		m.mu.Unlock()
		if launched {
			if a, ok := apps[l.id]; ok {
				return run(a), true
			}
		}
		for _, name := range []string{filepath.Base(exe), filepath.Base(argv0)} {
			if name == "." || name == "/" || name == "" {
				continue
			}
			// firefox → firefox-bin, et programmes renommés de la même façon.
			for _, n := range []string{name, strings.TrimSuffix(name, "-bin")} {
				if a, ok := apps[byProg[n]]; ok {
					return run(a), true
				}
			}
		}
		// Groupe du lancement (programme d'une autre application ouverte par celle-ci reconnu plus haut :
		// VLC ouvert depuis Thunar), puis programme d'aide installé avec l'application
		// (/usr/lib/firefox/crashhelper).
		if a, ok := apps[scope]; ok {
			return run(a), true
		}
		if a, ok := apps[byDir[filepath.Dir(exe)]]; ok && exe != "" {
			return run(a), true
		}
		return Running{}, false
	}
}

// programNames : noms possibles du programme d'une ligne Exec (tel qu'écrit, et cible réelle du lien), et
// dossier propre de l'application (/usr/lib/firefox), hors dossiers communs des programmes.
func programNames(execLine string) (names []string, dir string) {
	args := splitExec(execLine)
	for len(args) > 0 && (filepath.Base(args[0]) == "env" || strings.Contains(args[0], "=")) {
		args = args[1:]
	}
	if len(args) == 0 || genericPrograms[filepath.Base(args[0])] {
		return nil, ""
	}
	names = []string{filepath.Base(args[0])}
	if p, err := exec.LookPath(args[0]); err == nil {
		if real, err := filepath.EvalSymlinks(p); err == nil {
			if filepath.Base(real) != names[0] {
				names = append(names, filepath.Base(real))
			}
			if d := filepath.Dir(real); !commonDirs[d] {
				dir = d
			}
		}
	}
	return names, dir
}

var commonDirs = map[string]bool{"/usr/bin": true, "/bin": true, "/usr/sbin": true, "/sbin": true, "/usr/local/bin": true,
	"/usr/games": true, "/usr/lib": true, "/usr/libexec": true, "/opt": true}
