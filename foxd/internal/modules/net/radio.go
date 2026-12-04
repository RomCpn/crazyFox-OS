package net

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
)

// Mode avion : toutes les radios (Wi-Fi, Bluetooth, modem) coupées par rfkill. /dev/rfkill est accessible
// à l'utilisateur de la session active (étiquette « uaccess » de systemd).
var (
	rfkillSys = "/sys/class/rfkill"
	rfkillDev = "/dev/rfkill"
)

// airplane : (radios présentes, toutes coupées). Une coupure matérielle (touche avion du portable) compte aussi.
func airplane() (present, on bool) {
	dirs, _ := filepath.Glob(filepath.Join(rfkillSys, "rfkill*"))
	if len(dirs) == 0 {
		return false, false
	}
	on = true
	for _, d := range dirs {
		soft, _ := os.ReadFile(filepath.Join(d, "soft"))
		hard, _ := os.ReadFile(filepath.Join(d, "hard"))
		if strings.TrimSpace(string(soft)) != "1" && strings.TrimSpace(string(hard)) != "1" {
			on = false
		}
	}
	return true, on
}

// setAirplane : événement RFKILL_OP_CHANGE_ALL pour tous les types (struct rfkill_event du noyau, 8 octets).
func setAirplane(on bool) error {
	f, err := os.OpenFile(rfkillDev, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	ev := make([]byte, 8)
	binary.LittleEndian.PutUint32(ev[0:4], 0) // idx
	ev[4] = 0                                 // type : RFKILL_TYPE_ALL
	ev[5] = 3                                 // op : RFKILL_OP_CHANGE_ALL
	if on {
		ev[6] = 1 // soft
	}
	_, err = f.Write(ev)
	return err
}
