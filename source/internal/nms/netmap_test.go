package nms

import (
	"strings"
	"testing"

	"indir/device"
)

func mapFixture() ([]MapDevice, map[string]MapData) {
	gw := []int{1}
	devs := []MapDevice{{"sw1", "iosxe", "10.0.5.1", gw}, {"fw1", "fortios", "10.0.255.2", gw}, {"pve", "linux", "pve.example.com", gw},
		{"web", "linux", "10.0.5.11", gw}, {"db", "linux", "10.0.5.12", gw}, {"far", "iosxe", "10.9.0.1", []int{2}}, {"quiet", "ping", "8.8.8.8", gw}, {"db-app", "pbs", "db.example.com", gw}, {"web-app", "radarr", "web.example.com", gw}}
	nb := func(local, name, remote, addr string) device.Neighbor {
		return device.Neighbor{LocalPort: local, RemoteName: name, RemotePort: remote, RemoteAddr: addr, Protocol: "lldp"}
	}
	ifc := func(name, mac string, addrs ...string) MapIf { return MapIf{Name: name, MAC: mac, Addresses: addrs} }
	as := func(addr string, remote int64, up bool) device.Peer {
		return device.Peer{Protocol: "bgp", Address: addr, LocalAS: 65001, RemoteAS: remote, Up: up, State: map[bool]string{true: "established", false: "idle"}[up]}
	}
	data := map[string]MapData{
		"sw1": {Device: "sw1", Hostname: "sw1.example.com", Ifs: []MapIf{ifc("Vlan5", "", "10.0.5.1/24", "2001:db8:5::1"), ifc("TenGigabitEthernet1/0/47", "", "10.0.0.6/31"),
			ifc("Te1/0/1", "", "203.0.113.1/30")},
			Neighbors: []device.Neighbor{
				// the firewall announces a name that is nobody's
				nb("Te1/0/47", "fcush.local", "port13", ""),
				nb("Te1/0/44", "pve.example.com", "aaaa.bbbb.0001", ""),
				// heard through the host, not cabled there
				nb("TenGigabitEthernet1/0/44", "web", "eth0", ""),
				nb("Gi1/0/1", "FortiAP-U421EV", "0000.1111.2222", ""), nb("Gi1/0/2", "FortiAP-U421EV", "0000.1111.3333", ""),
				nb("GigabitEthernet1/0/2", "FortiAP-U421EV", "eth1", ""), // the same one, told by CDP too
				nb("Gi1/0/9", "far(SERIAL1)", "Gi0/1", ""),
			},
			Peers: []device.Peer{as("10.0.0.7", 65002, true), as("10.0.5.11", 65011, true), as("10.0.5.12", 65012, false), as("203.0.113.2", 64500, true)}},
		"fw1": {Device: "fw1", Hostname: "fw1", Ifs: []MapIf{ifc("port13", "", "10.0.0.7/31")},
			Neighbors: []device.Neighbor{nb("port13", "sw1.example.com", "Te1/0/47", "")}},
		"pve": {Device: "pve", Hostname: "pve", Ifs: []MapIf{ifc("eth0", "aa:aa:bb:bb:00:01"), ifc("docker0", "", "172.17.0.1/16")},
			Neighbors: []device.Neighbor{nb("eth0", "sw1.example.com", "Te1/0/44", ""), nb("veth1", "web", "eth0", "10.0.5.11")}},
		"web": {Device: "web", Hostname: "web", Ifs: []MapIf{ifc("eth0", "", "10.0.5.11/24", "2001:db8:5::11/64"), ifc("docker0", "", "172.17.0.1/16")},
			Neighbors: []device.Neighbor{nb("eth0", "pve", "veth1", "")}},
		"db":  {Device: "db", Hostname: "db", Ifs: []MapIf{ifc("eth0", "aa:aa:bb:bb:00:12", "10.0.5.12/24")}},
		"far": {Device: "far", Hostname: "far", Neighbors: []device.Neighbor{nb("Gi0/1", "sw1", "Gi1/0/9", "")}},
		// the backup server's own API, and an application on the web host
		"db-app":  {Device: "db-app", Hostname: "localhost", Ifs: []MapIf{{Name: "eth0", Addresses: []string{"10.0.5.12/24"}, Down: true}}},
		"web-app": {Device: "web-app", Hostname: "Radarr"},
		// an old snapshot of a device that is no longer in the inventory
		"sw1-old": {Device: "sw1-old", Hostname: "sw1", Neighbors: []device.Neighbor{nb("Gi9/9", "ghost", "1", "")}},
	}
	return devs, data
}

func linkOf(t *testing.T, r MapReply, a, b string) MapLink {
	t.Helper()
	for _, l := range r.Links {
		if l.A == a && l.B == b || l.A == b && l.B == a {
			return l
		}
	}
	t.Fatalf("no link %s - %s in %+v", a, b, r.Links)
	return MapLink{}
}

func TestMapLayer2(t *testing.T) {
	devs, data := mapFixture()
	r := BuildMap(devs, data, 1, 2)
	kinds := map[string]string{}
	for _, n := range r.Nodes {
		kinds[n.ID] = n.Kind
		if strings.Contains(n.Name, "fcush") || n.Name == "ghost" || n.Name == "sw1-old" {
			t.Errorf("node that should not be there: %+v", n)
		}
	}
	if l := linkOf(t, r, "d:sw1", "d:fw1"); len(l.APorts) != 1 || l.State != "ok" || l.BPorts[0] != "TenGigabitEthernet1/0/47" {
		t.Errorf("sw1-fw1 once, by the ports, the port by its interface's name: %+v", l)
	}
	if l := linkOf(t, r, "d:sw1", "d:pve"); len(l.APorts) != 1 || l.A != "d:pve" || l.APorts[0] != "eth0" || l.BPorts[0] != "Te1/0/44" {
		t.Errorf("sw1-pve, the MAC port ID resolved: %+v", l)
	}
	linkOf(t, r, "d:pve", "d:web")
	for _, l := range r.Links {
		if l.A == "d:sw1" && l.B == "d:web" || l.A == "d:web" && l.B == "d:sw1" {
			t.Error("web is heard through pve, not cabled to sw1")
		}
	}
	aps := 0
	for id, k := range kinds {
		if k == "other" && strings.HasPrefix(id, "x:fortiap-u421ev|") {
			aps++
		}
	}
	if aps != 2 || kinds["d:far"] != "foreign" || kinds["d:quiet"] != "device" {
		t.Errorf("two access points, one device of another gateway, the quiet one drawn: %v", kinds)
	}
	linkOf(t, r, "d:sw1", "d:far")
	if kinds["d:db-app"] != "" || kinds["d:web-app"] != "" {
		t.Errorf("an entry for the same box is folded into it: %v", kinds)
	}
}

func TestMapLayer3(t *testing.T) {
	devs, data := mapFixture()
	r := BuildMap(devs, data, 1, 3)
	var sub MapNode
	for _, n := range r.Nodes {
		if n.Kind == "subnet" {
			if sub.ID != "" {
				t.Errorf("one shared subnet box, IPv4 and IPv6 together at most per member set: %+v and %+v", sub, n)
			}
			sub = n
		}
		if strings.Contains(n.Name, "172.17.") {
			t.Errorf("a container bridge is no network: %+v", n)
		}
	}
	// 10.0.5.0/24 holds sw1, web and db; 2001:db8:5::/64 sw1 (address without a length) and web
	if sub.ID == "" || sub.Name != "10.0.5.0/24" {
		t.Fatalf("subnet box: %+v", r.Nodes)
	}
	if l := linkOf(t, r, sub.ID, "d:web"); l.State != "ok" || len(l.BPorts) != 1 || l.BPorts[0] != "eth0" {
		t.Errorf("web's session is up: %+v", l)
	}
	if l := linkOf(t, r, sub.ID, "d:db"); l.State != "bad" {
		t.Errorf("db's session is down: %+v", l)
	}
	if l := linkOf(t, r, sub.ID, "d:sw1"); l.State != "warn" {
		t.Errorf("the hub has one of two down: %+v", l)
	}
	if l := linkOf(t, r, "d:sw1", "d:fw1"); l.Label != "10.0.0.6/31 · BGP" || l.State != "ok" || l.A != "d:fw1" || l.APorts[0] != "port13" || l.BPorts[0] != "TenGigabitEthernet1/0/47" {
		t.Errorf("point-to-point link, with the interface at each end: %+v", l)
	}
	if l := linkOf(t, r, "d:sw1", "e:as64500"); l.Kind != "session" || l.State != "ok" {
		t.Errorf("outside neighbor: %+v", l)
	}
	for _, n := range r.Nodes {
		if n.ID == "d:sw1" && (n.AS != 65001 || n.Stubs != 1) {
			t.Errorf("sw1: AS and its one stub subnet: %+v", n)
		}
	}
}

func TestMapInternet(t *testing.T) {
	devs, data := mapFixture()
	fw := data["fw1"]
	fw.Ifs = append(fw.Ifs, MapIf{Name: "wan1", Addresses: []string{"198.18.0.2/28"}})
	fw.Defaults = []MapRoute{{NextHop: "10.0.0.6", Interface: "port13"}, {NextHop: "198.18.0.1", Interface: "wan1"}}
	data["fw1"] = fw
	// the switch has a public address inside the network, and its way out leads back to the firewall: it is not on the internet
	sw := data["sw1"]
	sw.Defaults = []MapRoute{{NextHop: "10.0.0.7"}}
	data["sw1"] = sw
	for _, layer := range []int{2, 3} {
		r := BuildMap(devs, data, 1, layer)
		var on []string
		for _, l := range r.Links {
			if l.Kind == "internet" {
				on = append(on, l.B)
			}
		}
		if len(on) != 1 || on[0] != "d:fw1" {
			t.Errorf("layer %d: the firewall alone faces the internet: %v", layer, on)
		}
	}
	// no default route reported: a public address says it
	data["quiet"] = MapData{Device: "quiet", Ifs: []MapIf{{Name: "eth0", Addresses: []string{"198.18.5.9/24"}}}}
	if r := BuildMap(devs, data, 1, 2); linkOf(t, r, "i:internet", "d:quiet").State != "ok" {
		t.Error("public address")
	}
}

// Two devices joined by several links: every link is its own line, with its own two interfaces.
func TestMapEveryLink(t *testing.T) {
	devs := []MapDevice{{"fw", "fortios", "10.0.0.1", []int{1}}, {"sw", "iosxe", "10.0.0.2", []int{1}}}
	nb := func(local, name, remote string) device.Neighbor {
		return device.Neighbor{LocalPort: local, RemoteName: name, RemotePort: remote, Protocol: "lldp"}
	}
	ifc := func(name string, addrs ...string) MapIf { return MapIf{Name: name, Addresses: addrs} }
	as := func(addr string, up bool) device.Peer {
		return device.Peer{Protocol: "bgp", Address: addr, LocalAS: 65001, RemoteAS: 65001, Up: up}
	}
	data := map[string]MapData{
		"fw": {Device: "fw", Hostname: "fw", Ifs: []MapIf{ifc("port3", "10.0.1.0/31", "2001:db8::/127"), ifc("port4", "10.0.1.2/31"), ifc("lo", "10.9.9.1/32")},
			Neighbors: []device.Neighbor{nb("port3", "sw", "Gi1/0/26"), nb("port4", "sw", "Gi1/0/28")},
			Peers:     []device.Peer{as("10.0.1.1", true), as("10.0.1.3", false), as("10.9.9.2", true)},
			Defaults:  []MapRoute{{NextHop: "198.18.0.1", Interface: "wan1"}, {NextHop: "198.18.1.1", Interface: "wan2"}}},
		"sw": {Device: "sw", Hostname: "sw", Ifs: []MapIf{ifc("Gi1/0/26", "10.0.1.1/31", "2001:db8::1/127"), ifc("Gi1/0/28", "10.0.1.3/31"), ifc("lo", "10.9.9.2/32")},
			Peers: []device.Peer{as("10.9.9.1", true)}},
	}
	data["fw"] = func(d MapData) MapData {
		d.Ifs = append(d.Ifs, ifc("wan1", "198.18.0.2/28"), ifc("wan2", "198.18.1.2/28"))
		return d
	}(data["fw"])
	of := func(layer int, kind string) (got []MapLink) {
		for _, l := range BuildMap(devs, data, 1, layer).Links {
			if l.Kind == kind {
				got = append(got, l)
			}
		}
		return got
	}
	if c := of(2, "cable"); len(c) != 2 || len(c[0].APorts) != 1 || len(c[1].APorts) != 1 || c[0].Label != "" {
		t.Errorf("two cables, two lines: %+v", c)
	}
	sub := of(3, "subnet")
	if len(sub) != 2 || sub[0].Label != "10.0.1.0/31 · BGP" || sub[0].APorts[0] != "port3" || sub[0].BPorts[0] != "Gi1/0/26" || sub[0].State != "ok" ||
		sub[1].Label != "10.0.1.2/31 · BGP" || sub[1].APorts[0] != "port4" || sub[1].BPorts[0] != "Gi1/0/28" || sub[1].State != "bad" {
		t.Errorf("a line each, IPv4 and IPv6 of one link together, each with its own session: %+v", sub)
	}
	if s := of(3, "session"); len(s) != 1 || s[0].State != "ok" || len(s[0].Info) != 2 {
		t.Errorf("the loopback session, as told by both ends, is one line of its own: %+v", s)
	}
	if i := of(2, "internet"); len(i) != 2 || i[0].BPorts[0] != "wan1" || i[1].BPorts[0] != "wan2" {
		t.Errorf("both ways out: %+v", i)
	}
}

// The traffic on a line: from the end that counted it, each direction the right way round, the share the higher of the two ends'.
func TestMapUse(t *testing.T) {
	devs := []MapDevice{{"fw", "fortios", "10.0.0.1", []int{1}}, {"sw", "iosxe", "10.0.0.2", []int{1}}}
	pc := func(v float64) *float64 { return &v }
	nb := func(local, name, remote string) device.Neighbor {
		return device.Neighbor{LocalPort: local, RemoteName: name, RemotePort: remote, Protocol: "lldp"}
	}
	data := map[string]MapData{
		"fw": {Device: "fw", Hostname: "fw", Ifs: []MapIf{{Name: "port1", Rate: &MapRate{In: 10, Out: 900, InPct: pc(1), OutPct: pc(90)}},
			{Name: "wan1", Addresses: []string{"198.18.0.2/28"}, Rate: &MapRate{In: 700, Out: 20, InPct: pc(70), OutPct: pc(2)}}},
			Neighbors: []device.Neighbor{nb("port1", "sw", "Gi1/0/1")}},
		"sw": {Device: "sw", Hostname: "sw", Ifs: []MapIf{{Name: "GigabitEthernet1/0/1", Rate: &MapRate{In: 899, Out: 11, InPct: pc(95), OutPct: pc(1)}},
			{Name: "GigabitEthernet1/0/2", Rate: &MapRate{In: 30, Out: 400, OutPct: pc(40)}}},
			Neighbors: []device.Neighbor{nb("Gi1/0/2", "ap", "eth0")}},
	}
	got := map[string]LinkUse{}
	for _, l := range BuildMap(devs, data, 1, 2).Links {
		if l.Use != nil {
			got[l.A+" "+l.B] = *l.Use
		}
	}
	if u := got["d:fw d:sw"]; u.Down != 900 || u.Up != 10 || *u.DownPct != 95 || *u.UpPct != 1 {
		t.Errorf("between two polled ends: %+v", u)
	}
	// the access point is not polled: the switch port alone, down being what the switch sends
	if u := got["d:sw x:ap"]; u.Down != 400 || u.Up != 30 || *u.DownPct != 40 || u.UpPct != nil {
		t.Errorf("one polled end: %+v", u)
	}
	// down from the internet is what comes in on the WAN port
	if u := got["i:internet d:fw"]; u.Down != 700 || u.Up != 20 || *u.DownPct != 70 {
		t.Errorf("internet: %+v", u)
	}
	for _, l := range BuildMap(devs, data, 1, 3).Links {
		if l.Use != nil {
			t.Errorf("layer 3 carries none: %+v", l)
		}
	}
}

// A node works the rates out from its own last two samples.
func TestMapRatesHere(t *testing.T) {
	s, err := NewService(nil, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	st := s.Store
	now := s.now().Unix()
	row := func(in, out int64) [10]int64 { return [10]int64{in, out, 0, 0, 0, 0, 0, 0, 0, 1000} }
	for i, c := range [][2]int64{{0, 0}, {1_000_000, 250_000}} {
		if err := st.Append("sw", Sample{T: now - 120 + int64(i)*60, If: IfCounters{"Gi1": row(c[0], c[1])}}); err != nil {
			t.Fatal(err)
		}
	}
	r := s.ratesHere("sw", now)["Gi1"]
	if r == nil || int(r.In) != 133333 || int(r.Out) != 33333 || r.InPct == nil {
		t.Fatalf("rates: %+v", r)
	}
	d := MapData{Ifs: []MapIf{{Name: "Gi2"}}}
	d.addRates(map[string]*MapRate{"Gi1": r})
	if len(d.Ifs) != 2 || d.rates()["Gi1"] != r {
		t.Errorf("a port with traffic only is carried too: %+v", d.Ifs)
	}
}

// The maps carry network gear only.
func TestMapNetworkOnly(t *testing.T) {
	for _, c := range []struct {
		name, desc string
		want       bool
	}{
		{"FortiAP-U431F", "", true},
		{"lobby", "AIR-AP2802I", true},
		{"lobby", apMark + "\n" + endpointMark, true},
		{"sw9", "Cisco IOS Software [IOSXE], Catalyst", true},
		{"leaf", "SONiC Software Version: 4, Linux", true},
		{"b4:96:91:f4:30:8f", "", false},
		{"pve10", "Debian GNU/Linux 13 (trixie)", false},
		{"esx1", "VMware ESXi 8", false},
		{"SEP001122334455", "Cisco IP Phone 8841", false},
		{"blade", "cisco UCSB-B200", false},
	} {
		if got := gearNeighbor(device.Neighbor{RemoteName: c.name, RemoteDesc: c.desc}); got != c.want {
			t.Errorf("%s %q: %v", c.name, c.desc, got)
		}
	}
	rep := networkOnly(MapReply{Nodes: []MapNode{
		{ID: "i", Kind: "internet"}, {ID: "fw", Kind: "device", Platform: "fortios"}, {ID: "sw", Kind: "device", Platform: "iosxe"},
		{ID: "pve", Kind: "device", Platform: "linux", gear: true}, {ID: "ap", Kind: "other", gear: true}, {ID: "nic", Kind: "other"},
		{ID: "ap2", Kind: "device", Platform: "ping", gear: true}, {ID: "both", Kind: "subnet"}, {ID: "one", Kind: "subnet"},
	}, Links: []MapLink{{A: "i", B: "pve"}, {A: "fw", B: "sw"}, {A: "sw", B: "pve"}, {A: "sw", B: "ap"}, {A: "sw", B: "nic"}, {A: "sw", B: "ap2"},
		{A: "both", B: "fw"}, {A: "both", B: "sw"}, {A: "both", B: "pve"}, {A: "one", B: "sw"}, {A: "one", B: "pve"}}})
	var ids []string
	for _, n := range rep.Nodes {
		ids = append(ids, n.ID)
	}
	if got := strings.Join(ids, " "); got != "fw sw ap ap2 both" || len(rep.Links) != 5 {
		t.Errorf("nodes %q, %d links", got, len(rep.Links))
	}
}

// A device left off takes its lines with it, and a subnet it leaves with one device goes too.
func TestMapUntagged(t *testing.T) {
	rep := networkOnly(untagged(MapReply{Nodes: []MapNode{
		{ID: "d:a", Kind: "device", Device: "a", Platform: "iosxe"}, {ID: "d:b", Kind: "device", Device: "b", Platform: "iosxe"},
		{ID: "d:c", Kind: "device", Device: "c", Platform: "iosxe"}, {ID: "n:1", Kind: "subnet"},
	}, Links: []MapLink{{A: "d:a", B: "d:b"}, {A: "d:a", B: "d:c"}, {A: "n:1", B: "d:a"}, {A: "n:1", B: "d:c"}}}, map[string]bool{"c": true}))
	if len(rep.Nodes) != 2 || len(rep.Links) != 1 || rep.Links[0].B != "d:b" {
		t.Errorf("%+v", rep)
	}
}

// A FortiAP device has its FortiGate's address: it is neither folded into the FortiGate nor found by it, and the switch's
// neighbor (which names only the model) is found by the MAC address, one line per cable.
func TestMapFortiAP(t *testing.T) {
	devs := []MapDevice{
		{Name: "fw1", Platform: "fortios", Address: "10.0.0.1", Gateways: []int{1}},
		{Name: "ap-kitchen", Platform: "fortiap", Address: "10.0.0.1", Gateways: []int{1}},
		{Name: "ap-attic", Platform: "fortiap", Address: "10.0.0.1", Gateways: []int{1}},
		{Name: "sw1", Platform: "iosxe", Address: "10.0.0.2", Gateways: []int{1}},
	}
	data := map[string]MapData{
		"fw1": {Device: "fw1", Hostname: "fw1", Ifs: []MapIf{{Name: "lan", MAC: "aa:00:00:00:00:01", Addresses: []string{"10.0.0.1/24"}}}},
		"sw1": {Device: "sw1", Hostname: "sw1", Ifs: []MapIf{{Name: "Te1/0/38", Addresses: []string{"10.0.0.2/24"}}},
			Neighbors: []device.Neighbor{
				{Protocol: "lldp", LocalPort: "Te1/0/38", RemoteName: "FortiAP-U431F", RemotePort: "d476.a000.0001"},
				{Protocol: "cdp", LocalPort: "Te1/0/38", RemoteName: "FortiAP-U431F", RemotePort: "eth1", RemoteAddr: "10.0.0.31"},
			}},
		"ap-kitchen": {Device: "ap-kitchen", Hostname: "PU431F0000000001", Ifs: []MapIf{{Name: "eth1", MAC: "d4:76:a0:00:00:01", Addresses: []string{"10.0.0.31"}}},
			Neighbors: []device.Neighbor{{Protocol: "lldp", LocalPort: "eth1", RemoteName: "sw1", RemotePort: "Te1/0/38"}}},
	}
	r := BuildMap(devs, data, 1, 2)
	n := 0
	for _, l := range r.Links {
		if l.A == "d:ap-kitchen" && l.B == "d:sw1" || l.A == "d:sw1" && l.B == "d:ap-kitchen" {
			n++
		} else {
			t.Errorf("unexpected link %+v", l)
		}
	}
	if n != 1 {
		t.Fatalf("%d lines between the switch and the access point: %+v", n, r.Links)
	}
	kinds := map[string]string{}
	for _, x := range r.Nodes {
		kinds[x.ID] = x.Kind
	}
	for _, id := range []string{"d:fw1", "d:ap-kitchen", "d:ap-attic"} {
		if kinds[id] != "device" {
			t.Errorf("%s: %v", id, kinds)
		}
	}
}
