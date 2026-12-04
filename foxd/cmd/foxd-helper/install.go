package main

// Installation de CrazyFox depuis la session live (installeur web). Le disque choisi est entièrement effacé :
// table GPT, partition EFI (UEFI) ou d'amorçage GRUB (BIOS), puis une partition système ext4. Le système
// du live (squashfs) y est copié, les paquets propres au live retirés, GRUB installé depuis le dépôt de la
// clé (avec shim : Secure Boot), puis la fin d'installation commune avec l'installeur Debian (late.sh) :
// compte provisoire, ouvert seul au premier démarrage, où l'accueil fait choisir nom et mot de passe.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"

	"crazyfox/foxd/internal/helper"
	"crazyfox/foxd/internal/installer"
	"crazyfox/foxd/internal/osutil"
	"crazyfox/foxd/internal/sysinfo"
)

const (
	installTarget = "/run/crazyfox-install/target"
	installSquash = "/run/crazyfox-install/squash"
	squashFile    = helper.LiveMedium + "/live/filesystem.squashfs"
)

// Paquets du live, inutiles (voire gênants) sur un système installé.
var livePackages = []string{"live-boot", "live-boot-initramfs-tools", "live-config", "live-config-systemd", "live-tools"}

// InstallSystem : installe CrazyFox sur disk (tâche « install », progression par les signaux Progress et
// Finished). Refusé hors du live, pour la clé du live elle-même et pour un disque trop petit.
func (h *Helper) InstallSystem(sender dbus.Sender, disk string) *dbus.Error {
	if _, err := os.Stat(squashFile); err != nil {
		return invalid("not_live")
	}
	if !installer.ValidPath(disk) {
		return invalid("disk")
	}
	disks, err := installer.List()
	if err != nil {
		return failed(err)
	}
	ok := false
	for _, d := range disks {
		if d.Path == disk && d.Usable() {
			ok = true
		}
	}
	if !ok {
		return invalid("disk")
	}
	return h.startJobAs(sender, actionSystem, "system-install", func(progress func(float64, string)) error {
		return installTo(disk, installer.UEFI(), progress)
	})
}

func installTo(disk string, uefi bool, progress func(float64, string)) (err error) {
	target := installTarget
	defer func() { // toujours démonté, même en cas d'erreur (le disque reste utilisable)
		_ = exec.Command("umount", "-R", target).Run()
		_ = exec.Command("umount", installSquash).Run()
		if err != nil {
			err = fmt.Errorf("installation : %w", err)
		}
	}()

	progress(1, "disk")
	// Partitions du disque montées automatiquement (bureau) : démontées avant d'effacer.
	if out, e := osutil.Output("lsblk", "-ln", "-o", "PATH,MOUNTPOINT", disk); e == nil {
		for _, l := range strings.Split(string(out), "\n") {
			if f := strings.Fields(l); len(f) == 2 {
				_ = exec.Command("umount", "-l", f[0]).Run()
			}
		}
	}
	_ = exec.Command("swapoff", "-a").Run()
	if err := run("wipefs", "-a", disk); err != nil {
		return err
	}
	sf := exec.Command("sfdisk", "--wipe", "always", disk)
	sf.Stdin = strings.NewReader(installer.Layout(uefi))
	if out, e := sf.CombinedOutput(); e != nil {
		return fmt.Errorf("sfdisk : %v : %s", e, out)
	}
	_ = exec.Command("partprobe", disk).Run()
	_ = exec.Command("udevadm", "settle").Run()
	boot, root := installer.Partition(disk, 1), installer.Partition(disk, 2)
	for i := 0; i < 20; i++ { // le noyau crée les nœuds des partitions
		if _, e := os.Stat(root); e == nil {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}

	progress(4, "format")
	if uefi {
		if err := run("mkfs.vfat", "-F", "32", "-n", "EFI", boot); err != nil {
			return err
		}
	}
	// encrypt : dossiers personnels chiffrables (fscrypt, Réglages > Comptes).
	if err := run("mkfs.ext4", "-F", "-q", "-L", "CrazyFox", "-O", "encrypt", root); err != nil {
		return err
	}
	if err := os.MkdirAll(target, 0o755); err != nil {
		return err
	}
	if err := run("mount", root, target); err != nil {
		return err
	}
	if uefi {
		if err := os.MkdirAll(filepath.Join(target, "boot/efi"), 0o755); err != nil {
			return err
		}
		if err := run("mount", boot, filepath.Join(target, "boot/efi")); err != nil {
			return err
		}
	}

	progress(6, "copy")
	if err := copySystem(target, func(f float64) { progress(6+f*62, "copy") }); err != nil {
		return err
	}

	progress(70, "configure")
	if err := writeSystemFiles(target, root, boot, uefi); err != nil {
		return err
	}
	if err := bindSystem(target); err != nil {
		return err
	}
	// Paquets du live retirés (initramfs reconstruit ensuite sans le démarrage « live »).
	args := append([]string{target, "dpkg", "--purge", "--force-depends"}, installedOf(target, livePackages)...)
	if len(args) > 4 {
		if err := chrootRun(args...); err != nil {
			return err
		}
	}

	progress(78, "bootloader")
	if err := installBootloader(target, disk, uefi); err != nil {
		return err
	}

	progress(88, "account")
	// Compte provisoire (sans mot de passe) : l'accueil du premier démarrage fait choisir nom et mot de passe.
	if err := chrootRun(target, "useradd", "-m", "-s", "/bin/bash", "-c", "CrazyFox", "-G", "sudo,users", "crazyfox"); err != nil {
		return err
	}
	progress(94, "initramfs")
	keymap, locale := liveKeyboard(), liveLocale()
	// late.sh régénère aussi l'initramfs (thème Plymouth, pilotes de cet ordinateur seulement).
	if err := chrootRun(target, "sh", "/usr/share/crazyfox/install/late.sh", keymap, locale); err != nil {
		return err
	}
	// late.sh ne garde qu'une disposition : celles de l'essai (plusieurs possibles) sont remises.
	if b, err := os.ReadFile(helper.KeyboardFile); err == nil {
		_ = os.WriteFile(filepath.Join(target, "etc/default/keyboard"), b, 0o644)
	}

	_ = chrootRun(target, "apt-get", "clean")
	progress(99, "finish")
	_ = exec.Command("sync").Run()
	return nil
}

// copySystem : copie du système du live (squashfs monté en lecture seule) ; avancement d'après la place
// occupée sur la cible, comparée à celle du squashfs.
func copySystem(target string, frac func(float64)) error {
	if err := os.MkdirAll(installSquash, 0o755); err != nil {
		return err
	}
	if err := run("mount", "-o", "loop,ro", squashFile, installSquash); err != nil {
		return err
	}
	// Taille décompressée (statfs du squashfs donnerait la taille compressée, et la barre finirait trop tôt).
	total := usedBytes(installSquash)
	if out, err := exec.Command("du", "-sxb", installSquash).Output(); err == nil {
		fmt.Sscan(string(out), &total)
	}
	start := usedBytes(target)
	cmd := exec.Command("cp", "-a", installSquash+"/.", target+"/")
	out := &strings.Builder{}
	cmd.Stderr = out
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case err := <-done:
			frac(1)
			if err != nil {
				return fmt.Errorf("copie : %v : %s", err, out.String())
			}
			return nil
		case <-t.C:
			if total > 0 {
				frac(min(0.99, float64(usedBytes(target)-start)/float64(total)))
			}
		}
	}
}

func usedBytes(path string) int64 { d, _ := sysinfo.DiskOf(path); return d.Used }

func uuid(dev string) string {
	out, _ := osutil.Output("blkid", "-s", "UUID", "-o", "value", dev)
	return strings.TrimSpace(string(out))
}

// writeSystemFiles : fstab, nom de la machine, et réglages faits pendant l'essai (clavier, langue, fuseau,
// réseaux Wi-Fi enregistrés).
func writeSystemFiles(target, root, boot string, uefi bool) error {
	fstab := fmt.Sprintf("# Créé par l'installeur de CrazyFox\nUUID=%s / ext4 errors=remount-ro 0 1\n", uuid(root))
	if uefi {
		fstab += fmt.Sprintf("UUID=%s /boot/efi vfat umask=0077 0 1\n", uuid(boot))
	}
	files := map[string]string{
		"etc/fstab":    fstab,
		"etc/hostname": "crazyfox\n",
		"etc/hosts":    "127.0.0.1\tlocalhost\n127.0.1.1\tcrazyfox\n::1\tlocalhost ip6-localhost ip6-loopback\n",
	}
	for p, c := range files {
		if err := os.WriteFile(filepath.Join(target, p), []byte(c), 0o644); err != nil {
			return err
		}
	}
	for _, p := range []string{helper.KeyboardFile, helper.LocaleFile, "/etc/timezone"} {
		if b, err := os.ReadFile(p); err == nil {
			_ = os.WriteFile(filepath.Join(target, p), b, 0o644)
		}
	}
	if tz, err := os.Readlink("/etc/localtime"); err == nil {
		_ = os.Remove(filepath.Join(target, "etc/localtime"))
		_ = os.Symlink(tz, filepath.Join(target, "etc/localtime"))
	}
	conns, _ := filepath.Glob("/etc/NetworkManager/system-connections/*")
	for _, c := range conns {
		if b, err := os.ReadFile(c); err == nil {
			_ = os.WriteFile(filepath.Join(target, "etc/NetworkManager/system-connections", filepath.Base(c)), b, 0o600)
		}
	}
	return nil
}

// bindSystem : /dev, /proc, /sys (variables EFI comprises), /run et la clé (dépôt de paquets) dans la cible.
func bindSystem(target string) error {
	for _, m := range [][]string{
		{"--rbind", "/dev", "dev"}, {"-t", "proc", "proc", "proc"}, {"--rbind", "/sys", "sys"}, {"-t", "tmpfs", "tmpfs", "run"},
	} {
		dst := filepath.Join(target, m[len(m)-1])
		if err := run("mount", append(m[:len(m)-1:len(m)-1], dst)...); err != nil {
			return err
		}
		// Esclave : démonter la cible (umount -R) ne doit jamais démonter les montages du live lui-même.
		if m[0] == "--rbind" {
			if err := run("mount", "--make-rslave", dst); err != nil {
				return err
			}
		}
	}
	cd := filepath.Join(target, "media/cdrom")
	if err := os.MkdirAll(cd, 0o755); err != nil {
		return err
	}
	return run("mount", "--bind", helper.LiveMedium, cd)
}

func chrootRun(args ...string) error {
	cmd := exec.Command("chroot", args...)
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C.UTF-8", "DEBIAN_FRONTEND=noninteractive", "HOME=/root"}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s : %v : %s", strings.Join(args[1:], " "), err, lastLines(string(out), 6))
	}
	return nil
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, " | ")
}

// installedOf : paquets de la liste présents dans la cible.
func installedOf(target string, pkgs []string) []string {
	var out []string
	for _, p := range pkgs {
		if _, err := os.Stat(filepath.Join(target, "var/lib/dpkg/info", p+".list")); err == nil {
			out = append(out, p)
		}
	}
	return out
}

// installBootloader : GRUB depuis le dépôt de la clé (pas de réseau nécessaire). UEFI : GRUB signé et shim
// (Secure Boot), copie de secours dans EFI/BOOT pour les firmwares qui oublient l'entrée ; BIOS : grub-pc.
func installBootloader(target, disk string, uefi bool) error {
	list := filepath.Join(target, "tmp/crazyfox-cdrom.list")
	if err := os.WriteFile(list, []byte("deb [trusted=yes] file:/media/cdrom trixie main\n"), 0o644); err != nil {
		return err
	}
	defer os.Remove(list)
	apt := []string{"-o", "Dir::Etc::SourceList=/tmp/crazyfox-cdrom.list", "-o", "Dir::Etc::SourceParts=/nonexistent", "-o", "APT::Get::List-Cleanup=0"}
	if err := chrootRun(append([]string{target, "apt-get"}, append(apt, "update")...)...); err != nil {
		return err
	}
	pkgs := []string{"grub-pc"}
	sel := "grub-pc grub-pc/install_devices multiselect " + disk + "\n"
	if uefi {
		pkgs = []string{"grub-efi-amd64", "grub-efi-amd64-signed", "shim-signed", "efibootmgr"}
		sel = "grub-efi-amd64 grub2/force_efi_extra_removable boolean true\n"
	}
	deb := exec.Command("chroot", target, "debconf-set-selections")
	deb.Stdin = strings.NewReader(sel)
	_ = deb.Run()
	if err := chrootRun(append([]string{target, "apt-get"}, append(apt, append([]string{"install", "-y", "--no-install-recommends"}, pkgs...)...)...)...); err != nil {
		return err
	}
	// Index du dépôt de la clé : inutiles ensuite (apt utilisera les dépôts en ligne).
	lists, _ := filepath.Glob(filepath.Join(target, "var/lib/apt/lists/*media_cdrom*"))
	for _, l := range lists {
		_ = os.Remove(l)
	}
	if uefi {
		if err := chrootRun(target, "grub-install", "--target=x86_64-efi", "--efi-directory=/boot/efi", "--bootloader-id=debian", "--force-extra-removable", "--recheck"); err != nil {
			return err
		}
	} else if err := chrootRun(target, "grub-install", "--target=i386-pc", "--recheck", disk); err != nil {
		return err
	}
	return chrootRun(target, "update-grub")
}

// liveKeyboard : disposition choisie pendant l'essai, au format de late.sh (« fr » ou « fr(bepo) »).
func liveKeyboard() string {
	vars := map[string]string{}
	b, _ := os.ReadFile(helper.KeyboardFile)
	for _, l := range strings.Split(string(b), "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(l), "="); ok {
			vars[k] = strings.Trim(v, `"`)
		}
	}
	layout, variant := strings.Split(vars["XKBLAYOUT"], ",")[0], strings.Split(vars["XKBVARIANT"], ",")[0]
	if layout == "" {
		return "fr"
	}
	if variant != "" {
		return layout + "(" + variant + ")"
	}
	return layout
}

// liveLocale : langue du système pendant l'essai.
func liveLocale() string {
	b, _ := os.ReadFile(helper.LocaleFile)
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(l), "LANG="); ok {
			return strings.Trim(v, `"`)
		}
	}
	return "fr_FR.UTF-8"
}
