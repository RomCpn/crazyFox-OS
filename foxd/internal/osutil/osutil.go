// Package osutil : petits outils système communs à foxd et foxd-helper (commandes avec délai, écriture
// atomique, lancement détaché).
package osutil

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

// Timeout : délai des commandes courtes (lire un état, appliquer un réglage). Un programme bloqué (service
// D-Bus figé, imprimante réseau, verrou) ne fige jamais le module qui l'appelle.
const Timeout = 15 * time.Second

func command(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = time.Second // un petit-enfant qui garde la sortie ouverte ne bloque pas non plus
	return cmd
}

// Output : sortie standard de la commande, arrêtée au bout de Timeout.
func Output(name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), Timeout)
	defer cancel()
	return command(ctx, name, args...).Output()
}

// Combined : sorties standard et d'erreur de la commande (messages d'erreur), arrêtée au bout de Timeout.
func Combined(name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), Timeout)
	defer cancel()
	return command(ctx, name, args...).CombinedOutput()
}

// Run : la commande, arrêtée au bout de Timeout.
func Run(name string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), Timeout)
	defer cancel()
	return command(ctx, name, args...).Run()
}

// DetachPID lance un programme détaché (nouvelle session, sorties ignorées), dans dir s'il n'est pas
// vide ; il continue après foxd. Renvoie le numéro du processus lancé (gestionnaire de tâches).
func DetachPID(dir string, name string, args ...string) (int, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	go func() { _ = cmd.Wait() }()
	return cmd.Process.Pid, nil
}

// WriteFile écrit dans un fichier temporaire puis renomme : un lecteur ne voit jamais un fichier à moitié
// écrit (coupure de courant, disque plein).
// Le fichier temporaire a un nom imprévisible, créé exclusivement (un lien ou un fichier posé d'avance à sa
// place n'est jamais suivi ni réutilisé avec d'autres droits), puis reçoit les droits demandés.
// Le dossier est créé s'il manque : 0755, ou 0700 pour un fichier privé (aucun droit pour les autres).
func WriteFile(path string, data []byte, perm os.FileMode) error {
	dirPerm := os.FileMode(0o755)
	if perm&0o077 == 0 {
		dirPerm = 0o700
	}
	if err := os.MkdirAll(filepath.Dir(path), dirPerm); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp, perm)
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

// WriteJSON écrit v en JSON indenté (deux espaces, saut de ligne final), comme WriteFile.
func WriteJSON(path string, v any, perm os.FileMode) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return WriteFile(path, append(b, '\n'), perm)
}

// Writable : le dossier accepte la création d'un fichier (droits, système de fichiers en lecture seule).
// access(2) répond sans rien écrire : appelée à chaque lecture d'état (Bibliothèque, Assistant), l'ancienne
// version créait et supprimait un fichier, une écriture sur le disque à chaque fois.
func Writable(dir string) bool {
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return false
	}
	return syscall.Access(dir, 0x2|0x1) == nil // W_OK | X_OK
}

// FreePort : un port TCP libre sur 127.0.0.1 (moteur de l'Assistant, serveur de la Bibliothèque).
func FreePort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port, nil
}

// AfterBoot attend la fin du démarrage du système (systemctl is-system-running --wait), au plus max, puis
// encore settle : le disque dur reste occupé par l'ouverture de session. Faux si ctx est annulé.
func AfterBoot(ctx context.Context, max, settle time.Duration) bool {
	wait, cancel := context.WithTimeout(ctx, max)
	_ = exec.CommandContext(wait, "systemctl", "is-system-running", "--wait").Run()
	cancel()
	select {
	case <-ctx.Done():
		return false
	case <-time.After(settle):
		return true
	}
}
