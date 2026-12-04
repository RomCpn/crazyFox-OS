package net

import (
	"fmt"
	"os"
	"testing"
	"time"
)

// Comparaison manuelle sur une vraie machine : CRAZYFOX_NET_COMPARE=1 ./net.test -test.run Compare
func TestCompareState(t *testing.T) {
	if os.Getenv("CRAZYFOX_NET_COMPARE") == "" {
		t.Skip()
	}
	t0 := time.Now()
	d, ok := dbusState()
	td := time.Since(t0)
	vpnProfiles.paths = nil
	t0 = time.Now()
	n, err := func() (State, error) { // ancienne lecture seule
		saved := dbusStateHook
		dbusStateHook = func() (State, bool) { return State{}, false }
		defer func() { dbusStateHook = saved }()
		return NM{}.State()
	}()
	tn := time.Since(t0)
	fmt.Printf("D-Bus (%v, ok=%v) : %+v\nnmcli (%v, err=%v) : %+v\n", td, ok, d, tn, err, n)
}
