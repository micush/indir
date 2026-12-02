package nms

import (
	"fmt"
	"testing"

	"indir/device"
	"indir/internal/core"
)

func devs(n int) []device.Device {
	out := make([]device.Device, n)
	for i := range out {
		out[i] = device.Device{Name: fmt.Sprintf("sw%03d", i), Platform: "ios"}
	}
	return out
}

func names(ds []device.Device) []string {
	out := make([]string, len(ds))
	for i, d := range ds {
		out[i] = d.Name
	}
	return out
}

func up(ids ...string) []Member {
	var out []Member
	for _, id := range ids {
		out = append(out, Member{NodeID: id, Up: true, Offnet: map[int]bool{}})
	}
	return out
}

func count(a map[string]string) map[string]int {
	c := map[string]int{}
	for _, n := range a {
		c[n]++
	}
	return c
}

// Three nodes at one site share 300 devices about evenly; when one goes away only its devices move, spread over the other two,
// and when it comes back exactly the same devices return to it.
func TestAssignSplitsAndMovesOnlyTheLostNodesDevices(t *testing.T) {
	ds := devs(300)
	gs := []core.GroupConfig{{GroupID: 1, Devices: names(ds)}}
	all := up("a", "b", "c")
	before := Assign(ds, gs, all)
	c := count(before)
	for _, n := range []string{"a", "b", "c"} {
		if c[n] < 70 || c[n] > 130 {
			t.Errorf("node %s polls %d of 300: not about a third (%v)", n, c[n], c)
		}
	}
	down := up("a", "b", "c")
	down[2].Up = false
	after := Assign(ds, gs, down)
	movedToA, movedToB := 0, 0
	for d, was := range before {
		now := after[d]
		if was != "c" && now != was {
			t.Fatalf("%s moved from %s to %s though %s is still up", d, was, now, was)
		}
		if was == "c" {
			switch now {
			case "a":
				movedToA++
			case "b":
				movedToB++
			default:
				t.Fatalf("%s of the lost node went to %q", d, now)
			}
		}
	}
	if movedToA == 0 || movedToB == 0 {
		t.Errorf("the lost node's devices should spread: a got %d, b got %d", movedToA, movedToB)
	}
	back := Assign(ds, gs, all)
	for d, n := range before {
		if back[d] != n {
			t.Fatalf("%s: %s before, %s after the node came back", d, n, back[d])
		}
	}
}

// Every node computes the same owners whatever order it lists the members in (this node first).
func TestAssignIsTheSameOnEveryNode(t *testing.T) {
	ds := devs(100)
	gs := []core.GroupConfig{{GroupID: 1, Devices: names(ds)}}
	a := Assign(ds, gs, up("a", "b", "c"))
	b := Assign(ds, gs, up("c", "a", "b"))
	for d := range a {
		if a[d] != b[d] {
			t.Fatalf("%s: %s on one node, %s on another", d, a[d], b[d])
		}
	}
}

// A device is polled only from the site of its gateway: a node not on the gateway's subnet, or removed from the gateway, never
// polls it.  A device on two gateways may be polled from either site.  A disabled device, or one whose site has nobody up, is not
// polled at all.
func TestAssignKeepsDevicesAtTheirSite(t *testing.T) {
	ds := devs(60)
	gs := []core.GroupConfig{{GroupID: 1, Devices: names(ds[:30])}, {GroupID: 2, Devices: names(ds[30:50]), ExcludedNodes: []string{"b2"}}, {GroupID: 3, Devices: names(ds[50:55])}}
	gs[0].Devices = append(gs[0].Devices, ds[59].Name) // on gateways 1 and 3
	gs[2].Devices = append(gs[2].Devices, ds[59].Name)
	ms := []Member{
		{NodeID: "a1", Up: true, Offnet: map[int]bool{2: true, 3: true}},
		{NodeID: "a2", Up: true, Offnet: map[int]bool{2: true, 3: true}},
		{NodeID: "b1", Up: true, Offnet: map[int]bool{1: true, 3: true}},
		{NodeID: "b2", Up: true, Offnet: map[int]bool{1: true, 3: true}},
		{NodeID: "c1", Up: false, Offnet: map[int]bool{1: true, 2: true}},
	}
	ds[10].Disabled = true
	got := Assign(ds, gs, ms)
	for _, d := range ds[:30] {
		if n := got[d.Name]; d.Disabled {
			if n != "" {
				t.Errorf("disabled %s is polled by %s", d.Name, n)
			}
		} else if n != "a1" && n != "a2" {
			t.Errorf("%s of gateway 1 is polled by %q", d.Name, n)
		}
	}
	for _, d := range ds[30:50] {
		if got[d.Name] != "b1" {
			t.Errorf("%s of gateway 2 is polled by %q (b2 is removed from it)", d.Name, got[d.Name])
		}
	}
	for _, d := range ds[50:55] {
		if n, ok := got[d.Name]; ok {
			t.Errorf("%s of gateway 3 (its only node is down) is polled by %s", d.Name, n)
		}
	}
	if n := got[ds[59].Name]; n != "a1" && n != "a2" {
		t.Errorf("a device on gateways 1 and 3 is polled by %q; site 1 is up", n)
	}
	for _, d := range ds[55:59] {
		if n, ok := got[d.Name]; ok {
			t.Errorf("%s is on no gateway but is polled by %s", d.Name, n)
		}
	}
}

// A node of weight 2 gets about twice the devices of a node of weight 1.
func TestAssignWeights(t *testing.T) {
	ds := devs(3000)
	gs := []core.GroupConfig{{GroupID: 1, Devices: names(ds)}}
	ms := up("big", "small")
	ms[0].Weight = 2
	c := count(Assign(ds, gs, ms))
	if r := float64(c["big"]) / float64(c["small"]); r < 1.7 || r > 2.3 {
		t.Errorf("weight 2 vs 1 gave %v", c)
	}
}
