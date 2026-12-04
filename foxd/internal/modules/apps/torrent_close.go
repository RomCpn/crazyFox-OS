package apps

import (
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

// Clients torrent de la logithèque, par nom d'exécutable (ceux d'apt, et leurs variantes).
var torrentClients = map[string]string{
	"qbittorrent": "qBittorrent", "qbittorrent-nox": "qBittorrent",
	"transmission-gtk": "Transmission", "transmission-qt": "Transmission", "transmission-daemon": "Transmission",
}

// runningTorrents : processus des clients torrent de l'utilisateur (uid) lus dans procRoot (/proc).
func runningTorrents(procRoot string, uid int) map[int]string {
	out := map[int]string{}
	entries, _ := os.ReadDir(procRoot)
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		dir := filepath.Join(procRoot, e.Name())
		if st, err := os.Stat(dir); err != nil || int(st.Sys().(*syscall.Stat_t).Uid) != uid {
			continue
		}
		exe, err := os.Readlink(filepath.Join(dir, "exe"))
		if err != nil {
			continue
		}
		if name, ok := torrentClients[filepath.Base(exe)]; ok {
			out[pid] = name
		}
	}
	return out
}

// CloseTorrents ferme les clients torrent ouverts (VPN coupé : les téléchargements ne doivent pas continuer
// hors du VPN). Fermeture normale (SIGTERM, l'état des téléchargements est enregistré), forcée après 5 s.
// Renvoie les noms des applications fermées.
func CloseTorrents() []string {
	procs := runningTorrents("/proc", os.Getuid())
	seen := map[string]bool{}
	var names []string
	for pid, name := range procs {
		_ = syscall.Kill(pid, syscall.SIGTERM)
		if !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	if len(procs) > 0 {
		go func() {
			time.Sleep(5 * time.Second)
			for pid := range runningTorrents("/proc", os.Getuid()) {
				if _, ok := procs[pid]; ok {
					_ = syscall.Kill(pid, syscall.SIGKILL)
				}
			}
		}()
	}
	return names
}
