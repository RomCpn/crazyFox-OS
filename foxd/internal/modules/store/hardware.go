package store

import (
	"os"
	"path/filepath"
	"strings"

	"crazyfox/foxd/internal/catalog"
	"crazyfox/foxd/internal/osutil"
)

// Detector : périphériques USB branchés et modules du noyau disponibles.
type Detector struct {
	SysUSB    string                 // /sys/bus/usb/devices
	HasModule func(name string) bool // le module existe pour le noyau en service
}

func SystemDetector() Detector {
	return Detector{SysUSB: "/sys/bus/usb/devices", HasModule: func(name string) bool {
		if _, err := os.Stat(filepath.Join("/sys/module", name)); err == nil {
			return true // déjà chargé
		}
		// modinfo est dans /usr/sbin, absent du PATH des utilisateurs sous Debian.
		bin := "/usr/sbin/modinfo"
		if _, err := os.Stat(bin); err != nil {
			bin = "modinfo"
		}
		return osutil.Run(bin, "-n", name) == nil
	}}
}

// usbDevices : identifiants « fabricant:produit » (minuscules) des périphériques branchés.
func (d Detector) usbDevices() map[string]bool {
	out := map[string]bool{}
	dirs, _ := filepath.Glob(filepath.Join(d.SysUSB, "*"))
	for _, dir := range dirs {
		v, err1 := os.ReadFile(filepath.Join(dir, "idVendor"))
		p, err2 := os.ReadFile(filepath.Join(dir, "idProduct"))
		if err1 == nil && err2 == nil {
			out[strings.ToLower(strings.TrimSpace(string(v))+":"+strings.TrimSpace(string(p)))] = true
		}
	}
	return out
}

// present : un périphérique décrit par h est-il branché ?
func present(h *catalog.Hardware, devices map[string]bool) bool {
	for id := range devices {
		vendor, _, _ := strings.Cut(id, ":")
		for _, v := range h.USBVendors {
			if vendor == v {
				return true
			}
		}
		for _, x := range h.USBIDs {
			if id == x {
				return true
			}
		}
	}
	return false
}
