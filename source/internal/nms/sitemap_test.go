package nms

import (
	"strings"
	"testing"

	"indir/device"
)

// Three places.  dub1 and sof1 speak BGP over an address each has alone; par1 and sof1 are cabled; two places use the same private subnet.
func siteFixture() ([]MapDevice, map[string]MapData) {
	devs := []MapDevice{{Name: "dub1", Platform: "nxos", Gateways: []int{10}}, {Name: "dub2", Platform: "nxos", Gateways: []int{10}},
		{Name: "sof1", Platform: "nxos", Gateways: []int{20}}, {Name: "par1", Platform: "nxos", Gateways: []int{5}}, {Name: "lost1", Platform: "nxos"}}
	ifs := func(l ...string) (out []MapIf) {
		for i, a := range l {
			out = append(out, MapIf{Name: "Eth1/" + string(rune('1'+i)), Addresses: []string{a}})
		}
		return
	}
	bgp := func(addr string, up bool) device.Peer { return device.Peer{Protocol: "bgp", Address: addr, Up: up} }
	data := map[string]MapData{
		"dub1": {Device: "dub1", Ifs: ifs("10.0.1.1/31", "192.168.1.1/24"), Peers: []device.Peer{bgp("10.0.1.0", true), bgp("10.0.9.2", true), bgp("192.168.1.9", true)}},
		"dub2": {Device: "dub2", Ifs: ifs("10.0.9.2/24"), Peers: []device.Peer{bgp("10.0.1.1", true)}},
		"sof1": {Device: "sof1", Ifs: ifs("10.0.1.0/31", "192.168.1.9/24"), Peers: []device.Peer{bgp("10.0.1.1", true), {Protocol: "ospf", Address: "10.0.1.1", AdminDown: true}},
			Neighbors: []device.Neighbor{{LocalPort: "Eth1/7", RemoteName: "par1", RemotePort: "Eth1/8", Protocol: "lldp"}}},
		"par1":  {Device: "par1", Ifs: ifs("192.168.1.9/24", "10.0.3.1/24")},
		"lost1": {Device: "lost1", Ifs: ifs("10.0.5.5/24"), Peers: []device.Peer{bgp("10.0.1.1", false)}},
	}
	return devs, data
}

func TestSiteLinks(t *testing.T) {
	devs, data := siteFixture()
	l := BuildSiteLinks(devs, data, nil)
	if len(l) != 2 {
		t.Fatalf("want Paris–Sofia by cable and Dublin–Sofia by BGP, got %+v", l)
	}
	if l[0].A != 5 || l[0].B != 20 || l[0].State != "ok" || len(l[0].Lines) != 1 || !strings.HasPrefix(l[0].Lines[0], "Cable ") {
		t.Errorf("the cable: %+v", l[0])
	}
	// one session told by both ends is one line; the address two devices have (192.168.1.9) makes none; nor do two devices of one place
	if l[1].A != 10 || l[1].B != 20 || l[1].State != "ok" || len(l[1].Lines) != 1 || l[1].Lines[0] != "BGP dub1 – sof1: up" || l[1].Pairs != nil {
		t.Errorf("the session: %+v", l[1])
	}
}

// One end says down, the other device is gone and its last poll still says up: it is down.
func TestSiteLinkDown(t *testing.T) {
	devs, data := siteFixture()
	d := data["dub1"]
	d.Peers[0].Up = false
	data["dub1"] = d
	l := BuildSiteLinks(devs, data, nil)[1]
	if l.State != "bad" || l.Lines[0] != "BGP dub1 – sof1: down" || strings.Join(l.Pairs, " ") != "dub1 sof1" {
		t.Errorf("%+v", l)
	}
	// a second protocol that is up: partly down, and what is down is said first
	d.Peers = append(d.Peers, device.Peer{Protocol: "bfd", Address: "10.0.1.0", Up: true})
	data["dub1"] = d
	l = BuildSiteLinks(devs, data, nil)[1]
	if l.State != "warn" || len(l.Lines) != 2 || !strings.HasSuffix(l.Lines[0], ": down") {
		t.Errorf("%+v", l)
	}
}

func TestSiteLinksHiddenAndShared(t *testing.T) {
	devs, data := siteFixture()
	if l := BuildSiteLinks(devs, data, map[string]bool{"d:sof1": true}); len(l) != 0 {
		t.Errorf("a device left off the maps still makes a line: %+v", l)
	}
	devs[0].Gateways = []int{10, 20} // dub1 is on Sofia's gateway too
	for _, l := range BuildSiteLinks(devs, data, nil) {
		if l.A == 10 && l.B == 20 {
			t.Errorf("devices with a gateway in common are at one place: %+v", l)
		}
	}
	if l := BuildSiteLinks(nil, nil, nil); l == nil || len(l) != 0 {
		t.Errorf("nothing to draw is an empty list, not null: %v", l)
	}
}
