package nms

import (
	"testing"

	"indir/device"
)

// The peers of a protocol whose read got no answer in time stay as they were last known: they have not gone.
func TestKeepLatePeers(t *testing.T) {
	old := &device.PeerReport{Peers: []device.Peer{
		{Protocol: "ospf", Address: "10.0.0.2", Up: true}, {Protocol: "ospf", Address: "10.9.0.2", VRF: "blue", Up: true}, {Protocol: "bgp", Address: "10.0.0.9", Up: true}}}
	rep := device.PeerReport{Unavailable: map[string]string{}}
	keepLatePeers(&rep, old, []device.LatePart{{Protocol: "ospf", VRF: "default"}})
	if len(rep.Peers) != 1 || rep.Peers[0].Address != "10.0.0.2" {
		t.Errorf("peers: %+v", rep.Peers)
	}
	ev := peerChanges(&Snapshot{Peers: &device.PeerReport{Peers: old.Peers[:1]}}, &Snapshot{Peers: &rep})
	if len(ev) != 0 {
		t.Errorf("events: %+v", ev)
	}
	keepLatePeers(&rep, nil, []device.LatePart{{Protocol: "ospf"}}) // a first poll has nothing to keep
}
