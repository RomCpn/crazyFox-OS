package audio

import "testing"

func TestParseDump(t *testing.T) {
	dump := `[
	 {"id":52,"type":"PipeWire:Interface:Node","info":{"props":{"media.class":"Audio/Sink","node.name":"alsa_out","node.description":"Haut-parleurs"}}},
	 {"id":60,"type":"PipeWire:Interface:Node","info":{"props":{"media.class":"Audio/Sink","node.name":"bluez_out","node.description":"Casque"}}},
	 {"id":53,"type":"PipeWire:Interface:Node","info":{"props":{"media.class":"Audio/Source","node.name":"alsa_in","node.description":"Micro"}}},
	 {"id":48,"type":"PipeWire:Interface:Device","info":{"props":{"media.class":"Audio/Device"}}},
	 {"id":40,"type":"PipeWire:Interface:Metadata","props":{"metadata.name":"default"},
	  "metadata":[{"subject":0,"key":"default.audio.sink","type":"Spa:String:JSON","value":{"name":"bluez_out"}}]}
	]`
	d := parseDump([]byte(dump))
	if len(d.Outputs) != 2 || len(d.Inputs) != 1 {
		t.Fatalf("périphériques inattendus : %+v", d)
	}
	if d.Outputs[0].Default || !d.Outputs[1].Default {
		t.Errorf("le casque est la sortie par défaut : %+v", d.Outputs)
	}
	if !d.Inputs[0].Default {
		t.Error("seule entrée : par défaut")
	}
}
