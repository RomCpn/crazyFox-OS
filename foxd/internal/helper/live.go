package helper

import (
	"os"
	"strings"
)

// IsLive : démarré depuis la clé (live-boot), et non depuis un système installé. Une seule définition pour
// foxd et foxd-helper (avant, quatre tests différents : SSH, mises à jour, système).
func IsLive() bool {
	if _, err := os.Stat(LiveMedium); err == nil {
		return true
	}
	b, _ := os.ReadFile("/proc/cmdline")
	return strings.Contains(" "+string(b)+" ", " boot=live ")
}
