package nms

import (
	"testing"

	"indir/device"
)

func TestNoteCallsListsOnlySlowReadsAndKeepsOldOnes(t *testing.T) {
	ctx, ct := device.WithCallTimes(t.Context())
	_ = ctx
	ct.Mark("routing")
	nu := &Snapshot{At: 100, Reads: map[string]ReadStat{
		"routing":                 {MS: 45000, At: 100},
		"ports":                   {MS: 900, At: 100},
		"routes":                  {MS: 21000, At: 40},                       // ran in an earlier poll
		"routes › /system/old":    {MS: 20000, At: 40, Read: "routes", N: 3}, // its line stays
		"routing › /system/stale": {MS: 1, At: 40, Read: "routing", N: 1},    // routing ran again: this goes
	}}
	noteCalls(nu, ct) // no requests were noted: no lines for routing, and the stale one is gone
	if _, ok := nu.Reads["routing › /system/stale"]; ok {
		t.Fatal("a line of a read that ran again must go")
	}
	if _, ok := nu.Reads["routes › /system/old"]; !ok {
		t.Fatal("a line of a read that did not run in this poll must stay")
	}
	if len(nu.Reads) != 4 {
		t.Fatalf("reads = %v", nu.Reads)
	}
}
