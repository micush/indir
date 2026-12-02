package core

import (
	"testing"
)

func TestTopologySquareLimitIsASetting(t *testing.T) {
	dc := NewDaemonConfig()
	dc.Settings.TopologySquaresAbove = 5001
	if err := dc.Validate(); err == nil {
		t.Error("5001 was accepted")
	}
	dc.Settings.TopologySquaresAbove = 50
	if err := dc.Validate(); err != nil {
		t.Errorf("50: %v", err)
	}
}
