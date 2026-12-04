// Package appscope lance une application dans son propre groupe de processus systemd
// (app-crazyfox-<application>-<pid>.scope, dans app.slice), comme GNOME et KDE.
//
// Sans lui, les applications lancées par foxd restaient dans le groupe de foxd.service : un plantage ou
// un redémarrage de foxd les fermait toutes (systemd arrête tout le groupe d'un service), et un outil de
// manque de mémoire (systemd-oomd) ne pouvait pas viser une application sans toucher au bureau.
//
// Le processus reste un enfant de foxd (même environnement, numéro connu du gestionnaire de tâches).
// Pour qu'aucun de ses futurs processus ne naisse dans le groupe de foxd, il démarre arrêté : un shell
// s'arrête lui-même (SIGSTOP), foxd le range dans son groupe, puis le relance (SIGCONT) et il devient
// l'application (exec). Si systemd ne répond pas, l'application est lancée quand même, dans le groupe de foxd.
package appscope

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"

	"crazyfox/foxd/internal/osutil"
)

// Enabled : foxd tourne comme service systemd de l'utilisateur (faux en simulation et hors de systemd).
var Enabled = os.Getenv("INVOCATION_ID") != ""

// trampoline : le shell s'arrête, puis, relancé par foxd, devient l'application.
const trampoline = `kill -STOP $$ && exec "$@"`

// Launch lance args (détaché de foxd, nouvelle session) dans le dossier dir, dans un groupe nommé d'après
// id (identifiant de l'application). Renvoie le numéro du processus, qui devient celui de l'application.
func Launch(dir, id string, args []string) (int, error) {
	if len(args) == 0 {
		return 0, exec.ErrNotFound
	}
	if !Enabled {
		return osutil.DetachPID(dir, args[0], args[1:]...)
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := Start(cmd, id, ""); err != nil {
		return 0, err
	}
	go func() { _ = cmd.Wait() }()
	return cmd.Process.Pid, nil
}

// Start démarre cmd (non démarrée, préparée par exec.Command) dans un groupe nommé d'après id ; l'appelant
// garde cmd (Wait, Kill), dont le processus devient le programme demandé. partOf : unité de l'utilisateur
// dont l'arrêt arrête aussi ce groupe (« foxd.service » pour un programme de foxd, comme le modèle de
// l'assistant : sinon il survivrait, orphelin, à un redémarrage de foxd) ; vide pour une application.
func Start(cmd *exec.Cmd, id, partOf string) error {
	if !Enabled {
		return cmd.Start()
	}
	// Programme introuvable : erreur tout de suite, comme un lancement direct (le shell, lui, démarre).
	if cmd.Err != nil {
		return cmd.Err
	}
	cmd.Args = append([]string{"/bin/sh", "-c", trampoline, "sh", cmd.Path}, cmd.Args[1:]...)
	cmd.Path = "/bin/sh"
	if err := cmd.Start(); err != nil {
		return err
	}
	pid := cmd.Process.Pid
	// Quoi qu'il arrive, le programme est relancé : un groupe manqué ne doit jamais bloquer un lancement.
	defer syscall.Kill(pid, syscall.SIGCONT)
	if !waitStopped(pid, time.Second) {
		log.Printf("applications : %s pas arrêté à temps, lancé sans groupe à part", id)
		return nil
	}
	unit := UnitName(id, pid)
	if err := startScope(unit, pid, id, partOf); err != nil {
		log.Printf("applications : groupe %s impossible, %s reste avec foxd : %v", unit, id, err)
		return nil
	}
	// La demande à systemd est une tâche : attendre que le processus soit vraiment rangé avant de le relancer.
	deadline := time.Now().Add(time.Second)
	for !inUnit(pid, unit) && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	return nil
}

// Simulated : simulation (make dev) : Open note ce qu'il aurait ouvert au lieu de l'ouvrir sur le poste de
// développement.
var Simulated bool

// Open ouvre un fichier, un dossier ou une adresse avec l'application par défaut (xdg-open), dans son propre
// groupe. Une seule fonction pour tous les modules (documents, dossiers, liens, cours, portail captif).
func Open(target string) error {
	if Simulated {
		log.Printf("[simulation] ouverture de %s", target)
		return nil
	}
	_, err := Launch("", "xdg-open", []string{"xdg-open", target})
	return err
}

// UnitName : nom du groupe (caractères permis par systemd seulement).
func UnitName(id string, pid int) string {
	clean := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-', r == ':':
			return r
		}
		return '_'
	}, id)
	if len(clean) > 120 {
		clean = clean[:120]
	}
	return fmt.Sprintf("app-crazyfox-%s-%d.scope", clean, pid)
}

type property struct {
	Name  string
	Value dbus.Variant
}

type auxUnit struct {
	Name  string
	Props []property
}

func startScope(unit string, pid int, id, partOf string) error {
	conn, err := dbus.SessionBus()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	props := []property{
		{"Description", dbus.MakeVariant("CrazyFox : " + id)},
		{"PIDs", dbus.MakeVariant([]uint32{uint32(pid)})},
		{"Slice", dbus.MakeVariant("app.slice")},
		// Groupe retiré dès que l'application est fermée, même en échec.
		{"CollectMode", dbus.MakeVariant("inactive-or-failed")},
	}
	if partOf != "" {
		props = append(props, property{"PartOf", dbus.MakeVariant([]string{partOf})})
	}
	var job dbus.ObjectPath
	return conn.Object("org.freedesktop.systemd1", "/org/freedesktop/systemd1").CallWithContext(ctx,
		"org.freedesktop.systemd1.Manager.StartTransientUnit", 0, unit, "fail", props, []auxUnit{}).Store(&job)
}

// StopOrphans arrête les groupes rattachés à partOf (« foxd.service ») laissés par une instance précédente :
// systemd transmet l'arrêt de foxd à ces groupes, mais pas un redémarrage (mise à jour, plantage), après
// lequel le modèle de l'assistant ou Kolibri tourneraient encore, inconnus du nouveau foxd, port occupé.
// À appeler au démarrage, avant tout lancement.
func StopOrphans(partOf string) {
	if !Enabled {
		return
	}
	conn, err := dbus.SessionBus()
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	manager := conn.Object("org.freedesktop.systemd1", "/org/freedesktop/systemd1")
	var units [][]any
	if err := manager.CallWithContext(ctx, "org.freedesktop.systemd1.Manager.ListUnitsByPatterns", 0,
		[]string{"active", "activating"}, []string{"app-crazyfox-*.scope"}).Store(&units); err != nil {
		return
	}
	for _, u := range units {
		if len(u) < 7 {
			continue
		}
		name, _ := u[0].(string)
		obj, _ := u[6].(dbus.ObjectPath)
		v, err := conn.Object("org.freedesktop.systemd1", obj).GetProperty("org.freedesktop.systemd1.Unit.PartOf")
		if err != nil {
			continue
		}
		parts, _ := v.Value().([]string)
		for _, p := range parts {
			if p == partOf {
				var job dbus.ObjectPath
				if err := manager.CallWithContext(ctx, "org.freedesktop.systemd1.Manager.StopUnit", 0, name, "replace").Store(&job); err == nil {
					log.Printf("applications : groupe orphelin %s arrêté", name)
				}
				break
			}
		}
	}
}

// waitStopped : le processus s'est arrêté lui-même (état T de /proc/<pid>/stat).
func waitStopped(pid int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		b, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
		if err != nil {
			return false
		}
		if end := strings.LastIndexByte(string(b), ')'); end >= 0 && end+2 < len(b) && b[end+2] == 'T' {
			return true
		}
		time.Sleep(time.Millisecond)
	}
	return false
}

func inUnit(pid int, unit string) bool {
	b, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "cgroup"))
	return err == nil && strings.Contains(string(b), "/"+unit)
}

// WatchOOM appelle fn(id) quand systemd-oomd arrête une application lancée par foxd, faute de mémoire
// (groupe app-crazyfox-*, résultat « oom-kill »). Abonnement aux signaux du gestionnaire systemd de
// l'utilisateur : aucune lecture périodique.
func WatchOOM(ctx context.Context, fn func(id string)) error {
	conn, err := dbus.SessionBus()
	if err != nil {
		return err
	}
	if err := conn.AddMatchSignal(dbus.WithMatchSender("org.freedesktop.systemd1"),
		dbus.WithMatchInterface("org.freedesktop.DBus.Properties"), dbus.WithMatchMember("PropertiesChanged"),
		dbus.WithMatchPathNamespace("/org/freedesktop/systemd1/unit"),
		dbus.WithMatchArg(0, "org.freedesktop.systemd1.Scope")); err != nil {
		return err
	}
	// Sans abonnement, systemd n'envoie aucun signal de ses unités.
	if err := conn.Object("org.freedesktop.systemd1", "/org/freedesktop/systemd1").CallWithContext(ctx,
		"org.freedesktop.systemd1.Manager.Subscribe", 0).Err; err != nil {
		return err
	}
	ch := make(chan *dbus.Signal, 32)
	conn.Signal(ch)
	go func() {
		defer conn.RemoveSignal(ch)
		for {
			select {
			case <-ctx.Done():
				return
			case sig := <-ch:
				if id, ok := oomKilled(sig); ok {
					fn(id)
				}
			}
		}
	}()
	return nil
}

// oomKilled : signal « Result = oom-kill » d'un groupe de lancement de foxd ; renvoie l'application.
func oomKilled(sig *dbus.Signal) (string, bool) {
	if sig == nil || sig.Name != "org.freedesktop.DBus.Properties.PropertiesChanged" || len(sig.Body) < 2 {
		return "", false
	}
	if iface, _ := sig.Body[0].(string); iface != "org.freedesktop.systemd1.Scope" {
		return "", false
	}
	changed, _ := sig.Body[1].(map[string]dbus.Variant)
	if r, ok := changed["Result"]; !ok || r.Value() != "oom-kill" {
		return "", false
	}
	return AppOfUnit(unescapePath(path.Base(string(sig.Path))))
}

// AppOfUnit : application d'un groupe app-crazyfox-<id>-<pid>.scope.
func AppOfUnit(unit string) (string, bool) {
	name, ok := strings.CutPrefix(unit, "app-crazyfox-")
	if !ok {
		return "", false
	}
	name, ok = strings.CutSuffix(name, ".scope")
	dash := strings.LastIndexByte(name, '-')
	if !ok || dash <= 0 {
		return "", false
	}
	if _, err := strconv.Atoi(name[dash+1:]); err != nil {
		return "", false
	}
	return name[:dash], true
}

// unescapePath : nom d'unité depuis son chemin D-Bus (« app_2dcrazyfox_2dfoot_2d12_2escope »).
func unescapePath(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '_' && i+2 < len(s) {
			if v, err := strconv.ParseUint(s[i+1:i+3], 16, 8); err == nil {
				b.WriteByte(byte(v))
				i += 2
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
