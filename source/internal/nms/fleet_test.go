package nms

import (
	"context"
	"testing"
	"time"

	"indir/device"
	"indir/internal/core"
)

func fleetService(t *testing.T) *Service {
	t.Helper()
	st, _ := NewStore(t.TempDir())
	up, down := true, false
	a := searchSnap()
	a.Ports = append(a.Ports, device.Port{Interface: device.Interface{Name: "Gi1/0/9", AdminUp: &up, OperUp: &down}}, device.Port{Interface: device.Interface{Name: "Gi1/0/10", AdminUp: &down, OperUp: &down}},
		device.Port{Interface: device.Interface{Name: "Gi1/0/11", AdminUp: &up, OperUp: &up}})
	a.Peers.Peers = append(a.Peers.Peers, device.Peer{Protocol: "bgp", Address: "203.0.113.77", State: "idle"}, device.Peer{Protocol: "bfd", Address: "10.9.9.9", State: "down", AdminDown: true})
	a.L2 = &device.L2{MACs: []device.MACEntry{{MAC: "aa:bb:cc:00:11:22", VLAN: 10, Port: "Gi1/0/9"}}, ARP: []device.ARPEntry{{IP: "10.1.10.50", MAC: "aa:bb:cc:00:11:22"}}}
	a.Resources = &device.Resources{CPU: &device.CPU{Now: 91, OneMin: 91}, Sensors: []device.Sensor{{Name: "PSU 2", Kind: "psu", State: "failed"}, {Name: "Fan 1", Kind: "fan", State: "ok"}}}
	a.Errors = map[string]string{"routes": "timeout"}
	a.Light = false
	st.SaveSnapshot(a)
	b := searchSnap()
	b.Device, b.Facts = "edge2", &device.Facts{Hostname: "edge2", Vendor: "Juniper"}
	b.Resources = &device.Resources{CPU: &device.CPU{Now: 10, OneMin: 10}}
	b.Routes = []device.Route{{Prefix: "10.1.10.0/24", Protocol: "connected"}, {Prefix: "192.0.2.0/24", Protocol: "static"}, {Prefix: "0.0.0.0/0", Protocol: "static"}}
	st.SaveSnapshot(b)
	s := &Service{Store: st, devs: map[string]*devState{}}
	s.fanFn = func(_ context.Context, m queryMsg, _ time.Duration) ([]queryReply, []NodeError) {
		return []queryReply{s.answer(m)}, nil
	}
	return s
}

func TestFleet(t *testing.T) {
	s := fleetService(t)
	ask := func(r FleetReq) FleetReply {
		rep, err := s.Fleet(context.Background(), r)
		if err != nil {
			t.Fatal(err)
		}
		return rep
	}
	names := func(rep FleetReply, k string) []string {
		var o []string
		for _, m := range rep.Rows {
			o = append(o, m["device"].(string)+":"+asString(m[k]))
		}
		return o
	}
	if rep := ask(FleetReq{What: "interfaces", State: "down"}); len(rep.Rows) != 1 || rep.Rows[0]["name"] != "Gi1/0/9" {
		t.Errorf("interfaces down: %v", names(rep, "name"))
	}
	if rep := ask(FleetReq{What: "interfaces", State: "admin_down"}); len(rep.Rows) != 1 || rep.Rows[0]["name"] != "Gi1/0/10" {
		t.Errorf("interfaces admin_down: %v", names(rep, "name"))
	}
	if rep := ask(FleetReq{What: "peers", State: "down"}); len(rep.Rows) != 1 || rep.Rows[0]["address"] != "203.0.113.77" {
		t.Errorf("peers down (a switched-off BFD is not down): %v", names(rep, "address"))
	}
	if rep := ask(FleetReq{What: "macs", Words: []string{"AA:BB:CC:00:11:22"}}); len(rep.Rows) != 1 || rep.Rows[0]["port"] != "Gi1/0/9" || rep.Rows[0]["device"] != "core1" {
		t.Errorf("mac: %v", rep.Rows)
	}
	if rep := ask(FleetReq{What: "arp", Words: []string{"10.1.10.50"}}); len(rep.Rows) != 1 {
		t.Errorf("arp: %v", rep.Rows)
	}
	if rep := ask(FleetReq{What: "inventory", Words: []string{"lit2233"}}); len(rep.Rows) != 2 || rep.Devices != 2 {
		t.Errorf("serial on both: %v (%d devices)", rep.Rows, rep.Devices)
	}
	if rep := ask(FleetReq{What: "inventory", Devices: []string{"juniper"}}); len(rep.Rows) != 1 || rep.Rows[0]["device"] != "edge2" {
		t.Errorf("devices filter: %v", rep.Rows)
	}
	// an address finds the routes that hold it, the longest and the shortest both
	if rep := ask(FleetReq{What: "routes", Words: []string{"10.1.10.7"}}); len(rep.Rows) != 5 { // core1: 0/0, 10/8, 10.1.10/24; edge2: 10.1.10/24 and 0/0 (the copy of searchSnap's table is replaced)
		t.Errorf("routes holding the address: %d %v", len(rep.Rows), names(rep, "prefix"))
	}
	if rep := ask(FleetReq{What: "health", Min: 80}); len(rep.Rows) != 1 || rep.Rows[0]["device"] != "core1" {
		t.Errorf("health >= 80: %v", rep.Rows)
	}
	if rep := ask(FleetReq{What: "sensors", State: "bad"}); len(rep.Rows) != 1 || rep.Rows[0]["name"] != "PSU 2" {
		t.Errorf("sensors bad: %v", rep.Rows)
	}
	if rep := ask(FleetReq{What: "errors"}); len(rep.Rows) != 1 || rep.Rows[0]["error"] != "timeout" {
		t.Errorf("errors: %v", rep.Rows)
	}
	if rep := ask(FleetReq{What: "interfaces", Max: 2}); len(rep.Rows) != 2 || !rep.Truncated || rep.Count <= 2 {
		t.Errorf("cut: %d rows, count %d, truncated %v", len(rep.Rows), rep.Count, rep.Truncated)
	}
}

func asString(v any) string {
	s, _ := v.(string)
	return s
}

// A device taken out of the inventory keeps its last poll on disk, and is no longer asked about.
func TestFleetLeavesOutRemovedDevices(t *testing.T) {
	s := fleetService(t)
	s.invFn = func() ([]device.Device, map[string]device.Credential, []core.GroupConfig) {
		return []device.Device{{Name: "edge2"}}, nil, nil
	}
	rep, err := s.Fleet(context.Background(), FleetReq{What: "interfaces", Max: 500})
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rep.Rows {
		if row["device"] != "edge2" {
			t.Fatalf("a row of a removed device: %v", row)
		}
	}
}

func TestFleetSubnets(t *testing.T) {
	up, down := true, false
	sn := &Snapshot{Device: "r1", Ports: []device.Port{
		{Interface: device.Interface{Name: "Vlan10", AdminUp: &up, OperUp: &up, Addresses: []string{"10.1.10.1/24", "fe80::1/64", "2001:db8:0:5::1/64"}}},
		{Interface: device.Interface{Name: "Gi1/0/2", AdminUp: &up, OperUp: &down, Addresses: []string{"10.1.10.2/24", "bogus", "10.9.9.9"}}},
		{Interface: device.Interface{Name: "Loopback0", AdminUp: &up, OperUp: &up, Addresses: []string{"127.0.0.1/8", "10.255.0.1/32"}}},
	}}
	rows := fleetRows(sn, "subnets")
	got := map[string]string{}
	for _, r := range rows {
		m := r.(map[string]any)
		got[m["prefix"].(string)+" "+m["interface"].(string)] = m["state"].(string)
	}
	want := map[string]string{"10.1.10.0/24 Vlan10": "up", "10.1.10.0/24 Gi1/0/2": "down", "2001:db8:0:5::/64 Vlan10": "up", "10.255.0.1/32 Loopback0": "up"}
	if len(got) != len(want) {
		t.Fatalf("rows %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("%s = %q, rows %v", k, got[k], got)
		}
	}
}

func TestFleetSubnetsNameTheirGateways(t *testing.T) {
	s := fleetService(t)
	s.invFn = func() ([]device.Device, map[string]device.Credential, []core.GroupConfig) {
		return nil, nil, []core.GroupConfig{{GroupID: 1, Name: "core", Devices: []string{"edge1"}}, {GroupID: 2, VIP4: "10.0.0.5/24", Devices: []string{"edge1"}}, {GroupID: 3, Devices: []string{"edge2"}}}
	}
	got := s.gatewaysOf()
	if g := got["edge1"]; len(g) != 2 || g[0] != "core" || g[1] != "10.0.0.5" {
		t.Fatalf("edge1 %v", g)
	}
	if g := got["edge2"]; len(g) != 1 || g[0] != "gateway 3" {
		t.Fatalf("edge2 %v", g)
	}
}
