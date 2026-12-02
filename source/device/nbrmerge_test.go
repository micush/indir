package device

import (
	"context"
	"testing"
)

func TestCanonPort(t *testing.T) {
	for a, b := range map[string]string{"Gi1/0/13": "GigabitEthernet1/0/13", "Te1/0/44": "TenGigabitEthernet1/0/44", "Po1": "Port-channel1", "port5": "port5"} {
		if CanonPort(a) != CanonPort(b) {
			t.Errorf("%s %q != %s %q", a, CanonPort(a), b, CanonPort(b))
		}
	}
	if CanonPort("Gi1/0/13") == CanonPort("Gi1/0/15") {
		t.Error("two ports are one")
	}
}

// switch1 as it answered: LLDP has the three access points (all named FortiAP-U421EV) on Gi1/0/13, 15 and 17, and the one on
// Gi1/0/20; CDP has only some of them, on GigabitEthernet1/0/17 and 1/0/20, and swaps which.  The CDP entries on ports LLDP
// covers are left out, so the list is the same whichever CDP keeps; a CDP neighbor on a port LLDP has nothing on stays.
func TestIOSXECDPOnLLDPPortsIsDropped(t *testing.T) {
	d, _ := stub(t, nil, map[string]string{
		"/restconf/data/Cisco-IOS-XE-lldp-oper:lldp-entries/lldp-entry": `{"Cisco-IOS-XE-lldp-oper:lldp-entry":[
			{"device-id":"FortiAP-U421EV","local-interface":"Gi1/0/20","connecting-interface":"0000.0083.5d62"},
			{"device-id":"FortiAP-U421EV","local-interface":"Gi1/0/13","connecting-interface":"0000.0083.5a90"},
			{"device-id":"FortiAP-U421EV","local-interface":"Gi1/0/15","connecting-interface":"0000.0083.5ac0"},
			{"device-id":"FortiAP-U421EV","local-interface":"Gi1/0/17","connecting-interface":"0000.0083.55b0"}]}`,
		"/restconf/data/Cisco-IOS-XE-cdp-oper:cdp-neighbor-details/cdp-neighbor-detail": `{"Cisco-IOS-XE-cdp-oper:cdp-neighbor-detail":[
			{"device-id":2041,"device-name":"FortiAP-U421EV","local-intf-name":"GigabitEthernet1/0/17","port-id":"eth1","platform-name":"FortiAP-U421EV"},
			{"device-id":6124,"device-name":"FortiAP-U421EV","local-intf-name":"GigabitEthernet1/0/20","port-id":"eth0","platform-name":"FortiAP-U421EV"},
			{"device-id":8165,"device-name":"gofer","local-intf-name":"TenGigabitEthernet1/0/44","port-id":"eth0","platform-name":"Liras"}]}`,
	})
	d.Platform = "iosxe"
	drv := open(t, d, Credential{Username: "u", Password: "p"})
	ns, err := drv.Neighbors(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var lldp, cdp int
	for _, n := range ns {
		switch n.Protocol {
		case "lldp":
			lldp++
		case "cdp":
			cdp++
			if n.RemoteName != "gofer" {
				t.Errorf("a CDP neighbor on a port LLDP has: %+v", n)
			}
		}
	}
	if lldp != 4 || cdp != 1 {
		t.Fatalf("%d LLDP, %d CDP: %+v", lldp, cdp, ns)
	}
}
