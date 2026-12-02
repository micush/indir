package main

import (
	"path/filepath"
	"testing"

	"indir/internal/core"
)

func TestDefaultLocations(t *testing.T) {
	if core.ConfPath != "/var/lib/indir/indir.conf" || filepath.Dir(core.ConfPath) != defaultStateDir {
		t.Fatalf("the config lives in the state directory: %s vs %s", core.ConfPath, defaultStateDir)
	}
	if core.StatusSocket != "/run/indir/indir.sock" {
		t.Fatalf("socket: %s", core.StatusSocket)
	}
}
