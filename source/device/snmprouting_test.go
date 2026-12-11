package device

import (
	"context"
	"sort"
	"testing"
	"time"
)

func peersOf(t *testing.T, extra ...snmpVar) PeerReport {
	t.Helper()
	m := append(iosMIB(), extra...)
	sort.Slice(m, func(i, j int) bool { return oidLess(m[i].OID, m[j].OID) })
	a := &testAgent{mib: m, comm: "ro-comm-7q2x"}
	drv, err := Open(iosDevice(startAgent(t, a)), Credential{Name: "x", Token: "ro-comm-7q2x"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { drv.Close(context.Background()) })
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	rep, err := drv.(PeerLister).RoutingPeers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

func peerBy(rep PeerReport, proto, addr string) *Peer {
	for i := range rep.Peers {
		if rep.Peers[i].Protocol == proto && rep.Peers[i].Address == addr {
			return &rep.Peers[i]
		}
	}
	return nil
}

// The standard MIBs: two BGP peers (one up, one switched off), an OSPF neighbor in full, an OSPFv3 neighbor on an interface,
// and a BFD session that is down.
func TestSNMPPeersStandard(t *testing.T) {
	rep := peersOf(t,
		vInt(oBgpLocalAs, 65000),
		vIP(oBgpPeerID+".10.0.0.2", "10.255.0.2"), vInt(oBgpPeerState+".10.0.0.2", 6), vInt(oBgpPeerAdmin+".10.0.0.2", 2),
		vIP(oBgpPeerLocal+".10.0.0.2", "10.0.0.1"), vInt(oBgpPeerAS+".10.0.0.2", 65002), vGauge(oBgpPeerEstT+".10.0.0.2", 3600),
		vInt(oBgpPeerState+".10.0.0.3", 1), vInt(oBgpPeerAdmin+".10.0.0.3", 1), vInt(oBgpPeerAS+".10.0.0.3", 65003),
		vIP(oOspfNbrRtrID+".10.1.0.2.0", "10.255.0.9"), vInt(oOspfNbrState+".10.1.0.2.0", 8),
		vBytes(oOspf3NbrAddr+".1.0.167772417", []byte{0xfe, 0x80, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 2}), vInt(oOspf3NbrState+".1.0.167772417", 3),
		vInt(oBfdState+".7", 2), vInt(oBfdAdmin+".7", 1), vInt(oBfdIf+".7", 2), vBytes(oBfdSrc+".7", []byte{10, 1, 0, 1}), vBytes(oBfdDst+".7", []byte{10, 1, 0, 2}),
	)
	if rep.Unavailable != nil {
		t.Errorf("unavailable: %v", rep.Unavailable)
	}
	up := peerBy(rep, "bgp", "10.0.0.2")
	if up == nil || !up.Up || up.State != "established" || up.RemoteAS != 65002 || up.LocalAS != 65000 || up.UpS != 3600 || up.RouterID != "10.255.0.2" || up.Local != "10.0.0.1" {
		t.Errorf("bgp up: %+v", up)
	}
	if off := peerBy(rep, "bgp", "10.0.0.3"); off == nil || off.Up || !off.AdminDown || off.State != "idle" {
		t.Errorf("bgp off: %+v", off)
	}
	if o := peerBy(rep, "ospf", "10.1.0.2"); o == nil || !o.Up || o.State != "full" || o.RouterID != "10.255.0.9" {
		t.Errorf("ospf: %+v", o)
	}
	if o := peerBy(rep, "ospfv3", "fe80::2"); o == nil || o.Up || o.State != "init" || o.RouterID != "10.0.1.1" || o.Interface == "" {
		t.Errorf("ospfv3: %+v", o)
	}
	if b := peerBy(rep, "bfd", "10.1.0.2"); b == nil || b.Up || b.AdminDown || b.State != "down" || b.Local != "10.1.0.1" || b.Interface == "" {
		t.Errorf("bfd: %+v", b)
	}
}

// Cisco's table (an IPv6 peer, prefixes over two address families) wins over the standard one; Juniper's names its instance.
func TestSNMPPeersVendor(t *testing.T) {
	v6 := ".2.16.32.1.13.184.0.0.0.0.0.0.0.0.0.0.0.2" // 2001:db8::2
	rep := peersOf(t,
		vInt(oBgpPeerState+".10.0.0.2", 6), // the standard table, which is ignored when Cisco's answers
		vInt(oCbgp2State+v6, 6), vInt(oCbgp2Admin+v6, 2), vGauge(oCbgp2AS+v6, 65010), vGauge(oCbgp2LocalAS+v6, 65000), vGauge(oCbgp2EstT+v6, 120),
		vGauge(oCbgp2Pfx+v6+".2.1", 100), vGauge(oCbgp2Pfx+v6+".2.2", 5),
	)
	if len(rep.Peers) != 1 {
		t.Fatalf("peers: %+v", rep.Peers)
	}
	p := rep.Peers[0]
	if p.Address != "2001:db8::2" || !p.Up || p.RemoteAS != 65010 || p.Prefixes == nil || *p.Prefixes != 105 || p.UpS != 120 {
		t.Errorf("cisco v6: %+v", p)
	}
	if rep.Unavailable["ospf"] == "" || rep.Unavailable["bfd"] == "" {
		t.Errorf("unavailable: %v", rep.Unavailable)
	}

	k := ".5.1.4.10.0.0.1.1.4.10.0.0.9" // instance 5, local 10.0.0.1, remote 10.0.0.9
	rep = peersOf(t,
		vInt(oJbgpState+k, 3), vInt(oJbgpStatus+k, 2), vGauge(oJbgpAS+k, 65020), vGauge(oJbgpIndex+k, 42), vGauge(oJbgpPfxAcc+".42.1.1", 7),
		vInt(oJbfdState+".1", 4), vBytes(oJbfdAddr+".1", []byte{10, 0, 0, 9}), vInt(oJbfdIf+".1", 1),
	)
	p2 := peerBy(rep, "bgp", "10.0.0.9")
	if p2 == nil || p2.Up || p2.State != "active" || p2.Local != "10.0.0.1" || p2.VRF != "instance 5" || p2.Prefixes == nil || *p2.Prefixes != 7 {
		t.Errorf("juniper bgp: %+v", p2)
	}
	if b := peerBy(rep, "bfd", "10.0.0.9"); b == nil || !b.Up || b.Interface == "" {
		t.Errorf("juniper bfd: %+v", b)
	}
	// a Cisco IOS agent: CISCO-IETF-BFD-MIB only (the standard table is absent)
	bg := func(n byte) []snmpVar {
		return []snmpVar{vInt(oJbgpState+".5.1.4.10.0.0.1.1.4.10.0.0."+string('0'+n), 6)}
	}
	// an ISR's table: the same sessions twice, under two index ranges, with the same discriminators
	twiceRows := []snmpVar{}
	for _, ix := range []string{".327692", ".327695", ".983052", ".983055"} {
		d := int64(12)
		if ix == ".327695" || ix == ".983055" {
			d = 15
		}
		twiceRows = append(twiceRows, vInt(oCbfdState+ix, 4), vBytes(oCbfdAddr+ix, []byte{10, 0, 0, 1}), vGauge(oCbfdDisc+ix, d))
	}
	rep = peersOf(t, append(append(bg(5), bg(7)...), twiceRows...)...)
	if peerBy(rep, "bfd", "10.0.0.5") == nil || peerBy(rep, "bfd", "10.0.0.7") == nil {
		t.Errorf("sessions listed twice: %+v", rep.Peers)
	}
	n := 0
	for _, p := range rep.Peers {
		if p.Protocol == "bfd" {
			n++
		}
	}
	if n != 2 {
		t.Errorf("sessions listed twice: %d bfd entries, want 2", n)
	}
	// two neighbors over one local address and two sessions in one state (the sessions cannot be told apart): each neighbor has one
	rep = peersOf(t, append(bg(5), append(bg(7), vInt(oCbfdState+".1", 4), vBytes(oCbfdAddr+".1", []byte{10, 0, 0, 1}), vInt(oCbfdState+".2", 4), vBytes(oCbfdAddr+".2", []byte{10, 0, 0, 1}))...)...)
	if peerBy(rep, "bfd", "10.0.0.5") == nil || peerBy(rep, "bfd", "10.0.0.7") == nil {
		t.Errorf("two neighbors, two sessions in one state: %+v", rep.Peers)
	}
	// ... in different states: not guessed
	rep = peersOf(t, append(bg(5), append(bg(7), vInt(oCbfdState+".1", 4), vBytes(oCbfdAddr+".1", []byte{10, 0, 0, 1}), vInt(oCbfdState+".2", 2), vBytes(oCbfdAddr+".2", []byte{10, 0, 0, 1}))...)...)
	if peerBy(rep, "bfd", "10.0.0.5") != nil || peerBy(rep, "bfd", "10.0.0.7") != nil {
		t.Errorf("mixed states were guessed: %+v", rep.Peers)
	}
	rep = peersOf(t,
		vInt(oCbfdState+".1", 4), vBytes(oCbfdAddr+".1", []byte{10, 0, 0, 5}), vInt(oCbfdIf+".1", 2),
		vInt(oCbfdState+".2", 2), vBytes(oCbfdAddr+".2", []byte{10, 0, 0, 6}), vInt(oCbfdIf+".2", 2),
	)
	// the same agent with a BGP session over the BFD session's local address: its neighbor is the BFD neighbor
	rep = peersOf(t,
		vInt(oJbgpState+".5.1.4.10.0.0.1.1.4.10.0.0.5", 6), vInt(oCbfdState+".1", 4), vBytes(oCbfdAddr+".1", []byte{10, 0, 0, 1}), vInt(oCbfdIf+".1", 2),
	)
	if b := peerBy(rep, "bfd", "10.0.0.5"); b == nil || b.Local != "10.0.0.1" {
		t.Errorf("cisco bfd neighbor from the routing session: %+v", rep.Peers)
	}
	rep = peersOf(t,
		vInt(oCbfdState+".1", 4), vBytes(oCbfdAddr+".1", []byte{10, 0, 0, 5}), vInt(oCbfdIf+".1", 2),
		vInt(oCbfdState+".2", 2), vBytes(oCbfdAddr+".2", []byte{10, 0, 0, 6}), vInt(oCbfdIf+".2", 2),
	)
	if b := peerBy(rep, "bfd", "?"); b == nil || !b.Up || b.State != "up" || b.Interface == "" || b.Local != "10.0.0.5" {
		t.Errorf("cisco bfd up: %+v", b)
	}
	if n := 0; true {
		for _, p := range rep.Peers {
			if p.Protocol == "bfd" && p.Local == "10.0.0.6" && !p.Up && p.State == "down" {
				n++
			}
		}
		if n != 1 {
			t.Errorf("cisco bfd down: %+v", rep.Peers)
		}
	} else if b := peerBy(rep, "bfd", "10.0.0.6"); b == nil {
		t.Errorf("cisco bfd down: %+v", b)
	}
	if rep.Unavailable["bfd"] != "" {
		t.Errorf("bfd was found: %v", rep.Unavailable)
	}
}

func TestInetIndex(t *testing.T) {
	typ, a, rest := inetIndex([]string{"1", "4", "192", "0", "2", "1", "7"})
	if typ != 1 || a != "192.0.2.1" || len(rest) != 1 || rest[0] != "7" {
		t.Fatal(typ, a, rest)
	}
	if _, a, _ := inetIndex([]string{"4", "8", "10", "0", "0", "1", "0", "0", "0", "3"}); a != "10.0.0.1" {
		t.Fatal(a)
	}
}
