package nms

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"indir/device"
	"indir/internal/core"
)

// fakeNet is the devices of a test: each answers with counters that grow by 1 MB and 1000 packets a second on Gi1, a temperature,
// a probe and an LLDP neighbor.  What it answers can be changed between rounds.
type fakeNet struct {
	mu       sync.Mutex
	now      func() time.Time
	gi2Up    map[string]bool
	probeBad map[string]bool
	dead     map[string]bool
	fanState map[string]string
	serial   map[string]string
	opens    map[string]int
}

type fakeDrv struct {
	n *fakeNet
	d device.Device
}

func (n *fakeNet) open(d device.Device, c device.Credential) (device.Driver, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.opens[d.Name]++
	if n.dead[d.Name] {
		return nil, fmt.Errorf("no answer from %s", d.Address)
	}
	return &fakeDrv{n: n, d: d}, nil
}

func (f *fakeDrv) Facts(context.Context) (device.Facts, error) {
	return device.Facts{Hostname: f.d.Name, Vendor: "Test", OSVersion: "1.0", UptimeS: 1000}, nil
}
func (f *fakeDrv) Interfaces(context.Context) ([]device.Interface, error) { return nil, nil }
func (f *fakeDrv) Neighbors(context.Context) ([]device.Neighbor, error) {
	return []device.Neighbor{{LocalPort: "Gi1", RemoteName: "core-" + f.d.Name, RemotePort: "Te1", Protocol: "lldp"}}, nil
}
func (f *fakeDrv) Config(context.Context) (string, error)       { return "", nil }
func (f *fakeDrv) Show(context.Context, string) (string, error) { return "", nil }
func (f *fakeDrv) Close(context.Context)                        {}
func (f *fakeDrv) Ports(context.Context) ([]device.Port, error) {
	f.n.mu.Lock()
	defer f.n.mu.Unlock()
	t := f.n.now().Unix()
	up, gi2 := true, f.n.gi2Up[f.d.Name]
	return []device.Port{
		{Interface: device.Interface{Name: "Gi1", OperUp: &up, SpeedMbps: 1000}, Counters: device.Counters{InOctets: t * 1e6, OutOctets: t * 5e5, InPackets: t * 1000, OutPackets: t * 500}},
		{Interface: device.Interface{Name: "Gi2", OperUp: &gi2, SpeedMbps: 1000}},
	}, nil
}
func (f *fakeDrv) Resources(context.Context) (device.Resources, error) {
	f.n.mu.Lock()
	defer f.n.mu.Unlock()
	r := 31.5
	return device.Resources{CPU: &device.CPU{Now: 12}, Memory: []device.Memory{{Name: "Processor", UsedPercent: 40}},
		Sensors: []device.Sensor{{Name: "Inlet", Kind: "temperature", Reading: &r, State: "ok"}, {Name: "Fan 1", Kind: "fan", State: f.n.fanState[f.d.Name]}}}, nil
}
func (f *fakeDrv) SLA(context.Context) ([]device.Probe, error) {
	f.n.mu.Lock()
	defer f.n.mu.Unlock()
	rtt := 20.0
	p := device.Probe{ID: "ipsla:1", Source: "ipsla", Tag: "wan", Target: "10.0.0.1", State: "ok", RTTms: &rtt}
	if f.n.probeBad[f.d.Name] {
		p.State, p.RTTms = "timeout", nil
	}
	return []device.Probe{p}, nil
}
func (f *fakeDrv) Inventory(context.Context) ([]device.Component, error) {
	f.n.mu.Lock()
	defer f.n.mu.Unlock()
	return []device.Component{{Index: "1", Class: "chassis", Name: "Chassis", Serial: "CH1"}, {Index: "2", Class: "psu", Name: "PS1", Serial: f.n.serial[f.d.Name]}}, nil
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time      { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) { c.mu.Lock(); c.t = c.t.Add(d); c.mu.Unlock() }

func testService(t *testing.T, self string, n *fakeNet, clk *clock, devs []device.Device, ms *[]Member) *Service {
	s, err := NewService(nil, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.now, s.Store.now, s.open = clk.now, clk.now, n.open
	s.started = clk.now().Add(-time.Hour)
	gs := []core.GroupConfig{{GroupID: 1, Devices: names(devs)}}
	s.invFn = func() ([]device.Device, map[string]device.Credential, []core.GroupConfig) {
		return devs, map[string]device.Credential{"x": {Name: "x", Token: "t"}}, gs
	}
	s.members = func() []Member {
		// this node first, as the cluster lists it
		var out []Member
		for _, m := range *ms {
			if m.NodeID == self {
				out = append([]Member{m}, out...)
			} else {
				out = append(out, m)
			}
		}
		return out
	}
	s.fetch = nil
	s.costFetch = nil // no costs unless a test sets them: two test nodes do not see each other's
	s.replSend = func(context.Context, string, *replBatch) error { return errNoPeer }
	return s
}

func (s *Service) roundAndWait(t *testing.T) {
	s.Round(context.Background())
	s.wg.Wait()
}

func TestPollerSplitsSamplesAndHandsOver(t *testing.T) {
	clk := &clock{t: time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)}
	n := &fakeNet{now: clk.now, gi2Up: map[string]bool{}, probeBad: map[string]bool{}, dead: map[string]bool{}, fanState: map[string]string{}, serial: map[string]string{}, opens: map[string]int{}}
	ds := devs(12)
	for i := range ds {
		ds[i].Credential = "x"
		n.gi2Up[ds[i].Name] = true
		n.fanState[ds[i].Name] = "ok"
		n.serial[ds[i].Name] = "PSU-A"
	}
	ms := []Member{{NodeID: "a", Up: true, Offnet: map[int]bool{}}, {NodeID: "b", Up: true, Offnet: map[int]bool{}}}
	A, B := testService(t, "a", n, clk, ds, &ms), testService(t, "b", n, clk, ds, &ms)
	A.fetch = func(ctx context.Context, dev string) *Snapshot { return B.Store.LoadSnapshot(dev) }
	B.fetch = func(ctx context.Context, dev string) *Snapshot { return A.Store.LoadSnapshot(dev) }

	// each node polls its own share, once each, and no device twice
	A.roundAndWait(t)
	B.roundAndWait(t)
	owner := Assign(ds, []core.GroupConfig{{GroupID: 1, Devices: names(ds)}}, ms)
	var onB string
	for _, d := range ds {
		if n.opens[d.Name] != 1 {
			t.Fatalf("%s was opened %d times in the first round", d.Name, n.opens[d.Name])
		}
		st := A.Store
		if owner[d.Name] == "b" {
			st = B.Store
			onB = d.Name
		}
		sn := st.LoadSnapshot(d.Name)
		if sn == nil || sn.Status != "ok" || sn.Facts == nil || len(sn.Inventory) != 2 || len(sn.Neighbors) != 1 || len(sn.Probes) != 1 {
			t.Fatalf("%s: first snapshot %+v", d.Name, sn)
		}
	}
	if onB == "" {
		t.Fatal("node b got no device")
	}
	// a round before the interval polls nothing
	clk.add(10 * time.Second)
	A.roundAndWait(t)
	if n.opens[ds[0].Name] != 1 && owner[ds[0].Name] == "a" {
		t.Fatal("polled again before the interval")
	}
	// a minute later: Gi2 goes down, the probe times out, the fan fails, a power supply is swapped (the slow reads are not due yet,
	// so the swap is not seen in this round)
	clk.add(50 * time.Second)
	n.mu.Lock()
	n.gi2Up[onB], n.probeBad[onB], n.fanState[onB], n.serial[onB] = false, true, "failed", "PSU-B"
	n.mu.Unlock()
	A.roundAndWait(t)
	B.roundAndWait(t)
	evs := B.Store.Events(onB, 0, clk.now().Unix(), 0)
	kinds := map[string]string{}
	for _, e := range evs {
		kinds[e.Kind] = e.Severity + " " + e.Text
	}
	if kinds["interface"] != "bad Interface Gi2 down" || kinds["probe"] != "bad SLA probe wan to 10.0.0.1: timeout" || kinds["sensor"] != "bad Fan Fan 1: ok → failed" {
		t.Errorf("events after the second round: %v", kinds)
	}
	if _, ok := kinds["inventory"]; ok {
		t.Errorf("the inventory is not read every round: %v", kinds)
	}
	if _, ok := kinds["neighbor"]; ok {
		t.Errorf("no neighbor changed: %v", kinds)
	}

	// node b goes away: a takes its devices, with b's last snapshot as the starting point, so nothing is reported as new and
	// Gi2 (down on b's last round) is not reported down again
	ms[1].Up = false
	clk.add(60 * time.Second)
	A.roundAndWait(t)
	for _, d := range ds {
		if A.Store.LoadSnapshot(d.Name) == nil {
			t.Fatalf("%s: a did not take it over", d.Name)
		}
	}
	evs = A.Store.Events(onB, 0, clk.now().Unix(), 0)
	for _, e := range evs {
		if e.Kind == "neighbor" || e.Kind == "interface" || e.Kind == "probe" || e.Kind == "sensor" {
			t.Errorf("handover reported a change that is not one: %+v", e)
		}
	}
	// the slow reads run at the handover (a's first round of the device): the swap is found against b's inventory
	found := false
	for _, e := range evs {
		if e.Kind == "inventory" && e.From == "PSU-A" && e.To == "PSU-B" {
			found = true
		}
	}
	if !found {
		t.Errorf("the swapped power supply was not reported: %+v", evs)
	}

	// the rates run across the handover: b's samples and a's merge into one history; 1 MB/s in is 8 Mb/s
	all := append(B.Store.Samples(onB, 0, clk.now().Unix()), A.Store.Samples(onB, 0, clk.now().Unix())...)
	m := mergeSamples(all)
	if len(m) != 3 {
		t.Fatalf("merged samples: %d (%+v)", len(m), m)
	}
	ser := IfSeries(m, "Gi1", 300)
	if len(ser.T) != 2 {
		t.Fatalf("rates: %+v", ser)
	}
	for i := range ser.T {
		if v := ser.Values["in_bps"][i]; v == nil || *v != 8e6 {
			t.Errorf("in_bps[%d] = %v", i, v)
		}
		if v := ser.Values["in_util"][i]; v == nil || *v != 0.8 {
			t.Errorf("in_util[%d] = %v", i, v)
		}
	}

	// a device that stops answering is one event, and so is its return
	n.mu.Lock()
	n.dead[ds[0].Name] = true
	n.mu.Unlock()
	clk.add(60 * time.Second)
	A.roundAndWait(t)
	n.mu.Lock()
	n.dead[ds[0].Name] = false
	n.mu.Unlock()
	clk.add(60 * time.Second)
	A.roundAndWait(t)
	var seq []string
	for _, e := range A.Store.Events(ds[0].Name, 0, clk.now().Unix(), 0) {
		if e.Kind == "device" {
			seq = append([]string{e.Severity}, seq...)
		}
	}
	if fmt.Sprint(seq) != "[bad ok]" {
		t.Errorf("down and back: %v", seq)
	}
}

func TestThinAverages(t *testing.T) {
	var s Series
	s.Values = map[string][]*float64{"v": nil}
	for i := 0; i < 100; i++ {
		v := float64(i % 2)
		s.T = append(s.T, int64(i*10))
		s.Values["v"] = append(s.Values["v"], &v)
	}
	th := Thin(s, 10)
	if len(th.T) > 10 || len(th.T) < 9 {
		t.Fatalf("thinned to %d points", len(th.T))
	}
	for _, v := range th.Values["v"] {
		if v == nil || *v != 0.5 {
			t.Fatalf("an average of 0 and 1 is 0.5: %v", *v)
		}
	}
}

// A counter the device did not hand over (-1) gives no rate, rather than a spike from 0.
func TestIfSeriesSkipsMissingCounters(t *testing.T) {
	smp := []Sample{{T: 0, If: map[string][10]int64{"x": {1000, 1000, -1, 10}}}, {T: 60, If: map[string][10]int64{"x": {7000, 1000, 500, 70}}}}
	s := IfSeries(smp, "x", 180)
	if s.Values["in_pps"][0] != nil || s.Values["in_bps"][0] == nil || *s.Values["in_bps"][0] != 800 || *s.Values["out_pps"][0] != 1 {
		t.Fatalf("%+v", s.Values)
	}
}

// A poll in which a device left out its counters (or answered late) leaves no hole: the average over the longer stretch is given to
// the points it covers.  A stretch longer than the gap limit is still left empty.
func TestIfSeriesNoHoleForOneMissedPoll(t *testing.T) {
	m := func(tm int64, in int64) Sample {
		return Sample{T: tm, If: map[string][10]int64{"x": {in, 0, 0, 0, 0, 0, 0, 0, 0, 100}}}
	}
	gone := Sample{T: 120, If: map[string][10]int64{"x": {-1, -1, -1, -1, -1, -1, -1, -1, 0, 100}}}
	smp := []Sample{m(0, 0), m(60, 60000), gone, m(180, 180000), m(240, 240000)}
	s := IfSeries(smp, "x", 180)
	if len(s.T) != 4 {
		t.Fatalf("points: %d", len(s.T))
	}
	for i, v := range s.Values["in_bps"] {
		if v == nil || *v != 8000 {
			t.Errorf("in_bps[%d] = %v, want 8000 (1000 bytes a second)", i, v)
		}
	}
	if u := s.Values["in_util"][1]; u == nil {
		t.Errorf("the use of the link has a hole too")
	}
	// the same stretch with a limit of 100 s is too long to draw across
	s = IfSeries(smp, "x", 100)
	if v := s.Values["in_bps"][2]; v != nil {
		t.Errorf("a stretch longer than the limit was drawn across: %v", *v)
	}
}

// A poll in which the device did not answer for its ports in time leaves no hole either; a poll without the interface at the end
// (it may be gone for good) is not kept.
func TestIfSeriesNoHoleForAPollWithoutPorts(t *testing.T) {
	m := func(tm int64, in int64) Sample {
		return Sample{T: tm, If: map[string][10]int64{"x": {in, 0, 0, 0, 0, 0, 0, 0, 0, 100}}}
	}
	smp := []Sample{m(0, 0), m(60, 60000), {T: 120}, m(180, 180000), m(240, 240000), {T: 300}, {T: 360}}
	s := IfSeries(smp, "x", 180)
	if len(s.T) != 4 {
		t.Fatalf("points: %d %v", len(s.T), s.T)
	}
	for i, v := range s.Values["in_bps"] {
		if v == nil || *v != 8000 {
			t.Errorf("in_bps[%d] = %v", i, v)
		}
	}
}

// A poll that did not get a reading leaves no hole in a gauge: the line runs from the reading before to the one after, if they
// are no more than the limit apart.
func TestGaugeSeriesBridgesAMissedReading(t *testing.T) {
	v := func(f float64) *float64 { return &f }
	smp := []Sample{{T: 0, CPU: v(10)}, {T: 60, CPU: v(20)}, {T: 120}, {T: 180, CPU: v(40)}, {T: 240}, {T: 300}, {T: 360}, {T: 420, CPU: v(50)}}
	pick := func(x Sample) map[string]*float64 {
		if x.CPU == nil {
			return nil
		}
		return map[string]*float64{"cpu": x.CPU}
	}
	s := GaugeSeries(smp, pick, 180)
	got := s.Values["cpu"]
	if got[2] == nil || *got[2] != 30 {
		t.Errorf("one missed reading: %v", got[2])
	}
	if got[4] != nil || got[5] != nil || got[6] != nil {
		t.Errorf("a stretch longer than the limit was drawn across")
	}
}
