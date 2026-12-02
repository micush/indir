package nms

import (
	"context"
	"fmt"
	"testing"
	"time"

	"indir/internal/core"
)

func threeNodes() []Member {
	return []Member{{NodeID: "a", Name: "nms-a", Up: true, Offnet: map[int]bool{}}, {NodeID: "b", Name: "nms-b", Up: true, Offnet: map[int]bool{}}, {NodeID: "c", Name: "nms-c", Up: true, Offnet: map[int]bool{}}}
}

// A pin by node ID or host name wins; a pin to a node that is down, or not at the device's site, is ignored.
func TestAssignPins(t *testing.T) {
	ds := devs(30)
	ds[0].PollNode, ds[1].PollNode, ds[2].PollNode = "c", "NMS-B", "zz"
	gs := []core.GroupConfig{{GroupID: 1, Devices: names(ds)}}
	ms := threeNodes()
	a := Assign(ds, gs, ms)
	if a[ds[0].Name] != "c" || a[ds[1].Name] != "b" || a[ds[2].Name] == "" {
		t.Fatalf("pins: %s %s %s", a[ds[0].Name], a[ds[1].Name], a[ds[2].Name])
	}
	ms[2].Up = false
	if a := Assign(ds, gs, ms); a[ds[0].Name] == "c" || a[ds[0].Name] == "" {
		t.Fatalf("a pin to a node that is down: %q", a[ds[0].Name])
	}
}

// Costs spread the polling time: no node ends up far over its fair share, whatever the hashing would have done.
func TestAssignBalancedCosts(t *testing.T) {
	ds := devs(60)
	gs := []core.GroupConfig{{GroupID: 1, Devices: names(ds)}}
	ms := threeNodes()
	costs := map[string]float64{}
	var total float64
	for i, d := range ds {
		c := 0.25
		if i%10 == 0 {
			c = 16 // six slow devices
		}
		costs[d.Name] = c
		total += c
	}
	a := AssignBalanced(ds, gs, ms, costs)
	load := map[string]float64{}
	for _, d := range ds {
		load[a[d.Name]] += costs[d.Name]
	}
	for _, m := range ms {
		if l := load[m.NodeID]; l > total/3*(1+balanceSlack)+16 {
			t.Errorf("node %s carries %.1f s of %.1f", m.NodeID, l, total)
		}
	}
	// the same inputs, in another order of members, give the same answer (every node computes it)
	b := AssignBalanced(ds, gs, []Member{ms[2], ms[0], ms[1]}, costs)
	for k, v := range a {
		if b[k] != v {
			t.Fatalf("%s: %s and %s", k, v, b[k])
		}
	}
}

func TestNextCost(t *testing.T) {
	c := nextCost(0, 0.9) // 1 s step
	if c != 1 {
		t.Fatal(c)
	}
	for _, took := range []float64{0.8, 1.2, 1.5, 0.6} { // within the step, by a quarter of a factor of two either way
		if c = nextCost(c, took); c != 1 {
			t.Fatalf("%.1f: %v", took, c)
		}
	}
	if c = nextCost(c, 3.5); c != 4 {
		t.Fatal(c)
	}
	if c = nextCost(c, 0.01); c != costStep {
		t.Fatal(c)
	}
}

// What one node polls reaches the device's second node: its samples, events and snapshot; the merged events count it once.
func TestReplicaCopies(t *testing.T) {
	clk := &clock{t: time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)}
	n := &fakeNet{now: clk.now, gi2Up: map[string]bool{}, probeBad: map[string]bool{}, dead: map[string]bool{}, fanState: map[string]string{}, serial: map[string]string{}, opens: map[string]int{}}
	ds := devs(4)
	for i := range ds {
		ds[i].Credential = "x"
		ds[i].PollNode = "a" // all on a, so b is every device's second node
		n.gi2Up[ds[i].Name], n.fanState[ds[i].Name], n.serial[ds[i].Name] = true, "ok", "PSU-A"
	}
	ms := []Member{{NodeID: "a", Up: true, Offnet: map[int]bool{}}, {NodeID: "b", Up: true, Offnet: map[int]bool{}}}
	A, B := testService(t, "a", n, clk, ds, &ms), testService(t, "b", n, clk, ds, &ms)
	down := true
	A.replSend = func(_ context.Context, node string, b *replBatch) error {
		if node != "b" {
			return fmt.Errorf("sent to %s", node)
		}
		if down {
			return errNoPeer
		}
		return B.takeReplica(b)
	}
	for i := 0; i < 4; i++ {
		A.roundAndWait(t)
		B.roundAndWait(t)
		if i == 1 {
			n.mu.Lock()
			n.gi2Up[ds[0].Name] = false // an event on a
			n.mu.Unlock()
		}
		clk.add(61 * time.Second)
	}
	if got := B.Store.Samples(ds[0].Name, clk.now().Unix()-86400, clk.now().Unix()); len(got) != 0 {
		t.Fatalf("b has samples before it answered: %d", len(got))
	}
	down = false
	A.lastFlush = time.Time{}
	A.roundAndWait(t)
	smpA, smpB := A.Store.Samples(ds[0].Name, clk.now().Unix()-86400, clk.now().Unix()), B.Store.Samples(ds[0].Name, clk.now().Unix()-86400, clk.now().Unix())
	if len(smpA) < 4 || len(smpB) < len(smpA)-1 { // the last round's sample may still be waiting
		t.Fatalf("samples: a %d, b %d", len(smpA), len(smpB))
	}
	if sn := B.Store.LoadSnapshot(ds[0].Name); sn == nil || sn.Node != "a" {
		t.Fatalf("snapshot on b: %+v", sn)
	}
	evA, evB := A.Store.Events(ds[0].Name, 0, 1<<40, 100), B.Store.Events(ds[0].Name, 0, 1<<40, 100)
	if len(evA) == 0 || len(evB) != len(evA) {
		t.Fatalf("events: a %d, b %d", len(evA), len(evB))
	}
	// the merge: both nodes' events, once
	reps := []queryReply{{Events: evA}, {Events: evB}}
	A.fanFn = func(context.Context, queryMsg, time.Duration) ([]queryReply, []NodeError) { return reps, nil }
	if got, _ := A.Events(context.Background(), ds[0].Name, 0, 1<<40, 100); len(got) != len(evA) {
		t.Fatalf("merged %d, want %d", len(got), len(evA))
	}
}
