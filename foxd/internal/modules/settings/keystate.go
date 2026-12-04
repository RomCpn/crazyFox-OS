package settings

import (
	"context"
	"encoding/json"
	"log"
	"os"

	"crazyfox/foxd/internal/helper"
	"crazyfox/foxd/internal/osutil"
)

// KeyStatePath : modificateurs maintenus par les touches rémanentes (écrit par crazyfox-accessx).
var KeyStatePath = helper.AccessxState

// KeyState : publié sur « keys.state » à chaque changement, pour l'afficher et l'annoncer (OSD).
type KeyState struct {
	Latched []string `json:"latched"` // valables pour la prochaine touche
	Locked  []string `json:"locked"`  // verrouillés jusqu'au prochain appui
}

// watchKeys suit le fichier d'état (inotify, sans scrutation) : chaque changement écrit par
// crazyfox-accessx est publié, tant que les touches rémanentes sont activées.
func (m *Module) watchKeys(ctx context.Context) {
	err := osutil.WatchFile(ctx, KeyStatePath, func() {
		if !m.Current().Keys.Sticky || m.bus == nil {
			return
		}
		var ks KeyState
		if b, err := os.ReadFile(KeyStatePath); err == nil && json.Unmarshal(b, &ks) == nil {
			m.bus.Publish("keys.state", ks)
		}
	})
	if err != nil {
		log.Printf("touches rémanentes : surveillance impossible : %v", err)
	}
}
