package nms

import (
	"testing"

	"indir/device"
)

// A device of an organization that goes offline is one event, with its site, and one coming back another; online to alerting
// is neither.
func TestMemberChanges(t *testing.T) {
	inv := []device.Component{{Serial: "S1", Site: "ABID - Abidjan"}}
	at := func(n int64, a, b string) *Snapshot {
		return &Snapshot{Device: "meraki", At: n, MembersAt: n, Inventory: inv, Members: []device.MemberState{{Serial: "S1", Name: "ap01", Status: a}, {Serial: "S2", Name: "ap02", Status: b}}}
	}
	ev := memberChanges(at(1, "online", "online"), at(2, "offline", "alerting"))
	if len(ev) != 1 || ev[0].Severity != "bad" || ev[0].Text != "ap01 (ABID - Abidjan) is offline" {
		t.Fatalf("%+v", ev)
	}
	ev = memberChanges(at(2, "offline", "alerting"), at(3, "online", "alerting"))
	if len(ev) != 1 || ev[0].Severity != "ok" || ev[0].Text != "ap01 (ABID - Abidjan) is online again" {
		t.Fatalf("%+v", ev)
	}
}
