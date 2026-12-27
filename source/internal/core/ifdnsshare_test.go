package core

import (
	"fmt"
	"testing"
	"time"
)

func TestIfDNSShareOwner(t *testing.T) {
	sh := &IfDNSShare{Self: "a", Nodes: []IfDNSNode{{Node: "a"}, {Node: "b", Cant: []string{"x.example"}}, {Node: "c"}, {Node: "d", None: true}}}
	n := map[string]int{}
	for i := range 3000 {
		n[sh.Owner(fmt.Sprintf("h%d.y.example", i), "y.example")]++
		if o := sh.Owner(fmt.Sprintf("h%d.x.example", i), "x.example"); o == "b" || o == "d" {
			t.Fatal(o)
		}
	}
	if n["d"] != 0 || n["a"] < 800 || n["b"] < 800 || n["c"] < 800 {
		t.Fatal(n)
	}
	sh.Nodes = []IfDNSNode{{Node: "a", Cant: []string{"x.example"}}, {Node: "d", None: true}} // nobody can: those that could at all try, so that it is seen
	if o := sh.Owner("h.x.example", "x.example"); o != "a" {
		t.Fatal(o)
	}
}

func TestIfDNSShareRun(t *testing.T) {
	f := newFakeDNS(t, "net.example", nil)
	f.mu.Lock()
	f.rev = "10.in-addr.arpa"
	f.mu.Unlock()
	r := testRegistrar(t, f, nil)
	cfg := &IfDNSConfig{Domains: []IfDNSDomain{{Domain: "net.example"}}}
	devs := []IfDNSDev{{Name: "h1", Host: "h1", Known: true}}
	for i := range 40 {
		devs[0].Ifs = append(devs[0].Ifs, IfDNSIf{fmt.Sprintf("Vlan%d", i), []string{fmt.Sprintf("10.0.0.%d/24", i+1)}})
	}
	nodes := []IfDNSNode{{Node: "a"}, {Node: "b"}, {Node: "c"}}
	var have []IfDNSRec
	names := 0
	for _, n := range nodes {
		rep, res := ifDNSShareRun(r, cfg, devs, nil, false, false, &IfDNSShare{Self: n.Node, Nodes: nodes})
		if rep.Counts[IfDNSAdded] != rep.Names || rep.Names == 0 || len(res.Done) != rep.Names || len(res.Trouble) != 0 {
			t.Fatalf("%s: %+v", n.Node, rep)
		}
		names += rep.Names
		for _, l := range res.Done {
			have = append(have, l...)
		}
	}
	if names != 80 || len(have) != 80 {
		t.Fatal(names, len(have))
	}
	// the names of a node that left are done by the others, and taken out by them too
	for _, n := range nodes[:2] {
		if rep, _ := ifDNSShareRun(r, cfg, nil, have, false, true, &IfDNSShare{Self: n.Node, Nodes: nodes[:2]}); rep.Counts[IfDNSRemoved] != rep.Names {
			t.Fatalf("%+v", rep)
		}
	}
	if len(f.get("h1-vlan7.net.example", dnsTypeA))+len(f.get("8.0.0.10.in-addr.arpa", dnsTypePTR)) != 0 {
		t.Fatal("records are left")
	}
}

func TestIfDNSTroubleAndProbe(t *testing.T) {
	key, _ := parseTSIGSpec("k1:c2VjcmV0c2VjcmV0")
	f := newFakeDNS(t, "net.example", key)
	r := testRegistrar(t, f, nil)
	cfg := &IfDNSConfig{NoPTR: true, Domains: []IfDNSDomain{{Domain: "net.example"}, {Domain: "other.test"}}} // no key: refused.  other.test has no zone
	devs := []IfDNSDev{{Name: "h1", Host: "h1", Known: true, Ifs: []IfDNSIf{{"eth0", []string{"10.0.0.1/24"}}}}}
	_, res := ifDNSShareRun(r, cfg, devs, nil, false, false, nil)
	if len(res.Trouble) != 1 || !res.Trouble[0].Refused || res.Trouble[0].At != "net.example" {
		t.Fatalf("%+v", res.Trouble)
	}
	if cant, none := ifDNSProbe(r, cfg, nil, 5*time.Second); none || len(cant) != 1 || cant[0] != "other.test" {
		t.Fatal(cant, none)
	}
	f.tcp.Close() // it can be asked, and not updated
	if cant, none := ifDNSProbe(r, cfg, nil, 5*time.Second); !none || len(cant) != 2 {
		t.Fatal(cant, none)
	}
	if _, res = ifDNSShareRun(r, cfg, devs, nil, false, false, nil); len(res.Trouble) != 1 || res.Trouble[0].Refused {
		t.Fatalf("%+v", res.Trouble)
	}
}
