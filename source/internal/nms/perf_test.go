package nms

import (
	"encoding/json"
	"fmt"
	"testing"

	"indir/device"
)

func perfSnap(n int, at int64) *Snapshot {
	sn := &Snapshot{Device: "sw1", Node: "n1", At: at, Status: "ok", PortsAt: at, FactsAt: at}
	for i := 0; i < n; i++ {
		st := map[string]any{}
		cf := map[string]any{}
		for k := 0; k < 40; k++ {
			st[fmt.Sprint("attr_", k)] = fmt.Sprint("value ", k, " of ", i)
			cf[fmt.Sprint("cfg_", k)] = k * i
		}
		up := true
		sn.Ports = append(sn.Ports, device.Port{Interface: device.Interface{Name: fmt.Sprintf("1/1/%d", i), Description: "uplink", AdminUp: &up, OperUp: &up, SpeedMbps: 25000, MAC: "aa:bb:cc:dd:ee:ff"},
			Counters:   device.Counters{InOctets: int64(i) * at, OutOctets: int64(i) * at, InPackets: at, All: map[string]any{"rx_bytes": at, "tx_bytes": at, "rx_dropped": 1, "tx_dropped": 2}},
			Properties: map[string]any{"status": st, "configuration": cf}})
	}
	return sn
}

func perfSample(at int64, n int) Sample {
	s := Sample{T: at, Node: "n1", If: map[string][10]int64{}}
	for i := 0; i < n; i++ {
		s.If[fmt.Sprintf("1/1/%d", i)] = [10]int64{at * 100, at * 90, at, at, 0, 0, 0, 0, 0, 0}
	}
	return s
}

func BenchmarkSnapshotMarshal(b *testing.B) {
	sn := perfSnap(56, 1000)
	j, _ := json.Marshal(sn)
	b.SetBytes(int64(len(j)))
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		json.Marshal(sn)
	}
}

func BenchmarkSnapshotUnmarshal(b *testing.B) {
	j, _ := json.Marshal(perfSnap(56, 1000))
	b.SetBytes(int64(len(j)))
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		var s Snapshot
		json.Unmarshal(j, &s)
	}
}

func BenchmarkChanges(b *testing.B) {
	o, n := perfSnap(56, 1000), perfSnap(56, 1060)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		Changes(o, n)
	}
}

func BenchmarkSampleOf(b *testing.B) {
	n := perfSnap(56, 1060)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		SampleOf(n)
	}
}

func BenchmarkLight(b *testing.B) {
	n := perfSnap(56, 1060)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		light(n)
	}
}

func BenchmarkSaveSnapshot(b *testing.B) {
	st, _ := NewStore(b.TempDir())
	n := perfSnap(56, 1060)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		st.SaveSnapshot(n)
	}
}

func BenchmarkAppend(b *testing.B) {
	st, _ := NewStore(b.TempDir())
	s := perfSample(86400*20000+5, 56)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		st.Append("sw1", s)
	}
}

func perfStore(b *testing.B, days int) (*Store, int64, int64) {
	st, _ := NewStore(b.TempDir())
	t0 := int64(86400 * 20000)
	for d := 0; d < days; d++ {
		for k := 0; k < 1440; k++ {
			st.Append("sw1", perfSample(t0+int64(d*86400+k*60), 56))
		}
	}
	return st, t0, t0 + int64(days*86400)
}

func BenchmarkSamplesDay(b *testing.B) {
	st, t0, t1 := perfStore(b, 1)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		st.Samples("sw1", t0, t1)
	}
}

func BenchmarkSamples7d(b *testing.B) {
	st, t0, t1 := perfStore(b, 7)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		st.Samples("sw1", t0, t1)
	}
}

func BenchmarkIfSeries7d(b *testing.B) {
	st, t0, t1 := perfStore(b, 7)
	smp := st.Samples("sw1", t0, t1)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ser := IfSeriesRates(DataOnly(smp), "1/1/7", 180, device.LinkRate{})
		Thin(ser, 600)
	}
}

func BenchmarkSplitBatch(b *testing.B) {
	bt := &replBatch{From: "n", Samples: map[string][]Sample{}, Snaps: map[string]*Snapshot{}}
	for d := 0; d < 40; d++ {
		name := fmt.Sprintf("sw%02d", d)
		bt.Snaps[name] = perfSnap(56, 1000)
		bt.Samples[name] = []Sample{perfSample(1000, 56), perfSample(1060, 56)}
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		splitBatch(bt, replMaxBytes)
	}
}

func TestCachedSamplesShared(t *testing.T) {
	st, _ := NewStore(t.TempDir())
	t0 := int64(86400 * 20000)
	for k := 0; k < 10; k++ {
		st.Append("sw1", Sample{T: t0 + int64(k*60)})
	}
	a := cachedSamples(st, "sw1", t0, t0+600, 0, false)
	b := cachedSamples(st, "sw1", t0+1, t0+601, 0, false)
	if len(a) != 10 || len(b) != 10 || &a[0] != &b[0] {
		t.Fatalf("%d %d, not one read", len(a), len(b))
	}
	if c := cachedSamples(st, "sw2", t0, t0+600, 0, false); len(c) != 0 {
		t.Fatal("another device")
	}
}

func BenchmarkSamplesLast3min(b *testing.B) {
	st, t0, t1 := perfStore(b, 1)
	_ = t0
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		st.Samples("sw1", t1-180-3600*12, t1-3600*12)
	}
}

func TestEventsByDevice(t *testing.T) {
	st, _ := NewStore(t.TempDir())
	var evs []Event
	for i := 0; i < 50; i++ {
		evs = append(evs, Event{T: int64(100 + i), Device: fmt.Sprint("sw", i%5), Kind: "k", Severity: "info", Text: `a "device":"sw1" in the text`})
	}
	if err := st.AddEvents(evs); err != nil {
		t.Fatal(err)
	}
	if got := st.Events("sw1", 0, 1000, 0); len(got) != 10 {
		t.Fatalf("%d", len(got))
	}
	if got := st.Events("sw", 0, 1000, 0); len(got) != 0 {
		t.Fatalf("a part of a name: %d", len(got))
	}
	if got := st.Events("", 0, 1000, 0); len(got) != 50 {
		t.Fatalf("all: %d", len(got))
	}
}

func TestSamplesGap(t *testing.T) {
	st, _ := NewStore(t.TempDir())
	t0 := int64(86400 * 20000)
	for k := 0; k < 600; k++ {
		st.Append("sw1", Sample{T: t0 + int64(k*60), If: IfCounters{"a": {int64(k)}}})
	}
	all := st.Samples("sw1", t0, t0+36000)
	thin := st.SamplesGap("sw1", t0, t0+36000, 600, false)
	if len(all) != 600 || len(thin) < 55 || len(thin) > 61 {
		t.Fatalf("%d of %d", len(thin), len(all))
	}
	for i := 1; i < len(thin); i++ {
		if d := thin[i].T - thin[i-1].T; d < 600 || d > 660 {
			t.Fatalf("%d apart", d)
		}
		if thin[i].If["a"][0] != (thin[i].T-t0)/60 {
			t.Fatal("counters of another sample")
		}
	}
	if thin[0].T != t0 {
		t.Fatal("first not kept")
	}
}

func BenchmarkSamples7dThin(b *testing.B) {
	st, t0, t1 := perfStore(b, 7)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		st.SamplesGap("sw1", t0, t1, 252, false)
	}
}

// A poll that carries no interface counters does not take the place of one that does, and the counters can be left out.
func TestSamplesGapPollsWithoutCounters(t *testing.T) {
	st, _ := NewStore(t.TempDir())
	t0 := int64(86400 * 20000)
	for k := 0; k < 100; k++ {
		s := Sample{T: t0 + int64(k*60), CPU: new(float64)}
		if k%2 == 0 {
			s.If = IfCounters{"a": {int64(k)}}
		}
		st.Append("sw1", s)
	}
	thin := st.SamplesGap("sw1", t0, t0+6000, 600, false)
	n := 0
	for _, x := range thin {
		if len(x.If) > 0 {
			n++
		}
	}
	if n < 8 {
		t.Fatalf("%d samples with counters of %d", n, len(thin))
	}
	for _, x := range st.SamplesGap("sw1", t0, t0+6000, 0, true) {
		if x.If != nil || x.CPU == nil {
			t.Fatalf("no_if: %+v", x)
		}
	}
}

func BenchmarkSearchHere300(b *testing.B) {
	st, _ := NewStore(b.TempDir())
	for i := 0; i < 300; i++ {
		sn := perfSnap(56, 1000)
		sn.Device = fmt.Sprintf("sw%03d", i)
		for k := 0; k < 200; k++ {
			sn.Routes = append(sn.Routes, device.Route{Prefix: fmt.Sprintf("10.%d.%d.0/24", i%250, k), NextHop: "10.0.0.1", Interface: "1/1/1", Protocol: "bgp"})
		}
		sn.Facts = &device.Facts{Hostname: sn.Device, Vendor: "Aruba", Model: "8360"}
		st.SaveSnapshot(sn)
	}
	s := &Service{Store: st, devs: map[string]*devState{}}
	q := ParseQuery("10.77.5.1")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.searchHere(q)
	}
}

// What a search reads of a snapshot is the same with and without the interfaces' properties and counters.
func TestStripPortExtras(t *testing.T) {
	sn := perfSnap(5, 1000)
	sn.Routes = []device.Route{{Prefix: "10.0.0.0/24", NextHop: "10.0.0.1", Raw: map[string]any{"a": "b{c}", "n": 1}}, {Prefix: "10.0.1.0/24", Raw: map[string]any{"z": 1}}}
	sn.Facts = &device.Facts{Hostname: "a\"b{c}", Vendor: "x"}
	sn.Ports[0].Description = `has "properties": and {braces} in it`
	sn.Ports[2].Properties = nil
	sn.Ports[3].Counters = device.Counters{}
	b, _ := json.Marshal(sn)
	var full, lite Snapshot
	if err := json.Unmarshal(b, &full); err != nil {
		t.Fatal(err)
	}
	sb := stripPortExtras(b)
	if len(sb) > len(b)/3 {
		t.Errorf("%d of %d bytes left", len(sb), len(b))
	}
	if err := json.Unmarshal(sb, &lite); err != nil {
		t.Fatal(err, string(sb[:300]))
	}
	for i := range full.Ports {
		full.Ports[i].Properties, full.Ports[i].Counters = nil, device.Counters{}
	}
	for i := range full.Routes {
		full.Routes[i].Raw = nil
	}
	fj, _ := json.Marshal(full)
	lj, _ := json.Marshal(lite)
	if string(fj) != string(lj) {
		t.Errorf("differs:\n%s\n%s", fj[:400], lj[:400])
	}
	if string(stripPortExtras([]byte(`{"a":"unfinished`))) != `{"a":"unfinished` {
		t.Error("odd input changed")
	}
}

func perfNode(b testing.TB, n int) *Store {
	st, _ := NewStore(b.TempDir())
	for i := 0; i < n; i++ {
		sn := perfSnap(56, 1000)
		sn.Device = fmt.Sprintf("sw%03d", i)
		for k := 0; k < 500; k++ {
			sn.Routes = append(sn.Routes, device.Route{Prefix: fmt.Sprintf("10.%d.%d.0/24", i%250, k%250), NextHop: "10.0.0.1", Interface: "1/1/1", Protocol: "bgp", Raw: map[string]any{"a": "b", "c": k}})
		}
		sn.Probes = []device.Probe{{ID: "ping", State: "ok"}}
		st.SaveSnapshot(sn)
	}
	return st
}

func BenchmarkSnapshotsAll(b *testing.B) {
	st := perfNode(b, 100)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		n := 0
		for _, sn := range st.Snapshots() {
			n += len(sn.Ports)
		}
	}
}

func BenchmarkEachSnapshotView(b *testing.B) {
	st := perfNode(b, 100)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		n := 0
		st.EachSnapshotView(func(sn *Snapshot) { n += len(sn.Ports) })
	}
}

func TestEachSnapshotView(t *testing.T) {
	st := perfNode(t, 3)
	n := 0
	st.EachSnapshotView(func(sn *Snapshot) {
		n++
		if sn.Device == "" || sn.At != 1000 || len(sn.Ports) != 56 || len(sn.Probes) != 1 || sn.Ports[3].Name != "1/1/3" || sn.Ports[3].Properties != nil || sn.Routes != nil {
			t.Errorf("%+v", sn)
		}
	})
	if n != 3 {
		t.Fatal(n)
	}
}

func BenchmarkPacked(b *testing.B) {
	sn := perfSnap(114, 1000)
	for k := 0; k < 2600; k++ {
		sn.Routes = append(sn.Routes, device.Route{Prefix: fmt.Sprintf("10.%d.%d.0/24", k/250, k%250), Raw: map[string]any{"prefix": "x", "metric": k, "nexthops": map[string]any{"a": "b"}}})
	}
	sn.RoutesAt = 1000
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		packed(sn)
	}
}
