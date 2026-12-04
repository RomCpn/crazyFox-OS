package apps

import (
	"os"
	"path/filepath"
	"strings"
)

// iconThemes : le thème CrazyFox d'abord (paquet crazyfox-session : Thunar en dossier jaune, plus parlant
// qu'une souris pour qui vient de Windows), puis ceux des applications.
var iconThemes = []string{"CrazyFox", "hicolor", "Adwaita"}

var iconSizes = []string{"scalable", "256x256", "128x128", "96x96", "64x64", "48x48", "32x32"}

// findIcon cherche une icône par nom dans les thèmes (svg de préférence, sinon png).
func findIcon(name string, themes, dataDirs []string) string {
	if name == "" {
		return ""
	}
	if filepath.IsAbs(name) {
		if ok(name) {
			return name
		}
		return ""
	}
	for _, theme := range themes {
		for _, base := range dataDirs {
			for _, size := range iconSizes {
				for _, ext := range []string{".svg", ".png"} {
					p := filepath.Join(base, "icons", theme, size, "apps", name+ext)
					if ok(p) {
						return p
					}
				}
			}
		}
	}
	for _, base := range dataDirs {
		for _, ext := range []string{".svg", ".png"} {
			if p := filepath.Join(base, "pixmaps", name+ext); ok(p) {
				return p
			}
		}
	}
	return ""
}

func ok(p string) bool {
	ext := strings.ToLower(filepath.Ext(p))
	if ext != ".svg" && ext != ".png" {
		return false
	}
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
