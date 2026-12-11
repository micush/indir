package device

import (
	"context"
	"testing"
)

// A FortiGate lists its BGP and OSPF neighbors in the common shape, so the Routing tab shows them in the neighbors table
// (with their state) rather than as the monitor's JSON.  The BGP rows are what FortiOS 7.6 answered on a real FG200E.
func TestFortiOSRoutingPeers(t *testing.T) {
	d, _ := countingStub(t, "fortios", map[string]any{
		"/api/v2/monitor/router/bgp/neighbors": map[string]any{"results": []any{
			map[string]any{"admin_status": true, "local_ip": "192.168.0.7", "neighbor_ip": "192.168.0.6", "remote_as": 4216825503, "state": "Established", "type": "ipv4"},
			map[string]any{"admin_status": false, "local_ip": "192.168.0.9", "neighbor_ip": "192.168.0.8", "remote_as": 65001, "state": "Idle", "type": "ipv4"}}},
		"/api/v2/monitor/router/ospf/neighbors": map[string]any{"results": []any{
			map[string]any{"neighbor_ip": "10.1.1.2", "router_id": "2.2.2.2", "state": "Full", "interface": "port2"}}},
		// neighbors6 and ospf6 answer 404: no IPv6 BGP, no OSPFv3
		// BFD is only in the configuration (the REST API has no session monitor): on for the first BGP neighbor and for port2 of OSPF
		"/api/v2/cmdb/router/bgp": map[string]any{"results": map[string]any{"neighbor": []any{
			map[string]any{"ip": "192.168.0.6", "bfd": "enable"}, map[string]any{"ip": "192.168.0.8", "bfd": "disable"}}}},
		"/api/v2/cmdb/router/ospf": map[string]any{"results": map[string]any{"bfd": "disable", "ospf-interface": []any{
			map[string]any{"name": "a", "interface": "port2", "bfd": "enable"}}}},
	})
	drv, err := Open(d, Credential{Token: "t"})
	if err != nil {
		t.Fatal(err)
	}
	rep, err := drv.(PeerLister).RoutingPeers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Peers) != 3 {
		t.Fatalf("peers %+v", rep.Peers)
	}
	by := map[string]Peer{}
	for _, p := range rep.Peers {
		by[p.Address] = p
	}
	if p := by["192.168.0.6"]; p.Protocol != "bgp" || !p.Up || p.RemoteAS != 4216825503 || p.Local != "192.168.0.7" || p.State != "established" {
		t.Errorf("established peer %+v", p)
	}
	if p := by["192.168.0.8"]; p.Up || !p.AdminDown {
		t.Errorf("switched-off peer %+v", p)
	}
	if p := by["10.1.1.2"]; p.Protocol != "ospf" || !p.Up || p.RouterID != "2.2.2.2" || p.Interface != "port2" {
		t.Errorf("ospf neighbor %+v", p)
	}
	if by["192.168.0.6"].BFD != "enabled" || by["192.168.0.8"].BFD != "" || by["10.1.1.2"].BFD != "enabled" {
		t.Errorf("bfd from the configuration: %+v %+v %+v", by["192.168.0.6"], by["192.168.0.8"], by["10.1.1.2"])
	}
	for _, p := range rep.Peers {
		if p.Protocol == "bfd" {
			t.Errorf("a configured BFD is not a session: %+v", p)
		}
	}
	if _, ok := rep.Unavailable["bgp"]; ok {
		t.Errorf("bgp named unavailable though its IPv4 half answered: %v", rep.Unavailable)
	}
	if _, ok := rep.Unavailable["ospfv3"]; !ok {
		t.Errorf("ospfv3 not named unavailable: %v", rep.Unavailable)
	}
}

func TestOSPFUp(t *testing.T) {
	for st, want := range map[string]bool{"Full": true, "full/dr": true, "2-Way": true, "2way/drother": true, "Init": false, "ExStart": false, "down": false} {
		if ospfUp(st) != want {
			t.Errorf("ospfUp(%q) = %v", st, !want)
		}
	}
}
