package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"

	"crazyfox/foxd/internal/catalog"
	"crazyfox/foxd/internal/helper"
	"crazyfox/foxd/internal/osutil"
)

// Logithèque : le helper n'installe QUE des applications d'un catalogue signé.
// foxd lui transmet le catalogue et sa signature ; les paquets viennent du catalogue, jamais de l'appelant.

const (
	catalogVersionFile = "/var/lib/crazyfox/catalog-version" // plus haute version vue (anti-retour en arrière)
	debCache           = "/var/cache/crazyfox/debs"
	// Paquets ajoutés par une application .deb (requires) et absents avant elle : un fichier par application,
	// relu à la désinstallation (apt les croit demandés par l'utilisateur et ne les retirerait jamais).
	requiresDir = "/var/lib/crazyfox/store-requires"
	maxDeb      = 2 << 30 // 2 Gio : au-delà, le téléchargement est abandonné
)

// trustedCatalog vérifie la signature et refuse un catalogue plus ancien qu'un catalogue déjà utilisé.
func trustedCatalog(data, sig []byte) (*catalog.Apps, error) {
	if err := catalog.Verify(data, sig); err != nil {
		return nil, err
	}
	c, err := catalog.ParseApps(data)
	if err != nil {
		return nil, err
	}
	seen := 0
	if b, err := os.ReadFile(catalogVersionFile); err == nil {
		seen, _ = strconv.Atoi(strings.TrimSpace(string(b)))
	}
	if c.Version < seen {
		return nil, fmt.Errorf("catalogue version %d plus ancien que la version %d déjà utilisée", c.Version, seen)
	}
	if c.Version > seen {
		_ = osutil.WriteFile(catalogVersionFile, []byte(strconv.Itoa(c.Version)+"\n"), 0o644)
	}
	return c, nil
}

func resolveApps(data, sig []byte, ids []string) ([]*catalog.App, *dbus.Error) {
	c, err := trustedCatalog(data, sig)
	if err != nil {
		return nil, dbus.NewError(helper.ErrBadCatalog, []any{err.Error()})
	}
	if len(ids) == 0 {
		return nil, invalid("apps")
	}
	var apps []*catalog.App
	for _, id := range ids {
		a := c.Find(id)
		if a == nil {
			return nil, invalid("app")
		}
		apps = append(apps, a)
	}
	return apps, nil
}

// InstallApps installe des applications du catalogue (une seule tâche « store » à la fois).
func (h *Helper) InstallApps(sender dbus.Sender, data, sig []byte, ids []string, lang string) *dbus.Error {
	apps, derr := resolveApps(data, sig, ids)
	if derr != nil {
		return derr
	}
	return h.startJobAs(sender, actionPackages, "store", func(progress func(float64, string)) error {
		n := float64(len(apps))
		// Les paquets apt partent ensemble (une seule transaction) ; les autres l'un après l'autre.
		var pkgs []string
		var others []*catalog.App
		for _, a := range apps {
			switch a.Method {
			case "apt":
				pkgs = append(pkgs, a.Packages...)
				pkgs = append(pkgs, a.L10n[lang]...)
			default:
				others = append(others, a)
			}
		}
		step, done := 100/n, 0.0
		// Dépôts des éditeurs (Kolibri…) : ajoutés, puis rafraîchis seuls avant l'installation (une source
		// cassée ailleurs ne bloque pas l'installation, et c'est plus rapide qu'un rafraîchissement complet).
		if added, err := addRepos(apps); err != nil {
			return err
		} else if len(added) > 0 {
			for _, src := range added {
				if err := runApt(progress, 0, 5, "update", "-o", "Dir::Etc::SourceList="+src, "-o", "Dir::Etc::SourceParts=-",
					"-o", "APT::Get::List-Cleanup=0"); err != nil {
					return err
				}
			}
		}
		if len(pkgs) > 0 {
			args := []string{"install"}
			if !anyRecommends(apps) {
				args = append(args, "--no-install-recommends")
			}
			hi := step * float64(len(apps)-len(others))
			if err := runApt(progress, 0, hi, append(args, pkgs...)...); err != nil {
				return err
			}
			done = hi
		}
		for _, a := range others {
			var err error
			if a.Method == "flatpak" {
				err = installFlatpak(a, progress, done, done+step)
			} else {
				err = installDebURL(a, progress, done, done+step)
			}
			if err != nil {
				return fmt.Errorf("%s : %w", a.ID, err)
			}
			done += step
		}
		disableServices(apps)
		progress(100, "")
		return nil
	})
}

const (
	repoKeyDir     = "/etc/apt/keyrings"
	repoSourcesDir = "/etc/apt/sources.list.d"
	repoPrefsDir   = "/etc/apt/preferences.d"
)

// repoPrefs : priorités apt du dépôt d'un éditeur. Il ne fournit que les paquets de son application
// (priorité normale, 500) ; tout autre paquet qu'il publierait (sudo, libc… dépôt compromis) passe en
// priorité 100 : jamais installé ni mis à jour à la place de celui de Debian.
func repoPrefs(a *catalog.App, host string) string {
	pkgs := append([]string{}, a.Packages...)
	for _, l := range a.L10n {
		pkgs = append(pkgs, l...)
	}
	return fmt.Sprintf("# Ajouté par la logithèque de CrazyFox (%s) ; retiré avec l'application.\n"+
		"Package: *\nPin: origin %s\nPin-Priority: 100\n\nPackage: %s\nPin: origin %s\nPin-Priority: 500\n",
		a.ID, host, strings.Join(pkgs, " "), host)
}

// addRepos écrit le dépôt et la clé (venus du catalogue signé) des applications qui en ont un ; renvoie les
// fichiers de sources de ces dépôts (listes à rafraîchir avant l'installation).
func addRepos(apps []*catalog.App) ([]string, error) {
	var sources []string
	for _, a := range apps {
		r := a.AptRepo
		if a.Method != "apt" || r == nil {
			continue
		}
		key := filepath.Join(repoKeyDir, "crazyfox-"+r.Name+".asc")
		sources = append(sources, filepath.Join(repoSourcesDir, "crazyfox-"+r.Name+".sources"))
		src := fmt.Sprintf("# Ajouté par la logithèque de CrazyFox (%s) ; retiré avec l'application.\nTypes: deb\nURIs: %s\nSuites: %s\nComponents: %s\nSigned-By: %s\n",
			a.ID, r.URL, r.Suite, strings.Join(r.Components, " "), key)
		u, err := url.Parse(r.URL)
		if err != nil || u.Hostname() == "" {
			return nil, fmt.Errorf("dépôt %s : adresse invalide", r.Name)
		}
		files := map[string]string{key: strings.TrimSpace(r.Key) + "\n", filepath.Join(repoSourcesDir, "crazyfox-"+r.Name+".sources"): src,
			filepath.Join(repoPrefsDir, "crazyfox-"+r.Name+".pref"): repoPrefs(a, u.Hostname())}
		for path, content := range files {
			if old, err := os.ReadFile(path); err == nil && string(old) == content {
				continue
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return nil, err
			}
			if err := osutil.WriteFile(path, []byte(content), 0o644); err != nil {
				return nil, err
			}
		}
	}
	return sources, nil
}

// removeRepos retire les dépôts ajoutés pour ces applications.
func removeRepos(apps []*catalog.App) {
	for _, a := range apps {
		if r := a.AptRepo; r != nil {
			_ = os.Remove(filepath.Join(repoSourcesDir, "crazyfox-"+r.Name+".sources"))
			_ = os.Remove(filepath.Join(repoKeyDir, "crazyfox-"+r.Name+".asc"))
			_ = os.Remove(filepath.Join(repoPrefsDir, "crazyfox-"+r.Name+".pref"))
		}
	}
}

// disableServices : services lancés au démarrage par le paquet, coupés (l'application démarre à la demande).
func disableServices(apps []*catalog.App) {
	for _, a := range apps {
		for _, s := range a.DisableServices {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute) // arrêt du service compris
			out, err := exec.CommandContext(ctx, "systemctl", "disable", "--now", s).CombinedOutput()
			cancel()
			if err != nil {
				log.Printf("%s : service %s non désactivé : %v %s", a.ID, s, err, out)
			}
		}
	}
}

func anyRecommends(apps []*catalog.App) bool {
	for _, a := range apps {
		if a.Method == "apt" && a.Recommends {
			return true
		}
	}
	return false
}

// RemoveApps désinstalle des applications du catalogue (ainsi que les dépendances devenues inutiles).
func (h *Helper) RemoveApps(sender dbus.Sender, data, sig []byte, ids []string) *dbus.Error {
	apps, derr := resolveApps(data, sig, ids)
	if derr != nil {
		return derr
	}
	return h.startJobAs(sender, actionPackages, "store", func(progress func(float64, string)) error {
		var pkgs []string
		removing := map[string]bool{}
		for _, a := range apps {
			removing[a.ID] = true
		}
		flatpaks := false
		for _, a := range apps {
			switch a.Method {
			case "flatpak":
				progress(10, a.ID)
				if out, err := exec.Command("flatpak", "uninstall", "--system", "-y", "--noninteractive", a.Ref).CombinedOutput(); err != nil {
					return fmt.Errorf("flatpak uninstall : %v : %s", err, lastLine(string(out)))
				}
				flatpaks = true
			default:
				pkgs = append(pkgs, a.Packages...)
				for _, l := range a.L10n {
					pkgs = append(pkgs, l...)
				}
				pkgs = append(pkgs, addedRequires(a.ID, removing)...)
			}
		}
		// Environnements Flatpak (runtimes, pilotes GL) qui ne servent plus à aucune application.
		if flatpaks {
			if out, err := exec.Command("flatpak", "uninstall", "--system", "-y", "--noninteractive", "--unused").CombinedOutput(); err != nil {
				log.Printf("flatpak uninstall --unused : %v %s", err, lastLine(string(out)))
			}
		}
		// Seuls les paquets réellement installés : apt refuse de retirer un paquet absent. Liste vide :
		// rien à faire (« purge --autoremove » seul retirerait toutes les dépendances orphelines). Purge :
		// les réglages système des paquets (/etc) partent aussi ; les données des comptes restent.
		if present := installedOnly(pkgs); len(present) > 0 {
			if err := runApt(progress, 0, 100, append([]string{"purge", "--autoremove"}, present...)...); err != nil {
				return err
			}
		}
		for _, a := range apps {
			_ = os.Remove(filepath.Join(requiresDir, a.ID))
		}
		removeRepos(apps)
		progress(100, "")
		return nil
	})
}

func installedOnly(pkgs []string) []string {
	out, _ := osutil.Output("dpkg-query", append([]string{"-W", "-f", "${Package} ${db:Status-Abbrev}\n"}, pkgs...)...)
	var list []string
	for _, l := range strings.Split(string(out), "\n") {
		f := strings.Fields(l)
		if len(f) == 2 && f[1] == "ii" {
			list = append(list, f[0])
		}
	}
	return list
}

var percentRe = regexp.MustCompile(`(\d{1,3})%`)

// installFlatpak : Flatpak est lui-même installé au premier besoin (évite son runtime sinon).
func installFlatpak(a *catalog.App, progress func(float64, string), lo, hi float64) error {
	if _, err := exec.LookPath("flatpak"); err != nil {
		if err := runApt(progress, lo, lo+(hi-lo)*0.2, "install", "--no-install-recommends", "flatpak"); err != nil {
			return err
		}
		lo += (hi - lo) * 0.2
	}
	if out, err := exec.Command("flatpak", "remote-add", "--system", "--if-not-exists", a.Remote, a.RemoteURL).CombinedOutput(); err != nil {
		return fmt.Errorf("flatpak remote-add : %v : %s", err, lastLine(string(out)))
	}
	progress(lo, a.Ref) // flatpak --noninteractive n'affiche pas toujours de pourcentage
	cmd := exec.Command("flatpak", "install", "--system", "-y", "--noninteractive", a.Remote, a.Ref)
	cmd.Env = append(os.Environ(), "LC_ALL=C.UTF-8")
	r, w := io.Pipe()
	cmd.Stdout, cmd.Stderr = w, w
	var tail strings.Builder
	read := make(chan struct{})
	go func() {
		defer close(read)
		buf := make([]byte, 4096)
		for {
			n, err := r.Read(buf)
			if n > 0 {
				chunk := string(buf[:n])
				tail.Reset()
				tail.WriteString(chunk)
				if m := percentRe.FindAllStringSubmatch(chunk, -1); m != nil {
					p, _ := strconv.ParseFloat(m[len(m)-1][1], 64)
					progress(lo+(hi-lo)*p/100, a.Ref)
				}
			}
			if err != nil {
				return
			}
		}
	}()
	err := cmd.Run()
	w.Close()
	<-read // tail n'est lu qu'une fois la lecture terminée
	if err != nil {
		return fmt.Errorf("flatpak install : %v : %s", err, lastLine(tail.String()))
	}
	return nil
}

// installDebURL télécharge le .deb officiel, vérifie sa somme SHA-256 (catalogue signé), puis l'installe.
func installDebURL(a *catalog.App, progress func(float64, string), lo, hi float64) error {
	if err := os.MkdirAll(debCache, 0o755); err != nil {
		return err
	}
	path := filepath.Join(debCache, a.Packages[0]+".deb")
	mid := lo + (hi-lo)*0.6
	client := &http.Client{Timeout: 30 * time.Minute}
	resp, err := client.Get(a.URL)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("téléchargement : %s", resp.Status)
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		if !ok {
			f.Close()
			os.Remove(path) // téléchargement interrompu : rien ne reste dans le cache
		}
	}()
	hash := sha256.New()
	var got int64
	buf := make([]byte, 64*1024)
	last := time.Now()
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, err := f.Write(buf[:n]); err != nil {
				return err
			}
			hash.Write(buf[:n])
			got += int64(n)
			if got > maxDeb {
				return fmt.Errorf("fichier trop gros")
			}
			if resp.ContentLength > 0 && time.Since(last) > 300*time.Millisecond {
				progress(lo+(mid-lo)*float64(got)/float64(resp.ContentLength), a.ID)
				last = time.Now()
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	if hex.EncodeToString(hash.Sum(nil)) != strings.ToLower(a.SHA256) {
		return fmt.Errorf("somme SHA-256 différente de celle du catalogue")
	}
	if err := f.Close(); err != nil {
		return err
	}
	ok = true
	defer os.Remove(path)
	var reqs []string
	for _, r := range a.Requires {
		if r == "@kernel-headers" {
			// En-têtes du noyau en service (compilation immédiate) et des suivants (mises à jour).
			reqs = append(reqs, "linux-headers-amd64")
			if rel, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
				reqs = append(reqs, "linux-headers-"+strings.TrimSpace(string(rel)))
			}
			continue
		}
		reqs = append(reqs, r)
	}
	added := missing(reqs) // avant l'installation : ceux que l'application apporte vraiment
	if err := runApt(progress, mid, hi, append([]string{"install", "--no-install-recommends", path}, reqs...)...); err != nil {
		return err
	}
	if len(added) > 0 {
		if err := os.MkdirAll(requiresDir, 0o755); err == nil {
			_ = osutil.WriteFile(filepath.Join(requiresDir, a.ID), []byte(strings.Join(added, "\n")+"\n"), 0o644)
		}
	}
	return nil
}

// missing : paquets de la liste qui ne sont pas installés.
func missing(pkgs []string) []string {
	have := map[string]bool{}
	for _, p := range installedOnly(pkgs) {
		have[p] = true
	}
	var out []string
	for _, p := range pkgs {
		if !have[p] {
			out = append(out, p)
		}
	}
	return out
}

// addedRequires : paquets apportés par l'application id (fichier de requiresDir), sans ceux qu'une autre
// application installée a aussi apportés.
func addedRequires(id string, removing map[string]bool) []string {
	b, err := os.ReadFile(filepath.Join(requiresDir, id))
	if err != nil {
		return nil
	}
	others := map[string]bool{}
	entries, _ := os.ReadDir(requiresDir)
	for _, e := range entries {
		if e.Name() == id || removing[e.Name()] {
			continue
		}
		o, _ := os.ReadFile(filepath.Join(requiresDir, e.Name()))
		for _, p := range strings.Fields(string(o)) {
			others[p] = true
		}
	}
	var out []string
	for _, p := range strings.Fields(string(b)) {
		if !others[p] {
			out = append(out, p)
		}
	}
	return out
}
