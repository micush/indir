package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestIfDNSNames(t *testing.T) {
	def := DefIfDNSRules
	for _, c := range []struct{ host, ifn, want string }{
		{"core1", "Ethernet1/2", "core1-ethernet1-2"},
		{"core1", "GigabitEthernet1/0/3", "core1-gigabitethernet1-0-3"},
		{"core1", "Vlan10", "core1-vlan10"},
		{"core1", "eth0", "core1-eth0"},
		{"core1", "Vlan 10", "core1-vlan-10"},
		{"core1", "Port-channel1.100", "core1-port-channel1-100"},
		{"cx1", "1/1/1", "cx1-1-1-1"},
		{"Core_1", "mgmt", "core-1-mgmt"},
		{"h", "docker0", ""},
		{"h", "br-0a1b2c3d", ""},
		{"h", "bridge1", "h-bridge1"},
	} {
		if got := IfDNSName(def, c.host, c.ifn); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.host, c.ifn, got, c.want)
		}
	}
	rules := []IfDNSRule{{"Loopback0, lo", "{host}"}, {"Gi1/0/*", "{port}.{type}.{host}"}, {"docker0", "{host}-docker"}, {"mgmt*", ""}, {"*", "{host}-{port}-x-{type}"}}
	for _, c := range []struct{ ifn, want string }{
		{"loopback0", "r1"}, {"GigabitEthernet1/0/7", "1-0-7.gigabitethernet.r1"}, {"docker0", "r1-docker"}, {"mgmt0", ""}, {"Ethernet3", "r1-3-x-ethernet"}, {"wan", "r1-x-wan"},
	} {
		if got := IfDNSName(rules, "r1", c.ifn); got != c.want {
			t.Errorf("%s: %q, want %q", c.ifn, got, c.want)
		}
	}
}

func TestDeviceWanted(t *testing.T) {
	for _, c := range []struct {
		pats []string
		name string
		want bool
	}{
		{nil, "a", true}, {[]string{"core*"}, "CORE1", true}, {[]string{"core*"}, "edge1", false}, {[]string{"!lab*"}, "edge1", true},
		{[]string{"!lab*"}, "lab1", false}, {[]string{"*", "!lab*"}, "lab1", false}, {[]string{"nptx???"}, "nptx123", true}, {[]string{"*sw*", "fw1"}, "fw1", true},
	} {
		if got := DeviceWanted(c.pats, c.name); got != c.want {
			t.Errorf("%v %s: %v", c.pats, c.name, got)
		}
	}
}

func TestIfDescText(t *testing.T) {
	v := map[string]string{"neighbor": "sw\n2\"", "neighbor_port": ""}
	if got := IfDescText("{neighbor} {neighbor_port}", v, 64); got != "sw 2" {
		t.Errorf("%q", got)
	}
	if got := IfDescText("to {neighbor} ({neighbor_port}) - ", v, 64); got != "to sw 2" {
		t.Errorf("%q", got)
	}
	if got := IfDescText(strings.Repeat("a", 90), v, 64); len(got) != 64 {
		t.Errorf("%d", len(got))
	}
}

func TestIfAutoValidate(t *testing.T) {
	bad := []IfDNSConfig{{Minutes: 1}, {Devices: []string{"a b"}}, {Domains: []IfDNSDomain{{Domain: "no good"}}}, {Domains: []IfDNSDomain{{Domain: "a.b"}, {Domain: "A.b."}}},
		{Domains: []IfDNSDomain{{Domain: "a.b", Key: "nokey"}}}, {Rules: []IfDNSRule{{Interfaces: " ", Name: "x"}}}, {Rules: []IfDNSRule{{Interfaces: "*", Name: "{hots}"}}}, {TTL: -1}}
	for i, c := range bad {
		if c.Validate() == nil {
			t.Errorf("DNS %d is accepted", i)
		}
	}
	neg := -1
	for i, c := range []IfDescConfig{{OfflineDays: &neg}, {Rules: []IfDescRule{{Interfaces: "*", Host: "{neighbor_port}"}}}, {Rules: []IfDescRule{{Interfaces: "*", Neighbor: "{a"}}}} {
		if c.Validate() == nil {
			t.Errorf("descriptions %d is accepted", i)
		}
	}
	for _, x := range []string{"{host}-{interface}", ""} {
		c := IfDNSConfig{Rules: []IfDNSRule{{"*", x}}, Domains: []IfDNSDomain{{"X.Example.", "k:" + "c2VjcmV0"}}}
		if err := c.Validate(); err != nil || c.Domains[0].Domain != "x.example" {
			t.Errorf("%v %v", err, c.Domains)
		}
	}
	// a file with the settings loads, and one without them has none
	p := filepath.Join(t.TempDir(), "c.json")
	os.WriteFile(p, []byte(`{"groups":[],"settings":{"interface_dns":{"enabled":true,"domains":[{"domain":"a.b"}]},"interface_descriptions":{"offline_days":0}}}`), 0o600)
	dc, err := LoadConfig(p)
	if err != nil || dc.Settings.IfDNS == nil || dc.Settings.IfDesc == nil || dc.Settings.IfDesc.Offline() != 0 || dc.Settings.IfDNS.Every() != 60 {
		t.Fatalf("%v %+v", err, dc)
	}
}

func TestIfDNSRun(t *testing.T) {
	spec := "k1:c2VjcmV0c2VjcmV0"
	key, _ := parseTSIGSpec(spec)
	f := newFakeDNS(t, "net.example", key)
	r := testRegistrar(t, f, nil)
	cfg := &IfDNSConfig{Domains: []IfDNSDomain{{Domain: "net.example", Key: spec}, {Domain: "mgmt.net.example", Key: spec}}, NoPTR: true}
	devs := []IfDNSDev{
		{Name: "sw1", Host: "sw1", Known: true, Ifs: []IfDNSIf{{"Vlan10", []string{"10.1.10.1/24", "2001:db8::1/64", "fe80::1/64"}}, {"Ethernet1/2", []string{"10.1.2.1/30", "127.0.0.1/8"}}}},
		{Name: "sw2", Host: "sw2", Known: true, Ifs: []IfDNSIf{{"Vlan10", []string{"10.1.10.2/24"}}}},
	}
	f.set("sw2-vlan10.net.example", dnsTypeA, "192.0.2.9") // somebody else's

	rep, have := ifDNSRun(r, cfg, devs, nil, true, false)
	if f.updates != 0 || have != nil || rep.Counts[IfDNSAdded] != 7 || rep.Counts[IfDNSConflict] != 1 {
		t.Fatalf("dry: %d updates, %v", f.updates, rep)
	}
	rep, have = ifDNSRun(r, cfg, devs, nil, false, false)
	if rep.Counts[IfDNSAdded] != 7 || rep.Counts[IfDNSConflict] != 1 || rep.Counts[IfDNSFailed] != 0 || len(have) != 7 {
		t.Fatalf("%+v %v", rep, have)
	}
	if got := f.get("sw1-ethernet1-2.mgmt.net.example", dnsTypeA); !reflect.DeepEqual(got, []string{"10.1.2.1"}) {
		t.Fatal(got)
	}
	if got := f.get("sw2-vlan10.net.example", dnsTypeA); !reflect.DeepEqual(got, []string{"192.0.2.9"}) {
		t.Fatalf("another's record was written over: %v", got)
	}
	n := f.updates
	rep, have = ifDNSRun(r, cfg, devs, have, false, false)
	if f.updates != n || rep.Counts[IfDNSOK] != 7 || len(have) != 7 {
		t.Fatalf("a second run is not quiet: %+v", rep)
	}

	// an address changes, an interface goes, and sw2 is not known just now
	devs[0].Ifs = []IfDNSIf{{"Vlan10", []string{"10.1.10.3/24"}}}
	devs[1].Known, devs[1].Ifs = false, nil
	rep, have = ifDNSRun(r, cfg, devs, have, false, false)
	if rep.Counts[IfDNSRemoved] != 4 || rep.Counts[IfDNSChanged] != 2 || rep.Counts[IfDNSOK] != 1 || len(have) != 3 {
		t.Fatalf("%+v %v", rep, have)
	}
	if got := f.get("sw2-vlan10.mgmt.net.example", dnsTypeA); len(got) != 1 {
		t.Fatal("the record of a device nothing is known of was taken out")
	}
	if got := f.get("sw1-ethernet1-2.net.example", dnsTypeA); len(got) != 0 {
		t.Fatal(got)
	}

	// a domain is taken off the list: its records stay, and are still remembered
	one := *cfg
	one.Domains = cfg.Domains[:1]
	_, have = ifDNSRun(r, &one, devs[:1], have, false, false)
	if len(f.get("sw1-vlan10.mgmt.net.example", dnsTypeA)) != 1 || len(have) != 3 {
		t.Fatal(have)
	}

	// a record somebody changed by hand is no longer ours, unless Replace
	f.set("sw1-vlan10.net.example", dnsTypeA, "192.0.2.77")
	rep, have2 := ifDNSRun(r, cfg, devs, have, false, false)
	if rep.Counts[IfDNSConflict] != 1 || len(have2) != 2 {
		t.Fatalf("%+v %v", rep, have2)
	}
	cfg.Replace = true
	rep, have = ifDNSRun(r, cfg, devs, have2, false, false)
	if rep.Counts[IfDNSChanged] != 1 || len(have) != 3 {
		t.Fatalf("%+v", rep)
	}

	// everything out
	rep, have = ifDNSRun(r, cfg, devs, have, false, true)
	if rep.Counts[IfDNSRemoved] != 3 || len(have) != 0 || len(f.get("sw1-vlan10.net.example", dnsTypeA)) != 0 {
		t.Fatalf("%+v %v", rep, have)
	}

	// an address whose reverse zone nobody has: the name is registered, and it is no failure
	rep, have = ifDNSRun(r, &IfDNSConfig{Domains: cfg.Domains[:1]}, devs[:1], nil, false, false)
	if rep.Counts[IfDNSNoZone] != 1 || rep.Counts[IfDNSFailed] != 0 || rep.Counts[IfDNSAdded] != 1 || len(have) != 1 {
		t.Fatalf("%+v", rep)
	}

	// a name that is right already is not written again, and as it is not ours it is not taken out later
	f.set("sw1-vlan10.net.example", dnsTypeA, "10.1.10.3")
	n = f.updates
	rep, have = ifDNSRun(r, &IfDNSConfig{Domains: cfg.Domains[:1], NoPTR: true}, devs[:1], nil, false, false)
	if f.updates != n || rep.Counts[IfDNSOK] != 1 || len(have) != 0 {
		t.Fatalf("%+v %v", rep, have)
	}
	ifDNSRun(r, &IfDNSConfig{Domains: cfg.Domains[:1], NoPTR: true}, nil, have, false, true)
	if f.updates != n || len(f.get("sw1-vlan10.net.example", dnsTypeA)) != 1 {
		t.Fatal("a record that was there before was taken out")
	}

	// the wrong key: refused, given up on after a few, and nothing is taken for registered
	bad := &IfDNSConfig{Domains: []IfDNSDomain{{Domain: "net.example", Key: "k1:d3JvbmdzZWNyZXQ="}}, NoPTR: true}
	many := []IfDNSDev{{Name: "x", Host: "x", Known: true}}
	for i := 0; i < 60; i++ {
		many[0].Ifs = append(many[0].Ifs, IfDNSIf{"Vlan" + string(rune('A'+i%26)) + strings.Repeat("a", i/26+1), []string{"10.2.0.1"}})
	}
	rep, have = ifDNSRun(r, bad, many, nil, false, false)
	if rep.Counts[IfDNSFailed] != 60 || len(have) != 0 {
		t.Fatalf("%v %v", rep.Counts, have)
	}
}

func TestIfDNSPlanPTR(t *testing.T) {
	cfg := &IfDNSConfig{Domains: []IfDNSDomain{{Domain: "a.example"}, {Domain: "b.example"}, {Domain: "10.in-addr.arpa", Key: "k"}}}
	devs := []IfDNSDev{{Name: "z", Host: "z", Known: true, Ifs: []IfDNSIf{{"Vlan1", []string{"10.0.0.1"}}}}, {Name: "a", Host: "a", Known: true, Ifs: []IfDNSIf{{"Vlan1", []string{"10.0.0.1"}}}}}
	var ptr []string
	n := 0
	for _, s := range ifDNSPlan(cfg, devs, nil) {
		if s.typ == dnsTypePTR {
			ptr = append(ptr, s.name+" "+strings.Join(s.want, ","))
		} else {
			n++
		}
	}
	if !reflect.DeepEqual(ptr, []string{"1.0.0.10.in-addr.arpa a-vlan1.a.example"}) || n != 4 {
		t.Fatal(ptr, n)
	}
	z := &ifDNSZones{keys: map[string]*tsigKey{"a.example": {Name: "a"}, "10.in-addr.arpa": {Name: "rev"}}, bad: map[string]error{}, def: "a.example"}
	for zone, want := range map[string]string{"0.0.10.in-addr.arpa": "rev", "10.in-addr.arpa": "rev", "168.192.in-addr.arpa": "a"} {
		if k, _ := z.keyFor(zone, ""); k == nil || k.Name != want {
			t.Errorf("%s: %+v", zone, k)
		}
	}
}

func TestIfDNSKeyIsSecret(t *testing.T) {
	b, _ := json.Marshal(IfDNSDomain{Domain: "a", Key: "s"})
	if !strings.Contains(string(b), `"key":`) { // the name the pages and MCP hide
		t.Fatal(string(b))
	}
}

func TestIfDNSRenames(t *testing.T) { // from host-eth-0 to host-eth0, as v422 did
	f := newFakeDNS(t, "net.example", nil)
	r := testRegistrar(t, f, nil)
	cfg := &IfDNSConfig{Domains: []IfDNSDomain{{Domain: "net.example"}}, NoPTR: true, Rules: []IfDNSRule{{"*", "{host}-{type}-{port}"}}}
	devs := []IfDNSDev{{Name: "h1", Host: "h1", Known: true, Ifs: []IfDNSIf{{"eth0", []string{"10.0.0.1/24"}}}}}
	_, have := ifDNSRun(r, cfg, devs, nil, false, false)
	if len(f.get("h1-eth-0.net.example", dnsTypeA)) != 1 {
		t.Fatal(have)
	}
	cfg.Rules = nil
	_, have = ifDNSRun(r, cfg, devs, have, false, false)
	if len(f.get("h1-eth-0.net.example", dnsTypeA)) != 0 || len(f.get("h1-eth0.net.example", dnsTypeA)) != 1 || len(have) != 1 {
		t.Fatal(have)
	}
}

func TestIfDNSLeavesAGoodPTR(t *testing.T) { // Replace is on, and still: a PTR whose name has the address is right as it is
	f := newFakeDNS(t, "net.example", nil)
	f.mu.Lock()
	f.rev = "10.in-addr.arpa"
	f.mu.Unlock()
	r := testRegistrar(t, f, nil)
	cfg := &IfDNSConfig{Domains: []IfDNSDomain{{Domain: "net.example"}}, Replace: true}
	devs := []IfDNSDev{{Name: "h1", Host: "h1", Known: true, Ifs: []IfDNSIf{{"eth0", []string{"10.0.0.1/24"}}, {"eth1", []string{"10.0.0.2/24"}}}}}
	f.set("1.0.0.10.in-addr.arpa", dnsTypePTR, "files.net.example")
	f.set("files.net.example", dnsTypeA, "10.0.0.1")
	f.set("2.0.0.10.in-addr.arpa", dnsTypePTR, "gone.net.example") // nothing at that name any more
	rep, have := ifDNSRun(r, cfg, devs, nil, false, false)
	if got := f.get("1.0.0.10.in-addr.arpa", dnsTypePTR); len(got) != 1 || got[0] != "files.net.example" {
		t.Fatalf("%v %+v", got, rep)
	}
	if got := f.get("2.0.0.10.in-addr.arpa", dnsTypePTR); len(got) != 1 || got[0] != "h1-eth1.net.example" {
		t.Fatalf("%v %+v", got, rep)
	}
	if rep.Counts[IfDNSConflict] != 1 || rep.Counts[IfDNSChanged] != 1 || rep.Counts[IfDNSAdded] != 2 || len(have) != 3 {
		t.Fatalf("%+v %v", rep, have)
	}
	// the one it wrote is its own, and follows a new name though the old name still points back at this moment
	devs[0].Host = "h2"
	if ifDNSRun(r, cfg, devs, have, false, false); f.get("2.0.0.10.in-addr.arpa", dnsTypePTR)[0] != "h2-eth1.net.example" {
		t.Fatal(f.get("2.0.0.10.in-addr.arpa", dnsTypePTR))
	}
	for n, w := range map[string]string{"1.0.0.10.in-addr.arpa": "10.0.0.1", "1.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.8.b.d.0.1.0.0.2.ip6.arpa": "2001:db8::1", "x": "invalid IP"} {
		if got := ptrAddr(n).String(); got != w {
			t.Errorf("%s: %s", n, got)
		}
	}
}

func TestIfDNSOthersZone(t *testing.T) { // the reverse zone of a public address is the provider's
	key, _ := parseTSIGSpec("k1:c2VjcmV0c2VjcmV0")
	mine := newFakeDNS(t, "net.example", nil)
	r := testRegistrar(t, mine, nil)
	z := newIfDNSZones(r, &IfDNSConfig{Domains: []IfDNSDomain{{Domain: "net.example"}, {Domain: "113.0.203.in-addr.arpa"}}})
	z.keys["113.0.203.in-addr.arpa"] = key
	host := z.find(&rrset{name: "net.example", domain: "net.example", typ: dnsTypeA}).z.Host
	for _, c := range []struct {
		ptr, zone, host string
		want            bool
	}{
		{"9.247.64.174.in-addr.arpa", "247.64.174.in-addr.arpa", "ns.provider.example", true},
		{"9.247.64.174.in-addr.arpa", "247.64.174.in-addr.arpa", host, false},                // on our own server
		{"9.113.0.203.in-addr.arpa", "113.0.203.in-addr.arpa", "ns.provider.example", false}, // it has a row
		{"9.0.0.10.in-addr.arpa", "10.in-addr.arpa", "ns2.net.example", false},               // private: ours, wherever it is
		{"9.0.64.100.in-addr.arpa", "64.100.in-addr.arpa", "ns2.net.example", false},
		{strings.Repeat("0.", 24) + "8.b.d.0.1.0.0.2.ip6.arpa", "8.b.d.0.1.0.0.2.ip6.arpa", "ns.provider.example", true},
		{strings.Repeat("0.", 24) + "0.0.0.0.0.0.d.f.ip6.arpa", "d.f.ip6.arpa", "ns2.net.example", false},
	} {
		if got := z.others(c.ptr, c.zone, c.host); got != c.want {
			t.Errorf("%s on %s: %v", c.zone, c.host, got)
		}
	}
	// on the server of the domain it is registered like any other
	mine.mu.Lock()
	mine.rev = "174.in-addr.arpa"
	mine.mu.Unlock()
	devs := []IfDNSDev{{Name: "fw", Host: "fw", Known: true, Ifs: []IfDNSIf{{"wan1", []string{"174.64.247.9/24"}}}}}
	rep, _ := ifDNSRun(r, &IfDNSConfig{Domains: []IfDNSDomain{{Domain: "net.example"}}}, devs, nil, false, false)
	if rep.Counts[IfDNSAdded] != 2 || rep.Counts[IfDNSFailed] != 0 {
		t.Fatalf("%+v", rep)
	}
}

func TestIfDNSFindsTheReverseZone(t *testing.T) { // fdf5:168:0:5::30 in a zone for all of fdf5::/16
	cfg := &IfDNSConfig{Domains: []IfDNSDomain{{Domain: "net.example"}}}
	devs := []IfDNSDev{{Name: "h1", Host: "h1", Known: true, Ifs: []IfDNSIf{{"eth0", []string{"fdf5:168:0:5::30/64"}}}}}
	const ptr = "0.3.0.0.0.0.0.0.0.0.0.0.0.0.0.0.5.0.0.0.0.0.0.0.8.6.1.0.5.f.d.f.ip6.arpa"
	check := func(f *fakeDNS, r *dnsReg) {
		t.Helper()
		rep, _ := ifDNSRun(r, cfg, devs, nil, false, false)
		if got := f.get(ptr, dnsTypePTR); rep.Counts[IfDNSAdded] != 2 || len(got) != 1 {
			t.Fatalf("%v %+v", got, rep)
		}
	}
	set := func(f *fakeDNS, rev string, bare bool) {
		f.mu.Lock()
		f.rev, f.bare = rev, bare
		f.mu.Unlock()
	}
	f := newFakeDNS(t, "net.example", nil)
	set(f, "5.f.d.f.ip6.arpa", true) // names in it are answered without an SOA record: the zone is found by going up
	check(f, testRegistrar(t, f, nil))

	// the resolver knows nothing of the zone, the primary of the domain has it
	main := newFakeDNSAt(t, "127.0.0.2", "0", "net.example", nil)
	set(main, "5.f.d.f.ip6.arpa", false)
	res := newFakeDNSAt(t, "127.0.0.1", main.port, "net.example", nil)
	res.set("ns.net.example", dnsTypeA, "127.0.0.2")
	check(main, testRegistrar(t, res, nil))

	// nobody has it
	set(main, "", false)
	main.set(ptr, dnsTypePTR)
	rep, _ := ifDNSRun(testRegistrar(t, res, nil), cfg, devs, nil, false, false)
	if rep.Counts[IfDNSNoZone] != 1 || rep.Counts[IfDNSFailed] != 0 {
		t.Fatalf("%+v", rep)
	}
}
