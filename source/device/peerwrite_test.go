package device

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakePeers struct {
	peers  []Peer
	err    error
	sticky bool // the device keeps listing the old state
}

func (f *fakePeers) RoutingPeers(context.Context) (PeerReport, error) {
	return PeerReport{Peers: append([]Peer(nil), f.peers...)}, f.err
}

func TestRunPeerAdmin(t *testing.T) {
	ctx := context.Background()
	mk := func() *fakePeers {
		return &fakePeers{peers: []Peer{
			{Protocol: "bgp", Address: "10.0.0.2", VRF: "", LocalAS: 65001},
			{Protocol: "bgp", Address: "10.0.0.2", VRF: "red", LocalAS: 65001},
			{Protocol: "bgp", Address: "2001:db8::2", VRF: "default", LocalAS: 65001, AdminDown: true},
			{Protocol: "ospf", Address: "10.9.9.9"},
		}}
	}
	// shut down the default-VRF neighbor: the one listed with no VRF, not the one in red
	f := mk()
	var sent []Peer
	res, err := runPeerAdmin(ctx, f, PeerRef{Address: "10.0.0.2", VRF: "default"}, true, func(p Peer) (string, error) {
		sent = append(sent, p)
		for i := range f.peers {
			if f.peers[i].Address == p.Address && f.peers[i].VRF == p.VRF {
				f.peers[i].AdminDown = true
			}
		}
		return "", nil
	})
	if err != nil || res.Unchanged || !res.After || res.Before || res.Note != "" || len(sent) != 1 || sent[0].VRF != "" {
		t.Fatalf("shutdown: %+v %v %+v", res, err, sent)
	}
	// the VRF one
	sent = nil
	if _, err := runPeerAdmin(ctx, mk(), PeerRef{Address: "10.0.0.2", VRF: "red"}, true, func(p Peer) (string, error) { sent = append(sent, p); return "", nil }); err != nil || len(sent) != 1 || sent[0].VRF != "red" {
		t.Fatalf("red: %v %+v", err, sent)
	}
	// already as asked: nothing is sent (an IPv6 address in another spelling is the same neighbor)
	sent = nil
	res, err = runPeerAdmin(ctx, mk(), PeerRef{Address: "2001:0db8:0:0:0:0:0:2"}, true, func(p Peer) (string, error) { sent = append(sent, p); return "", nil })
	if err != nil || !res.Unchanged || len(sent) != 0 {
		t.Fatalf("unchanged: %+v %v %v", res, err, sent)
	}
	// not listed, an OSPF neighbor, a bad address, a bad VRF
	for _, r := range []PeerRef{{Address: "10.1.1.1"}, {Address: "10.9.9.9"}, {Address: "10.0.0.2", VRF: "blue"}, {Address: "x; reload"}, {Address: "10.0.0.2", VRF: "a b;c"}} {
		if _, err := runPeerAdmin(ctx, mk(), r, true, func(Peer) (string, error) { t.Errorf("sent for %+v", r); return "", nil }); err == nil {
			t.Errorf("%+v was accepted", r)
		}
	}
	// the send fails
	if _, err := runPeerAdmin(ctx, mk(), PeerRef{Address: "10.0.0.2"}, true, func(Peer) (string, error) { return "", errors.New("refused") }); err == nil || err.Error() != "refused" {
		t.Errorf("send error: %v", err)
	}
	// the device does not list the new state yet: a note, not an error
	res, err = runPeerAdmin(ctx, mk(), PeerRef{Address: "10.0.0.2"}, true, func(Peer) (string, error) { return "kept", nil })
	if err != nil || !strings.Contains(res.Note, "kept") || !strings.Contains(res.Note, "yet") {
		t.Errorf("not yet: %+v %v", res, err)
	}
	// the listing fails
	if _, err := runPeerAdmin(ctx, &fakePeers{err: errors.New("down")}, PeerRef{Address: "10.0.0.2"}, true, nil); err == nil {
		t.Error("a failed listing was accepted")
	}
}

func TestPeerAdminLines(t *testing.T) {
	eq := func(got, want []string) {
		t.Helper()
		if strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("got %q want %q", got, want)
		}
	}
	eq(eosPeerLines("65001", "", "10.0.0.2", true), []string{"router bgp 65001", "neighbor 10.0.0.2 shutdown"})
	eq(eosPeerLines("65001", "red", "10.0.0.2", false), []string{"router bgp 65001", "vrf red", "no neighbor 10.0.0.2 shutdown"})
	eq(nxosPeerLines("65001", "", "10.0.0.2", true), []string{"router bgp 65001", "neighbor 10.0.0.2", "shutdown"})
	eq(nxosPeerLines("65001", "red", "2001:db8::2", false), []string{"router bgp 65001", "vrf red", "neighbor 2001:db8::2", "no shutdown"})
	if g := frrPeerLine("65001", "red", "10.0.0.2", false); g != "vtysh -c 'configure terminal' -c 'router bgp 65001 vrf red' -c 'no neighbor 10.0.0.2 shutdown'" {
		t.Errorf("frr: %s", g)
	}
	if _, err := asText(0); err == nil {
		t.Error("AS 0")
	}
	for _, p := range []string{"aoscx", "eos", "fortios", "iosxe", "linux", "nxos"} {
		if !CanPeerAdmin(p) {
			t.Errorf("%s", p)
		}
	}
	for _, p := range []string{"junos", "panos", "bigip", "snmp"} {
		if CanPeerAdmin(p) {
			t.Errorf("%s is offered", p)
		}
	}
}

// Every driver that is offered answers SetPeerAdmin.
func TestPeerAdminersAreDrivers(t *testing.T) {
	var _ PeerAdminer = (*eos)(nil)
	var _ PeerAdminer = (*nxos)(nil)
	var _ PeerAdminer = (*linux)(nil)
	var _ PeerAdminer = (*iosxe)(nil)
	var _ PeerAdminer = (*aoscx)(nil)
	var _ PeerAdminer = (*fortios)(nil)
}
