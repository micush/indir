package device

import (
	"context"
	"encoding/json"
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
	peerSettle = 0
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
	// asked to shut down, still established afterwards: an error; a neighbor that went down is fine
	still := mk()
	still.peers[0].Up = true
	if _, err := runPeerAdmin(ctx, still, PeerRef{Address: "10.0.0.2"}, true, func(Peer) (string, error) { return "", nil }); err == nil || !strings.Contains(err.Error(), "still established") {
		t.Errorf("a neighbor that stayed up: %v", err)
	}
	// bringing one up does not wait for a session
	if _, err := runPeerAdmin(ctx, &fakePeers{peers: []Peer{{Protocol: "bgp", Address: "10.0.0.2", AdminDown: true}}}, PeerRef{Address: "10.0.0.2"}, false, func(Peer) (string, error) { return "", nil }); err != nil {
		t.Errorf("no shutdown: %v", err)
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
	for _, p := range []string{"panos", "bigip", "snmp"} {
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

func TestJunosBGPConfig(t *testing.T) {
	// the REST API's JSON of the XML: every element a list of objects, an attribute on the element
	js := `{"configuration":[{"protocols":[{"bgp":[{"group":[
	  {"name":[{"data":"EXT"}],"neighbor":[{"name":[{"data":"10.0.0.2"}]},{"name":[{"data":"10.0.0.3"}],"attributes":{"inactive":"inactive"}}]},
	  {"name":[{"data":"V6"}],"neighbor":[{"name":[{"data":"2001:db8::2"}],"attributes":{"inactive":"inactive"}}]}]}]}],
	  "routing-instances":[{"instance":[{"name":[{"data":"red"}],"protocols":[{"bgp":[{"group":[{"name":[{"data":"R"}],"neighbor":[{"name":[{"data":"192.0.2.9"}]}]}]}]}]}]}]}]}`
	var v any
	if err := json.Unmarshal([]byte(js), &v); err != nil {
		t.Fatal(err)
	}
	got := junBGPConfig(v)
	want := []junNbr{{"", "EXT", "10.0.0.2", false}, {"", "EXT", "10.0.0.3", true}, {"", "V6", "2001:db8::2", true}, {"red", "R", "192.0.2.9", false}}
	if len(got) != len(want) {
		t.Fatalf("%+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: %+v want %+v", i, got[i], want[i])
		}
	}
	// the other spelling of an attribute, and a whole inactive group
	var w any
	_ = json.Unmarshal([]byte(`{"configuration":{"protocols":{"bgp":{"group":{"name":"G","@":{"inactive":"inactive"},"neighbor":{"name":"10.1.1.1"}}}}}}`), &w)
	if g := junBGPConfig(w); len(g) != 1 || !g[0].Inactive || g[0].Group != "G" {
		t.Errorf("%+v", g)
	}
	for _, c := range []struct {
		n    junNbr
		down bool
		want string
	}{
		{junNbr{"", "EXT", "10.0.0.2", false}, true, "deactivate protocols bgp group EXT neighbor 10.0.0.2"},
		{junNbr{"red", "R", "192.0.2.9", true}, false, "activate routing-instances red protocols bgp group R neighbor 192.0.2.9"},
		{junNbr{"", "V6", "2001:db8::2", true}, false, "activate protocols bgp group V6 neighbor 2001:db8::2"},
	} {
		if g, err := junPeerLine(c.n, c.down); err != nil || g != c.want {
			t.Errorf("%q %v want %q", g, err, c.want)
		}
	}
	for _, n := range []junNbr{{"", "a b", "10.0.0.2", false}, {"", "G;x", "10.0.0.2", false}, {"r r", "G", "10.0.0.2", false}, {"", "G", "not-an-ip", false}} {
		if _, err := junPeerLine(n, true); err == nil {
			t.Errorf("%+v was accepted", n)
		}
	}
	if !CanPeerAdmin("junos") || CanPeerAdmin("panos") {
		t.Error("platforms")
	}
	var _ PeerAdminer = (*junos)(nil)
}

func TestRunPeerAdminAlways(t *testing.T) {
	peerSettle = 0
	f := &fakePeers{peers: []Peer{{Protocol: "bgp", Address: "10.0.0.2"}}}
	sent := 0
	// a list that cannot say a neighbor is switched off: No shutdown is sent although the list says it is not
	if _, err := runPeerAdminOpt(context.Background(), f, PeerRef{Address: "10.0.0.2"}, false, true, func(Peer) (string, error) { sent++; return "", nil }); err != nil || sent != 1 {
		t.Fatalf("%v %d", err, sent)
	}
	if _, err := runPeerAdmin(context.Background(), f, PeerRef{Address: "10.0.0.2"}, false, func(Peer) (string, error) { sent++; return "", nil }); err != nil || sent != 1 {
		t.Fatalf("a listed neighbor that is up was sent: %v %d", err, sent)
	}
}

func TestFortiNeighborKey(t *testing.T) {
	res := []any{map[string]any{"ip": "192.0.2.1"}, map[string]any{"ip": "FDF5:168:4:0:0:0:0:4"}}
	k, ok := fortiNeighborKey(res, "fdf5:168:4::4")
	if !ok || k != "FDF5:168:4:0:0:0:0:4" {
		t.Fatalf("key %q %v", k, ok)
	}
	if _, ok := fortiNeighborKey(res, "192.0.2.9"); ok {
		t.Fatal("matched a neighbor that is not listed")
	}
	if got := fortiKeyEsc("fdf5:168:4::4"); got != "fdf5%3A168%3A4%3A%3A4" {
		t.Fatalf("esc %q", got)
	}
}
