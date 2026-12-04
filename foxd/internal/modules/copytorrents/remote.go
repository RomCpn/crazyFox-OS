package copytorrents

import (
	"bytes"
	"context"
	"log"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"crazyfox/foxd/internal/api"
)

// Commande imposée à la clé de ce PC sur le PC de destination (ligne command= de la clé), installée par le
// guide. L'envoi passe à rrsync en ajout seul, comme avant ; « crazyfox-list » donne les noms du dossier
// (jamais le contenu des fichiers) ; « crazyfox-rename » renomme dans le dossier, sans rien remplacer ni
// supprimer, sans changer de dossier, jamais les dossiers du premier niveau (les bibliothèques). Python 3 :
// rrsync en dépend déjà.
const (
	remoteCmd     = "/usr/local/bin/crazyfox-to-pc"
	remoteVersion = "crazyfox-to-pc 1"
)

var remoteScript = []string{
	`#!/usr/bin/python3 -I`,
	`# CrazyFox (Utilitaire torrent) : seule commande permise à la clé d'un PC CrazyFox. Envoi : rrsync, en`,
	`# ajout seul. crazyfox-list : noms du dossier, jamais le contenu. crazyfox-rename : renommer dans le`,
	`# dossier, sans rien remplacer, ni supprimer, ni déplacer.`,
	`import os, stat, sys`,
	`VERSION = b"` + remoteVersion + `"`,
	`root = os.fsencode(os.path.realpath(sys.argv[1]))`,
	`cmd = os.environ.get("SSH_ORIGINAL_COMMAND", "")`,
	`out = sys.stdout.buffer`,
	`if cmd.startswith("rsync --server"):`,
	`    os.execv("/usr/bin/rrsync", ["rrsync", "-wo", "-no-del", sys.argv[1]])`,
	`def walk(d, rel):`,
	`    try:`,
	`        entries = sorted(os.scandir(d), key=lambda e: e.name)`,
	`    except OSError:`,
	`        return`,
	`    for e in entries:`,
	`        if e.name.startswith(b"."):`,
	`            continue`,
	`        r = rel + e.name`,
	`        try:`,
	`            if e.is_symlink():`,
	`                continue`,
	`            if e.is_dir():`,
	`                out.write(b"d\t0\t" + r + b"\0")`,
	`                walk(e.path, r + b"/")`,
	`            elif e.is_file():`,
	`                out.write(b"f\t%d\t" % e.stat(follow_symlinks=False).st_size + r + b"\0")`,
	`        except OSError:`,
	`            pass`,
	`def rename(old, new):`,
	`    parts = old.split(b"/")`,
	`    if any(p in (b"", b".", b"..") or p.startswith(b".") for p in parts):`,
	`        return b"bad"`,
	`    if new in (b"", b".", b"..") or new.startswith(b".") or b"/" in new or len(new) > 255:`,
	`        return b"bad"`,
	`    src = os.path.join(root, old)`,
	`    parent = os.path.dirname(src)`,
	`    if os.path.realpath(parent) != parent:`,
	`        return b"bad"`,
	`    try:`,
	`        st = os.lstat(src)`,
	`    except FileNotFoundError:`,
	`        return b"missing"`,
	`    if stat.S_ISLNK(st.st_mode) or (len(parts) == 1 and stat.S_ISDIR(st.st_mode)):`,
	`        return b"bad"`,
	`    dst = os.path.join(parent, new)`,
	`    if os.path.lexists(dst):`,
	`        return b"exists"`,
	`    try:`,
	`        os.rename(src, dst)`,
	`    except PermissionError:`,
	`        return b"denied"`,
	`    except OSError:`,
	`        return b"error"`,
	`    return b"ok"`,
	`if cmd == "crazyfox-list":`,
	`    out.write(VERSION + b"\0")`,
	`    walk(root, b"")`,
	`elif cmd == "crazyfox-rename":`,
	`    out.write(VERSION + b"\0")`,
	`    data = sys.stdin.buffer.read(4 << 20).split(b"\0")`,
	`    for i in range(0, len(data) - 1, 2):`,
	`        out.write(rename(data[i], data[i + 1]) + b"\0")`,
	`else:`,
	`    sys.stderr.write("crazyfox-to-pc: commande refusee\n")`,
	`    sys.exit(2)`,
}

// scriptCommand : étape du guide qui installe la commande (une ligne, lisible avant de la lancer).
func scriptCommand() string {
	q := make([]string, len(remoteScript))
	for i, l := range remoteScript {
		q[i] = shQuote(l)
	}
	return "printf '%s\\n' " + strings.Join(q, " ") + " | sudo tee " + remoteCmd + " >/dev/null && sudo chmod 755 " +
		remoteCmd + " && echo OK"
}

// Entry : fichier ou dossier du PC de destination (chemin relatif au dossier de destination).
type Entry struct {
	Path string
	Dir  bool
	Size int64
}

// maxEntries : au-delà, la liste est refusée (mémoire de foxd).
const maxEntries = 300_000

// remote lance une commande de crazyfox-to-pc par SSH. Sans l'en-tête attendu, la commande du PC de
// destination est celle d'avant (rrsync seul) : il faut la mettre à jour.
func (m *Module) remote(ctx context.Context, c Config, name string, stdin []byte) ([]string, error) {
	args := append(m.sshArgs(), c.User+"@"+c.Host, name)
	cmd := exec.CommandContext(ctx, "ssh", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	out, err := cmd.Output()
	fields := strings.Split(string(out), "\x00")
	if len(fields) == 0 || fields[0] != remoteVersion {
		log.Printf("utilitaire torrent : %s : %v %s", name, err, stderr.String())
		if key := failure(stderr.String(), exitCode(err)); key != "ct_failed" && key != "ct_partial" {
			return nil, api.NewError(http.StatusBadGateway, key)
		}
		return nil, api.NewError(http.StatusBadGateway, "ct_remote_update")
	}
	if err != nil {
		log.Printf("utilitaire torrent : %s : %v %s", name, err, stderr.String())
		return nil, api.NewError(http.StatusBadGateway, failure(stderr.String(), exitCode(err)))
	}
	fields = fields[1:]
	if n := len(fields); n > 0 && fields[n-1] == "" {
		fields = fields[:n-1]
	}
	return fields, nil
}

// parseEntries : lignes « f\t<taille>\t<chemin> » ou « d\t0\t<chemin> ».
func parseEntries(fields []string) ([]Entry, error) {
	if len(fields) > maxEntries {
		return nil, api.NewError(http.StatusRequestEntityTooLarge, "ct_too_many")
	}
	out := make([]Entry, 0, len(fields))
	for _, f := range fields {
		p := strings.SplitN(f, "\t", 3)
		if len(p) != 3 || p[2] == "" || (p[0] != "f" && p[0] != "d") {
			continue
		}
		size, _ := strconv.ParseInt(p[1], 10, 64)
		out = append(out, Entry{Path: p[2], Dir: p[0] == "d", Size: size})
	}
	return out, nil
}

// listRemote : fichiers et dossiers du dossier de destination (cachés et liens symboliques exclus).
func (m *Module) listRemote(ctx context.Context, c Config) ([]Entry, error) {
	if m.mock {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.mockLib == nil {
			m.mockLib = mockLibrary()
		}
		return append([]Entry(nil), m.mockLib...), nil
	}
	fields, err := m.remote(ctx, c, "crazyfox-list", nil)
	if err != nil {
		return nil, err
	}
	return parseEntries(fields)
}

// Rename : un nom à changer au PC de destination (Name : nouveau nom du dernier niveau).
type Rename struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

// renameRemote renomme, dans l'ordre donné ; un statut par renommage (ok, exists, missing, denied, bad,
// error).
func (m *Module) renameRemote(ctx context.Context, c Config, list []Rename) ([]string, error) {
	if m.mock {
		return m.mockRename(list), nil
	}
	var in bytes.Buffer
	for _, r := range list {
		in.WriteString(r.Path + "\x00" + r.Name + "\x00")
	}
	got, err := m.remote(ctx, c, "crazyfox-rename", in.Bytes())
	if err != nil {
		return nil, err
	}
	if len(got) != len(list) {
		return nil, api.NewError(http.StatusBadGateway, "ct_failed")
	}
	return got, nil
}

// Audit vérifie les noms du dossier de destination (liste relue si refresh, ou s'il n'y en a pas encore).
func (m *Module) Audit(ctx context.Context, refresh bool) (*Report, error) {
	m.mu.Lock()
	c, listing := m.cfg, m.listing
	m.mu.Unlock()
	if err := m.checkRemote(c); err != nil {
		return nil, err
	}
	if refresh || listing == nil {
		var err error
		if listing, err = m.listRemote(ctx, c); err != nil {
			return nil, err
		}
	}
	rep := Audit(listing, c)
	rep.Time = time.Now().UnixMilli()
	m.mu.Lock()
	m.report, m.listing = &rep, listing
	m.mu.Unlock()
	return &rep, nil
}

func (m *Module) checkRemote(c Config) error {
	switch {
	case !m.tools():
		return api.NewError(http.StatusServiceUnavailable, "ct_no_tools")
	case c.Host == "" || c.User == "" || c.Dest == "":
		return api.NewError(http.StatusBadRequest, "ct_no_host")
	case m.fingerprint(c.Host) == "" && !m.mock:
		return api.NewError(http.StatusBadRequest, "ct_no_fingerprint")
	}
	return nil
}

// RenameResult : bilan des renommages, et nouveau bilan des noms.
type RenameResult struct {
	Renamed int       `json:"renamed"`
	Failed  []Failure `json:"failed"`
	Report  *Report   `json:"report"`
}

// Failure : renommage refusé par le PC de destination (exists, missing, denied, bad, error).
type Failure struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// Rename applique les corrections cochées (seulement celles du dernier bilan), jamais pendant une copie.
func (m *Module) Rename(ctx context.Context, picks []Rename) (*RenameResult, error) {
	m.mu.Lock()
	c, rep := m.cfg, m.report
	if m.running != "" {
		m.mu.Unlock()
		return nil, api.NewError(http.StatusConflict, "ct_busy")
	}
	if rep == nil {
		m.mu.Unlock()
		return nil, api.NewError(http.StatusBadRequest, "ct_no_audit")
	}
	m.running = "rename"
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.running = ""
		m.mu.Unlock()
	}()
	if err := m.checkRemote(c); err != nil {
		return nil, err
	}
	list := renameOrder(rep, picks)
	res := &RenameResult{Failed: []Failure{}}
	if len(list) > 0 {
		got, err := m.renameRemote(ctx, c, list)
		if err != nil {
			return nil, err
		}
		for i, s := range got {
			if s == "ok" {
				res.Renamed++
			} else {
				res.Failed = append(res.Failed, Failure{Path: list[i].Path, Reason: s})
			}
		}
		log.Printf("utilitaire torrent : %d nom(s) corrigé(s) au PC de destination, %d refusé(s)", res.Renamed, len(res.Failed))
	}
	m.mu.Lock()
	m.running = ""
	m.mu.Unlock()
	r, err := m.Audit(ctx, true)
	if err != nil {
		return nil, err
	}
	res.Report = r
	return res, nil
}
