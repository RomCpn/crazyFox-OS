package events

import (
	"context"
	"os"
	"testing"
	"time"
)

// Essai réel (root, vraie machine) : CRAZYFOX_UEVENT_TEST=1 ./events.test -test.run Uevents
// Un « change » écrit dans /sys/bus/usb/devices/usb1/uevent doit être signalé.
func TestUevents(t *testing.T) {
	if os.Getenv("CRAZYFOX_UEVENT_TEST") == "" {
		t.Skip()
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := Uevents(ctx, "usb")
	if ch == nil {
		t.Fatal("socket netlink refusée")
	}
	time.Sleep(100 * time.Millisecond)
	// CRAZYFOX_UEVENT_WAIT : un compte ordinaire écoute, l'événement est déclenché à côté (root).
	if os.Getenv("CRAZYFOX_UEVENT_WAIT") == "" {
		if err := os.WriteFile("/sys/bus/usb/devices/usb1/uevent", []byte("change"), 0); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case <-ch:
		t.Log("événement USB reçu")
	case <-time.After(3 * time.Second):
		t.Fatal("aucun événement")
	}
}

// Distribution : chaque abonné ne reçoit que son sous-système, un abonné annulé plus rien.
func TestDispatchUevent(t *testing.T) {
	uevents.Lock()
	if uevents.subs == nil {
		uevents.subs = map[*ueventSub]struct{}{}
	}
	uevents.started = true // pas de vraie socket dans ce test
	uevents.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	usb := Uevents(ctx, "usb")
	bl := Uevents(context.Background(), "backlight")
	dispatchUevent([]byte("change@/devices/x\x00ACTION=change\x00SUBSYSTEM=backlight\x00"))
	select {
	case <-bl:
	default:
		t.Fatal("backlight non reçu")
	}
	select {
	case <-usb:
		t.Fatal("usb reçu à tort")
	default:
	}
	cancel()
	time.Sleep(20 * time.Millisecond)
	uevents.Lock()
	n := len(uevents.subs)
	uevents.Unlock()
	if n != 1 {
		t.Fatalf("%d abonnés restants", n)
	}
}
