// Package aptlist : paquets pouvant être mis à jour (« apt list --upgradable »), partagés par la
// logithèque et les mises à jour. La commande prend plusieurs secondes sur un disque lent : son résultat
// est gardé tant que ni la base de dpkg ni le cache d'apt ne changent (installation, mise à jour, apt update).
package aptlist

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"time"
)

var (
	mu     sync.Mutex
	key    string
	cached string
	// Paths : fichiers dont la date de modification invalide le résultat (remplacés dans les tests).
	Paths = []string{"/var/lib/dpkg/status", "/var/cache/apt/pkgcache.bin"}
	// Command : commande lancée (remplacée dans les tests).
	Command = func() string {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "apt", "list", "--upgradable")
		cmd.Env = append(os.Environ(), "LC_ALL=C.UTF-8")
		out, _ := cmd.Output()
		return string(out)
	}
)

func stamp() string {
	k := ""
	for _, p := range Paths {
		if fi, err := os.Stat(p); err == nil {
			k += fmt.Sprintf("%s:%d:%d;", p, fi.ModTime().UnixNano(), fi.Size())
		}
	}
	return k
}

// Upgradable renvoie la sortie de « apt list --upgradable » (relancée seulement si dpkg ou apt ont changé).
func Upgradable() string {
	mu.Lock()
	defer mu.Unlock()
	if k := stamp(); k == "" || k != key {
		cached, key = Command(), k
	}
	return cached
}
