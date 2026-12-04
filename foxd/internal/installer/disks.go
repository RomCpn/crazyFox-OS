// Package installer : installation de CrazyFox depuis la session live (installeur web). Ce fichier : choix du
// disque et partitionnement, partagés par foxd (liste des disques) et foxd-helper (installation).
package installer

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"

	"crazyfox/foxd/internal/osutil"
)

// MinSize : taille minimale du disque (système, applications, mises à jour).
const MinSize = 16 << 30

// Disk : disque où installer.
type Disk struct {
	Path       string   `json:"path"` // /dev/sda, /dev/nvme0n1…
	Model      string   `json:"model"`
	Size       int64    `json:"size"`        // octets
	Transport  string   `json:"transport"`   // sata, nvme, usb, mmc…
	Systems    []string `json:"systems"`     // contenu repéré (étiquettes, systèmes de fichiers), qui sera effacé
	TooSmall   bool     `json:"too_small"`   // moins de MinSize
	LiveMedium bool     `json:"live_medium"` // la clé qui fait tourner le live : jamais proposée
}

type lsblkDev struct {
	Name       string     `json:"name"`
	Path       string     `json:"path"`
	Type       string     `json:"type"`
	Size       int64      `json:"size"`
	Model      string     `json:"model"`
	Tran       string     `json:"tran"`
	RO         bool       `json:"ro"`
	FSType     string     `json:"fstype"`
	Label      string     `json:"label"`
	PartLabel  string     `json:"partlabel"`
	Mountpoint string     `json:"mountpoint"`
	Children   []lsblkDev `json:"children"`
}

var diskPath = regexp.MustCompile(`^/dev/(sd[a-z]+|vd[a-z]+|nvme[0-9]+n[0-9]+|mmcblk[0-9]+|hd[a-z]+|xvd[a-z]+)$`)

// ValidPath : chemin de disque entier acceptable (jamais une partition ni un autre périphérique).
func ValidPath(p string) bool { return diskPath.MatchString(p) }

// ParseLsblk : disques entiers de la sortie JSON de lsblk (-J -b -o …), la clé du live repérée par son point
// de montage (/run/live/medium).
func ParseLsblk(data []byte) ([]Disk, error) {
	var out struct {
		Blockdevices []lsblkDev `json:"blockdevices"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	disks := []Disk{}
	for _, d := range out.Blockdevices {
		if d.Type != "disk" || d.RO || !ValidPath(d.Path) {
			continue
		}
		disk := Disk{Path: d.Path, Model: strings.TrimSpace(d.Model), Size: d.Size, Transport: d.Tran,
			Systems: []string{}, TooSmall: d.Size < MinSize}
		var walk func(c lsblkDev)
		walk = func(c lsblkDev) {
			if strings.HasPrefix(c.Mountpoint, "/run/live") {
				disk.LiveMedium = true
			}
			if c.Type == "part" {
				name := c.Label
				if name == "" {
					name = c.PartLabel
				}
				if c.FSType != "" || name != "" {
					disk.Systems = append(disk.Systems, strings.TrimSpace(strings.Join([]string{name, c.FSType}, " ")))
				}
			}
			for _, cc := range c.Children {
				walk(cc)
			}
		}
		walk(d)
		disks = append(disks, disk)
	}
	return disks, nil
}

// List : disques de l'ordinateur.
func List() ([]Disk, error) {
	out, err := osutil.Output("lsblk", "-J", "-b", "-o", "NAME,PATH,TYPE,SIZE,MODEL,TRAN,RO,FSTYPE,LABEL,PARTLABEL,MOUNTPOINT")
	if err != nil {
		return nil, err
	}
	return ParseLsblk(out)
}

// Usable : disque où l'installation est permise.
func (d Disk) Usable() bool { return !d.TooSmall && !d.LiveMedium }

// UEFI : l'ordinateur a démarré en UEFI (sinon BIOS ancien).
func UEFI() bool {
	_, err := os.Stat("/sys/firmware/efi")
	return err == nil
}

// Types de partitions GPT.
const (
	typeESP      = "C12A7328-F81F-11D2-BA4B-00A0C93EC93B"
	typeBIOSBoot = "21686148-6449-6E6F-744E-656564454649"
	typeLinux    = "0FC63DAF-8483-4772-8E79-3D69D8477DE4"
)

// Layout : script sfdisk. UEFI : partition EFI de 512 Mo puis système ; BIOS : petite partition d'amorçage
// GRUB (GPT) puis système. Pas de partition d'échange : zram.
func Layout(uefi bool) string {
	first := fmt.Sprintf("size=512MiB, type=%s, name=\"EFI\"", typeESP)
	if !uefi {
		first = fmt.Sprintf("size=1MiB, type=%s, name=\"BIOS\"", typeBIOSBoot)
	}
	return "label: gpt\n" + first + "\n" + fmt.Sprintf("type=%s, name=\"CrazyFox\"", typeLinux) + "\n"
}

// Partition : nom de la n-ième partition (sda → sda1, nvme0n1 → nvme0n1p1, mmcblk0 → mmcblk0p1).
func Partition(disk string, n int) string {
	last := disk[len(disk)-1]
	if last >= '0' && last <= '9' {
		return fmt.Sprintf("%sp%d", disk, n)
	}
	return fmt.Sprintf("%s%d", disk, n)
}
