package storage

import (
	"context"
	"errors"
	"log"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/bus"
)

// Clés et disques branchés (Réglages > Stockage : formatage ; sauvegarde), lus par UDisks2. La liste est
// relue à chaque branchement ou retrait (signaux InterfacesAdded/Removed d'UDisks), jamais en boucle.

// Volume : un système de fichiers d'un disque.
type Volume struct {
	ID         string `json:"id"` // objet UDisks du bloc (« sdb1 »)
	Label      string `json:"label"`
	FSType     string `json:"fs_type"` // vfat, exfat, ext4, ntfs…
	UUID       string `json:"uuid"`
	Size       int64  `json:"size"`
	MountPoint string `json:"mount_point,omitempty"`
}

// Drive : une clé ou un disque externe.
type Drive struct {
	ID      string   `json:"id"` // objet UDisks du disque
	Name    string   `json:"name"`
	Size    int64    `json:"size"`
	Volumes []Volume `json:"volumes"`
}

// Systèmes de fichiers proposés au formatage : type UDisks, type de partition MBR et GPT.
var formats = map[string]struct{ mbr, gpt string }{
	"exfat": {"0x07", "ebd0a0a2-b9e5-4433-87c0-68b6b72699c7"},
	"vfat":  {"0x0c", "ebd0a0a2-b9e5-4433-87c0-68b6b72699c7"},
	"ext4":  {"0x83", "0fc63daf-8483-4772-8e79-3d69d8477de4"},
}

// Longueur maximale du nom de volume selon le système de fichiers.
var labelMax = map[string]int{"exfat": 15, "vfat": 11, "ext4": 16}

// minDriveSize : en dessous, ce n'est pas un disque de l'utilisateur (disque virtuel de pilote d'une clé
// Wi-Fi : 3,6 Mo sur le PC de test).
const minDriveSize = 64 << 20

// DriveBackend : UDisks2, ou la simulation.
type DriveBackend interface {
	Drives() ([]Drive, error)
	Format(driveID, fsType, label string) (Volume, error)
	// Mount : point de montage d'un volume, monté s'il ne l'est pas.
	Mount(volumeID string) (string, error)
	// Watch appelle fn à chaque branchement ou retrait (nil : pas d'événement).
	Watch(ctx context.Context, fn func()) error
}

// UDisks : disques réels, sur le bus système.
type UDisks struct{}

const udisksDest = "org.freedesktop.UDisks2"

type objects map[dbus.ObjectPath]map[string]map[string]dbus.Variant

func (UDisks) objects() (objects, error) {
	conn, err := dbus.SystemBus()
	if err != nil {
		return nil, err
	}
	var out objects
	err = conn.Object(udisksDest, "/org/freedesktop/UDisks2").Call("org.freedesktop.DBus.ObjectManager.GetManagedObjects", 0).Store(&out)
	return out, err
}

func prop[T any](ifaces map[string]map[string]dbus.Variant, iface, name string) T {
	var zero T
	v, ok := ifaces[iface][name]
	if !ok {
		return zero
	}
	t, _ := v.Value().(T)
	return t
}

// cstr : chaîne d'octets terminée par zéro (Device, MountPoints).
func cstr(b []byte) string { return strings.TrimRight(string(b), "\x00") }

const (
	ifDrive = "org.freedesktop.UDisks2.Drive"
	ifBlock = "org.freedesktop.UDisks2.Block"
	ifFS    = "org.freedesktop.UDisks2.Filesystem"
	ifPart  = "org.freedesktop.UDisks2.Partition"
	ifTable = "org.freedesktop.UDisks2.PartitionTable"
)

// listDrives : clés et disques de l'utilisateur, d'après les objets UDisks (fonction pure, testée).
// Écartés : lecteurs optiques, disques du système (HintSystem, ou qui portent / ou /boot), trop petits.
func listDrives(objs objects) []Drive {
	drives := map[dbus.ObjectPath]*Drive{}
	for path, ifaces := range objs {
		if _, ok := ifaces[ifDrive]; !ok {
			continue
		}
		if prop[bool](ifaces, ifDrive, "Optical") || prop[uint64](ifaces, ifDrive, "Size") < minDriveSize {
			continue
		}
		bus := prop[string](ifaces, ifDrive, "ConnectionBus")
		if !prop[bool](ifaces, ifDrive, "Removable") && bus != "usb" {
			continue
		}
		name := strings.TrimSpace(prop[string](ifaces, ifDrive, "Vendor") + " " + prop[string](ifaces, ifDrive, "Model"))
		drives[path] = &Drive{ID: string(path), Name: name, Size: int64(prop[uint64](ifaces, ifDrive, "Size"))}
	}
	system := map[dbus.ObjectPath]bool{}
	for path, ifaces := range objs {
		if _, ok := ifaces[ifBlock]; !ok {
			continue
		}
		d := drives[prop[dbus.ObjectPath](ifaces, ifBlock, "Drive")]
		if d == nil {
			continue
		}
		var mounts []string
		for _, m := range prop[[][]byte](ifaces, ifFS, "MountPoints") {
			mounts = append(mounts, cstr(m))
		}
		for _, m := range mounts {
			if m == "/" || m == "/boot" || m == "/boot/efi" || m == "/usr" || m == "/home" {
				system[dbus.ObjectPath(d.ID)] = true
			}
		}
		if prop[bool](ifaces, ifBlock, "HintSystem") {
			system[dbus.ObjectPath(d.ID)] = true
		}
		if _, isFS := ifaces[ifFS]; !isFS {
			continue
		}
		v := Volume{ID: string(path), Label: prop[string](ifaces, ifBlock, "IdLabel"), FSType: prop[string](ifaces, ifBlock, "IdType"),
			UUID: prop[string](ifaces, ifBlock, "IdUUID"), Size: int64(prop[uint64](ifaces, ifBlock, "Size"))}
		if len(mounts) > 0 {
			v.MountPoint = mounts[0]
		}
		d.Volumes = append(d.Volumes, v)
	}
	out := []Drive{}
	for path, d := range drives {
		if system[path] {
			continue
		}
		sort.Slice(d.Volumes, func(i, j int) bool { return d.Volumes[i].ID < d.Volumes[j].ID })
		out = append(out, *d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (u UDisks) Drives() ([]Drive, error) {
	objs, err := u.objects()
	if err != nil {
		return nil, err
	}
	return listDrives(objs), nil
}

func (u UDisks) Mount(volumeID string) (string, error) {
	objs, err := u.objects()
	if err != nil {
		return "", err
	}
	ifaces, ok := objs[dbus.ObjectPath(volumeID)]
	if !ok {
		return "", api.NewError(http.StatusNotFound, "drive_gone")
	}
	if mp := prop[[][]byte](ifaces, ifFS, "MountPoints"); len(mp) > 0 {
		return cstr(mp[0]), nil
	}
	conn, err := dbus.SystemBus()
	if err != nil {
		return "", err
	}
	var path string
	err = conn.Object(udisksDest, dbus.ObjectPath(volumeID)).Call(ifFS+".Mount", 0, map[string]dbus.Variant{}).Store(&path)
	return path, err
}

// Format efface le disque : volumes démontés, nouvelle table de partitions (MBR, GPT au-delà de 2 To) et une
// seule partition au système de fichiers choisi, montée ensuite (elle apparaît dans Thunar). Les droits
// d'UDisks suffisent pour une clé USB (polkit : modify-device, sans mot de passe dans la session active).
func (u UDisks) Format(driveID, fsType, label string) (Volume, error) {
	f, ok := formats[fsType]
	if !ok {
		return Volume{}, api.ErrBadRequest
	}
	objs, err := u.objects()
	if err != nil {
		return Volume{}, err
	}
	var target *Drive
	for _, d := range listDrives(objs) {
		if d.ID == driveID {
			target = &d
		}
	}
	if target == nil {
		return Volume{}, api.NewError(http.StatusNotFound, "drive_gone")
	}
	conn, err := dbus.SystemBus()
	if err != nil {
		return Volume{}, err
	}
	call := func(path dbus.ObjectPath, method string, timeout time.Duration, args ...any) *dbus.Call {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		return conn.Object(udisksDest, path).CallWithContext(ctx, method, 0, args...)
	}
	// Disque entier : le bloc du disque qui n'est pas une partition.
	var whole dbus.ObjectPath
	for path, ifaces := range objs {
		if _, ok := ifaces[ifBlock]; !ok || prop[dbus.ObjectPath](ifaces, ifBlock, "Drive") != dbus.ObjectPath(driveID) {
			continue
		}
		if _, isPart := ifaces[ifPart]; !isPart {
			whole = path
		}
		if mp := prop[[][]byte](ifaces, ifFS, "MountPoints"); len(mp) > 0 {
			if err := call(path, ifFS+".Unmount", 30*time.Second, map[string]dbus.Variant{}).Err; err != nil {
				log.Printf("stockage : démontage de %s impossible : %v", path, err)
				return Volume{}, api.NewError(http.StatusConflict, "drive_busy")
			}
		}
	}
	if whole == "" {
		return Volume{}, api.NewError(http.StatusNotFound, "drive_gone")
	}
	table, ptype := "dos", f.mbr
	if target.Size > 2<<40 {
		table, ptype = "gpt", f.gpt
	}
	// Sans « tear-down » : cette option retire aussi le disque de /etc/fstab et /etc/crypttab, ce qui demande
	// le mot de passe administrateur (modify-system-configuration) ; les volumes sont déjà démontés plus haut.
	if err := call(whole, ifBlock+".Format", 2*time.Minute, table, map[string]dbus.Variant{}).Err; err != nil {
		return Volume{}, udisksError("table", err)
	}
	opts := map[string]dbus.Variant{"label": dbus.MakeVariant(cleanLabel(label, fsType))}
	if fsType == "ext4" {
		opts["take-ownership"] = dbus.MakeVariant(true) // dossier racine à l'utilisateur, sinon à root
	}
	var part dbus.ObjectPath
	if err := call(whole, ifTable+".CreatePartitionAndFormat", 10*time.Minute, uint64(0), uint64(0), ptype, "",
		map[string]dbus.Variant{}, fsType, opts).Store(&part); err != nil {
		return Volume{}, udisksError("format", err)
	}
	mp, err := u.Mount(string(part))
	if err != nil {
		log.Printf("stockage : %s formaté mais pas monté : %v", part, err)
	}
	return Volume{ID: string(part), Label: cleanLabel(label, fsType), FSType: fsType, MountPoint: mp}, nil
}

// udisksError : erreur d'UDisks traduite (droits refusés, disque occupé), sinon erreur interne notée.
func udisksError(step string, err error) error {
	var e dbus.Error
	errors.As(err, &e)
	switch {
	case strings.Contains(e.Name, "NotAuthorized"):
		return api.NewError(http.StatusForbidden, "auth_required")
	case strings.Contains(e.Name, "DeviceBusy"):
		return api.NewError(http.StatusConflict, "drive_busy")
	}
	log.Printf("stockage : formatage (%s) : %v", step, err)
	return api.NewError(http.StatusInternalServerError, "format_failed")
}

// unaccent : lettres accentuées (majuscules) ramenées à leur lettre de base, pour les noms FAT.
var unaccent = map[rune]rune{'À': 'A', 'Â': 'A', 'Ä': 'A', 'Á': 'A', 'É': 'E', 'È': 'E', 'Ê': 'E', 'Ë': 'E', 'Î': 'I', 'Ï': 'I',
	'Í': 'I', 'Ô': 'O', 'Ö': 'O', 'Ó': 'O', 'Ù': 'U', 'Û': 'U', 'Ü': 'U', 'Ú': 'U', 'Ç': 'C', 'Ñ': 'N', 'Ÿ': 'Y'}

// cleanLabel : nom de volume permis par le système de fichiers (longueur ; FAT : majuscules, sans
// caractères interdits).
func cleanLabel(label, fsType string) string {
	label = strings.TrimSpace(label)
	if fsType == "vfat" {
		label = strings.Map(func(r rune) rune {
			if base, ok := unaccent[r]; ok {
				return base
			}
			if r > 127 || strings.ContainsRune(`"*/:<>?\|+,.;=[]`, r) {
				return '_'
			}
			return r
		}, strings.ToUpper(label))
	}
	if r := []rune(label); len(r) > labelMax[fsType] {
		label = string(r[:labelMax[fsType]])
	}
	return label
}

func (UDisks) Watch(ctx context.Context, fn func()) error {
	conn, err := dbus.SystemBus()
	if err != nil {
		return err
	}
	for _, member := range []string{"InterfacesAdded", "InterfacesRemoved"} {
		if err := conn.AddMatchSignal(dbus.WithMatchSender(udisksDest), dbus.WithMatchObjectPath("/org/freedesktop/UDisks2"),
			dbus.WithMatchInterface("org.freedesktop.DBus.ObjectManager"), dbus.WithMatchMember(member)); err != nil {
			return err
		}
	}
	// Montage et démontage : PropertiesChanged des systèmes de fichiers.
	if err := conn.AddMatchSignal(dbus.WithMatchSender(udisksDest), dbus.WithMatchInterface("org.freedesktop.DBus.Properties"),
		dbus.WithMatchMember("PropertiesChanged"), dbus.WithMatchArg(0, ifFS)); err != nil {
		return err
	}
	ch := make(chan *dbus.Signal, 32)
	conn.Signal(ch)
	go func() {
		defer conn.RemoveSignal(ch)
		var timer *time.Timer
		for {
			select {
			case <-ctx.Done():
				return
			case sig := <-ch:
				if sig == nil || !strings.HasPrefix(string(sig.Path), "/org/freedesktop/UDisks2") {
					continue
				}
				// Un branchement arrive en rafale de signaux : un seul rappel, 500 ms après le dernier.
				if timer != nil {
					timer.Stop()
				}
				timer = time.AfterFunc(500*time.Millisecond, fn)
			}
		}
	}()
	return nil
}

// drivesState : liste courante, partagée par le formatage et la sauvegarde.
type drivesState struct {
	mu      sync.Mutex
	backend DriveBackend
	list    []Drive
	read    bool
	// OnChange : liste relue après un branchement ou un retrait (sauvegarde automatique).
	onChange []func([]Drive)
}

func (s *drivesState) get() ([]Drive, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.read {
		return s.list, nil
	}
	list, err := s.backend.Drives()
	if err != nil {
		return nil, err
	}
	s.list, s.read = list, true
	return list, nil
}

func (s *drivesState) refresh(b *bus.Bus) {
	list, err := s.backend.Drives()
	if err != nil {
		log.Printf("stockage : lecture des disques : %v", err)
		return
	}
	s.mu.Lock()
	s.list, s.read = list, true
	fns := append([]func([]Drive){}, s.onChange...)
	s.mu.Unlock()
	if b != nil {
		b.Publish("storage.drives", list)
	}
	for _, fn := range fns {
		fn(list)
	}
}
