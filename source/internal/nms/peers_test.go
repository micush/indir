package nms

import (
	"strings"
	"testing"

	"indir/device"
)

func i64(n int64) *int64 { return &n }

func TestPeerChanges(t *testing.T) {
	old := &Snapshot{Device: "r1", At: 1000, PeersAt: 1000, Status: "ok", Peers: &device.PeerReport{Peers: []device.Peer{
		{Protocol: "bgp", Address: "10.0.0.2", State: "established", Up: true, UpS: 5000, RemoteAS: 65002, Prefixes: i64(1000)},
		{Protocol: "bgp", Address: "10.0.0.3", State: "established", Up: true, UpS: 5000, Prefixes: i64(100)},
		{Protocol: "bgp", Address: "10.0.0.4", State: "established", Up: true, UpS: 9000},
		{Protocol: "ospf", Address: "10.1.0.2", State: "full", Up: true},
		{Protocol: "bfd", Address: "10.1.0.2", State: "down"},
		{Protocol: "bgp", Address: "10.0.0.5", State: "established", Up: true},
		{Protocol: "ospf", Address: "10.1.0.9", State: "full", Up: true},
	}}}
	nu := &Snapshot{Device: "r1", At: 1300, PeersAt: 1300, Status: "ok", Peers: &device.PeerReport{Peers: []device.Peer{
		{Protocol: "bgp", Address: "10.0.0.2", State: "active", RemoteAS: 65002},                             // down
		{Protocol: "bgp", Address: "10.0.0.3", State: "established", Up: true, UpS: 5300, Prefixes: i64(10)}, // prefixes fell
		{Protocol: "bgp", Address: "10.0.0.4", State: "established", Up: true, UpS: 60},                      // flapped
		{Protocol: "ospf", Address: "10.1.0.2", State: "full", Up: true},
		{Protocol: "bfd", Address: "10.1.0.2", State: "up", Up: true},          // back
		{Protocol: "bgp", Address: "10.0.0.5", State: "idle", AdminDown: true}, // switched off
		{Protocol: "bgp", Address: "10.0.0.6", State: "connect"},               // new, not up
	}}}
	evs := Changes(old, nu)
	want := map[string]string{
		"10.0.0.2 (AS 65002) is down": "bad", "accepted prefixes fell from 100 to 10": "warn", "10.0.0.4 flapped": "warn",
		"BFD 10.1.0.2 is up again": "ok", "10.0.0.5 switched off": "info", "New BGP 10.0.0.6": "warn", "OSPF 10.1.0.9 is no longer listed": "warn",
	}
	for frag, sev := range want {
		found := false
		for _, e := range evs {
			if strings.Contains(e.Text, frag) {
				found = true
				if e.Severity != sev {
					t.Errorf("%q: severity %s, want %s", e.Text, e.Severity, sev)
				}
			}
		}
		if !found {
			t.Errorf("no event %q in %+v", frag, evs)
		}
	}
	if len(evs) != len(want) {
		t.Errorf("%d events, want %d: %+v", len(evs), len(want), evs)
	}
}

func TestPlacePeers(t *testing.T) {
	rep := &device.PeerReport{Peers: []device.Peer{{Protocol: "ospf", Address: "10.1.0.2"}, {Protocol: "bgp", Address: "192.0.2.9"}, {Protocol: "bfd", Address: "10.1.0.2", Interface: "Et9"}}}
	placePeers(rep, []device.Port{{Interface: device.Interface{Name: "Gi1", Addresses: []string{"10.1.0.1/24", "10.9.9.9/32"}}}, {Interface: device.Interface{Name: "Gi2", Addresses: []string{"10.1.0.1/30"}}}})
	if rep.Peers[0].Interface != "Gi2" || rep.Peers[1].Interface != "" || rep.Peers[2].Interface != "Et9" {
		t.Fatalf("%+v", rep.Peers)
	}
}
