package nms

import (
	"testing"

	"indir/device"
)

func TestReadNoteChanges(t *testing.T) {
	a := &Snapshot{Peers: &device.PeerReport{Unavailable: map[string]string{"bfd": "no monitor", "ospfv3": "not on this device"}}, RoutesErr: "timeout"}
	got := readNoteChanges(nil, a)
	if len(got) != 3 || got[0] != "BFD not read: no monitor" {
		t.Fatalf("%q", got)
	}
	// the same again says nothing; a new reason says it
	if g := readNoteChanges(a, a); len(g) != 0 {
		t.Fatalf("%q", g)
	}
	b := &Snapshot{Peers: a.Peers, RoutesErr: "refused", L2Err: "snmp timeout"}
	g := readNoteChanges(a, b)
	if len(g) != 2 || g[0] != "MAC, ARP and VLAN tables not read: snmp timeout" || g[1] != "routing table not read: refused" {
		t.Fatalf("%q", g)
	}
	if g := readNoteChanges(b, &Snapshot{}); len(g) != 0 {
		t.Fatalf("%q", g)
	}
}
