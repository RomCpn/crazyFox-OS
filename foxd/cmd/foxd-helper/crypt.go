package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"log"
	"math/big"
	"os"
	"os/exec"
	osuser "os/user"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"

	"crazyfox/foxd/internal/helper"
	"crazyfox/foxd/internal/osutil"
)

// Chiffrement des dossiers personnels avec fscrypt (ext4) : le mot de passe de connexion
// déverrouille le dossier (pam_fscrypt) ; une clé de récupération permet de le retrouver.

func recoveryName(user string) string { return "crazyfox-recovery-" + user }

// fscrypt lance la commande en lui passant les phrases secrètes par l'entrée standard.
func fscrypt(stdin []string, args ...string) (string, error) {
	cmd := exec.Command("fscrypt", args...)
	cmd.Stdin = strings.NewReader(strings.Join(stdin, "\n") + "\n")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("fscrypt %v : %v : %s", args, err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

// newRecoveryKey : 24 caractères lisibles (sans 0/O, 1/I), en 6 groupes.
func newRecoveryKey() string {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	var b strings.Builder
	for i := 0; i < 24; i++ {
		if i > 0 && i%4 == 0 {
			b.WriteByte('-')
		}
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		b.WriteByte(alphabet[n.Int64()])
	}
	return b.String()
}

// ensureFscrypt prépare le système de fichiers racine (option ext4 « encrypt », métadonnées).
func ensureFscrypt() error {
	if _, err := exec.LookPath("fscrypt"); err != nil {
		return fmt.Errorf("fscrypt absent")
	}
	dev, err := osutil.Output("findmnt", "-no", "SOURCE", "/")
	if err != nil {
		return err
	}
	root := strings.TrimSpace(string(dev))
	if out, _ := osutil.Output("tune2fs", "-l", root); !strings.Contains(string(out), " encrypt") {
		if err := run("tune2fs", "-O", "encrypt", root); err != nil {
			return err
		}
	}
	if _, err := os.Stat("/etc/fscrypt.conf"); err != nil {
		if _, err := fscrypt(nil, "setup", "--quiet", "--force"); err != nil {
			return err
		}
	}
	if _, err := os.Stat("/.fscrypt"); err != nil {
		if _, err := fscrypt(nil, "setup", "/", "--quiet"); err != nil {
			return err
		}
	}
	return nil
}

// cryptIDs : politique du dossier, protecteur de connexion et protecteur de récupération.
type cryptIDs struct{ policy, login, recovery string }

// fscryptStatus : lignes de « fscrypt status <chemin> » ; pour « / », un protecteur par ligne, identifiant en tête.
func fscryptStatus(path string) ([]string, error) {
	out, err := osutil.Combined("fscrypt", "status", path)
	return strings.Split(string(out), "\n"), err
}

// protector : identifiant du premier protecteur de « / » dont la ligne contient match ("" : aucun).
func protector(match string) string {
	lines, _ := fscryptStatus("/")
	for _, l := range lines {
		if f := strings.Fields(l); len(f) > 0 && strings.Contains(l, match) {
			return f[0]
		}
	}
	return ""
}

func encryptionOf(user, home string) (cryptIDs, bool) {
	lines, err := fscryptStatus(home)
	if err != nil || !strings.Contains(strings.Join(lines, "\n"), "is encrypted with fscrypt") {
		return cryptIDs{}, false
	}
	var ids cryptIDs
	for _, l := range lines {
		f := strings.Fields(l)
		switch {
		case len(f) >= 2 && f[0] == "Policy:":
			ids.policy = f[1]
		case strings.Contains(l, "login protector for "+user) && len(f) > 0:
			ids.login = f[0]
		case strings.Contains(l, `"`+recoveryName(user)+`"`) && len(f) > 0:
			ids.recovery = f[0]
		}
	}
	return ids, ids.policy != ""
}

// encryptHome chiffre un dossier personnel VIDE et renvoie la clé de récupération.
func encryptHome(user, home, password string) (string, error) {
	if _, err := fscrypt([]string{password}, "encrypt", home, "--source=pam_passphrase", "--user="+user, "--quiet"); err != nil {
		return "", err
	}
	key := newRecoveryKey()
	if _, err := fscrypt([]string{key, key}, "metadata", "create", "protector", "/", "--source=custom_passphrase",
		"--name="+recoveryName(user), "--quiet"); err != nil {
		return "", err
	}
	ids, _ := encryptionOf(user, home)
	rec := recoveryProtector(user)
	if rec == "" || ids.login == "" {
		return "", fmt.Errorf("protecteurs introuvables pour %s", user)
	}
	if _, err := fscrypt([]string{key, password}, "metadata", "add-protector-to-policy", "--protector=/:"+rec,
		"--policy=/:"+ids.policy, "--unlock-with=/:"+ids.login, "--quiet"); err != nil {
		return "", err
	}
	return key, nil
}

// recoveryProtector cherche le protecteur de récupération dans les métadonnées de « / ».
func recoveryProtector(user string) string { return protector(`"` + recoveryName(user) + `"`) }

// syncLoginProtector : après un changement de mot de passe (ancien connu).
func syncLoginProtector(user, home, oldPw, newPw string) error {
	ids, ok := encryptionOf(user, home)
	if !ok || ids.login == "" {
		return nil
	}
	_, err := fscrypt([]string{oldPw, newPw}, "metadata", "change-passphrase", "--protector=/:"+ids.login, "--quiet")
	return err
}

// resetWithRecovery : nouveau mot de passe d'un compte chiffré grâce à sa clé de récupération.
// La clé est d'abord vérifiée SANS rien modifier ; rien n'est détruit si elle est fausse.
func resetWithRecovery(user, home, key, newPw string) error {
	ids, ok := encryptionOf(user, home)
	rec := recoveryProtector(user)
	if !ok || rec == "" {
		return fmt.Errorf("pas de clé de récupération pour %s", user)
	}
	// Vérification sans effet : « changer » la phrase de la clé vers la même valeur exige la bonne clé.
	if _, err := fscrypt([]string{key, key}, "metadata", "change-passphrase", "--protector=/:"+rec, "--quiet"); err != nil {
		return errWrongKey
	}
	// Ancien protecteur de connexion (lié à la politique, ou resté seul) : retiré puis détruit.
	lines, _ := fscryptStatus("/")
	for _, l := range lines {
		if f := strings.Fields(l); len(f) > 0 && strings.Contains(l, "login protector for "+user) {
			p := f[0]
			_, _ = fscrypt(nil, "metadata", "remove-protector-from-policy", "--protector=/:"+p, "--policy=/:"+ids.policy, "--force", "--quiet")
			_, _ = fscrypt(nil, "metadata", "destroy", "--protector=/:"+p, "--force", "--quiet")
		}
	}
	if err := setPassword(user, newPw); err != nil {
		return err
	}
	if _, err := fscrypt([]string{newPw}, "metadata", "create", "protector", "/", "--source=pam_passphrase", "--user="+user, "--quiet"); err != nil {
		return err
	}
	login := protector("login protector for " + user)
	_, err := fscrypt([]string{newPw, key}, "metadata", "add-protector-to-policy", "--protector=/:"+login,
		"--policy=/:"+ids.policy, "--unlock-with=/:"+rec, "--quiet")
	return err
}

// cleanupStale : supprime les protecteurs restés d'un compte du même nom (création interrompue,
// ancien compte supprimé…), sans quoi fscrypt refuse d'en créer de nouveaux.
// Les protecteurs de connexion sont liés à l'UID : ceux d'un compte supprimé (« unknown user ») et
// les clés de récupération d'un compte disparu sont aussi supprimés.
func cleanupStale(user string) {
	lines, _ := fscryptStatus("/")
	for _, l := range lines {
		orphanRecovery := false
		if i := strings.Index(l, `"crazyfox-recovery-`); i >= 0 {
			owner := strings.TrimSuffix(strings.TrimPrefix(l[i+1:], "crazyfox-recovery-"), `"`)
			_, err := osuser.Lookup(owner)
			orphanRecovery = err != nil
		}
		if strings.Contains(l, "login protector for "+user) || strings.Contains(l, `"`+recoveryName(user)+`"`) ||
			strings.Contains(l, "unknown user]") || orphanRecovery {
			if f := strings.Fields(l); len(f) > 0 {
				_, _ = fscrypt(nil, "metadata", "destroy", "--protector=/:"+f[0], "--force", "--quiet")
			}
		}
	}
}

// forgetEncryption : supprime les métadonnées d'un compte supprimé (au mieux).
func forgetEncryption(ids cryptIDs) {
	for _, p := range []string{ids.login, ids.recovery} {
		if p != "" {
			_, _ = fscrypt(nil, "metadata", "destroy", "--protector=/:"+p, "--force", "--quiet")
		}
	}
	if ids.policy != "" {
		_, _ = fscrypt(nil, "metadata", "destroy", "--policy=/:"+ids.policy, "--force", "--quiet")
	}
}

var errWrongKey = fmt.Errorf("clé de récupération incorrecte")

// EncryptedUsers : comptes dont le dossier personnel est chiffré (lecture seule, sans autorisation :
// les métadonnées de fscrypt ne sont lisibles que par root). Réservé aux comptes humains, comme
// PasswordlessAdmins (pas aux comptes de service).
func (h *Helper) EncryptedUsers(sender dbus.Sender) ([]string, *dbus.Error) {
	if _, ok := regular(h.callerName(sender)); !ok {
		return nil, dbus.NewError(helper.ErrNotAuthorized, nil)
	}
	h.mu.Lock()
	h.last = time.Now()
	h.mu.Unlock()
	list := []string{}
	for _, a := range helper.Accounts() {
		if _, enc := encryptionOf(a.Name, a.Home); enc {
			list = append(list, a.Name)
		}
	}
	return list, nil
}

// Module PAM de fscrypt : actif seulement s'il existe un compte chiffré. Écrit en Go, il démarre à son
// chargement un runtime à 6 threads, chargé par tout programme qui passe par PAM (fichiers communs, inclus
// aussi par /etc/pam.d/other) ; greetd verrouille toute sa mémoire (mlockall) : 90 Mo gardés en mémoire
// pendant toute la session, sans dossier chiffré à déverrouiller. Profil « fscrypt » de pam-auth-update :
// désactivé, il le reste aux mises à jour de libpam-fscrypt (choix enregistré).
func setFscryptPAM(enable bool) error {
	op := "--disable"
	if enable {
		op = "--enable"
	}
	ctx, cancel := context.WithTimeout(context.Background(), osutil.Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "pam-auth-update", "--package", op, "fscrypt")
	cmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("pam-auth-update %s fscrypt : %v : %s", op, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// syncFscryptPAM : module PAM de fscrypt actif si au moins un compte est chiffré (après une suppression).
func syncFscryptPAM() {
	enable := false
	for _, a := range helper.Accounts() {
		if _, enc := encryptionOf(a.Name, a.Home); enc {
			enable = true
			break
		}
	}
	if err := setFscryptPAM(enable); err != nil {
		log.Printf("chiffrement : %v", err)
	}
}
