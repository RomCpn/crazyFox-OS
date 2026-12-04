package copytorrents

import (
	"crypto/sha256"
	"encoding/base64"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/osutil"
)

// ensureKey crée la clé de ce PC (~/.ssh/crazyfox-to-pc), sans phrase de passe : la copie se lance seule
// à la fin des torrents, et la clé ne permet que d'ajouter des fichiers dans un dossier.
func (m *Module) ensureKey() error {
	if _, err := os.Stat(m.p.Key); err == nil {
		return nil
	}
	if m.mock {
		_ = os.MkdirAll(filepath.Dir(m.p.Key), 0o700)
		_ = os.WriteFile(m.p.Key, []byte("simulation\n"), 0o600)
		return os.WriteFile(m.p.Key+".pub", []byte("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAISimulationDeLaCleDuPCCrazyFox crazyfox-to-pc@simulation\n"), 0o644)
	}
	if err := os.MkdirAll(filepath.Dir(m.p.Key), 0o700); err != nil {
		return err
	}
	host, _ := os.Hostname()
	if out, err := osutil.Combined("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "crazyfox-to-pc@"+host, "-f", m.p.Key); err != nil {
		log.Printf("utilitaire torrent : clé non créée : %v %s", err, out)
		return api.NewError(http.StatusInternalServerError, "ct_key_failed")
	}
	return nil
}

func (m *Module) publicKey() string {
	b, err := os.ReadFile(m.p.Key + ".pub")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// Fingerprint : empreinte SHA256 d'une clé publique (« ssh-ed25519 AAAA… »), au format de ssh-keygen -l.
func Fingerprint(key string) string {
	f := strings.Fields(key)
	if len(f) < 2 {
		return ""
	}
	blob, err := base64.StdEncoding.DecodeString(f[1])
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(blob)
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
}

// fingerprint : empreinte acceptée pour host (fichier known_hosts de l'utilitaire), vide sinon.
func (m *Module) fingerprint(host string) string {
	b, err := os.ReadFile(m.p.KnownHosts)
	if err != nil {
		return ""
	}
	for _, l := range strings.Split(string(b), "\n") {
		f := strings.Fields(l)
		if len(f) == 3 && f[0] == host && f[1] == "ssh-ed25519" {
			return Fingerprint(f[1] + " " + f[2])
		}
	}
	return ""
}

// scan lit la clé du PC de destination ; elle n'est enregistrée qu'après confirmation (trust), une fois
// l'empreinte comparée avec celle affichée sur le PC de destination.
func (m *Module) scan() (string, error) {
	m.mu.Lock()
	host := m.cfg.Host
	m.mu.Unlock()
	if host == "" {
		return "", api.NewError(http.StatusBadRequest, "ct_no_host")
	}
	var key string
	if m.mock {
		key = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIA36o0SEjUykd507oMA1ponrTkynZCnwnrPYUFP/+JiI"
	} else {
		out, _ := exec.Command("ssh-keyscan", "-t", "ed25519", "-T", "5", host).Output()
		for _, l := range strings.Split(string(out), "\n") {
			f := strings.Fields(l)
			if len(f) == 3 && f[1] == "ssh-ed25519" {
				key = f[1] + " " + f[2]
			}
		}
	}
	if key == "" {
		return "", api.NewError(http.StatusBadGateway, "ct_unreachable")
	}
	m.mu.Lock()
	m.scanned = host + " " + key
	m.mu.Unlock()
	return Fingerprint(key), nil
}

// trust enregistre la clé lue par scan (et seulement elle) comme celle du PC de destination.
func (m *Module) trust() error {
	m.mu.Lock()
	line, host := m.scanned, m.cfg.Host
	m.mu.Unlock()
	if line == "" || !strings.HasPrefix(line, host+" ") {
		return api.NewError(http.StatusBadRequest, "ct_no_scan")
	}
	if err := osutil.WriteFile(m.p.KnownHosts, []byte(line+"\n"), 0o644); err != nil {
		return err
	}
	m.publish()
	return nil
}

// sshArgs : options de ssh. Clé de l'utilitaire seulement, empreinte vérifiée dans son propre known_hosts,
// jamais de question (BatchMode).
func (m *Module) sshArgs() []string {
	return []string{"-i", m.p.Key, "-o", "IdentitiesOnly=yes", "-o", "BatchMode=yes",
		"-o", "ConnectTimeout=10", "-o", "StrictHostKeyChecking=yes", "-o", "UserKnownHostsFile=" + m.p.KnownHosts,
		"-o", "HostKeyAlgorithms=ssh-ed25519"}
}

// sshCommand : commande ssh donnée à rsync (-e), découpée par rsync aux espaces hors apostrophes.
func (m *Module) sshCommand() string {
	q := func(s string) string {
		if strings.ContainsAny(s, " '") {
			return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
		}
		return s
	}
	args := []string{"ssh"}
	for _, a := range m.sshArgs() {
		args = append(args, q(a))
	}
	return strings.Join(args, " ")
}
