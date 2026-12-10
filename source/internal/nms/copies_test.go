package nms

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"indir/device"
)

// Copies that are more than one message may hold go in several, and nothing is lost.
func TestSplitBatch(t *testing.T) {
	b := &replBatch{From: "n1", Samples: map[string][]Sample{}, Snaps: map[string]*Snapshot{}}
	for d := 0; d < 40; d++ {
		name := fmt.Sprintf("sw%02d", d)
		b.Snaps[name] = &Snapshot{Device: name, Detail: strings.Repeat("x", 3000)}
		for k := 0; k < 30; k++ {
			b.Samples[name] = append(b.Samples[name], Sample{T: int64(k), Node: strings.Repeat("n", 100)})
		}
	}
	for i := 0; i < 1200; i++ {
		b.Events = append(b.Events, Event{T: int64(i)})
	}
	const max = 64 << 10
	parts := splitBatch(b, max)
	if len(parts) < 3 {
		t.Fatal("not split:", len(parts))
	}
	for _, p := range parts {
		if j, _ := json.Marshal(p); len(j) > max*5/4 {
			t.Fatal("a message of", len(j), "bytes")
		}
		if p.From != "n1" {
			t.Fatal("from")
		}
	}
	all := joinBatches(parts)
	if len(all.Snaps) != 40 || len(all.Events) != 1200 {
		t.Fatal("lost:", len(all.Snaps), len(all.Events))
	}
	for d, q := range all.Samples {
		if len(q) != 30 || q[0].T != 0 || q[29].T != 29 {
			t.Fatal(d, len(q))
		}
	}
}

// The short snapshots follow the files, and a caller cannot change what the next one is given.
func TestLightSnapshots(t *testing.T) {
	st, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	put := func(status string) {
		if err := st.SaveSnapshot(&Snapshot{Device: "a", Status: status}); err != nil {
			t.Fatal(err)
		}
	}
	put("ok")
	l := st.LightSnapshots()
	if len(l) != 1 || l[0].Status != "ok" {
		t.Fatal(l)
	}
	l[0].Status = "changed"
	if st.LightSnapshots()[0].Status != "ok" {
		t.Fatal("a caller changed the kept one")
	}
	put("warn")
	if st.LightSnapshots()[0].Status != "warn" {
		t.Fatal("the new file was not read")
	}
}

// Answering another node never waits for the dashboard's figures.
func TestOverviewDoesNotWaitForDashboard(t *testing.T) {
	st, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := &Service{Store: st, now: time.Now, devs: map[string]*devState{}}
	if err := st.SaveSnapshot(&Snapshot{Device: "a", Status: "ok"}); err != nil {
		t.Fatal(err)
	}
	if r := s.answer(queryMsg{Op: "overview"}); len(r.Snaps) != 1 || r.Dash != nil {
		t.Fatal(r.Snaps, r.Dash)
	}
	s.wg.Wait()
	if r := s.answer(queryMsg{Op: "overview"}); len(r.Dash) != 1 {
		t.Fatal("not worked out in the background:", r.Dash)
	}
}

func TestLineTime(t *testing.T) {
	for in, want := range map[string]int64{`{"t":123,"n":"x"}`: 123, `{"t":7}`: 7} {
		if got, ok := lineTime([]byte(in)); !ok || got != want {
			t.Error(in, got, ok)
		}
	}
	for _, in := range []string{`{"n":"x","t":1}`, `{"t":`, `{"t":12`, `{"t":-1}`, `{"t":1.5}`, ""} {
		if _, ok := lineTime([]byte(in)); ok {
			t.Error("taken:", in)
		}
	}
}

// A copy that went without its tables (too big for one message) does not take the page's place: the interfaces came and went.
func TestBetterSnap(t *testing.T) {
	full := &Snapshot{At: 100, Ports: nil}
	cp := &Snapshot{At: 101, Light: true}
	for _, c := range []struct {
		c, best             *Snapshot
		cHere, bestHere, ok bool
	}{
		{full, cp, false, true, true},  // the copy is on this site and newer; the full one still wins
		{cp, full, true, false, false}, // and not the other way round
		{full, nil, false, false, true},
		{&Snapshot{At: 200}, full, false, false, true},                            // newer full
		{&Snapshot{At: 5000, Light: true}, &Snapshot{At: 100}, true, false, true}, // the full one is far older: the light one is the news
		{&Snapshot{At: 101}, &Snapshot{At: 100}, false, true, false},              // site first among equals
	} {
		if got := betterSnap(c.c, c.best, c.cHere, c.bestHere); got != c.ok {
			t.Errorf("%+v over %+v: %v", c.c, c.best, got)
		}
	}
	if !light(&Snapshot{}).Light {
		t.Error("light does not say so")
	}
}

// A snapshot for a page has no interface properties and no raw routes, the one it is made from keeps them, and what the page shows is the same.
func TestLean(t *testing.T) {
	sn := perfSnap(4, 1000)
	sn.Routes = []device.Route{{Prefix: "10.0.0.0/24", NextHop: "10.0.0.1", Raw: map[string]any{"a": 1}}}
	l := lean(sn)
	if l.Ports[1].Properties != nil || l.Ports[1].Counters.All != nil || l.Routes[0].Raw != nil {
		t.Fatal("not lean")
	}
	if l.Ports[1].Name != sn.Ports[1].Name || l.Ports[1].Counters.InOctets != sn.Ports[1].Counters.InOctets || l.Routes[0].Prefix != "10.0.0.0/24" || l.At != sn.At {
		t.Fatal("changed what is shown")
	}
	if sn.Ports[1].Properties == nil || sn.Ports[1].Counters.All == nil || sn.Routes[0].Raw == nil {
		t.Fatal("the original lost them")
	}
	a, _ := json.Marshal(sn)
	b, _ := json.Marshal(l)
	if len(b) > len(a)/5 {
		t.Errorf("%d of %d bytes", len(b), len(a))
	}
}

func TestPackedRoundTrip(t *testing.T) {
	sn := perfSnap(20, 1000)
	sn.Routes = []device.Route{{Prefix: "10.0.0.0/24", Raw: map[string]any{"a": "b", "n": 1.0}}, {Prefix: "10.0.1.0/24"}, {Prefix: "10.0.2.0/24", Raw: map[string]any{"z": []any{"x"}}}}
	sn.RoutesAt = 1000
	full, _ := json.Marshal(sn)
	pk := packed(sn)
	if pk.Packed == nil || pk.Ports[3].Properties != nil || pk.Ports[3].Counters.All != nil || pk.Routes[0].Raw != nil || pk.Ports[3].Name != sn.Ports[3].Name || pk.Ports[3].Counters.InOctets != sn.Ports[3].Counters.InOctets {
		t.Fatal("not packed")
	}
	if sn.Packed != nil || sn.Ports[3].Properties == nil || sn.Routes[0].Raw == nil {
		t.Fatal("the original changed")
	}
	pj, _ := json.Marshal(pk)
	if len(pj) > len(full)/2 { // (base64 of gzip; real attributes repeat their names far more than these)
		t.Errorf("%d of %d bytes", len(pj), len(full))
	}
	// through the file and back, and unpacked
	var back Snapshot
	if err := json.Unmarshal(pj, &back); err != nil {
		t.Fatal(err)
	}
	uj, _ := json.Marshal(unpacked(&back))
	var a, b any
	json.Unmarshal(full, &a)
	json.Unmarshal(uj, &b)
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("what comes back is not what went in:\n%.300s\n%.300s", full, uj)
	}
	// carried over a poll that read neither: still there; a poll that read the interfaces again: the new ones
	next := *pk
	if c := packed(&next); c.Packed == nil || c.Packed.Ports == nil || c.Packed.Routes == nil {
		t.Fatal("not carried")
	}
	next.PortsAt = 2000
	if c := packed(&next); c.Packed == nil || c.Packed.Ports != nil || c.Packed.Routes == nil {
		t.Fatalf("stale interfaces kept: %+v", c.Packed)
	}
	if u := unpacked(&Snapshot{Device: "x"}); u == nil || u.Packed != nil {
		t.Fatal("nothing packed")
	}
}

func TestAnswerUnpacks(t *testing.T) {
	sn := perfSnap(3, 1000)
	sn.Device = "sw1"
	st, _ := NewStore(t.TempDir())
	k := packed(sn)
	st.SaveSnapshot(k)
	s := &Service{Store: st, devs: map[string]*devState{"sw1": {last: k}}, owner: map[string]string{}}
	if r := s.answer(queryMsg{Op: "snap", Device: "sw1"}); r.Snap == nil || r.Snap.Ports[1].Properties == nil || r.Snap.Packed != nil {
		t.Fatal("the whole one is not unpacked")
	}
	if r := s.answer(queryMsg{Op: "snap", Device: "sw1", Lean: true}); r.Snap == nil || r.Snap.Ports[1].Properties != nil || r.Snap.Packed != nil {
		t.Fatal("lean has more")
	}
	if l := st.LoadSnapshotLean("sw1"); l == nil || l.Packed != nil || l.Ports[1].Properties != nil || len(l.Ports) != 3 {
		t.Fatal("lean read of a packed file")
	}
}

func TestLightCountsNoBFD(t *testing.T) {
	sn := &Snapshot{Device: "r", Peers: &device.PeerReport{Peers: []device.Peer{
		{Protocol: "bgp", Address: "10.0.0.1", Up: true}, {Protocol: "bgp", Address: "10.0.0.2"},
		{Protocol: "bfd", Address: "10.0.0.1", Up: true}, {Protocol: "bfd", Address: "10.0.0.2"}}}}
	l := light(sn)
	if l.PeersUp != 1 || l.PeersDown != 1 {
		t.Fatalf("up %d down %d, want 1 and 1", l.PeersUp, l.PeersDown)
	}
}
