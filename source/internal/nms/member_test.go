package nms

import (
	"strings"
	"testing"

	"indir/device"
)

// A device of an organization that goes offline or starts alerting is an event, with its site, and one coming back another.
func TestMemberChanges(t *testing.T) {
	inv := []device.Component{{Serial: "S1", Site: "ABID - Abidjan"}}
	at := func(n int64, a, b string) *Snapshot {
		return &Snapshot{Device: "meraki", At: n, MembersAt: n, Inventory: inv, Members: []device.MemberState{{Serial: "S1", Name: "ap01", Status: a}, {Serial: "S2", Name: "ap02", Status: b}}}
	}
	ev := memberChanges(at(1, "online", "online"), at(2, "offline", "alerting"))
	if len(ev) != 2 || ev[0].Severity != "bad" || ev[0].Text != "ap01 (ABID - Abidjan) is offline" || ev[1].Severity != "warn" || ev[1].Text != "ap02 is alerting" {
		t.Fatalf("%+v", ev)
	}
	ev = memberChanges(at(2, "offline", "alerting"), at(3, "online", "alerting"))
	if len(ev) != 1 || ev[0].Severity != "ok" || ev[0].Text != "ap01 (ABID - Abidjan) is online again" {
		t.Fatalf("%+v", ev)
	}
}

// Each member raises its own alert: offline under one rule, alerting under the other.
func TestMemberAlertStates(t *testing.T) {
	s := &Service{devs: map[string]*devState{}, owner: map[string]string{"meraki": "n1"}, selfID: "n1"}
	s.devs["meraki"] = &devState{last: &Snapshot{Device: "meraki", Status: "ok", Members: []device.MemberState{{Serial: "S1", Name: "ap01", Status: "offline"}, {Serial: "S2", Name: "ap02", Status: "alerting"}, {Serial: "S3", Name: "ap03", Status: "online"}}}}
	var bad []string
	for _, a := range s.AlertStates() {
		if a.Bad {
			bad = append(bad, a.Rule+" "+a.Subject)
		}
	}
	if got := strings.Join(bad, "; "); got != "device_member_down meraki S1; device_member_alerting meraki S2" {
		t.Errorf("%s", got)
	}
}
