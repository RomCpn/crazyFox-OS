package copytorrents

import (
	"bufio"
	"bytes"
	"context"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/osutil"
)

// Exclusions, appliquées aussi à la suppression : fichiers cachés, téléchargements en cours de
// qBittorrent (.!qB) et de Transmission (.part).
var excludes = []string{".*", "*.!qB", "*.part"}

func excluded(name string) bool {
	return strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".!qB") || strings.HasSuffix(name, ".part")
}

// baseArgs : dossier copié tel quel (barre finale) à la racine imposée par rrsync au PC de destination.
// Dates des fichiers gardées, pas celles des dossiers (-O : un dossier du PC de destination qui
// n'appartient pas au compte ferait échouer chaque copie) ; un fichier déjà présent n'est jamais remplacé.
// -8 : noms accentués écrits tels quels dans la sortie (sinon « \#303\#251 » avec LC_ALL=C), relus ensuite
// comme chemins.
func (m *Module) baseArgs() []string {
	args := []string{"-rtO8", "-e", m.sshCommand()}
	for _, e := range excludes {
		args = append(args, "--exclude="+e)
	}
	return args
}

func target(c Config) string { return c.User + "@" + c.Host + ":" }

func source(c Config) string { return strings.TrimSuffix(c.Source, "/") + "/" }

func rsyncCmd(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "rsync", args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C") // nombres sans espaces ni virgules à la française
	return cmd
}

// failure : clé de traduction d'une erreur de rsync ou de ssh (stderr).
func failure(stderr string, code int) string {
	switch {
	case strings.Contains(stderr, "Host key verification failed"), strings.Contains(stderr, "REMOTE HOST IDENTIFICATION HAS CHANGED"):
		return "ct_host_key"
	case strings.Contains(stderr, "Permission denied"):
		return "ct_denied"
	case strings.Contains(stderr, "No route to host"), strings.Contains(stderr, "Connection timed out"),
		strings.Contains(stderr, "Connection refused"), strings.Contains(stderr, "Could not resolve"):
		return "ct_unreachable"
	case strings.Contains(stderr, "No space left"):
		return "ct_no_space"
	case code == 23 || code == 24:
		return "ct_partial"
	}
	return "ct_failed"
}

// item : ligne --out-format='%i|%l|%n' de rsync. Un fichier envoyé commence par « <f » vers un autre
// ordinateur (« >f » en copie locale), un fichier identique par « .f ».
type item struct {
	flags string
	size  int64
	path  string
}

// sent : fichier transféré (ou à transférer, en essai à blanc).
func (it item) sent() bool {
	return strings.HasPrefix(it.flags, "<f") || strings.HasPrefix(it.flags, ">f")
}

func parseItems(out []byte) []item {
	var items []item
	for _, l := range strings.Split(string(out), "\n") {
		f := strings.SplitN(l, "|", 3)
		if len(f) != 3 || strings.HasSuffix(f[2], "/") {
			continue // dossiers
		}
		size, _ := strconv.ParseInt(f[1], 10, 64)
		items = append(items, item{flags: f[0], size: size, path: f[2]})
	}
	return items
}

// dryRun : essai à blanc de from vers le PC de destination, fichiers qui y manquent.
func (m *Module) dryRun(ctx context.Context, c Config, from string, extra []string) ([]item, error) {
	args := append(append(m.baseArgs(), extra...), "-n", "--ignore-existing", "--out-format=%i|%l|%n", from, target(c))
	var stderr bytes.Buffer
	cmd := rsyncCmd(ctx, args...)
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		log.Printf("utilitaire torrent : essai à blanc : %v %s", err, stderr.String())
		return nil, api.NewError(http.StatusBadGateway, failure(stderr.String(), exitCode(err)))
	}
	var sent []item
	for _, it := range parseItems(out) {
		if it.sent() {
			sent = append(sent, it)
		}
	}
	return sent, nil
}

// plan : ce que la copie enverrait, les fichiers absents du PC de destination sous leur nom d'origine
// comme sous leur nom nettoyé (déjà envoyé nettoyé, ou avant le nettoyage : jamais en double là-bas),
// sans ceux du registre des envois (renommés là-bas depuis). match : chercher aussi là-bas un fichier de
// la même taille pour chaque fichier proposé (sent.go).
func (m *Module) plan(ctx context.Context, match bool) (*Plan, error) {
	m.mu.Lock()
	c := m.cfg
	m.mu.Unlock()
	if err := m.check(c); err != nil {
		return nil, err
	}
	if m.mock {
		return m.mockPlan(ctx, c, match), nil
	}
	before := snapshot(c.Source)
	items, err := m.dryRun(ctx, c, source(c), nil)
	if err != nil {
		return nil, err
	}
	files := make([]File, 0, len(items))
	for _, it := range items {
		files = append(files, File{Path: it.path, Size: it.size})
	}
	files = withClean(files, c)
	var renamed []File
	for _, f := range files {
		if f.Clean != "" {
			renamed = append(renamed, f)
		}
	}
	if len(renamed) > 0 {
		st, err := newStage(c.Source)
		if err != nil {
			return nil, err
		}
		defer st.remove()
		for i, f := range files {
			if f.Clean != "" && st.add(c.Source, f.Path, f.Clean) != nil {
				files[i].Clean = "" // nom illisible (caractère de contrôle, échappé par rsync) : gardé tel quel
			}
		}
		items, err := m.dryRun(ctx, c, st.root(), st.args())
		if err != nil {
			return nil, err
		}
		missing := map[string]bool{}
		for _, it := range items {
			missing[it.path] = true
		}
		files = slices.DeleteFunc(files, func(f File) bool { return f.Clean != "" && !missing[f.Clean] })
	}
	files = m.withRegistry(c, files, before)
	if match {
		files = m.withMatches(ctx, c, files)
	}
	return newPlan(files), nil
}

// withClean : nom nettoyé de chaque fichier, sauf s'il prendrait la place d'un autre de la liste.
func withClean(files []File, c Config) []File {
	used := map[string]bool{}
	for _, f := range files {
		used[f.Path] = true
	}
	for i, f := range files {
		if cl := CleanPath(f.Path, c); cl != f.Path && !used[cl] {
			files[i].Clean = cl
			used[cl] = true
		}
	}
	return files
}

func newPlan(files []File) *Plan {
	p := &Plan{Files: files}
	paths := make([]string, len(files))
	for i, f := range files {
		p.Bytes += f.Size
		paths[i] = f.Path
	}
	p.Tags = Tags(paths)
	return p
}

// Pick : fichier coché dans la liste, envoyé sous son nom nettoyé ou non.
type Pick struct {
	Path  string `json:"path"`
	Clean bool   `json:"clean"`
}

// choose : les fichiers de la liste qui sont cochés (picks nil : tous, nettoyés, sauf ceux qui ont sans
// doute déjà leur pareil là-bas, Found). Un chemin inconnu de la liste est ignoré : seuls des fichiers vus
// par rsync dans le dossier des torrents partent.
func choose(p *Plan, picks []Pick) *Plan {
	if picks == nil {
		return newPlan(slices.DeleteFunc(slices.Clone(p.Files), func(f File) bool { return f.Found != "" }))
	}
	want := map[string]bool{}
	for _, k := range picks {
		want[k.Path] = k.Clean
	}
	var files []File
	for _, f := range p.Files {
		clean, ok := want[f.Path]
		if !ok {
			continue
		}
		if !clean {
			f.Clean = ""
		}
		files = append(files, f)
	}
	return newPlan(files)
}

func (m *Module) check(c Config) error {
	switch {
	case !m.tools():
		return api.NewError(http.StatusServiceUnavailable, "ct_no_tools")
	case c.Host == "" || c.User == "" || c.Dest == "":
		return api.NewError(http.StatusBadRequest, "ct_no_host")
	case m.fingerprint(c.Host) == "" && !m.mock:
		return api.NewError(http.StatusBadRequest, "ct_no_fingerprint")
	}
	if fi, err := os.Stat(c.Source); err != nil || !fi.IsDir() {
		return api.NewError(http.StatusBadRequest, "ct_no_source")
	}
	return nil
}

func exitCode(err error) int {
	if e, ok := err.(*exec.ExitError); ok {
		return e.ExitCode()
	}
	return -1
}

// Auto : fin d'un torrent. Copie si l'option est cochée et le PC de destination prêt ; pendant une copie,
// une autre suivra (le nouveau fichier n'était peut-être pas dans la liste).
func (m *Module) Auto() {
	m.mu.Lock()
	c := m.cfg
	if !c.Auto || !m.ready(c) {
		m.mu.Unlock()
		return
	}
	if m.running != "" {
		m.pending = true
		m.mu.Unlock()
		return
	}
	m.mu.Unlock()
	if err := m.Run(true, nil); err != nil {
		log.Printf("utilitaire torrent : copie automatique impossible : %v", err)
	}
}

// Run lance la copie en arrière-plan : liste, envoi des fichiers cochés (picks nil : tous, noms nettoyés)
// avec progression (événements copy-torrents.state), vérification, puis suppression facultative.
func (m *Module) Run(auto bool, picks []Pick) error {
	m.mu.Lock()
	c := m.cfg
	if m.running != "" {
		m.mu.Unlock()
		return api.NewError(http.StatusConflict, "ct_busy")
	}
	if err := m.check(c); err != nil {
		m.mu.Unlock()
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.running, m.cancel, m.progress = "copy", cancel, &Progress{}
	m.mu.Unlock()
	m.publish()
	go func() {
		r := m.copy(ctx, c, picks)
		r.Auto, r.Time = auto, time.Now().UnixMilli()
		cancel()
		m.mu.Lock()
		m.running, m.cancel, m.progress, m.last = "", nil, nil, &r
		again := m.pending
		m.pending = false
		m.mu.Unlock()
		m.publish()
		if m.Notify != nil && (r.Copied > 0 || r.Deleted > 0 || !r.OK) && r.Error != "ct_cancelled" {
			m.Notify(r, c.Host)
		}
		if again && r.OK {
			m.Auto()
		}
	}()
	return nil
}

func (m *Module) setProgress(f func(p *Progress)) {
	m.mu.Lock()
	if m.progress != nil {
		f(m.progress)
	}
	m.mu.Unlock()
}

// copy : liste, envoi, vérification, suppression. Toujours un bilan, jamais d'erreur perdue. Les fichiers
// partent d'un dossier d'envoi (stage) où ils portent leur nom à l'arrivée.
func (m *Module) copy(ctx context.Context, c Config, picks []Pick) Result {
	plan, err := m.plan(ctx, picks == nil) // copie automatique : sans les fichiers sans doute déjà là-bas
	if err != nil {
		return Result{Error: errKey(err)}
	}
	plan = choose(plan, picks)
	m.setProgress(func(p *Progress) { p.Total, p.Count = plan.Bytes, len(plan.Files) })
	m.publish()
	if m.mock {
		return m.mockCopy(ctx, plan)
	}
	r := Result{}
	st, err := newStage(c.Source)
	if err != nil {
		return Result{Error: "ct_failed", Detail: err.Error()}
	}
	defer st.remove()
	for _, f := range plan.Files {
		dest := f.Path
		if f.Clean != "" {
			dest = f.Clean
		}
		if err := st.add(c.Source, f.Path, dest); err != nil {
			log.Printf("utilitaire torrent : %s laissé de côté : %v", f.Path, err) // nom illisible, ou supprimé entre-temps
		}
	}
	if len(plan.Files) > 0 {
		// Sans --partial : un fichier interrompu est jeté au PC de destination (il n'y prend son nom qu'une
		// fois complet) et renvoyé en entier la fois suivante. Avec rrsync, --partial-dir ne garde pas le
		// morceau (dossier passé en /proc/self/fd/…, vérifié), et --partial laisserait un fichier tronqué
		// sous son vrai nom, que --ignore-existing ne remplacerait jamais.
		args := append(append(m.baseArgs(), st.args()...), "--ignore-existing", "--chmod=D755,F644",
			"--info=progress2", "--out-format=%i|%l|%n", st.root(), target(c))
		cmd := rsyncCmd(ctx, args...)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGINT) } // morceau gardé à part
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, _ := cmd.StdoutPipe()
		if err := cmd.Start(); err != nil {
			return Result{Error: "ct_failed", Detail: err.Error()}
		}
		last := time.Time{}
		var cur *item // fichier en cours : compté envoyé quand le suivant commence, ou à la fin réussie
		// Registre des envois : chemin d'origine : taille, inscrit même après une copie interrompue.
		done := map[string]int64{}
		defer func() { m.updateSent(c, done, nil) }()
		finish := func() {
			if cur != nil {
				r.Copied++
				r.Bytes += cur.size
				if rel, ok := st.orig[cur.path]; ok {
					done[rel] = cur.size
				}
				cur = nil
			}
		}
		sc := bufio.NewScanner(out)
		sc.Split(osutil.ScanLinesCR)
		for sc.Scan() {
			l := sc.Text()
			if b, speed, eta, ok := osutil.ParseRsyncProgress(l); ok {
				m.setProgress(func(p *Progress) {
					p.Bytes, p.Speed, p.ETA = min(b, p.Total), speed, eta
					if p.Total > 0 {
						p.Percent = float64(p.Bytes) * 100 / float64(p.Total)
					}
				})
			} else if its := parseItems([]byte(l)); len(its) == 1 && its[0].sent() {
				finish()
				cur = &its[0]
				m.setProgress(func(p *Progress) { p.File, p.Done = cur.path, r.Copied })
			}
			if time.Since(last) > 500*time.Millisecond { // la page suit sans être noyée d'événements
				last = time.Now()
				m.publish()
			}
		}
		err := cmd.Wait()
		if err == nil {
			finish()
		}
		if ctx.Err() != nil {
			return Result{Error: "ct_cancelled", Copied: r.Copied, Bytes: r.Bytes}
		}
		if err != nil {
			log.Printf("utilitaire torrent : copie : %v %s", err, stderr.String())
			return Result{Error: failure(stderr.String(), exitCode(err)), Copied: r.Copied, Bytes: r.Bytes}
		}
	}
	r.OK = true
	if !c.DeleteAfter {
		return r
	}
	// Vérification de tout le dossier (aussi ce qui était déjà là-bas) sous le nom d'origine, puis sous le
	// nom nettoyé (fichiers envoyés nettoyés, cette fois ou une autre).
	same, different, err := m.verify(ctx, c, source(c), nil)
	if err == nil {
		err = m.verifyCleaned(ctx, c, same, &different)
	}
	if err != nil {
		r.OK, r.Error = false, errKey(err)
		return r
	}
	slices.Sort(different)
	r.Different = slices.Compact(different)
	r.Deleted = DeleteVerified(c.Source, same)
	return r
}

func errKey(err error) string {
	if e, ok := err.(*api.Error); ok {
		return e.Code
	}
	return "ct_failed"
}

// verify : fichiers de from présents au PC de destination avec la même taille (same), et ceux qui y
// existent avec une autre taille (different, jamais remplacés ni supprimés ici).
func (m *Module) verify(ctx context.Context, c Config, from string, extra []string) (same map[string]bool, different []string, err error) {
	args := append(append(m.baseArgs(), extra...), "-n", "--size-only", "-ii", "--out-format=%i|%l|%n", from, target(c))
	var stderr bytes.Buffer
	cmd := rsyncCmd(ctx, args...)
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		log.Printf("utilitaire torrent : vérification : %v %s", err, stderr.String())
		return nil, nil, api.NewError(http.StatusBadGateway, failure(stderr.String(), exitCode(err)))
	}
	same = map[string]bool{}
	for _, it := range parseItems(out) {
		switch {
		case strings.HasPrefix(it.flags, ".f"):
			same[it.path] = true
		case it.sent() && !strings.Contains(it.flags, "+++"):
			different = append(different, it.path)
		}
	}
	return same, different, nil
}

// verifyCleaned ajoute à same les fichiers du dossier présents là-bas sous leur nom nettoyé.
func (m *Module) verifyCleaned(ctx context.Context, c Config, same map[string]bool, different *[]string) error {
	st, err := newStage(c.Source)
	if err != nil {
		return err
	}
	defer st.remove()
	for _, rel := range sourceFiles(c.Source) {
		if cl := CleanPath(rel, c); cl != rel {
			if err := st.add(c.Source, rel, cl); err != nil {
				return err
			}
		}
	}
	if len(st.orig) == 0 {
		return nil
	}
	found, diff, err := m.verify(ctx, c, st.root(), st.args())
	for dest := range found {
		same[st.orig[dest]] = true
	}
	*different = append(*different, diff...)
	return err
}

// sourceFiles : fichiers ordinaires du dossier (chemins relatifs), sans les exclus de la copie.
func sourceFiles(src string) []string {
	var out []string
	_ = filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == src {
			return nil
		}
		if excluded(d.Name()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() {
			rel, _ := filepath.Rel(src, path)
			out = append(out, rel)
		}
		return nil
	})
	return out
}

// DeleteVerified supprime de src les fichiers de same (chemins relatifs vérifiés au PC de destination),
// puis les dossiers vidés, sauf ceux du premier niveau (le rangement : FILMS, SERIES…). Les liens
// symboliques ne sont pas suivis ; les fichiers exclus de la copie ne sont jamais touchés.
func DeleteVerified(src string, same map[string]bool) int {
	deleted := 0
	var dirs []string
	_ = filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == src {
			return nil
		}
		if excluded(d.Name()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(src, path)
		if d.IsDir() {
			if strings.Contains(rel, "/") {
				dirs = append(dirs, path)
			}
			return nil
		}
		if d.Type().IsRegular() && same[rel] {
			if os.Remove(path) == nil {
				deleted++
			}
		}
		return nil
	})
	for i := len(dirs) - 1; i >= 0; i-- { // du plus profond au moins profond
		_ = os.Remove(dirs[i]) // échoue tant que le dossier n'est pas vide
	}
	return deleted
}
