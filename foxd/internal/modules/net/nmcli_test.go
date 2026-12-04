package net

import (
	"reflect"
	"testing"
)

func TestFields(t *testing.T) {
	cases := map[string][]string{
		`wifi:connected:Fox-Maison`: {"wifi", "connected", "Fox-Maison"},
		`*:Café\: Wi-Fi:72:WPA2`:    {"*", "Café: Wi-Fi", "72", "WPA2"},
		`:Antislash\\:10:`:          {"", `Antislash\`, "10", ""},
	}
	for in, want := range cases {
		if got := fields(in); !reflect.DeepEqual(got, want) {
			t.Errorf("fields(%q) = %q ; attendu %q", in, got, want)
		}
	}
}

func TestSecurity(t *testing.T) {
	for in, want := range map[string]string{"": "", "--": "", "WPA2": "wpa", "WPA1 WPA2": "wpa", "WPA3": "wpa3", "WPA2 802.1X": "enterprise"} {
		if got := security(in); got != want {
			t.Errorf("security(%q) = %q ; attendu %q", in, got, want)
		}
	}
}

func TestValidate(t *testing.T) {
	eap := &EAP{Method: "peap", Identity: "renard", Phase2: "mschapv2", CA: "system", Domain: "univ.fr"}
	good := []ConnectRequest{
		{SSID: "Café"},
		{SSID: "Maison", Security: "wpa", Password: "renard123"},
		{SSID: "Maison", Security: "wpa"}, // réseau connu : pas de mot de passe
		{SSID: "Caché", Security: "wpa3", Password: "renard123", Hidden: true},
		{SSID: "eduroam", Security: "enterprise", Password: "x", EAP: eap},
	}
	bad := []ConnectRequest{
		{},
		{SSID: "Maison", Security: "wpa", Password: "court"},
		{SSID: "Maison", Security: "wep", Password: "renard123"},
		{SSID: "eduroam", Security: "enterprise", Password: "x"},
		{SSID: "eduroam", Security: "enterprise", EAP: &EAP{Method: "tls", Identity: "a", Phase2: "pap", CA: "none"}},
		{SSID: "eduroam", Security: "enterprise", EAP: &EAP{Method: "peap", Phase2: "pap", CA: "none"}},
	}
	for _, r := range good {
		if !r.Validate() {
			t.Errorf("refusé à tort : %+v", r)
		}
	}
	for _, r := range bad {
		if r.Validate() {
			t.Errorf("accepté à tort : %+v", r)
		}
	}
}

func TestWifiSettings(t *testing.T) {
	s := wifiSettings(ConnectRequest{SSID: "eduroam", Security: "enterprise", Password: "secret", Hidden: true,
		EAP: &EAP{Method: "ttls", Identity: "renard", Phase2: "pap", CA: "system", Domain: "univ.fr"}})
	if s["802-11-wireless-security"]["key-mgmt"].Value() != "wpa-eap" ||
		s["802-1x"]["domain-suffix-match"].Value() != "univ.fr" ||
		s["802-1x"]["system-ca-certs"].Value() != true ||
		s["802-11-wireless"]["hidden"].Value() != true {
		t.Fatalf("profil inattendu : %+v", s)
	}
	if k := wifiSettings(ConnectRequest{SSID: "x", Security: "wpa3", Password: "renard123"})["802-11-wireless-security"]["key-mgmt"].Value(); k != "sae" {
		t.Fatalf("WPA3 : key-mgmt = %v", k)
	}
	if _, has := wifiSettings(ConnectRequest{SSID: "x"})["802-11-wireless-security"]; has {
		t.Fatal("un réseau ouvert ne doit pas avoir de section sécurité")
	}
}
