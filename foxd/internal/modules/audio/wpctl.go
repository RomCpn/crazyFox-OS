package audio

import (
	"fmt"
	"strconv"
	"strings"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/osutil"
)

const sink = "@DEFAULT_AUDIO_SINK@"

// Wpctl pilote PipeWire via l'outil wpctl de WirePlumber.
type Wpctl struct{}

func (Wpctl) Get() (State, error) {
	out, err := osutil.Output("wpctl", "get-volume", sink)
	if err != nil {
		return State{}, api.ErrUnavailable
	}
	return parse(string(out))
}

// parse lit une sortie du type « Volume: 0.40 [MUTED] ».
func parse(out string) (State, error) {
	fields := strings.Fields(out)
	if len(fields) < 2 || fields[0] != "Volume:" {
		return State{}, fmt.Errorf("sortie wpctl inattendue : %q", out)
	}
	v, err := strconv.ParseFloat(fields[1], 64)
	if err != nil {
		return State{}, err
	}
	return State{Volume: min(v, 1), Muted: strings.Contains(out, "[MUTED]")}, nil
}

func (Wpctl) SetVolume(v float64) error {
	return osutil.Run("wpctl", "set-volume", "-l", "1.0", sink, strconv.FormatFloat(v, 'f', 2, 64))
}

func (Wpctl) SetMuted(m bool) error {
	val := "0"
	if m {
		val = "1"
	}
	return osutil.Run("wpctl", "set-mute", sink, val)
}
