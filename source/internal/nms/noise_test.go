package nms

import (
	"testing"

	"indir/device"
)

func noiseSnap(at int64, ha string, addrs ...string) *Snapshot {
	up := true
	return &Snapshot{Device: "lb1", Status: "ok", At: at, PortsAt: at, Resources: &device.Resources{HA: ha},
		Ports: []device.Port{{Interface: device.Interface{Name: "1.1", OperUp: &up, Addresses: addrs}}}}
}

func TestAddressOrderIsNotAChange(t *testing.T) {
	a, b, v6 := "10.0.0.1/24", "10.0.0.2/24", "2001:db8::1/64"
	for name, c := range map[string]struct{ was, now []string }{
		"reordered":                  {[]string{a, b}, []string{b, a}},
		"reordered with IPv6":        {[]string{a, v6, b}, []string{v6, b, a}},
		"IPv6 first read, new order": {[]string{a, b}, []string{b, v6, a}},
	} {
		if evs := Changes(noiseSnap(1, "", c.was...), noiseSnap(2, "", c.now...)); len(evs) != 0 {
			t.Errorf("%s: %+v", name, evs)
		}
	}
	if evs := Changes(noiseSnap(1, "", a, b), noiseSnap(2, "", b, "10.0.0.3/24")); len(evs) != 1 {
		t.Errorf("a changed address: %+v", evs)
	}
}

func TestHAOkIsNotAState(t *testing.T) {
	for _, c := range [][2]string{{"ok", "active"}, {"active", "ok"}, {"ok", "passive"}} {
		if evs := Changes(noiseSnap(1, c[0]), noiseSnap(2, c[1])); len(evs) != 0 {
			t.Errorf("%v: %+v", c, evs)
		}
	}
	if evs := Changes(noiseSnap(1, "passive"), noiseSnap(2, "active")); len(evs) != 1 || evs[0].Kind != "ha" {
		t.Errorf("a failover: %+v", evs)
	}
}
