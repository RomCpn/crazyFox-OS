package net

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

func TestVPNImportValidate(t *testing.T) {
	ok := VPNImport{File: "bureau.ovpn", Data: []byte("client\nremote vpn.exemple.fr 1194\n")}
	if !ok.Validate() {
		t.Fatal("import valide refusé")
	}
	for _, bad := range []VPNImport{
		{File: "../../etc/passwd", Data: []byte("x")},
		{File: "wg0.conf"},
		{File: "a.ovpn", Data: make([]byte, 300<<10)},
		{File: "a.ovpn", Data: []byte("x"), Name: "a\nb"},
		{File: "a.ovpn", Data: []byte("x"), Files: []VPNFile{{Name: "x/../ca.crt", Data: []byte("x")}}},
	} {
		if bad.Validate() {
			t.Errorf("accepté : %+v", bad.File)
		}
	}
}

// Fichier de CyberGhost : certificats et clé à côté du .ovpn.
const cyberghost = "client\r\nremote vpn.example.org 443\r\nauth-user-pass\r\n# ca commentaire.crt\r\nca ca.crt\r\ncert \"client.crt\"\r\nkey C:\\vpn\\client.key\r\ntls-auth ta.key 1\r\n"

func TestInlineOpenVPN(t *testing.T) {
	files := map[string][]byte{"ca.crt": []byte("CA\r\n"), "client.crt": []byte("CERT\n"), "client.key": []byte("KEY"), "ta.key": []byte("TA\n")}
	out, _, _, missing := inlineOpenVPN([]byte(cyberghost), files)
	if len(missing) != 0 {
		t.Fatalf("manquants : %v", missing)
	}
	for _, want := range []string{"<ca>\nCA\n</ca>\n", "<cert>\nCERT\n</cert>\n", "<key>\nKEY\n</key>\n", "<tls-auth>\nTA\n</tls-auth>\nkey-direction 1\n", "# ca commentaire.crt\n", "auth-user-pass\n"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("absent : %q dans\n%s", want, out)
		}
	}
	if strings.Contains(string(out), "\r") || strings.Contains(string(out), "ca ca.crt") {
		t.Errorf("non converti :\n%s", out)
	}
	_, _, _, missing = inlineOpenVPN([]byte(cyberghost), map[string][]byte{"ca.crt": []byte("CA")})
	if strings.Join(missing, ",") != "client.crt,client.key,ta.key" {
		t.Errorf("manquants : %v", missing)
	}
}

func TestInlineKeepsBlocksAndReadsCredentials(t *testing.T) {
	in := "client\n<ca>\nca pas-une-directive.crt\n</ca>\nauth-user-pass login.txt\n"
	out, user, pass, missing := inlineOpenVPN([]byte(in), map[string][]byte{"login.txt": []byte("renard\r\nsecret\n")})
	if len(missing) != 0 || user != "renard" || pass != "secret" {
		t.Fatalf("user=%q pass=%q manquants=%v", user, pass, missing)
	}
	if !strings.Contains(string(out), "<ca>\nca pas-une-directive.crt\n</ca>\nauth-user-pass\n") {
		t.Errorf("bloc modifié :\n%s", out)
	}
}

func TestPrepareZipAndKind(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string]string{"fr/openvpn.ovpn": cyberghost, "fr/ca.crt": "CA", "fr/client.crt": "C", "fr/client.key": "K", "fr/ta.key": "T", "__MACOSX/fr/._openvpn.ovpn": "x"} {
		w, _ := zw.Create(name)
		_, _ = w.Write([]byte(body))
	}
	_ = zw.Close()
	c, err := VPNImport{File: "cyberghost.zip", Data: buf.Bytes()}.prepare()
	if err != nil || c.Kind != "openvpn" || c.Base != "openvpn" || len(c.Missing) != 0 || !strings.Contains(string(c.Data), "<key>\nK\n</key>") {
		t.Fatalf("zip : %+v %v", c, err)
	}
	wg, err := VPNImport{File: "maison.conf", Data: []byte("[Interface]\nPrivateKey = x\n")}.prepare()
	if err != nil || wg.Kind != "wireguard" || wg.Base != "maison" {
		t.Errorf("wireguard : %+v %v", wg, err)
	}
	ov, err := VPNImport{File: "client.conf", Data: []byte("client\nremote a 1194\n")}.prepare()
	if err != nil || ov.Kind != "openvpn" {
		t.Errorf(".conf OpenVPN : %+v %v", ov, err)
	}
	if _, err := (VPNImport{File: "x.txt", Data: []byte("x")}).prepare(); err == nil {
		t.Error(".txt accepté")
	}
}

func TestVPNData(t *testing.T) {
	d := vpnData(`ca = /home/renard/.local/share/networkmanagement/certificates/nm-openvpn/a-ca.pem, data-ciphers = AES-256-GCM\:AES-128-GCM, remote = vpn.example.org\:443, username = renard`)
	if d["ca"] != "/home/renard/.local/share/networkmanagement/certificates/nm-openvpn/a-ca.pem" || d["remote"] != "vpn.example.org:443" || d["username"] != "renard" || d["data-ciphers"] != "AES-256-GCM:AES-128-GCM" {
		t.Errorf("%v", d)
	}
}

func TestVPNReason(t *testing.T) {
	for r, want := range map[uint32]string{9: "auth", 10: "auth", 6: "timeout", 8: "config", 2: ""} {
		if got := vpnReason(r); got != want {
			t.Errorf("raison %d : %q, attendu %q", r, got, want)
		}
	}
}
