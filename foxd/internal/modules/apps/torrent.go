package apps

import (
	"os"
	"path/filepath"

	"crazyfox/foxd/internal/osutil"
)

// TorrentPort : port des pairs des clients torrent, ouvert par le pare-feu de CrazyFox (crazyfox-firewall)
// quand Transmission ou qBittorrent est installé. C'est celui de Transmission par défaut.
const TorrentPort = "51413"

// qBittorrent tire un port au hasard à son premier lancement, que le pare-feu ne connaît pas : avant ce
// premier lancement, sa configuration est créée avec TorrentPort. Une configuration existante (port choisi
// par l'utilisateur, ou ancien lancement) n'est jamais modifiée.
const qbittorrentID = "org.qbittorrent.qBittorrent"

func seedQBittorrent(configHome string) error {
	if configHome == "" {
		return nil
	}
	path := filepath.Join(configHome, "qBittorrent", "qBittorrent.conf")
	if _, err := os.Stat(path); err == nil || !os.IsNotExist(err) {
		return nil
	}
	return osutil.WriteFile(path, []byte("[BitTorrent]\nSession\\Port="+TorrentPort+"\n"), 0o644)
}
