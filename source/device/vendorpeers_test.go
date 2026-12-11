package device

import (
	"testing"
)

// Every driver that reads routing protocols also lists its neighbors in the common shape, so the Routing tab shows a table
// of sessions for each of them, never the device's own JSON.
func TestEveryRouterListsPeers(t *testing.T) {
	for _, d := range allDrivers {
		if _, ok := d.(Router); !ok {
			continue
		}
		if _, ok := d.(PeerLister); !ok {
			t.Errorf("%T reads routing protocols but does not list its neighbors", d)
		}
	}
}

func peersByKey(t *testing.T, rep PeerReport, want int) map[string]Peer {
	t.Helper()
	if len(rep.Peers) != want {
		t.Fatalf("%d peers, want %d: %+v (unavailable %v)", len(rep.Peers), want, rep.Peers, rep.Unavailable)
	}
	m := map[string]Peer{}
	for _, p := range rep.Peers {
		m[p.Protocol+" "+p.Address] = p
	}
	return m
}

func TestIOSXEPeersFrom(t *testing.T) {
	rep := (&iosxe{}).PeersFrom(Routing{Protocols: map[string]any{
		"bgp": map[string]any{"neighbors": map[string]any{"neighbor": []any{
			map[string]any{"afi-safi": "ipv4-unicast", "vrf-name": "default", "neighbor-id": "10.0.0.1", "as": 65001, "session-state": "fsm-established", "up-time": "1w2d",
				"transport": map[string]any{"local-host": "10.0.0.2"}, "prefix-activity": map[string]any{"received": map[string]any{"current-prefixes": 12}}},
			map[string]any{"afi-safi": "ipv6-unicast", "vrf-name": "default", "neighbor-id": "10.0.0.1", "as": 65001, "session-state": "fsm-established", "up-time": "1w2d",
				"prefix-activity": map[string]any{"received": map[string]any{"current-prefixes": 3}}},
			map[string]any{"vrf-name": "red", "neighbor-id": "10.9.0.1", "as": 65009, "session-state": "fsm-idle"}}}},
		"ospf": map[string]any{"ospf-state": map[string]any{"ospf-instance": []any{map[string]any{"ospf-area": []any{map[string]any{"ospf-interface": []any{
			map[string]any{"name": "GigabitEthernet2", "ospf-neighbor": []any{map[string]any{"neighbor-id": "2.2.2.2", "address": "10.1.1.2", "state": "ospf-nbr-full"}}}}}}}}}},
		"bfd": map[string]any{"sessions": map[string]any{"session": []any{map[string]any{"bfd-nbrs": map[string]any{"ipv4-session": []any{
			map[string]any{"ip": "10.1.1.2", "state": "bfd-state-up"}}}}}}},
	}})
	by := peersByKey(t, rep, 4)
	if p := by["bgp 10.0.0.1"]; !p.Up || p.RemoteAS != 65001 || p.UpS != 9*86400 || p.Prefixes == nil || *p.Prefixes != 15 || p.Local != "10.0.0.2" || p.VRF != "" {
		t.Errorf("bgp %+v", p)
	}
	if p := by["bgp 10.9.0.1"]; p.Up || p.State != "idle" || p.VRF != "red" {
		t.Errorf("idle bgp %+v", p)
	}
	if p := by["ospf 10.1.1.2"]; !p.Up || p.RouterID != "2.2.2.2" || p.Interface != "GigabitEthernet2" {
		t.Errorf("ospf %+v", p)
	}
	if p := by["bfd 10.1.1.2"]; !p.Up {
		t.Errorf("bfd %+v", p)
	}
}

func TestNXOSPeersFrom(t *testing.T) {
	rep := (&nxos{}).PeersFrom(Routing{Protocols: map[string]any{
		"bgp": map[string]any{"TABLE_vrf": map[string]any{"ROW_vrf": []any{map[string]any{"vrf-name-out": "default", "vrf-local-as": 65000,
			"TABLE_af": map[string]any{"ROW_af": map[string]any{"TABLE_saf": map[string]any{"ROW_saf": map[string]any{"TABLE_neighbor": map[string]any{"ROW_neighbor": []any{
				map[string]any{"neighborid": "10.0.0.1", "neighboras": 65001, "state": "Established", "time": "2d03h", "prefixreceived": 7},
				map[string]any{"neighborid": "10.0.0.5", "neighboras": 65005, "state": "Idle", "time": "never"}}}}}}}}}}},
		"ospf": map[string]any{"TABLE_ctx": map[string]any{"ROW_ctx": map[string]any{"cname": "default", "TABLE_nbr": map[string]any{"ROW_nbr": map[string]any{
			"rid": "2.2.2.2", "state": "FULL", "addr": "10.1.1.2", "intf": "Eth1/1", "uptime": "01:02:03"}}}}},
		"bfd": map[string]any{"TABLE_bfdNbr": map[string]any{"ROW_bfdNbr": map[string]any{"dest_ip_addr": "10.1.1.2", "src_ip_addr": "10.1.1.1", "local_state": "Up", "intf": "Eth1/1", "vrf_name": "default"}}},
	}, Unavailable: map[string]string{"ospfv3": "not enabled"}})
	by := peersByKey(t, rep, 4)
	if p := by["bgp 10.0.0.1"]; !p.Up || p.LocalAS != 65000 || p.UpS != 2*86400+3*3600 || *p.Prefixes != 7 {
		t.Errorf("bgp %+v", p)
	}
	if p := by["ospf 10.1.1.2"]; !p.Up || p.UpS != 3723 || p.Interface != "Eth1/1" {
		t.Errorf("ospf %+v", p)
	}
	if p := by["bfd 10.1.1.2"]; !p.Up || p.Local != "10.1.1.1" {
		t.Errorf("bfd %+v", p)
	}
	if rep.Unavailable["ospfv3"] == "" {
		t.Errorf("unavailable %v", rep.Unavailable)
	}
}

func TestPANOSPeersFrom(t *testing.T) {
	rep := (&panos{}).PeersFrom(Routing{Protocols: map[string]any{
		"bgp_peers": map[string]any{"entry": []any{map[string]any{"peer": "isp1", "vr": "default", "peer-address": "203.0.113.1:179", "local-address": "203.0.113.2:52011",
			"remote-as": "64500", "status": "Established", "status-duration": "86400", "peer-router-id": "203.0.113.1",
			"prefix-counter": map[string]any{"entry": []any{map[string]any{"afi-safi": "bgpAfiIpv4-unicast", "incoming-accepted": "800"}}}}}},
		"ospf_neighbors": map[string]any{"entry": []any{map[string]any{"virtual-router": "default", "neighbor-address": "10.1.1.2", "neighbor-router-id": "2.2.2.2", "status": "full"}}},
		// the sessions as a firewall lists them (the columns of its BFD table): one IPv4 up, one IPv6 down
		"bfd": map[string]any{"entry": []any{
			map[string]any{"session-id": "1", "interface": "ethernet1/1", "local-ip-address": "203.0.113.2", "neighbor-ip-address": "203.0.113.1", "state-local": "up", "discriminator-local": "0x592d0001"},
			map[string]any{"session-id": "5", "interface": "ethernet1/1", "local-ip-address": "2620:ad:8081:f8ff:10:129:5:254", "neighbor-ip-address": "2620:ad:8081:f8ff:10:129:5:250", "state-local": "down"}}},
	}})
	by := peersByKey(t, rep, 4)
	if p := by["bfd 203.0.113.1"]; !p.Up || p.Interface != "ethernet1/1" || p.Local != "203.0.113.2" {
		t.Errorf("bfd v4 %+v", p)
	}
	if p := by["bfd 2620:ad:8081:f8ff:10:129:5:250"]; p.Up || p.State != "down" {
		t.Errorf("bfd v6 %+v", p)
	}
	if p := by["bgp 203.0.113.1"]; !p.Up || p.Local != "203.0.113.2" || p.RemoteAS != 64500 || p.UpS != 86400 || *p.Prefixes != 800 {
		t.Errorf("bgp %+v", p)
	}
	if p := by["ospf 10.1.1.2"]; !p.Up {
		t.Errorf("ospf %+v", p)
	}
}

func TestAOSCXPeersFrom(t *testing.T) {
	rep := (&aoscx{}).PeersFrom(Routing{Protocols: map[string]any{
		"bgp_routers_default": map[string]any{"65000": map[string]any{"bgp_neighbors": map[string]any{
			"10.0.0.1": map[string]any{"remote_as": 65001, "shutdown": false, "status": map[string]any{"bgp_peer_state": "Established", "bgp_peer_uptime": 3600}},
			"10.0.0.9": map[string]any{"remote_as": 65009, "shutdown": true, "status": map[string]any{"bgp_peer_state": "Idle"}},
			"spine-RR": map[string]any{"is_peer_group": true, "remote_as": 4212924712, "status": map[string]any{"bgp_peer_state": "Idle"}}}}},
		"ospf_routers_default": map[string]any{"1": map[string]any{"areas": map[string]any{"0.0.0.0": map[string]any{"ospf_interfaces": map[string]any{
			"1/1/1": map[string]any{"ospf_neighbors": map[string]any{"2.2.2.2": map[string]any{"nbr_router_id": "2.2.2.2", "nbr_if_addr": "10.1.1.2", "nfsm_state": "full"}}}}}}}},
	}})
	by := peersByKey(t, rep, 3)
	if p := by["bgp 10.0.0.1"]; !p.Up || p.UpS != 3600 {
		t.Errorf("bgp %+v", p)
	}
	if p := by["bgp 10.0.0.9"]; !p.AdminDown || p.Up {
		t.Errorf("shut bgp %+v", p)
	}
	if p := by["ospf 10.1.1.2"]; !p.Up || p.Interface != "1/1/1" {
		t.Errorf("ospf %+v", p)
	}
}

func TestFRRPeers(t *testing.T) {
	rep := frrPeers(map[string]string{
		"bgp": `{"default":{"ipv4Unicast":{"as":65000,"peers":{"10.0.0.1":{"remoteAs":65001,"state":"Established","peerUptimeMsec":60000,"pfxRcd":4}}},
		         "ipv6Unicast":{"as":65000,"peers":{"10.0.0.1":{"remoteAs":65001,"state":"Established","peerUptimeMsec":60000,"pfxRcd":2}}}}}`,
		"ospf":  `{"neighbors":{"2.2.2.2":[{"nbrState":"Full/DR","ifaceAddress":"10.1.1.2","ifaceName":"eth1:10.1.1.1","upTimeInMsec":5000}]}}`,
		"ospf6": `{}`,
		"bfd":   `[{"peer":"10.1.1.2","local":"10.1.1.1","vrf":"default","interface":"eth1","status":"up","uptime":30}]`,
	})
	by := peersByKey(t, rep, 3)
	if p := by["bgp 10.0.0.1"]; !p.Up || p.UpS != 60 || *p.Prefixes != 6 || p.LocalAS != 65000 {
		t.Errorf("bgp %+v", p)
	}
	if p := by["ospf 10.1.1.2"]; !p.Up || p.Interface != "eth1" || p.RouterID != "2.2.2.2" {
		t.Errorf("ospf %+v", p)
	}
	if rep := frrPeers(map[string]string{"nofrr": ""}); len(rep.Peers) != 0 || rep.Unavailable["bgp"] == "" {
		t.Errorf("no FRR: %+v", rep)
	}
}

func TestWindowsPeers(t *testing.T) {
	rep, err := winPeers(`{"name":"isp","local":"10.0.0.2","peer":"10.0.0.1","las":65000,"ras":65001,"state":"Connected","rd":""}`)
	if err != nil {
		t.Fatal(err)
	}
	if p := peersByKey(t, rep, 1)["bgp 10.0.0.1"]; !p.Up || p.RemoteAS != 65001 {
		t.Errorf("bgp %+v", p)
	}
	if rep, _ := winPeers("null"); rep.Unavailable["bgp"] == "" {
		t.Errorf("no RRAS: %+v", rep)
	}
}

func TestAgeSecs(t *testing.T) {
	for in, want := range map[string]int64{"1w2d": 9 * 86400, "2d03h": 2*86400 + 3*3600, "01:02:03": 3723, "1d02:00:00": 93600, "12345": 12345, "never": 0, "4h5m6s": 14706, "1y2w": 365*86400 + 14*86400} {
		if got := ageSecs(in); got != want {
			t.Errorf("ageSecs(%q) = %d, want %d", in, got, want)
		}
	}
	for in, want := range map[string]string{"10.0.0.1:179": "10.0.0.1", "[2001:db8::1]:179": "2001:db8::1", "10.0.0.1+179": "10.0.0.1", "2001:db8::1": "2001:db8::1", "2620:ad:8081:8080:208:67:128:41:179": "2620:ad:8081:8080:208:67:128:41", "2620:ad:8081:8080:208:67:128:52:37279": "2620:ad:8081:8080:208:67:128:52", "2001:db8::1:179": "2001:db8::1:179", "fe80::1": "fe80::1"} {
		if got := hostOnly(in); got != want {
			t.Errorf("hostOnly(%q) = %q", in, got)
		}
	}
}

// The shape of a Catalyst 9300 on IOS-XE 17.18 (Cisco-IOS-XE-bfd-oper:bfd-state): the sessions are bfd-nbrs/bfd-nbr, and the same
// sessions are also listed under bfd-if/bfd-peer/peer (rem-addr, sess-state), which must not make a second row.
func TestIOSXEPeersBFD17(t *testing.T) {
	x := &iosxe{}
	rep := x.PeersFrom(Routing{Protocols: map[string]any{
		"bgp": map[string]any{"bgp-state-data": map[string]any{"neighbors": map[string]any{"neighbor": []any{
			map[string]any{"afi-safi": "ipv4-unicast", "vrf-name": "default", "neighbor-id": "192.0.2.3", "as": 65001, "session-state": "fsm-established"},
			map[string]any{"afi-safi": "ipv6-unicast", "vrf-name": "default", "neighbor-id": "2001:db8::3", "as": 65001, "session-state": "fsm-established"}}}}},
		"bfd": map[string]any{"bfd-state": map[string]any{
			"bfd-if": []any{map[string]any{"if-name": "Gi1/0/26", "bfd-peer": []any{map[string]any{"peer": map[string]any{"rem-addr": "192.0.2.3", "sess-state": "up"}}}}},
			"sessions": map[string]any{"session": []any{
				map[string]any{"type": "ipv4", "bfd-nbrs": map[string]any{"bfd-nbr": []any{map[string]any{"ip": "192.0.2.3", "interface": "GigabitEthernet1/0/26", "state": "up", "remote-state": "remote-up"}}}},
				map[string]any{"type": "ipv6", "bfd-nbrs": map[string]any{"bfd-nbr": []any{map[string]any{"ip": "2001:db8::3", "interface": "GigabitEthernet1/0/26", "state": "down"}}}}}}}}}})
	by := peersByKey(t, rep, 4)
	if p := by["bfd 192.0.2.3"]; !p.Up || p.Interface != "GigabitEthernet1/0/26" {
		t.Errorf("bfd v4 %+v", p)
	}
	if p := by["bfd 2001:db8::3"]; p.Up || p.State != "down" {
		t.Errorf("bfd v6 %+v", p)
	}
}
