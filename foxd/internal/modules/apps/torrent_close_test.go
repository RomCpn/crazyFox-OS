package apps

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRunningTorrents(t *testing.T) {
	root := t.TempDir()
	for pid, exe := range map[string]string{"10": "/usr/bin/qbittorrent", "11": "/usr/bin/transmission-gtk", "12": "/usr/bin/firefox-esr", "self": "/usr/bin/qbittorrent"} {
		_ = os.MkdirAll(filepath.Join(root, pid), 0o755)
		_ = os.Symlink(exe, filepath.Join(root, pid, "exe"))
	}
	got := runningTorrents(root, os.Getuid())
	if len(got) != 2 || got[10] != "qBittorrent" || got[11] != "Transmission" {
		t.Errorf("%v", got)
	}
	if len(runningTorrents(root, os.Getuid()+1)) != 0 {
		t.Error("processus d'un autre utilisateur retenu")
	}
}
