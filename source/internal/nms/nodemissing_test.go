package nms

import (
	"testing"
	"time"
)

func TestLogMissingOncePerInterval(t *testing.T) {
	missingMu.Lock()
	missingSeen = map[string]time.Time{}
	missingMu.Unlock()
	logMissing("x", []NodeError{{Node: "n1", Error: "not reachable"}})
	first := missingSeen["n1|not reachable"]
	logMissing("x", []NodeError{{Node: "n1", Error: "not reachable"}})
	if !missingSeen["n1|not reachable"].Equal(first) || first.IsZero() {
		t.Fatal("logged again inside the interval, or not at all")
	}
}
