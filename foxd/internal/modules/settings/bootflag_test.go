package settings

import (
	"os"
	"path/filepath"
	"testing"
)

// L'entrée « lecteur d'écran » du menu de démarrage de la clé active le lecteur d'écran.
func TestBootFlagScreenReader(t *testing.T) {
	dir := t.TempDir()
	old, oldFlag := Cmdline, LoginReaderFlag
	defer func() { Cmdline, LoginReaderFlag = old, oldFlag }()
	Cmdline, LoginReaderFlag = filepath.Join(dir, "cmdline"), filepath.Join(dir, "screen-reader")
	langs := func() []string { return []string{"fr", "en"} }

	os.WriteFile(Cmdline, []byte("boot=live quiet crazyfox.screen-reader-off\n"), 0o644)
	if New(filepath.Join(dir, "a.json"), langs, Nop{}).Current().ScreenReader {
		t.Fatal("option voisine prise pour crazyfox.screen-reader")
	}
	os.WriteFile(Cmdline, []byte("boot=live quiet crazyfox.screen-reader splash\n"), 0o644)
	if !New(filepath.Join(dir, "b.json"), langs, Nop{}).Current().ScreenReader {
		t.Fatal("crazyfox.screen-reader ignoré")
	}
}

// Système où le lecteur d'écran sert déjà (installation vocale) : un nouveau compte démarre avec lui, un
// compte existant garde son réglage.
func TestLoginFlagNewAccount(t *testing.T) {
	dir := t.TempDir()
	old, oldFlag := Cmdline, LoginReaderFlag
	defer func() { Cmdline, LoginReaderFlag = old, oldFlag }()
	Cmdline, LoginReaderFlag = filepath.Join(dir, "cmdline"), filepath.Join(dir, "screen-reader")
	langs := func() []string { return []string{"fr"} }
	os.WriteFile(LoginReaderFlag, nil, 0o644)
	if !New(filepath.Join(dir, "new.json"), langs, Nop{}).Current().ScreenReader {
		t.Fatal("nouveau compte sans lecteur d'écran")
	}
	existing := filepath.Join(dir, "old.json")
	os.WriteFile(existing, []byte(`{"screen_reader":false}`), 0o644)
	if New(existing, langs, Nop{}).Current().ScreenReader {
		t.Fatal("réglage d'un compte existant écrasé")
	}
}
