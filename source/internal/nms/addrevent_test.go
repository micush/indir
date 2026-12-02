package nms

import (
	"strings"
	"testing"

	"indir/device"
)

func portsWith(addrs map[string][]string) []device.Port {
	var out []device.Port
	for n, a := range addrs {
		out = append(out, device.Port{Interface: device.Interface{Name: n, Addresses: a}})
	}
	return out
}

// A change of an interface's addresses is an event; IPv6 addresses that a driver starts reading are not.
func TestInterfaceAddressChangesAreEvents(t *testing.T) {
	old := &Snapshot{Device: "sw", At: 1, Ports: portsWith(map[string][]string{"Vlan5": {"10.0.5.1/24"}, "Vlan6": {"10.0.6.1/24"}})}
	nu := &Snapshot{Device: "sw", At: 2, Ports: portsWith(map[string][]string{"Vlan5": {"10.0.5.2/24"}, "Vlan6": {"10.0.6.1/24", "2001:db8::1"}})}
	ev := portChanges(old, nu)
	if len(ev) != 1 || ev[0].Subject != "Vlan5" || !strings.Contains(ev[0].Text, "10.0.5.1/24 → 10.0.5.2/24") {
		t.Fatalf("%+v", ev)
	}
	// once the device has IPv6, a new IPv6 address is a change like any other
	old2 := &Snapshot{Device: "sw", At: 3, Ports: nu.Ports}
	nu2 := &Snapshot{Device: "sw", At: 4, Ports: portsWith(map[string][]string{"Vlan5": {"10.0.5.2/24", "2001:db8:5::1"}, "Vlan6": {"10.0.6.1/24", "2001:db8::1"}})}
	if ev := portChanges(old2, nu2); len(ev) != 1 || ev[0].Subject != "Vlan5" {
		t.Fatalf("%+v", ev)
	}
	// an address removed
	nu3 := &Snapshot{Device: "sw", At: 5, Ports: portsWith(map[string][]string{"Vlan5": nil, "Vlan6": {"10.0.6.1/24", "2001:db8::1"}})}
	if ev := portChanges(nu2, nu3); len(ev) != 1 || !strings.Contains(ev[0].Text, "→ none") {
		t.Fatalf("%+v", ev)
	}
}
