package helper

import (
	"os"
	"regexp"
)

var autologinRe = regexp.MustCompile(`(?s)\[initial_session\].*?user\s*=\s*"([^"]+)"`)

// Autologin lit le compte en connexion automatique dans la configuration de greetd ("" : aucun).
func Autologin(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	if m := autologinRe.FindSubmatch(b); m != nil {
		return string(m[1])
	}
	return ""
}
