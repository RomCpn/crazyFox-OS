package tasks

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"crazyfox/foxd/internal/appscope"
)

// proc : un processus de l'utilisateur lu dans /proc.
type proc struct {
	pid, ppid int
	comm      string // nom court du noyau (15 caractères au plus)
	exe       string // programme réel (lien /proc/<pid>/exe)
	argv0     string // premier mot de la ligne de commande
	cmdline   string // ligne de commande, raccourcie
	start     uint64 // date de début (tops d'horloge depuis le démarrage)
	ticks     uint64 // temps processeur consommé (utilisateur + système)
	mem       int64  // mémoire propre en octets (PSS + PSS en zram), sinon RSS
	scope     string // application du groupe systemd du lancement : par foxd (app-crazyfox-<id>-<pid>.scope) ou Flatpak
}

// scopeApp : application d'un groupe de lancement, d'après /proc/<pid>/cgroup : celui de foxd, ou celui
// de Flatpak (app-flatpak-<id>-<n>.scope), qui suit aussi les bacs à sable démarrés par flatpak-portal
// (fenêtres web et jeux de Steam), sans quoi ils seraient rangés sous ce service.
func scopeApp(cgroup string) string {
	line, _, _ := strings.Cut(cgroup, "\n")
	unit := filepath.Base(strings.TrimSpace(line))
	if id, ok := appscope.AppOfUnit(unit); ok {
		return id
	}
	name, ok := strings.CutPrefix(unit, "app-flatpak-")
	if name, ok2 := strings.CutSuffix(name, ".scope"); ok && ok2 {
		if dash := strings.LastIndexByte(name, '-'); dash > 0 {
			if _, err := strconv.Atoi(name[dash+1:]); err == nil {
				return name[:dash]
			}
		}
	}
	return ""
}

// parseStat lit /proc/<pid>/stat : le nom est entre parenthèses et peut contenir des espaces ou des
// parenthèses, les champs suivants commencent après la dernière « ) ».
func parseStat(b []byte) (comm string, ppid int, ticks, start uint64, ok bool) {
	open, end := bytes.IndexByte(b, '('), bytes.LastIndexByte(b, ')')
	if open < 0 || end < open {
		return "", 0, 0, 0, false
	}
	comm = string(b[open+1 : end])
	f := strings.Fields(string(b[end+1:]))
	// f[0] = état (champ 3) ; ppid = champ 4, utime = 14, stime = 15, starttime = 22.
	if len(f) < 20 {
		return "", 0, 0, 0, false
	}
	ppid, _ = strconv.Atoi(f[1])
	utime, _ := strconv.ParseUint(f[11], 10, 64)
	stime, _ := strconv.ParseUint(f[12], 10, 64)
	start, _ = strconv.ParseUint(f[19], 10, 64)
	return comm, ppid, utime + stime, start, true
}

// parseRollup : mémoire propre d'un processus (smaps_rollup) : sa part des pages partagées (Pss) et de
// celles placées en zram (SwapPss), en octets.
func parseRollup(b []byte) (int64, bool) {
	var total int64
	found := false
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		line := sc.Text()
		key, rest, ok := strings.Cut(line, ":")
		if !ok || (key != "Pss" && key != "SwapPss") {
			continue
		}
		f := strings.Fields(rest)
		if len(f) == 0 {
			continue
		}
		kb, err := strconv.ParseInt(f[0], 10, 64)
		if err == nil {
			total += kb * 1024
			found = true
		}
	}
	return total, found
}

// readProcs : processus de l'utilisateur uid (les autres, du système, ne sont pas lisibles en détail).
// known : mémoire déjà lue des processus (nil : tout relire) ; la lecture de smaps_rollup coûte au noyau
// le parcours des pages de chaque processus (30 ms pour une session avec Firefox, sur un i3 de 2015).
func readProcs(root string, uid int, known map[pidStart]int64) []proc {
	entries, _ := os.ReadDir(root)
	page := int64(os.Getpagesize())
	out := make([]proc, 0, len(entries)/2)
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		dir := filepath.Join(root, e.Name())
		st, err := os.Stat(dir)
		if err != nil || int(st.Sys().(*syscall.Stat_t).Uid) != uid {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, "stat"))
		if err != nil {
			continue
		}
		comm, ppid, ticks, start, ok := parseStat(b)
		if !ok {
			continue
		}
		p := proc{pid: pid, ppid: ppid, comm: comm, ticks: ticks, start: start}
		p.exe, _ = os.Readlink(filepath.Join(dir, "exe"))
		if cg, err := os.ReadFile(filepath.Join(dir, "cgroup")); err == nil {
			p.scope = scopeApp(string(cg))
		}
		p.exe = strings.TrimSuffix(p.exe, " (deleted)") // programme remplacé par une mise à jour
		if cl, err := os.ReadFile(filepath.Join(dir, "cmdline")); err == nil && len(cl) > 0 {
			args := strings.Split(strings.TrimRight(string(cl), "\x00"), "\x00")
			p.argv0 = args[0]
			p.cmdline = strings.Join(args, " ")
			if len(p.cmdline) > 300 {
				p.cmdline = p.cmdline[:300]
			}
		}
		if mem, cached := known[pidStart{pid, start}]; cached {
			p.mem = mem
		} else if r, err := os.ReadFile(filepath.Join(dir, "smaps_rollup")); err == nil {
			p.mem, ok = parseRollup(r)
		}
		if !ok || p.mem == 0 {
			if sm, err := os.ReadFile(filepath.Join(dir, "statm")); err == nil {
				if f := strings.Fields(string(sm)); len(f) > 1 {
					rss, _ := strconv.ParseInt(f[1], 10, 64)
					p.mem = rss * page
				}
			}
		}
		out = append(out, p)
	}
	return out
}

// memInfo : mémoire de l'ordinateur (/proc/meminfo), en octets.
type memInfo struct {
	Total, Available, SwapTotal, SwapFree int64
}

func parseMeminfo(b []byte) memInfo {
	var m memInfo
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		key, rest, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue
		}
		f := strings.Fields(rest)
		if len(f) == 0 {
			continue
		}
		v, _ := strconv.ParseInt(f[0], 10, 64)
		v *= 1024
		switch key {
		case "MemTotal":
			m.Total = v
		case "MemAvailable":
			m.Available = v
		case "SwapTotal":
			m.SwapTotal = v
		case "SwapFree":
			m.SwapFree = v
		}
	}
	return m
}

// cpuStat : tops d'horloge de tous les cœurs (première ligne de /proc/stat), dont ceux d'attente (idle et
// iowait), et nombre de cœurs.
func cpuStat(b []byte) (total, idle uint64, cores int) {
	for i, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if i == 0 && f[0] == "cpu" {
			for k, s := range f[1:] {
				v, _ := strconv.ParseUint(s, 10, 64)
				total += v
				if k == 3 || k == 4 {
					idle += v
				}
			}
			continue
		}
		if strings.HasPrefix(f[0], "cpu") {
			cores++
		}
	}
	return total, idle, cores
}

// pressure : part du temps des 10 dernières secondes où des programmes attendaient de la mémoire
// (/proc/pressure/memory, ligne « some »), en pour cent. Signe d'un ordinateur qui rame faute de mémoire.
func pressure(b []byte) float64 {
	for _, line := range strings.Split(string(b), "\n") {
		if !strings.HasPrefix(line, "some ") {
			continue
		}
		for _, f := range strings.Fields(line) {
			if v, ok := strings.CutPrefix(f, "avg10="); ok {
				p, _ := strconv.ParseFloat(v, 64)
				return p
			}
		}
	}
	return 0
}
