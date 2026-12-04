package net

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestAirplane(t *testing.T) {
	dir := t.TempDir()
	oldSys, oldDev := rfkillSys, rfkillDev
	defer func() { rfkillSys, rfkillDev = oldSys, oldDev }()
	rfkillSys, rfkillDev = dir, filepath.Join(dir, "dev")
	if present, _ := airplane(); present {
		t.Fatal("aucune radio : mode avion impossible")
	}
	radio := func(name, soft, hard string) {
		os.MkdirAll(filepath.Join(dir, name), 0o755)
		os.WriteFile(filepath.Join(dir, name, "soft"), []byte(soft+"\n"), 0o644)
		os.WriteFile(filepath.Join(dir, name, "hard"), []byte(hard+"\n"), 0o644)
	}
	radio("rfkill0", "1", "0") // Wi-Fi coupé
	radio("rfkill1", "0", "0") // Bluetooth allumé
	if present, on := airplane(); !present || on {
		t.Fatalf("une radio allumée : pas en mode avion (%v %v)", present, on)
	}
	radio("rfkill1", "0", "1") // coupé par la touche du portable
	if _, on := airplane(); !on {
		t.Fatal("toutes coupées : mode avion")
	}
	os.WriteFile(rfkillDev, nil, 0o644)
	if err := setAirplane(true); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(rfkillDev)
	if !bytes.Equal(got, []byte{0, 0, 0, 0, 0, 3, 1, 0}) {
		t.Fatalf("événement rfkill : %v", got)
	}
}
