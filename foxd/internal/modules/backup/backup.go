// Package backup : sauvegarde du dossier personnel sur une clé ou un disque USB (Réglages > Sauvegarde).
//
// La sauvegarde n'occupe qu'un dossier du disque, choisi par l'utilisateur (« Sauvegarde CrazyFox (pc) »
// par défaut) : rien d'autre n'y est lu, modifié ni supprimé. Dedans :
//   - « Dossier personnel » : copie à jour du dossier personnel (rsync) ;
//   - « Versions/<date> » : fichiers modifiés ou supprimés depuis la sauvegarde précédente (--backup-dir),
//     pour que rien ne soit perdu ;
//   - « .crazyfox-sauvegarde » : marque du dossier ; un dossier « Dossier personnel » sans elle n'est jamais
//     touché (il appartient à autre chose, et --delete l'aurait vidé).
//
// Le disque est reconnu par l'identifiant de son volume (UUID), jamais par son nom ou son port. Sauvegarde
// à la demande, et en option dès que ce disque est branché (événements d'UDisks, module storage), au plus
// une fois par heure. La place est vérifiée avant d'écrire (essai à blanc de rsync).
package backup

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/bus"
	"crazyfox/foxd/internal/modules/storage"
	"crazyfox/foxd/internal/osutil"
	"crazyfox/foxd/internal/sysinfo"
)

const (
	currentDir  = "Dossier personnel"
	versionsDir = "Versions"
	marker      = ".crazyfox-sauvegarde"
	// autoEvery : délai minimal entre deux sauvegardes automatiques (débranché puis rebranché aussitôt).
	autoEvery = time.Hour
	// margin : place laissée libre sur le disque en plus de la sauvegarde.
	margin = 100 << 20
)

// Exclusions, relatives au dossier personnel : caches, corbeille, et ce qui se retélécharge (modèles de
// l'assistant, Flatpak, jeux Steam et Epic, Proton, cours Kolibri), fichiers en cours de téléchargement.
// Les sauvegardes des jeux Windows restent : dossier users des préfixes Wine (seul drive_c/windows, recréé
// par Proton, est exclu).
var excludes = []string{
	"/.cache/", "/.local/share/Trash/", "/.local/share/crazyfox/models/", "/.local/share/flatpak/",
	"/.var/app/*/cache/", "/.var/app/*/.cache/", "/.local/share/Steam/", "/.steam/", "/snap/", "/.thumbnails/",
	"/.local/share/gvfs-metadata/", "*.part", "*.crdownload", "*.!qB", "/.torrents-en-cours/",
	// Steam en Flatpak (logithèque) : client, jeux et Proton.
	"/.var/app/com.valvesoftware.Steam/.local/share/Steam/", "/.var/app/com.valvesoftware.Steam/.steam/",
	// Epic Games Launcher : jeux (dossier Games, celui du lanceur), Proton, caches, Windows des préfixes.
	"/Games/", "/.local/share/com.epicgames.eglv2/compat/runtime/", "/.local/share/com.epicgames.eglv2/WebKitCache/",
	"/.local/share/com.epicgames.eglv2/CacheStorage/", "/.local/share/com.epicgames.eglv2/cache/",
	"/.local/share/com.epicgames.eglv2/compat/compatdata/*/pfx/drive_c/windows/",
	// Kolibri : chaînes de cours importées (se réimportent).
	"/.kolibri/content/",
}

// Config : réglages enregistrés.
type Config struct {
	VolumeUUID  string `json:"volume_uuid"`
	VolumeLabel string `json:"volume_label"` // pour l'affichage quand le disque est débranché
	DriveName   string `json:"drive_name"`
	Folder      string `json:"folder"` // chemin relatif dans le volume
	Auto        bool   `json:"auto"`
	// Keep : sauvegardes précédentes dont les fichiers modifiés ou supprimés sont gardés dans « Versions »
	// (0 : aucune, par défaut ; 1, 3 ou 10). Les plus anciennes partent après chaque sauvegarde réussie.
	Keep int `json:"keep_versions"`
	// KeyID : identifiant aléatoire écrit dans la marque du dossier de sauvegarde. Un disque qui porte le
	// même UUID (clone, copie de la clé) mais pas cet identifiant n'est jamais rempli.
	KeyID string `json:"key_id,omitempty"`
}

// Result : bilan d'une sauvegarde.
type Result struct {
	OK      bool     `json:"ok"`
	Auto    bool     `json:"auto"`
	Error   string   `json:"error,omitempty"` // clé de traduction
	Time    int64    `json:"time"`
	Copied  int      `json:"copied"`
	Bytes   int64    `json:"bytes"`
	Skipped []string `json:"skipped,omitempty"` // fichiers non copiés (nom refusé par FAT, plus de 4 Go…)
	Need    int64    `json:"need,omitempty"`    // place manquante : nécessaire et libre
	Free    int64    `json:"free,omitempty"`
}

// Progress : sauvegarde en cours.
type Progress struct {
	Phase   string  `json:"phase"` // check (préparation), copy
	Percent float64 `json:"percent"`
	Bytes   int64   `json:"bytes"`
	Total   int64   `json:"total"`
	Speed   string  `json:"speed"`
	ETA     string  `json:"eta"`
	File    string  `json:"file"`
}

// Target : disque de sauvegarde tel qu'on le voit maintenant.
type Target struct {
	Connected  bool     `json:"connected"`
	FSType     string   `json:"fs_type,omitempty"`
	Free       int64    `json:"free,omitempty"`
	Versions   int      `json:"versions"`          // dossiers de versions présents
	OldestPath string   `json:"oldest,omitempty"`  // date de la plus ancienne (nom du dossier)
	Folders    []string `json:"folders,omitempty"` // dossiers du premier niveau du volume (suggestions)
}

// State : réponse de GET /api/backup.
type State struct {
	Config  Config           `json:"config"`
	Last    *Result          `json:"last,omitempty"`
	Running *Progress        `json:"running,omitempty"`
	Target  Target           `json:"target"`
	Volumes []storage.Volume `json:"volumes"` // volumes branchés, pour choisir le disque
	Default string           `json:"default_folder"`
	Mock    bool             `json:"-"`
}

type saved struct {
	Config
	Last *Result `json:"last,omitempty"`
}

// Module : routes /api/backup.
type Module struct {
	mu      sync.Mutex
	path    string // fichier des réglages
	home    string
	store   *storage.Module
	mock    bool
	bus     *bus.Bus
	cfg     Config
	last    *Result
	running *Progress
	cancel  context.CancelFunc
	// Notify : bilan d'une sauvegarde automatique (ou démarrage), pour une notification. Facultatif.
	Notify func(r Result, label string)
	// NotifyStart : sauvegarde automatique commencée.
	NotifyStart func(label string)
}

// New : config = fichier des réglages (~/.config/crazyfox/backup.json), home = dossier sauvegardé.
func New(config, home string, store *storage.Module, mock bool) *Module {
	m := &Module{path: config, home: home, store: store, mock: mock}
	if b, err := os.ReadFile(config); err == nil {
		var s saved
		if json.Unmarshal(b, &s) == nil {
			m.cfg, m.last = s.Config, s.Last
		}
	}
	return m
}

func (m *Module) Name() string { return "backup" }

func (m *Module) Start(ctx context.Context, b *bus.Bus) {
	m.bus = b
	m.store.OnDrives(func(list []storage.Drive) { m.maybeAuto(list) })
	// Disque déjà branché à l'ouverture de la session : une fois, un peu plus tard (pas pendant le
	// démarrage, sur un disque dur lent).
	go func() {
		select {
		case <-ctx.Done():
		case <-time.After(45 * time.Second):
			if list, err := m.store.Drives(); err == nil {
				m.maybeAuto(list)
			}
		}
	}()
}

// DefaultFolder : dossier proposé, avec le nom de l'ordinateur (plusieurs PC sur un même disque).
func DefaultFolder() string {
	host, _ := os.Hostname()
	if host == "" {
		return "Sauvegarde CrazyFox"
	}
	return "Sauvegarde CrazyFox (" + host + ")"
}

// cleanFolder : chemin relatif sûr dans le volume (jamais la racine du disque ni au-dessus).
func cleanFolder(f string) (string, error) {
	f = strings.Trim(strings.TrimSpace(f), "/")
	c := filepath.Clean(f)
	if f == "" || c == "." || c == ".." || strings.HasPrefix(c, "../") || strings.ContainsAny(c, "\x00\n") {
		return "", api.NewError(http.StatusBadRequest, "backup_folder_invalid")
	}
	return c, nil
}

func (m *Module) save() {
	if err := osutil.WriteJSON(m.path, saved{m.cfg, m.last}, 0o600); err != nil {
		log.Printf("sauvegarde : réglages non enregistrés : %v", err)
	}
}

func (m *Module) publish() {
	if m.bus != nil {
		m.bus.Publish("backup.state", nil)
	}
}

// find : volume du disque de sauvegarde, s'il est branché.
func (m *Module) find(list []storage.Drive, uuid string) (storage.Volume, bool) {
	for _, d := range list {
		for _, v := range d.Volumes {
			if uuid != "" && v.UUID == uuid {
				return v, true
			}
		}
	}
	return storage.Volume{}, false
}

// State : réglages, dernier bilan, progression et disque.
func (m *Module) State() State {
	m.mu.Lock()
	cfg, last := m.cfg, m.last
	var running *Progress
	if m.running != nil {
		p := *m.running
		running = &p
	}
	m.mu.Unlock()
	s := State{Config: cfg, Last: last, Running: running, Default: DefaultFolder(), Volumes: []storage.Volume{}}
	list, _ := m.store.Drives()
	for _, d := range list {
		for _, v := range d.Volumes {
			if v.UUID != "" {
				s.Volumes = append(s.Volumes, v)
			}
		}
	}
	if v, ok := m.find(list, cfg.VolumeUUID); ok {
		s.Target = Target{Connected: true, FSType: v.FSType}
		if v.MountPoint != "" {
			s.Target.Free = sysinfo.FreeBytes(v.MountPoint)
			s.Target.Folders = topFolders(v.MountPoint)
			if cfg.Folder != "" {
				s.Target.Versions, s.Target.OldestPath = versions(filepath.Join(v.MountPoint, cfg.Folder))
			}
		}
	}
	return s
}

// topFolders : dossiers du premier niveau du volume (suggestions pour le choix du dossier).
func topFolders(root string) []string {
	entries, _ := os.ReadDir(root)
	var out []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") && !strings.HasPrefix(e.Name(), "$") && e.Name() != "System Volume Information" {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

// versions : nombre de dossiers de versions et le plus ancien.
func versions(dest string) (int, string) {
	entries, _ := os.ReadDir(filepath.Join(dest, versionsDir))
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	if len(names) == 0 {
		return 0, ""
	}
	return len(names), names[0]
}

// SetConfig : disque (UUID d'un volume branché), dossier, sauvegarde automatique.
func (m *Module) SetConfig(c Config) (Config, error) {
	folder, err := cleanFolder(c.Folder)
	if err != nil {
		return Config{}, err
	}
	c.Folder = folder
	if c.Keep != 0 && c.Keep != 1 && c.Keep != 3 && c.Keep != 10 {
		return Config{}, api.ErrBadRequest
	}
	list, _ := m.store.Drives()
	v, ok := m.find(list, c.VolumeUUID)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.running != nil {
		return Config{}, api.NewError(http.StatusConflict, "backup_running")
	}
	if !ok && c.VolumeUUID != m.cfg.VolumeUUID {
		return Config{}, api.NewError(http.StatusNotFound, "drive_gone")
	}
	if ok {
		c.VolumeLabel = v.Label
		for _, d := range list {
			for _, x := range d.Volumes {
				if x.UUID == v.UUID {
					c.DriveName = d.Name
				}
			}
		}
	} else {
		c.VolumeLabel, c.DriveName = m.cfg.VolumeLabel, m.cfg.DriveName
	}
	// Identifiant du dossier : jamais fourni par la page ; gardé tant que le disque et le dossier ne changent pas.
	c.KeyID = ""
	if c.VolumeUUID == m.cfg.VolumeUUID && c.Folder == m.cfg.Folder {
		c.KeyID = m.cfg.KeyID
	}
	m.cfg = c
	m.save()
	return c, nil
}

// maybeAuto : disque de sauvegarde branché, option cochée, dernière sauvegarde réussie il y a plus d'une heure.
func (m *Module) maybeAuto(list []storage.Drive) {
	m.mu.Lock()
	cfg, last, busy := m.cfg, m.last, m.running != nil
	m.mu.Unlock()
	if !cfg.Auto || busy || cfg.Folder == "" {
		return
	}
	if _, ok := m.find(list, cfg.VolumeUUID); !ok {
		return
	}
	if last != nil && last.OK && time.Since(time.UnixMilli(last.Time)) < autoEvery {
		return
	}
	if err := m.Run(true); err != nil {
		log.Printf("sauvegarde automatique : %v", err)
	}
}

// Run lance une sauvegarde en arrière-plan ; « backup.state » suit la progression.
func (m *Module) Run(auto bool) error {
	m.mu.Lock()
	if m.running != nil {
		m.mu.Unlock()
		return api.NewError(http.StatusConflict, "backup_running")
	}
	cfg := m.cfg
	if cfg.VolumeUUID == "" || cfg.Folder == "" {
		m.mu.Unlock()
		return api.NewError(http.StatusBadRequest, "backup_not_set")
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.running, m.cancel = &Progress{Phase: "check"}, cancel
	m.mu.Unlock()
	m.publish()
	label := cfg.VolumeLabel
	if label == "" {
		label = cfg.DriveName
	}
	if auto && m.NotifyStart != nil {
		m.NotifyStart(label)
	}
	go func() {
		r := m.run(ctx, cfg)
		r.Auto, r.Time = auto, time.Now().UnixMilli()
		cancel()
		m.mu.Lock()
		m.running, m.cancel, m.last = nil, nil, &r
		m.save()
		m.mu.Unlock()
		log.Printf("sauvegarde : fin (ok=%v, %d fichiers, erreur %q, %d non copiés)", r.OK, r.Copied, r.Error, len(r.Skipped))
		m.publish()
		if auto && m.Notify != nil {
			m.Notify(r, label)
		}
	}()
	return nil
}

// Cancel arrête la sauvegarde en cours (ce qui est déjà copié reste ; rien n'est supprimé).
func (m *Module) Cancel() {
	m.mu.Lock()
	if m.cancel != nil {
		m.cancel()
	}
	m.mu.Unlock()
}

func (m *Module) setProgress(f func(p *Progress)) {
	m.mu.Lock()
	if m.running != nil {
		f(m.running)
	}
	m.mu.Unlock()
}

// prepare : volume monté, dossier de sauvegarde créé et marqué ; renvoie le dossier et le type du volume.
func (m *Module) prepare(cfg Config) (dest, fsType string, err error) {
	list, err := m.store.Drives()
	if err != nil {
		return "", "", err
	}
	v, ok := m.find(list, cfg.VolumeUUID)
	if !ok {
		return "", "", api.NewError(http.StatusNotFound, "backup_drive_missing")
	}
	mp, err := m.store.MountVolume(v.ID)
	if err != nil || mp == "" {
		log.Printf("sauvegarde : montage de %s : %v", v.ID, err)
		return "", "", api.NewError(http.StatusConflict, "backup_mount")
	}
	dest = filepath.Join(mp, cfg.Folder)
	if rel, err := filepath.Rel(mp, dest); err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return "", "", api.NewError(http.StatusBadRequest, "backup_folder_invalid")
	}
	// Disque piégé : un lien (« Versions » -> dossier personnel) ferait supprimer ou écraser des fichiers
	// de l'ordinateur. Le chemin, « Dossier personnel » et « Versions » doivent être de vrais dossiers.
	for _, p := range []string{dest, filepath.Join(dest, currentDir), filepath.Join(dest, versionsDir)} {
		if err := noLinks(mp, p); err != nil {
			return "", "", err
		}
	}
	if _, err := os.Lstat(filepath.Join(dest, marker)); err != nil {
		// Dossier sans marque : seulement s'il ne contient pas déjà un « Dossier personnel » étranger.
		if _, err := os.Stat(filepath.Join(dest, currentDir)); err == nil {
			return "", "", api.NewError(http.StatusConflict, "backup_folder_used")
		}
		if err := os.MkdirAll(dest, 0o755); err != nil {
			return "", "", writeError(err)
		}
		note := "Sauvegarde du dossier personnel faite par CrazyFox. « Dossier personnel » : copie à jour ; « Versions » : fichiers modifiés ou supprimés, par date.\n"
		if err := os.WriteFile(filepath.Join(dest, marker), []byte(note), 0o644); err != nil {
			return "", "", writeError(err)
		}
	}
	if err := m.checkKey(dest, cfg); err != nil {
		return "", "", err
	}
	return dest, v.FSType, nil
}

func writeError(err error) error {
	if errors.Is(err, syscall.EROFS) || errors.Is(err, syscall.EACCES) || errors.Is(err, os.ErrPermission) {
		return api.NewError(http.StatusForbidden, "backup_readonly")
	}
	if errors.Is(err, syscall.ENOSPC) {
		return api.NewError(http.StatusInsufficientStorage, "backup_no_space")
	}
	log.Printf("sauvegarde : écriture : %v", err)
	return api.NewError(http.StatusInternalServerError, "backup_failed")
}

// Args : options de rsync selon le système de fichiers du disque. FAT, exFAT et NTFS ne gardent ni
// droits ni liens symboliques, et leurs dates sont à 2 s près.
func Args(home, dest, fsType, stamp string, keep int, dry bool) []string {
	args := []string{"-x", "--delete"}
	if keep > 0 {
		args = append(args, "--backup", "--backup-dir="+filepath.Join(dest, versionsDir, stamp))
	}
	switch fsType {
	case "vfat", "exfat", "ntfs", "ntfs3", "msdos":
		args = append(args, "-rt", "--modify-window=2")
	default:
		args = append(args, "-rlpt")
	}
	for _, e := range excludes {
		args = append(args, "--exclude="+e)
	}
	if dry {
		args = append(args, "--dry-run", "--stats")
	} else {
		args = append(args, "--info=progress2", "--out-format=%l|%n")
	}
	return append(args, strings.TrimSuffix(home, "/")+"/", filepath.Join(dest, currentDir)+"/")
}

var totalRe = regexp.MustCompile(`(?m)^Total transferred file size: ([0-9,]+) bytes`)

// TransferSize : octets à copier, lus dans les statistiques de l'essai à blanc.
func TransferSize(stats string) int64 {
	mm := totalRe.FindStringSubmatch(stats)
	if mm == nil {
		return 0
	}
	n, _ := strconv.ParseInt(strings.ReplaceAll(mm[1], ",", ""), 10, 64)
	return n
}

var (
	failedRe = regexp.MustCompile(`rsync: \[(?:receiver|sender|generator)\] [^"\n]*"([^"\n]+)"`)
	// Fichier temporaire de rsync (« .nom.Ab12Cd ») : nom du vrai fichier.
	tempRe = regexp.MustCompile(`(^|/)\.([^/]+)\.[A-Za-z0-9]{6}$`)
)

var rsyncEscRe = regexp.MustCompile(`\\#([0-7]{3})`)

// unescapeRsync : rsync écrit les octets non ASCII de ses messages en « \#ooo » (octal, LC_ALL=C) :
// « r\#303\#251union » redevient « réunion ».
func unescapeRsync(s string) string {
	return rsyncEscRe.ReplaceAllStringFunc(s, func(m string) string {
		n, _ := strconv.ParseUint(m[2:], 8, 8)
		return string([]byte{byte(n)})
	})
}

// Skipped : fichiers que rsync n'a pas pu copier (stderr), dix au plus, chemins relatifs au dossier personnel.
func Skipped(stderr, home, dest string) []string {
	var out []string
	seen := map[string]bool{}
	for _, mm := range failedRe.FindAllStringSubmatch(stderr, -1) {
		p := mm[1]
		for _, base := range []string{strings.TrimSuffix(home, "/") + "/", filepath.Join(dest, currentDir) + "/"} {
			p = strings.TrimPrefix(p, base)
		}
		p = tempRe.ReplaceAllString(unescapeRsync(p), "$1$2")
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
		if len(out) == 10 {
			break
		}
	}
	return out
}

func rsync(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "rsync", args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGINT) }
	cmd.WaitDelay = 10 * time.Second
	return cmd
}

func exitCode(err error) int {
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	return -1
}

// run : préparation, vérification de la place, copie. Toujours un bilan.
func (m *Module) run(ctx context.Context, cfg Config) Result {
	if m.mock {
		return m.mockRun(ctx)
	}
	if _, err := exec.LookPath("rsync"); err != nil {
		return Result{Error: "backup_no_rsync"}
	}
	dest, fsType, err := m.prepare(cfg)
	if err != nil {
		return Result{Error: keyOf(err)}
	}
	stamp := time.Now().Format("2006-01-02 15h04")
	// Essai à blanc : volume à copier, comparé à la place libre (les fichiers remplacés partent dans
	// Versions, sur le même disque : ils ne libèrent rien).
	var out, stderr bytes.Buffer
	cmd := rsync(ctx, Args(m.home, dest, fsType, stamp, cfg.Keep, true)...)
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil && ctx.Err() == nil && exitCode(err) != 23 && exitCode(err) != 24 {
		log.Printf("sauvegarde : essai à blanc : %v %s", err, stderr.String())
		return Result{Error: "backup_failed"}
	}
	if ctx.Err() != nil {
		return Result{Error: "backup_cancelled"}
	}
	need, free := TransferSize(out.String()), sysinfo.FreeBytes(dest)
	if need+margin > free {
		return Result{Error: "backup_no_space", Need: need, Free: free}
	}
	m.setProgress(func(p *Progress) { p.Phase, p.Total = "copy", need })
	m.publish()

	r := Result{}
	stderr.Reset()
	cmd = rsync(ctx, Args(m.home, dest, fsType, stamp, cfg.Keep, false)...)
	cmd.Stderr = &stderr
	pipe, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		return Result{Error: "backup_failed"}
	}
	last := time.Time{}
	sc := bufio.NewScanner(pipe)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	sc.Split(osutil.ScanLinesCR)
	for sc.Scan() {
		l := sc.Text()
		if b, speed, eta, ok := osutil.ParseRsyncProgress(l); ok {
			m.setProgress(func(p *Progress) {
				p.Bytes, p.Speed, p.ETA = min(b, max(p.Total, b)), speed, eta
				if p.Total > 0 {
					p.Percent = min(100, float64(p.Bytes)*100/float64(p.Total))
				}
			})
		} else if size, name, ok := strings.Cut(l, "|"); ok {
			if n, err := strconv.ParseInt(size, 10, 64); err == nil && !strings.HasSuffix(name, "/") {
				r.Copied++
				r.Bytes += n
				m.setProgress(func(p *Progress) { p.File = name })
			}
		}
		if time.Since(last) > 500*time.Millisecond {
			last = time.Now()
			m.publish()
		}
	}
	err = cmd.Wait()
	if ctx.Err() != nil {
		r.Error = "backup_cancelled"
		return r
	}
	defer func() {
		if r.OK {
			pruneVersions(dest, cfg.Keep)
		}
	}()
	switch code := exitCode(err); {
	case err == nil:
		r.OK = true
	case code == 23 || code == 24: // quelques fichiers non copiés (ou disparus pendant la copie) : le reste l'est
		r.OK = true
		r.Skipped = Skipped(stderr.String(), m.home, dest)
	case code == 11 && strings.Contains(stderr.String(), "No space left"):
		r.Error = "backup_no_space"
	default:
		log.Printf("sauvegarde : rsync : %v %s", err, stderr.String())
		r.Error = "backup_failed"
	}
	return r
}

var errLink = api.NewError(http.StatusConflict, "backup_folder_link")

// noLinks : chaque élément du chemin p, sous base, est un vrai dossier (ou n'existe pas encore) : jamais un
// lien symbolique ni un fichier.
func noLinks(base, p string) error {
	rel, err := filepath.Rel(base, p)
	if err != nil || strings.HasPrefix(rel, "..") {
		return errLink
	}
	cur := base
	for _, part := range strings.Split(rel, string(os.PathSeparator)) {
		if part == "." {
			continue
		}
		cur = filepath.Join(cur, part)
		fi, err := os.Lstat(cur)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil || !fi.IsDir() {
			return errLink
		}
	}
	return nil
}

// markerID : identifiant « id=… » de la marque (vide s'il n'y en a pas).
func markerID(b []byte) string {
	for _, l := range strings.Split(string(b), "\n") {
		if id, ok := strings.CutPrefix(strings.TrimSpace(l), "id="); ok {
			return id
		}
	}
	return ""
}

// checkKey : la marque du dossier porte l'identifiant de ce compte (KeyID) ; à la première sauvegarde (ou
// avec une marque d'avant cet identifiant), il est créé et retenu des deux côtés.
func (m *Module) checkKey(dest string, cfg Config) error {
	path := filepath.Join(dest, marker)
	if fi, err := os.Lstat(path); err != nil || !fi.Mode().IsRegular() {
		return errLink
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return writeError(err)
	}
	have := markerID(b)
	switch {
	case cfg.KeyID != "" && have == cfg.KeyID:
		return nil
	case cfg.KeyID != "":
		return api.NewError(http.StatusConflict, "backup_drive_unknown")
	}
	id := have
	if id == "" {
		id = randomID()
		if !bytes.HasSuffix(b, []byte("\n")) && len(b) > 0 {
			b = append(b, '\n')
		}
		if err := osutil.WriteFile(path, append(b, []byte("id="+id+"\n")...), 0o644); err != nil {
			return writeError(err)
		}
	}
	m.mu.Lock()
	if m.cfg.VolumeUUID == cfg.VolumeUUID && m.cfg.Folder == cfg.Folder {
		m.cfg.KeyID = id
		m.save()
	}
	m.mu.Unlock()
	return nil
}

func randomID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// pruneVersions : ne garde que les keep jeux de versions les plus récents (noms datés, triés).
func pruneVersions(dest string, keep int) {
	if noLinks(dest, filepath.Join(dest, versionsDir)) != nil {
		return
	}
	entries, _ := os.ReadDir(filepath.Join(dest, versionsDir))
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for len(names) > keep {
		if err := os.RemoveAll(filepath.Join(dest, versionsDir, names[0])); err != nil {
			log.Printf("sauvegarde : anciennes versions %s : %v", names[0], err)
			return
		}
		names = names[1:]
	}
}

func keyOf(err error) string {
	var e *api.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return "backup_failed"
}

// CleanVersions supprime les anciennes versions (dossier « Versions » du dossier de sauvegarde seulement).
func (m *Module) CleanVersions() error {
	m.mu.Lock()
	cfg, busy := m.cfg, m.running != nil
	m.mu.Unlock()
	if busy {
		return api.NewError(http.StatusConflict, "backup_running")
	}
	list, _ := m.store.Drives()
	v, ok := m.find(list, cfg.VolumeUUID)
	if !ok || v.MountPoint == "" || cfg.Folder == "" {
		return api.NewError(http.StatusNotFound, "backup_drive_missing")
	}
	dest := filepath.Join(v.MountPoint, cfg.Folder)
	if err := noLinks(v.MountPoint, filepath.Join(dest, versionsDir)); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dest, marker)); err != nil {
		return api.NewError(http.StatusConflict, "backup_folder_used")
	}
	if err := os.RemoveAll(filepath.Join(dest, versionsDir)); err != nil {
		return writeError(err)
	}
	m.publish()
	return nil
}

// Folder : dossier de sauvegarde sur le disque branché (pour l'ouvrir dans le gestionnaire de fichiers).
func (m *Module) Folder() (string, error) {
	m.mu.Lock()
	cfg := m.cfg
	m.mu.Unlock()
	list, _ := m.store.Drives()
	v, ok := m.find(list, cfg.VolumeUUID)
	if !ok {
		return "", api.NewError(http.StatusNotFound, "backup_drive_missing")
	}
	mp, err := m.store.MountVolume(v.ID)
	if err != nil {
		return "", api.NewError(http.StatusConflict, "backup_mount")
	}
	dir := filepath.Join(mp, cfg.Folder)
	if _, err := os.Stat(dir); err != nil {
		return mp, nil
	}
	return dir, nil
}

func (m *Module) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/backup", func(w http.ResponseWriter, r *http.Request) { api.OK(w, m.State()) })
	mux.HandleFunc("POST /api/backup/config", func(w http.ResponseWriter, r *http.Request) {
		var c Config
		if err := api.Decode(r, &c); err != nil {
			api.Fail(w, err)
			return
		}
		if _, err := m.SetConfig(c); err != nil {
			api.Fail(w, err)
			return
		}
		m.publish()
		api.OK(w, m.State())
	})
	mux.HandleFunc("POST /api/backup/run", func(w http.ResponseWriter, r *http.Request) {
		if err := m.Run(false); err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, m.State())
	})
	mux.HandleFunc("POST /api/backup/cancel", func(w http.ResponseWriter, r *http.Request) {
		m.Cancel()
		api.OK(w, nil)
	})
	mux.HandleFunc("POST /api/backup/versions/clean", func(w http.ResponseWriter, r *http.Request) {
		if err := m.CleanVersions(); err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, m.State())
	})
	mux.HandleFunc("POST /api/backup/open", func(w http.ResponseWriter, r *http.Request) {
		dir, err := m.Folder()
		if err == nil && OpenDir != nil {
			err = OpenDir(dir)
		}
		if err != nil {
			api.Fail(w, err)
			return
		}
		api.OK(w, nil)
	})
}

// OpenDir ouvre un dossier dans le gestionnaire de fichiers (posé par main : appscope).
var OpenDir func(dir string) error

// mockRun : simulation (make dev), 6 s de copie, aucun fichier écrit.
func (m *Module) mockRun(ctx context.Context) Result {
	const total = int64(3_400_000_000)
	m.setProgress(func(p *Progress) { p.Phase, p.Total = "copy", total })
	for i := 1; i <= 24; i++ {
		select {
		case <-ctx.Done():
			return Result{Error: "backup_cancelled"}
		case <-time.After(250 * time.Millisecond):
		}
		m.setProgress(func(p *Progress) {
			p.Bytes = total * int64(i) / 24
			p.Percent = float64(i) * 100 / 24
			p.Speed, p.ETA, p.File = "28.40MB/s", fmt.Sprintf("0:00:%02d", (24-i)/4), "Images/Vacances 2026/IMG_"+strconv.Itoa(4100+i)+".jpg"
		})
		m.publish()
	}
	return Result{OK: true, Copied: 1284, Bytes: total, Skipped: []string{"Documents/Notes: réunion?.txt"}}
}
