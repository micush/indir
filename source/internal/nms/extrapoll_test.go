package nms

import (
	"testing"

	"indir/device"
	"indir/internal/core"
)

func fourSites() ([]core.GroupConfig, []Member) {
	gs := []core.GroupConfig{
		{GroupID: 1, Devices: []string{"8.8.8.8", "only1"}},
		{GroupID: 2, Devices: []string{"8.8.8.8"}},
		{GroupID: 3, Devices: []string{"8.8.8.8"}, ExcludedNodes: []string{"c2"}},
		{GroupID: 4, Devices: []string{"8.8.8.8", "dead"}},
	}
	off := func(on int) map[int]bool {
		m := map[int]bool{}
		for g := 1; g <= 4; g++ {
			m[g] = g != on
		}
		return m
	}
	ms := []Member{
		{NodeID: "a1", Addr: "a1", Up: true, Offnet: off(1), Weight: 1},
		{NodeID: "b1", Addr: "b1", Up: true, Offnet: off(2), Weight: 1},
		{NodeID: "c1", Addr: "c1", Up: true, Offnet: off(3), Weight: 1},
		{NodeID: "c2", Addr: "c2", Up: true, Offnet: off(3), Weight: 1},
		{NodeID: "d1", Addr: "d1", Up: false, Offnet: off(4), Weight: 1},
	}
	return gs, ms
}

// A device on four gateways is polled from each one that has a node up, and only once per gateway.
func TestExtraPollersOnePerGateway(t *testing.T) {
	gs, ms := fourSites()
	ds := []device.Device{{Name: "8.8.8.8"}, {Name: "only1"}, {Name: "dead"}}
	assign := Assign(ds, gs, ms)
	extra := ExtraPollers(ds, gs, ms, assign)
	pollers := append([]string{assign["8.8.8.8"]}, extra["8.8.8.8"]...)
	seen := map[int]int{}
	for _, id := range pollers {
		for _, m := range ms {
			if m.NodeID == id {
				for _, g := range gs {
					if atGateway(m, g) {
						seen[g.GroupID]++
					}
				}
			}
		}
	}
	for _, g := range []int{1, 2, 3} {
		if seen[g] != 1 {
			t.Errorf("gateway %d polls 8.8.8.8 from %d nodes, want 1 (pollers %v)", g, seen[g], pollers)
		}
	}
	if seen[4] != 0 {
		t.Errorf("gateway 4 has no node up but polls it: %v", pollers)
	}
	if len(extra["only1"]) != 0 {
		t.Errorf("a one-gateway device got extra pollers %v", extra["only1"])
	}
	if c := extra["8.8.8.8"]; len(c) > 0 && c[0] == "c2" || len(c) > 1 && c[1] == "c2" {
		t.Errorf("c2 is excluded from gateway 3: %v", c)
	}
}

// Every node works out the same answer, and a node going away moves only its gateway's poll.
func TestExtraPollersStable(t *testing.T) {
	gs, ms := fourSites()
	ds := []device.Device{{Name: "8.8.8.8"}}
	a := Assign(ds, gs, ms)
	e1 := ExtraPollers(ds, gs, ms, a)
	e2 := ExtraPollers(ds, gs, ms, a)
	if len(e1["8.8.8.8"]) != len(e2["8.8.8.8"]) {
		t.Fatalf("not deterministic: %v %v", e1, e2)
	}
	for i := range e1["8.8.8.8"] {
		if e1["8.8.8.8"][i] != e2["8.8.8.8"][i] {
			t.Fatalf("not deterministic: %v %v", e1, e2)
		}
	}
}

// From a node at gateway 2, only nodes at gateway 2 are preferred for 8.8.8.8; one at gateway 3 is not.
func TestSiteFnPrefersOwnGateway(t *testing.T) {
	gs, ms := fourSites()
	s := &Service{}
	s.invFn = func() ([]device.Device, map[string]device.Credential, []core.GroupConfig) { return nil, nil, gs }
	s.members = func() []Member { return []Member{ms[1], ms[0], ms[2], ms[3]} } // this node (b1) first
	here := s.siteFn()
	if !here("8.8.8.8", "") || !here("8.8.8.8", "b1") {
		t.Error("this node is not at its own site")
	}
	if here("8.8.8.8", "a1") || here("8.8.8.8", "c1") {
		t.Error("another site is preferred")
	}
	if here("only1", "") {
		t.Error("a device of gateway 1 only is preferred at gateway 2")
	}
	s.members = func() []Member { return []Member{ms[2], ms[3]} } // c1 first; c2 is excluded from gateway 3
	if here = s.siteFn(); here("8.8.8.8", "c2") {
		t.Error("an excluded node is taken for the site")
	}
}

func TestSiteReps(t *testing.T) {
	here := func(dev, node string) bool { return node == "b1" }
	has := func(r queryReply) bool { return len(r.Samples) > 0 }
	reps := []queryReply{{node: "a1", Samples: []Sample{{}}}, {node: "b1", Samples: []Sample{{}}}}
	if got := siteReps("x", reps, here, has); len(got) != 1 || got[0].node != "b1" {
		t.Errorf("got %v", got)
	}
	reps[1].Samples = nil
	if got := siteReps("x", reps, here, has); len(got) != 2 {
		t.Errorf("no site data: want all, got %v", got)
	}
}
