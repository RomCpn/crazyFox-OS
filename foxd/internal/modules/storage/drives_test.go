package storage

import (
	"testing"

	"github.com/godbus/dbus/v5"
)

func v(x any) dbus.Variant { return dbus.MakeVariant(x) }

func TestListDrives(t *testing.T) {
	objs := objects{
		// Disque interne du système (SATA, porte /) : jamais proposé.
		"/d/ssd": {ifDrive: {"Size": v(uint64(500e9)), "ConnectionBus": v(""), "Vendor": v("WD"), "Model": v("Blue")}},
		"/b/sda": {ifBlock: {"Drive": v(dbus.ObjectPath("/d/ssd")), "Size": v(uint64(500e9))}, ifTable: {}},
		"/b/sda2": {ifBlock: {"Drive": v(dbus.ObjectPath("/d/ssd")), "IdType": v("ext4"), "HintSystem": v(true)},
			ifFS: {"MountPoints": v([][]byte{[]byte("/\x00")})}, ifPart: {}},
		// Clé USB : proposée, avec son volume monté.
		"/d/key": {ifDrive: {"Size": v(uint64(16e9)), "ConnectionBus": v("usb"), "Removable": v(true), "Vendor": v("SanDisk"), "Model": v("Cruzer")}},
		"/b/sdb": {ifBlock: {"Drive": v(dbus.ObjectPath("/d/key"))}, ifTable: {}},
		"/b/sdb1": {ifBlock: {"Drive": v(dbus.ObjectPath("/d/key")), "IdType": v("vfat"), "IdLabel": v("PHOTOS"), "IdUUID": v("1A2B"), "Size": v(uint64(16e9))},
			ifFS: {"MountPoints": v([][]byte{[]byte("/media/renard/PHOTOS\x00")})}, ifPart: {}},
		// Disque virtuel du pilote d'une clé Wi-Fi (3,6 Mo) et lecteur optique : écartés.
		"/d/aic": {ifDrive: {"Size": v(uint64(3784704)), "ConnectionBus": v("usb"), "Removable": v(true)}},
		"/d/dvd": {ifDrive: {"Size": v(uint64(4e9)), "ConnectionBus": v("usb"), "Removable": v(true), "Optical": v(true)}},
	}
	got := listDrives(objs)
	if len(got) != 1 || got[0].Name != "SanDisk Cruzer" || len(got[0].Volumes) != 1 {
		t.Fatalf("disques : %+v", got)
	}
	vol := got[0].Volumes[0]
	if vol.Label != "PHOTOS" || vol.FSType != "vfat" || vol.MountPoint != "/media/renard/PHOTOS" || vol.UUID != "1A2B" {
		t.Fatalf("volume : %+v", vol)
	}
}

func TestCleanLabel(t *testing.T) {
	for _, c := range [][3]string{
		{"Clé photos été", "vfat", "CLE PHOTOS "},
		{"a/b:c", "vfat", "A_B_C"},
		{"  Sauvegarde du salon  ", "exfat", "Sauvegarde du s"},
		{"Disque Linux pour films", "ext4", "Disque Linux pou"},
	} {
		if got := cleanLabel(c[0], c[1]); got != c[2] {
			t.Errorf("%q en %s : %q, attendu %q", c[0], c[1], got, c[2])
		}
	}
}
