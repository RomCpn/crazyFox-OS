package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"crazyfox/foxd/internal/bus"
	"crazyfox/foxd/internal/catalog"
)

func newTestModule(t *testing.T) (*Module, *Mock) {
	mock := NewMock()
	cache := t.TempDir()
	m := New(mock, mock, func() string { return "fr" }, cache, "../../../../catalog")
	m.url = "http://127.0.0.1:1/" // hors ligne
	m.Watch = mock.Watch
	return m, mock
}

func TestBundledCatalog(t *testing.T) {
	m, _ := newTestModule(t)
	m.load()
	st := m.State()
	if st.Source != "bundled" || len(st.Apps) == 0 || len(st.Packs) == 0 {
		t.Fatalf("catalogue fourni non chargé : %+v", st.Source)
	}
	for _, a := range st.Apps {
		if a.ID == "vlc" && a.State != "update" {
			t.Fatal("état de VLC")
		}
		if a.ID == "krita" && !a.LowRAM {
			t.Fatal("Krita demande 3 Go : avertissement attendu sur 2 Go")
		}
	}
}

func TestTamperedCacheIgnored(t *testing.T) {
	m, _ := newTestModule(t)
	data, _ := os.ReadFile("../../../../catalog/apps.json")
	sig, _ := os.ReadFile("../../../../catalog/apps.json.sig")
	data = append([]byte{}, data...)
	data[len(data)-3] = ' ' // altération
	_ = os.WriteFile(filepath.Join(m.cache, "apps.json"), data, 0o644)
	_ = os.WriteFile(filepath.Join(m.cache, "apps.json.sig"), sig, 0o644)
	m.load()
	if m.State().Source != "bundled" {
		t.Fatal("un catalogue altéré a été retenu")
	}
}

func TestInstallFlow(t *testing.T) {
	m, mock := newTestModule(t)
	m.load()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b := bus.New()
	m.Start(ctx, b)
	if err := m.start("install", []string{"keepassxc"}); err != nil {
		t.Fatal(err)
	}
	// Une tâche en cours : les suivantes attendent leur tour (sans doublon).
	for _, ids := range [][]string{{"gimp"}, {"keepassxc", "gimp"}, {"vlc", "inkscape"}} {
		if err := m.start("install", ids); err != nil {
			t.Fatal(err)
		}
	}
	if q := m.State().Queue; len(q) != 2 || len(q[0].IDs) != 1 || q[0].IDs[0] != "gimp" {
		t.Fatalf("file d'attente : %+v", q)
	}
	m.dequeue([]string{"vlc"})
	if q := m.State().Queue; len(q) != 2 || q[1].IDs[0] != "inkscape" {
		t.Fatalf("retrait de la file : %+v", q)
	}
	for i := 0; i < 200 && (m.State().Job != nil || len(m.State().Queue) > 0); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	inst := mock.Installed(nil)
	if inst["keepassxc"] != "installed" || inst["gimp"] != "installed" || inst["inkscape"] != "installed" || inst["vlc"] != "update" || m.State().Job != nil {
		t.Fatalf("installations non terminées : %v", inst)
	}
	if err := m.start("install", []string{"absent"}); err == nil {
		t.Fatal("application inconnue acceptée")
	}
}

func TestHardwareDetection(t *testing.T) {
	m, _ := newTestModule(t)
	m.load()
	sys := t.TempDir()
	dev := filepath.Join(sys, "1-2")
	_ = os.MkdirAll(dev, 0o755)
	_ = os.WriteFile(filepath.Join(dev, "idVendor"), []byte("a69c\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dev, "idProduct"), []byte("5721\n"), 0o644)
	hasModule := false
	m.SetDetector(Detector{SysUSB: sys, HasModule: func(string) bool { return hasModule }})
	var told []string
	m.SetNotifier(func(a catalog.App) { told = append(told, a.ID) })
	ctx, cancel := context.WithCancel(context.Background())
	m.bus = bus.New()
	go m.watchHardware(ctx)
	time.Sleep(200 * time.Millisecond)
	cancel()
	if len(told) != 1 || told[0] != "wifi-aic8800" {
		t.Fatalf("notifications : %v", told)
	}
	var drv AppView
	for _, a := range m.State().Apps {
		if a.ID == "wifi-aic8800" {
			drv = a
		}
	}
	if !drv.Detected || !drv.Needed {
		t.Fatalf("%+v", drv)
	}
	hasModule = true
	m.forgetModules() // fin de l'installation du pilote
	for _, a := range m.State().Apps {
		if a.ID == "wifi-aic8800" && a.Needed {
			t.Fatal("pilote disponible : plus besoin")
		}
	}
}
