package main

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"

	"crazyfox/foxd/internal/helper"
	"crazyfox/foxd/internal/osutil"
)

const (
	actionPackages = "org.crazyfox.helper.packages"
	sourcesFile    = helper.AptSources
	autoFile       = helper.AutoUpgrades
)

// Une seule opération apt à la fois ; la progression part en signaux D-Bus :
//
//	Progress(job, pourcentage, message) et Finished(job, réussi, message).
var aptJob struct {
	sync.Mutex
	running string
}

// aptRunning : nom de la tâche apt en cours ("" : aucune).
func aptRunning() string {
	aptJob.Lock()
	defer aptJob.Unlock()
	return aptJob.running
}

// Délais : apt attend la fin d'unattended-upgrades (verrou de dpkg) au lieu d'échouer, et une commande
// bloquée ne garde pas le helper occupé indéfiniment.
const (
	aptLockWait = "120"
	aptTimeout  = 3 * time.Hour
)

func (h *Helper) emit(signal string, args ...any) {
	_ = h.conn.Emit(dbusPath, ifaceName+"."+signal, args...)
}

// startJobAs lance l'opération en arrière-plan, après l'autorisation polkit demandée ; le helper
// reste actif tant qu'elle dure.
func (h *Helper) startJobAs(sender dbus.Sender, action, name string, run func(progress func(float64, string)) error) *dbus.Error {
	if err := h.authorize(sender, action); err != nil {
		return err
	}
	aptJob.Lock()
	if aptJob.running != "" {
		aptJob.Unlock()
		return invalid("busy")
	}
	aptJob.running = name
	aptJob.Unlock()
	release := h.inhibitShutdown(name)
	go func() {
		defer release()
		stop := make(chan struct{})
		go func() { // garde le helper en vie
			for {
				select {
				case <-stop:
					return
				case <-time.After(5 * time.Second):
					h.mu.Lock()
					h.last = time.Now()
					h.mu.Unlock()
				}
			}
		}()
		err := run(func(p float64, msg string) { h.emit("Progress", name, p, msg) })
		close(stop)
		aptJob.Lock()
		aptJob.running = ""
		aptJob.Unlock()
		h.mu.Lock()
		h.last = time.Now()
		h.mu.Unlock()
		if err == nil && name == "store" { // client torrent ajouté ou retiré : son port s'ouvre ou se ferme
			if ferr := reloadFirewall(); ferr != nil {
				log.Print(ferr)
			}
		}
		if err != nil {
			log.Print(err)
			h.emit("Finished", name, false, err.Error())
		} else {
			h.emit("Finished", name, true, "")
		}
		// Binaire remplacé par la mise à jour : on s'arrête, le prochain appel lancera le nouveau.
		if replaced() {
			time.Sleep(time.Second)
			os.Exit(0)
		}
	}()
	return nil
}

// inhibitShutdown : pendant une installation (paquets, mises à jour, installation du système), extinction et
// redémarrage bloqués auprès de logind : couper dpkg au milieu laisse des paquets à moitié installés. Le
// motif est le nom de la tâche, que foxd lit (ListInhibitors) pour prévenir et proposer d'éteindre à la fin.
// La mise en veille reste permise : l'installation reprend au réveil. Rien pour une simple recherche.
func (h *Helper) inhibitShutdown(job string) func() {
	if job == "refresh" {
		return func() {}
	}
	var fd dbus.UnixFD
	err := h.conn.Object("org.freedesktop.login1", "/org/freedesktop/login1").Call(
		"org.freedesktop.login1.Manager.Inhibit", 0, "shutdown", helper.InhibitWho, job, "block").Store(&fd)
	if err != nil {
		log.Printf("extinction non bloquée pendant « %s » : %v", job, err)
		return func() {}
	}
	return func() { _ = syscall.Close(int(fd)) }
}

// replaced : le fichier exécuté a été remplacé sur le disque (mise à jour du paquet).
func replaced() bool {
	exe, err := os.Readlink("/proc/self/exe")
	return err == nil && strings.HasSuffix(exe, " (deleted)")
}

// onlyCrazyFoxFailed : seules les erreurs concernent le dépôt CrazyFox (pas encore en ligne, ou
// injoignable) ; les listes Debian sont à jour, la recherche continue sans lui.
func onlyCrazyFoxFailed(out string) bool {
	errs := 0
	for _, l := range strings.Split(out, "\n") {
		if !strings.HasPrefix(l, "E:") {
			continue
		}
		errs++
		if !strings.Contains(l, crazyfoxRepo) {
			return false
		}
	}
	return errs > 0
}

const crazyfoxRepo = "crazyfox.alchimiedupixel.fr/crazyfox-os/apt"

func aptEnv() []string {
	return append(os.Environ(), "DEBIAN_FRONTEND=noninteractive", "LC_ALL=C.UTF-8")
}

// Mises à jour (dépôts signés Debian et CrazyFox) : les installer demande l'action « système », sans
// mot de passe pour un administrateur ; installer ou retirer une application demande l'action « paquets ».

// RefreshUpdates : apt-get update. Action « session » (sans mot de passe, session locale et active) :
// rafraîchir les listes signées ne change rien au système, et foxd la lance à chaque démarrage, même
// pour un compte standard (comme PackageKit dans Debian).
func (h *Helper) RefreshUpdates(sender dbus.Sender) *dbus.Error {
	return h.startJobAs(sender, actionSession, "refresh", func(progress func(float64, string)) error {
		progress(0, "")
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "apt-get", "update", "-q", "-o", "DPkg::Lock::Timeout="+aptLockWait)
		cmd.Env = aptEnv()
		if out, err := cmd.CombinedOutput(); err != nil && !onlyCrazyFoxFailed(string(out)) {
			return fmt.Errorf("apt-get update : %v : %s", err, lastLine(string(out)))
		}
		// Date de la recherche, lue par foxd (« Dernière vérification », recherche au démarrage) : celle de
		// pkgcache.bin ne convient pas, toute lecture d'apt en root le réécrit.
		_ = osutil.WriteFile(helper.UpdatesStamp, []byte(time.Now().Format(time.RFC3339)+"\n"), 0o644)
		progress(100, "")
		return nil
	})
}

// InstallSecurity : correctifs de sécurité installés tout de suite par unattended-upgrades, au lieu
// d'attendre son passage quotidien (vers 6 h, ou après le démarrage). Seulement si les correctifs
// automatiques sont activés (choix d'un administrateur) : action « session », sans mot de passe, et
// unattended-upgrades n'installe que les origines Debian-Security (51crazyfox-unattended-upgrades).
func (h *Helper) InstallSecurity(sender dbus.Sender) *dbus.Error {
	if b, err := os.ReadFile(autoFile); err != nil || !strings.Contains(string(b), `Unattended-Upgrade "1"`) {
		return invalid("auto_off")
	}
	return h.startJobAs(sender, actionSession, "security", func(progress func(float64, string)) error {
		progress(0, "")
		ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
		defer cancel()
		cmd := exec.CommandContext(ctx, "unattended-upgrade")
		cmd.Env = aptEnv()
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("unattended-upgrade : %v : %s", err, lastLine(string(out)))
		}
		progress(100, "")
		return nil
	})
}

var statusRe = regexp.MustCompile(`^(dlstatus|pmstatus):([^:]*):([0-9.]+):(.*)$`)

// InstallUpdates : apt-get full-upgrade ; téléchargement = 0–50 %, installation = 50–100 %.
func (h *Helper) InstallUpdates(sender dbus.Sender) *dbus.Error {
	return h.startJobAs(sender, actionSystem, "install", func(progress func(float64, string)) error {
		if err := runApt(progress, 0, 100, "full-upgrade"); err != nil {
			return err
		}
		removeLivePackages()
		progress(100, "")
		return nil
	})
}

// removeLivePackages : systèmes installés avant la 0.2.15, où les paquets du live sont restés. Leur crochet
// ajoutait à l'initramfs tous les pilotes réseau et leurs micrologiciels (39 Mo au lieu d'environ 15, lus
// par GRUB à chaque démarrage) : retirés une fois, comme à l'installation, puis initramfs reconstruit.
func removeLivePackages() {
	if helper.IsLive() {
		return // session live : ils servent
	}
	live := installedOf("/", livePackages)
	if len(live) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "dpkg", append([]string{"--purge", "--force-depends"}, live...)...).CombinedOutput(); err != nil {
		log.Printf("paquets du live : %v : %s", err, lastLine(string(out)))
		return
	}
	if out, err := exec.CommandContext(ctx, "update-initramfs", "-u", "-k", "all").CombinedOutput(); err != nil {
		log.Printf("initramfs : %v : %s", err, lastLine(string(out)))
	}
}

// runApt exécute apt-get en suivant sa progression (APT::Status-Fd), ramenée entre lo et hi :
// téléchargement sur la première moitié, installation sur la seconde.
func runApt(progress func(float64, string), lo, hi float64, args ...string) error {
	r, w, err := os.Pipe()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), aptTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "apt-get", append([]string{"-y", "-q", "-o", "APT::Status-Fd=3", "-o", "DPkg::Lock::Timeout=" + aptLockWait,
		"-o", "Dpkg::Options::=--force-confdef", "-o", "Dpkg::Options::=--force-confold"}, args...)...)
	cmd.Env = aptEnv()
	cmd.ExtraFiles = []*os.File{w} // descripteur 3
	var out strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		w.Close()
		r.Close()
		return err
	}
	w.Close()
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		m := statusRe.FindStringSubmatch(sc.Text())
		if m == nil {
			continue
		}
		p, _ := strconv.ParseFloat(m[3], 64)
		if m[1] == "dlstatus" {
			p = p / 2
		} else {
			p = 50 + p/2
		}
		progress(lo+(hi-lo)*p/100, m[4])
	}
	r.Close()
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("apt-get %s : %v : %s", args[0], err, lastLine(out.String()))
	}
	return nil
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return lines[len(lines)-1]
}

// SetChannel : canal du dépôt CrazyFox (stable ou beta).
func (h *Helper) SetChannel(sender dbus.Sender, channel string) *dbus.Error {
	suite := map[string]string{"stable": "trixie", "beta": "trixie-beta"}[channel]
	if suite == "" {
		return invalid("channel")
	}
	done, derr := h.begin(sender, actionSystem)
	if derr != nil {
		return derr
	}
	defer done()
	if aptRunning() != "" {
		return invalid("busy")
	}
	b, err := os.ReadFile(sourcesFile)
	if err != nil {
		return failed(err)
	}
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, "Suites:") {
			l = "Suites: " + suite
		}
		out = append(out, l)
	}
	if err := osutil.WriteFile(sourcesFile, []byte(strings.Join(out, "\n")), 0o644); err != nil {
		return failed(err)
	}
	return nil
}

// SetAutoUpdates : correctifs de sécurité installés automatiquement (unattended-upgrades). Seule
// l'installation dépend de ce choix : les listes restent rafraîchies chaque jour par apt, et foxd cherche
// les mises à jour et les annonce dans tous les cas.
func (h *Helper) SetAutoUpdates(sender dbus.Sender, enabled bool) *dbus.Error {
	done, derr := h.begin(sender, actionSystem)
	if derr != nil {
		return derr
	}
	defer done()
	v := "0"
	if enabled {
		v = "1"
	}
	conf := fmt.Sprintf("// Géré par CrazyFox (Réglages > Mises à jour)\nAPT::Periodic::Update-Package-Lists \"1\";\nAPT::Periodic::Unattended-Upgrade \"%s\";\n", v)
	if err := osutil.WriteFile(autoFile, []byte(conf), 0o644); err != nil {
		return failed(err)
	}
	return nil
}
