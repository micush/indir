package device

import (
	"context"
	"testing"
	"time"
)

func TestEOSRoutingPeers(t *testing.T) {
	up := float64(time.Now().Unix() - 600)
	d, _ := eosStub(t, map[string]any{
		"show ip bgp summary vrf all": J{"vrfs": J{
			"default": J{"asn": "65000", "peers": J{
				"10.0.0.2": J{"peerState": "Established", "asn": "65002", "prefixAccepted": 12.0, "upDownTime": up},
				"10.0.0.3": J{"peerState": "Idle", "asn": "4259905537", "idleReason": "AdminShutdown"},
			}},
			"blue": J{"asn": "65000.1", "peers": J{"10.9.0.2": J{"peerState": "Active", "asn": 65009.0}}},
		}},
		"show ip ospf neighbor vrf all": J{"vrfs": J{"default": J{"instList": J{"1": J{"ospfNeighborEntries": []any{
			J{"routerId": "10.255.0.9", "interfaceAddress": "10.1.0.2", "interfaceName": "Ethernet1", "adjacencyState": "full"}}}}}}},
		"show bfd peers": J{"vrfs": J{"default": J{"ipv4Neighbors": J{"10.1.0.2": J{"peerStats": J{"Ethernet1": J{"status": "down"}}}}}}},
	}, nil)
	drv, err := Open(d, Credential{Name: "x", Username: "admin", Password: "s3cret"})
	if err != nil {
		t.Fatal(err)
	}
	defer drv.Close(context.Background())
	rep, err := drv.(PeerLister).RoutingPeers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if b := peerBy(rep, "bgp", "10.0.0.2"); b == nil || !b.Up || b.RemoteAS != 65002 || b.LocalAS != 65000 || b.Prefixes == nil || *b.Prefixes != 12 || b.UpS < 590 || b.UpS > 700 {
		t.Errorf("bgp: %+v", b)
	}
	if b := peerBy(rep, "bgp", "10.0.0.3"); b == nil || b.Up || !b.AdminDown || b.RemoteAS != 4259905537 {
		t.Errorf("bgp off: %+v", b)
	}
	if b := peerBy(rep, "bgp", "10.9.0.2"); b == nil || b.VRF != "blue" || b.LocalAS != 65000<<16|1 || b.RemoteAS != 65009 {
		t.Errorf("bgp vrf: %+v", b)
	}
	if o := peerBy(rep, "ospf", "10.1.0.2"); o == nil || !o.Up || o.Interface != "Ethernet1" {
		t.Errorf("ospf: %+v", o)
	}
	if f := peerBy(rep, "bfd", "10.1.0.2"); f == nil || f.Up || f.Interface != "Ethernet1" {
		t.Errorf("bfd: %+v", f)
	}
	if rep.Unavailable["some"] == "" { // the IPv6 commands are not in the stub
		t.Errorf("unavailable: %v", rep.Unavailable)
	}
}
