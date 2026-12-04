package main

// Commandes de foxd qui s'adressent au foxd de la session (raccourcis clavier de labwc, fin d'un torrent).

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// socketClient : client HTTP vers le foxd de la session (socket Unix), délai timeout.
func socketClient(socket string, timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		}}}
}

// copyTorrentsDone : programme lancé par qBittorrent ou Transmission à la fin d'un torrent
// (/usr/libexec/crazyfox/copy-torrents-done) ; foxd copie si l'option de l'utilitaire est cochée.
func copyTorrentsDone(socket string) int {
	c := socketClient(socket, 10*time.Second)
	resp, err := c.Post("http://foxd/api/copy-torrents/auto", "application/json", strings.NewReader("{}"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "foxd injoignable :", err)
		return 1
	}
	resp.Body.Close()
	return 0
}

// launchApp : raccourci clavier de labwc (Super+Entrée, Super+E) : l'application est lancée par foxd, dans
// son propre groupe comme depuis le menu. foxd injoignable : la commande de secours est lancée directement.
func launchApp(socket, id string, fallback []string) int {
	c := socketClient(socket, 5*time.Second)
	body := fmt.Sprintf(`{"id":%q,"repeat":true}`, id)
	resp, err := c.Post("http://foxd/api/apps/launch", "application/json", strings.NewReader(body))
	if err == nil {
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			return 0
		}
		err = fmt.Errorf("réponse %d", resp.StatusCode)
	}
	fmt.Fprintln(os.Stderr, "lancement par foxd impossible :", err)
	if len(fallback) == 0 {
		return 1
	}
	path, lerr := exec.LookPath(fallback[0])
	if lerr == nil {
		lerr = syscall.Exec(path, fallback, os.Environ())
	}
	fmt.Fprintln(os.Stderr, "lancement impossible :", lerr)
	return 1
}
