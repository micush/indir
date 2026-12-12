package nms

import (
	"strings"
	"testing"

	"indir/device"
	"indir/internal/core"
)

func searchSnap() *Snapshot {
	as := int64(1200)
	return &Snapshot{Device: "core1", At: 100,
		Facts: &device.Facts{Hostname: "core1.cush.local", Vendor: "Cisco", Model: "C9300-48P", Serial: "FOC1234X0YZ", OSVersion: "17.9.4"},
		Ports: []device.Port{
			{Interface: device.Interface{Name: "Vlan10", Description: "users", Addresses: []string{"10.1.10.1/24"}, MAC: "00:11:22:33:44:55"}},
			{Interface: device.Interface{Name: "TenGigabitEthernet1/1/1", Description: "uplink to fw1", Addresses: []string{"fdf5:168:5::1/64"}}},
		},
		Neighbors: []device.Neighbor{{LocalPort: "Te1/1/1", RemoteName: "fw1.cush.local", RemotePort: "port1", RemoteAddr: "192.168.5.1", Protocol: "lldp"}},
		Peers: &device.PeerReport{Peers: []device.Peer{
			{Protocol: "bgp", Address: "203.0.113.9", RemoteAS: 65001, LocalAS: 65000, State: "established", Up: true, Prefixes: &as},
			{Protocol: "ospf", Address: "10.1.99.2", RouterID: "10.255.0.2", State: "full", Up: true, Interface: "Vlan99"}}},
		Routes: []device.Route{
			{Prefix: "0.0.0.0/0", NextHop: "192.168.5.1", Protocol: "static"},
			{Prefix: "10.0.0.0/8", NextHop: "10.1.99.2", Protocol: "ospf"},
			{Prefix: "10.1.10.0/24", Interface: "Vlan10", Protocol: "connected"},
			{Prefix: "172.16.0.0/12", NextHop: "10.1.99.2", Protocol: "ospf"}},
		Routing:   &device.Routing{Protocols: map[string]any{"bgp": map[string]any{"neighbor": []any{map[string]any{"address": "203.0.113.9", "description": "transit-isp", "password": "s3cr3t-transit"}}}}},
		Inventory: []device.Component{{Index: "1", Name: "PSU 1", Model: "PWR-C1-715WAC", Serial: "LIT2233ABCD"}},
		Probes:    []device.Probe{{ID: "ipsla:10", Tag: "wan-check", Target: "8.8.8.8", State: "ok"}},
	}
}

func titles(hs []Hit, kind string) []string {
	var out []string
	for _, h := range hs {
		if kind == "" || h.Kind == kind {
			out = append(out, h.Title)
		}
	}
	return out
}

func TestSearchSnapshot(t *testing.T) {
	sn := searchSnap()
	find := func(q string) []Hit { hs := SearchSnapshot(sn, ParseQuery(q)); SortHits(hs); return hs }

	// an address: the interface whose subnet holds it, and the routes that cover it, the most specific first
	hs := find("10.1.10.77")
	if got := titles(hs, "interface"); len(got) != 1 || got[0] != "Vlan10" {
		t.Errorf("10.1.10.77 interfaces: %v", got)
	}
	if got := titles(hs, "route"); strings.Join(got, " ") != "10.1.10.0/24 10.0.0.0/8 0.0.0.0/0" {
		t.Errorf("10.1.10.77 routes: %v", got)
	}
	if hs[0].Tab != "Interfaces" || hs[0].Find != "Vlan10" || hs[0].Device != "core1" {
		t.Errorf("best hit %+v", hs[0])
	}
	// a prefix: the routes and addresses inside it
	if got := titles(find("172.16.0.0/12"), "route"); len(got) != 1 || got[0] != "172.16.0.0/12" {
		t.Errorf("prefix routes: %v", got)
	}
	// an AS number, with or without "AS"
	for _, q := range []string{"AS65001", "65001", "asn 65001"} {
		if got := titles(find(q), "peer"); len(got) != 1 || got[0] != "BGP 203.0.113.9" {
			t.Errorf("%s: %v", q, got)
		}
	}
	// a neighbor by name, a serial, a probe, words together
	if got := titles(find("fw1"), ""); !contains(got, "LLDP fw1.cush.local") || !contains(got, "TenGigabitEthernet1/1/1") {
		t.Errorf("fw1: %v", got)
	}
	if hs := find("LIT2233"); len(hs) != 1 || hs[0].Kind != "inventory" || hs[0].Tab != "Inventory" || hs[0].Find != "LIT2233ABCD" {
		t.Errorf("serial: %+v", hs)
	}
	if got := titles(find("FOC1234X0YZ"), "device"); len(got) != 1 {
		t.Errorf("chassis serial: %v", got)
	}
	if got := titles(find("wan-check"), "probe"); len(got) != 1 {
		t.Errorf("probe: %v", got)
	}
	if got := find("uplink fw1"); len(got) != 1 || got[0].Title != "TenGigabitEthernet1/1/1" {
		t.Errorf("two words: %+v", got)
	}
	if got := find("uplink nothere"); len(got) != 0 {
		t.Errorf("a word that is nowhere: %+v", got)
	}
	// the routing protocols as answered: values found, secrets never
	if got := titles(find("transit-isp"), "routing"); len(got) != 1 {
		t.Errorf("routing value: %v", got)
	}
	if got := find("s3cr3t"); len(got) != 0 {
		t.Errorf("a secret was searched: %+v", got)
	}
	// too short to search
	if !ParseQuery("a").Empty() || ParseQuery("ab").Empty() {
		t.Error("Empty")
	}
}

func TestSearchEventsAndCaps(t *testing.T) {
	evs := []Event{{T: 10, Device: "core1", Kind: "interface", Subject: "Gi1/0/5", Text: "went down", Severity: "bad"}, {T: 20, Device: "core1", Kind: "neighbor", Subject: "Te1/1/1", Text: "fw1 came", Severity: "ok"}}
	hs := SearchEvents(evs, ParseQuery("went down"))
	if len(hs) != 1 || hs[0].Tab != "Events" || hs[0].At != 10 {
		t.Errorf("events: %+v", hs)
	}
	// a full routing table: one device's route hits stop at the cap, the most specific kept
	sn := &Snapshot{Device: "edge"}
	for i := 0; i < 200; i++ {
		sn.Routes = append(sn.Routes, device.Route{Prefix: "10.0.0.0/8", NextHop: "x"})
	}
	sn.Routes = append(sn.Routes, device.Route{Prefix: "10.9.9.0/24"})
	got := SearchSnapshot(sn, ParseQuery("10.9.9.9"))
	if len(got) != perDeviceKind || got[0].Title != "10.9.9.0/24" {
		t.Errorf("cap: %d hits, first %+v", len(got), got[0])
	}
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func TestSearchWirelessClients(t *testing.T) {
	sn := &Snapshot{Device: "ap1", Wireless: &device.Wireless{Protocols: map[string]any{
		"clients": []any{map[string]any{"hostname": "Naveeds-iPhone", "mac": "9e:07:b4:fc:14:9a", "ip": "10.135.21.57", "ssid": "corp", "wtp_name": "ap1"}, map[string]any{"mac": "dc:90:09:1f:b9:cc", "ip": "10.135.14.101"}},
		"aps":     []any{map[string]any{"name": "ap1", "wtp_id": "Q2MR-AAAA-BBBB", "model": "MR56"}}}}}
	find := func(q string) []Hit { hs := SearchSnapshot(sn, ParseQuery(q)); SortHits(hs); return hs }
	for q, want := range map[string]string{"naveed": "Naveeds-iPhone", "10.135.21.57": "Naveeds-iPhone", "9e07b4fc149a": "Naveeds-iPhone", "dc:90:09": "dc:90:09:1f:b9:cc", "Q2MR-AAAA": "ap1"} {
		hs := find(q)
		if len(hs) == 0 || hs[0].Title != want || hs[0].Tab != "Wireless" {
			t.Errorf("%q: %+v", q, hs)
		}
	}
	if hs := find("nobody"); len(hs) != 0 {
		t.Errorf("nobody: %+v", hs)
	}
}

func TestContainsFold(t *testing.T) {
	for _, c := range [][2]string{{"Gi1/0/1", "gi1"}, {"GigabitEthernet", "ether"}, {"abc", "abcd"}, {"", "a"}, {"abc", ""}, {"Zürich-SW", "zürich"}, {"ÄÖ x", "äö"}, {"aaab", "aab"}, {"10.1.2.3", "2.3"}, {"x", "y"}} {
		if got, want := containsFold(c[0], c[1]), strings.Contains(strings.ToLower(c[0]), c[1]); got != want {
			t.Errorf("containsFold(%q, %q) = %v, want %v", c[0], c[1], got, want)
		}
	}
}

func TestSearchNotes(t *testing.T) {
	s, err := NewService(nil, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.invFn = func() ([]device.Device, map[string]device.Credential, []core.GroupConfig) {
		return []device.Device{{Name: "sw1", Platform: "iosxe", Address: "10.0.0.1", Notes: "Rack 4, U12\nCircuit ID ABC-123 with the carrier\n\nspare optics in the cabinet"},
			{Name: "sw2", Platform: "iosxe", Address: "10.0.0.2"}}, nil, nil
	}
	snaps := []*Snapshot{{Device: "sw1"}, {Device: "sw2"}}
	h := s.searchNotes(snaps, ParseQuery("circuit abc-123"))
	if len(h) != 1 || h[0].Kind != "note" || h[0].Device != "sw1" || h[0].Tab != "Notes" || !strings.Contains(h[0].Text, "ABC-123") || h[0].Find != h[0].Text {
		t.Fatalf("notes search: %+v", h)
	}
	if h := s.searchNotes(snaps, ParseQuery("circuit cabinet")); len(h) != 0 {
		t.Errorf("words from two lines found as one thing: %+v", h)
	}
	if h := s.searchNotes([]*Snapshot{{Device: "sw2"}}, ParseQuery("rack")); len(h) != 0 {
		t.Errorf("a device without notes: %+v", h)
	}
}
