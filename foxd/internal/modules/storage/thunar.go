package storage

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/godbus/dbus/v5"

	"crazyfox/foxd/internal/osutil"
)

// ThunarComputer règle les entrées du système dans Thunar. « Ordinateur » (emplacements) est masqué pour
// tous : « Système de fichiers » (périphériques) mène au même endroit, à côté des clés et disques. Celui-ci
// est montré aux administrateurs et masqué aux comptes standard : il ouvre tous les dossiers du système,
// dont un compte standard n'a rien à faire (lecture seule pour lui, comme pour « Ordinateur » avant). Appliqué
// quand le statut du compte change (marque dans ~/.config/crazyfox) : un choix fait ensuite par clic droit
// dans Thunar est gardé. Réglage de Thunar : propriété /hidden-bookmarks du canal « thunar », écrite par
// xfconfd (D-Bus), qui garde le fichier de configuration à jour lui-même.
func ThunarComputer(configHome string, admin bool) error {
	mark := filepath.Join(configHome, "crazyfox", "thunar-computer-hidden")
	want := "standard-2"
	if admin {
		want = "admin-2"
	}
	if b, err := os.ReadFile(mark); err == nil && strings.TrimSpace(string(b)) == want {
		return nil
	}
	conn, err := dbus.SessionBus()
	if err != nil {
		return err
	}
	obj := conn.Object("org.xfce.Xfconf", "/org/xfce/Xfconf")
	var cur dbus.Variant
	var hidden []string
	if err := obj.Call("org.xfce.Xfconf.GetProperty", 0, "thunar", "/hidden-bookmarks").Store(&cur); err == nil {
		hidden = toStrings(cur.Value())
	}
	next := hiddenEntries(hidden, admin)
	if !slices.Equal(next, hidden) {
		var err error
		if len(next) == 0 {
			err = obj.Call("org.xfce.Xfconf.ResetProperty", 0, "thunar", "/hidden-bookmarks", false).Err
		} else {
			vals := make([]dbus.Variant, len(next))
			for i, h := range next {
				vals[i] = dbus.MakeVariant(h)
			}
			err = obj.Call("org.xfce.Xfconf.SetProperty", 0, "thunar", "/hidden-bookmarks", dbus.MakeVariant(vals)).Err
		}
		if err != nil {
			return err
		}
	}
	return osutil.WriteFile(mark, []byte(want+"\n"), 0o644)
}

// hiddenEntries : entrées masquées de Thunar après réglage (les autres, masquées par l'utilisateur, restent).
func hiddenEntries(hidden []string, admin bool) []string {
	next := slices.DeleteFunc(slices.Clone(hidden), func(h string) bool { return h == "computer:///" || h == "file:///" })
	next = append(next, "computer:///")
	if !admin {
		next = append(next, "file:///")
	}
	return next
}

// toStrings : tableau xfconf (av, ou as) en chaînes.
func toStrings(v any) []string {
	var out []string
	switch l := v.(type) {
	case []dbus.Variant:
		for _, x := range l {
			if s, ok := x.Value().(string); ok {
				out = append(out, s)
			}
		}
	case []string:
		out = l
	}
	return out
}
