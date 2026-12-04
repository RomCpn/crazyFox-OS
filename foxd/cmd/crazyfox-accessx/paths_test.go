package main

import (
	"testing"

	"crazyfox/foxd/internal/helper"
)

// Les chemins recopiés restent ceux de foxd et foxd-helper.
func TestPaths(t *testing.T) {
	if configPath != helper.AccessxConfig || statePath != helper.AccessxState {
		t.Fatal(configPath, statePath)
	}
}
