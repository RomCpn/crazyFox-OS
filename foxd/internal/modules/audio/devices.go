package audio

import (
	"encoding/json"
	"strconv"

	"crazyfox/foxd/internal/api"
	"crazyfox/foxd/internal/osutil"
)

// Device : sortie (haut-parleurs, casque, HDMI, Bluetooth) ou entrée (micro).
type Device struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Default bool   `json:"default"`
}

type Devices struct {
	Outputs     []Device `json:"outputs"`
	Inputs      []Device `json:"inputs"`
	InputVolume float64  `json:"input_volume"`
	InputMuted  bool     `json:"input_muted"`
}

// DeviceBackend : liste et choix des périphériques, niveau du micro.
type DeviceBackend interface {
	Devices() (Devices, error)
	SetDefault(id int) error
	SetInput(volume *float64, muted *bool) error
}

type pwObject struct {
	ID    int            `json:"id"`
	Type  string         `json:"type"`
	Props map[string]any `json:"props"`
	Info  struct {
		Props map[string]any `json:"props"`
	} `json:"info"`
	Metadata []struct {
		Key   string          `json:"key"`
		Value json.RawMessage `json:"value"`
	} `json:"metadata"`
}

// parseDump lit la sortie JSON de pw-dump.
func parseDump(data []byte) Devices {
	var objs []pwObject
	_ = json.Unmarshal(data, &objs)
	defaults := map[string]string{} // default.audio.sink → node.name
	for _, o := range objs {
		if o.Type != "PipeWire:Interface:Metadata" {
			continue
		}
		name, _ := o.Props["metadata.name"].(string)
		if name == "" {
			name, _ = o.Info.Props["metadata.name"].(string)
		}
		if name != "default" {
			continue
		}
		for _, m := range o.Metadata {
			var v struct {
				Name string `json:"name"`
			}
			if json.Unmarshal(m.Value, &v) == nil {
				defaults[m.Key] = v.Name
			}
		}
	}
	d := Devices{Outputs: []Device{}, Inputs: []Device{}}
	for _, o := range objs {
		class, _ := o.Info.Props["media.class"].(string)
		node, _ := o.Info.Props["node.name"].(string)
		desc, _ := o.Info.Props["node.description"].(string)
		if desc == "" {
			desc = node
		}
		switch class {
		case "Audio/Sink":
			d.Outputs = append(d.Outputs, Device{ID: o.ID, Name: desc, Default: node == defaults["default.audio.sink"]})
		case "Audio/Source":
			d.Inputs = append(d.Inputs, Device{ID: o.ID, Name: desc, Default: node == defaults["default.audio.source"]})
		}
	}
	// Sans information « par défaut », le premier périphérique l'est.
	for _, list := range [][]Device{d.Outputs, d.Inputs} {
		has := false
		for _, x := range list {
			has = has || x.Default
		}
		if !has && len(list) > 0 {
			list[0].Default = true
		}
	}
	return d
}

func (Wpctl) Devices() (Devices, error) {
	out, err := osutil.Output("pw-dump")
	if err != nil {
		return Devices{}, api.ErrUnavailable
	}
	d := parseDump(out)
	if v, err := osutil.Output("wpctl", "get-volume", "@DEFAULT_AUDIO_SOURCE@"); err == nil {
		if st, err := parse(string(v)); err == nil {
			d.InputVolume, d.InputMuted = st.Volume, st.Muted
		}
	}
	return d, nil
}

func (Wpctl) SetDefault(id int) error {
	return osutil.Run("wpctl", "set-default", strconv.Itoa(id))
}

func (Wpctl) SetInput(volume *float64, muted *bool) error {
	const src = "@DEFAULT_AUDIO_SOURCE@"
	if volume != nil {
		if err := osutil.Run("wpctl", "set-volume", src, strconv.FormatFloat(*volume, 'f', 2, 64)); err != nil {
			return err
		}
	}
	if muted != nil {
		v := "0"
		if *muted {
			v = "1"
		}
		return osutil.Run("wpctl", "set-mute", src, v)
	}
	return nil
}

// --- simulation ---

func (m *Mock) Devices() (Devices, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	outs := []Device{{ID: 52, Name: "Haut-parleurs intégrés"}, {ID: 60, Name: "Casque Bluetooth"}, {ID: 61, Name: "HDMI - Écran"}}
	for i := range outs {
		outs[i].Default = outs[i].ID == m.sink
	}
	return Devices{Outputs: outs, Inputs: []Device{{ID: 53, Name: "Micro intégré", Default: true}},
		InputVolume: m.inVol, InputMuted: m.inMuted}, nil
}

func (m *Mock) SetDefault(id int) error {
	m.mu.Lock()
	m.sink = id
	m.mu.Unlock()
	return nil
}

func (m *Mock) SetInput(volume *float64, muted *bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if volume != nil {
		m.inVol = *volume
	}
	if muted != nil {
		m.inMuted = *muted
	}
	return nil
}
