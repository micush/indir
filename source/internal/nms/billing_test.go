package nms

import (
	"context"
	"math"
	"testing"
	"time"

	"indir/device"
	"indir/internal/core"
)

func TestPercentile95(t *testing.T) {
	var v []float64
	for i := 100; i >= 1; i-- { // unsorted on purpose
		v = append(v, float64(i))
	}
	if got := percentile95(v); got != 95 {
		t.Errorf("100 slots: the highest five are thrown away, 95 is billed: %v", got)
	}
	if got := percentile95([]float64{5}); got != 5 {
		t.Errorf("one slot: %v", got)
	}
	if got := percentile95(nil); got != 0 {
		t.Errorf("none: %v", got)
	}
	twenty := make([]float64, 20)
	for i := range twenty {
		twenty[i] = float64(i + 1)
	}
	if got := percentile95(twenty); got != 19 {
		t.Errorf("20 slots: one is thrown away, the 19th is billed: %v", got)
	}
	if v[0] != 100 {
		t.Error("the caller's slice is not sorted in place")
	}
}

func ifs(in, out int64) map[string][10]int64 {
	return map[string][10]int64{"Te0/0/1": {in, out, -1, -1, -1, -1, -1, -1, -1, 0}}
}

func TestRollBuckets(t *testing.T) {
	base := int64(1_800_000_000) - 1_800_000_000%rollStep // a slot boundary
	var smp []Sample
	// a minute apart for 14 minutes: 1 MB/s in (8 Mb/s), 0.5 MB/s out (4 Mb/s)
	for i := int64(0); i <= 14; i++ {
		smp = append(smp, Sample{T: base + i*60, If: ifs(i*60*1_000_000, i*60*500_000)})
	}
	got := rollBuckets(smp, "Te0/0/1", base, base+2*rollStep, 600)
	if len(got) != 2 {
		t.Fatalf("two slots asked for: %v", got)
	}
	for i, p := range got {
		if p[0] != base+int64(i)*rollStep || p[1] != 8_000_000 || p[2] != 4_000_000 {
			t.Errorf("slot %d: %v", i, p)
		}
	}
	// a slot is not made before from, or at to
	if got := rollBuckets(smp, "Te0/0/1", base+rollStep, base+2*rollStep, 600); len(got) != 1 || got[0][0] != base+rollStep {
		t.Errorf("only the second: %v", got)
	}
	// a long silence (the device did not answer for 20 minutes) leaves slots out: they are not made up
	gap := []Sample{{T: base + 60, If: ifs(0, 0)}, {T: base + 120, If: ifs(60_000_000, 30_000_000)}, {T: base + 20*60, If: ifs(60_000_000+1200*1_000_000, 30_000_000)},
		{T: base + 21*60, If: ifs(60_000_000+1260*1_000_000, 30_000_000)}}
	g := rollBuckets(gap, "Te0/0/1", base, base+30*60, 600)
	for _, p := range g {
		if p[0] >= base+rollStep && p[0] < base+15*60 {
			t.Errorf("a slot inside the silence: %v", p)
		}
	}
}

func TestMergeRolls(t *testing.T) {
	a := []RollPoint{{0, 100, 10}, {300, 200, 20}}
	b := []RollPoint{{300, 400, 40}, {600, 50, 5}}
	got := mergeRolls([][]RollPoint{a, b})
	want := []RollPoint{{0, 100, 10}, {300, 300, 30}, {600, 50, 5}}
	if len(got) != 3 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Errorf("a slot both nodes have is their average: %v", got)
	}
}

func TestComputeBill(t *testing.T) {
	from := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC).Unix()
	to := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC).Unix()
	n := int((to - from) / rollStep)
	m1, m2 := core.BillMember{Device: "edge1", Interface: "Te0/0/1"}, core.BillMember{Device: "edge2", Interface: "Te0/0/2"}
	p1, p2 := []RollPoint{}, []RollPoint{}
	for i := 0; i < n; i++ {
		t0 := from + int64(i)*rollStep
		// 100 slots (a little over 1 %) at 1 Gb/s in, the rest at 100 Mb/s in; out is always 200 Mb/s on the first
		in := int64(100e6)
		if i < 100 {
			in = 1e9
		}
		p1 = append(p1, RollPoint{t0, in, 200e6})
		p2 = append(p2, RollPoint{t0, 50e6, 300e6})
	}
	per := map[string][]RollPoint{memberKey(m1): p1, memberKey(m2): p2}
	b := core.Bill{ID: "acme", Name: "ACME", Members: []core.BillMember{m1, m2}, CommitMbps: 100, Fee: 500, PerMbps: 2, Currency: "USD"}
	r := ComputeBill(b, from, to, to+10, per, true)
	if r.Open || r.Expected != n || r.Slots != n || r.Coverage != 100 {
		t.Fatalf("a full period: open %v expected %d slots %d coverage %v", r.Open, r.Expected, r.Slots, r.Coverage)
	}
	// the interfaces add up: in 150 Mb/s (1050 for the 100 busy slots), out 500 Mb/s; by the greater of the two: 500 Mb/s
	if r.In95BPS != 150e6 || r.Out95BPS != 500e6 || r.Billable95BPS != 500e6 || r.PeakBPS != 1050e6 {
		t.Errorf("95th in %v out %v billed %v peak %v", r.In95BPS, r.Out95BPS, r.Billable95BPS, r.PeakBPS)
	}
	if r.Used != 500 || r.Over != 400 || r.Charge != 500+400*2 {
		t.Errorf("charge: used %v over %v charge %v", r.Used, r.Over, r.Charge)
	}
	if len(r.Members) != 2 || r.Members[0].In95BPS != 100e6 || r.Members[1].Out95BPS != 300e6 {
		t.Errorf("members: %+v", r.Members)
	}
	if len(r.Chart) == 0 || len(r.Chart) > chartMax {
		t.Errorf("chart: %d points", len(r.Chart))
	}
	var peak int64
	for _, c := range r.Chart {
		peak = max64(peak, c[1])
	}
	if peak != 1050e6 {
		t.Errorf("the chart keeps the peaks: %d", peak)
	}

	// by sum, in, out
	for method, want := range map[string]float64{"sum": 650e6, "in": 150e6, "out": 500e6} {
		b.Method = method
		if got := ComputeBill(b, from, to, to+10, per, false).Billable95BPS; got != want {
			t.Errorf("%s: %v want %v", method, got, want)
		}
	}
	b.Method = ""

	// under the commit: the fee only
	b.CommitMbps = 800
	if r := ComputeBill(b, from, to, to+10, per, false); r.Over != 0 || r.Charge != 500 {
		t.Errorf("under the commit: over %v charge %v", r.Over, r.Charge)
	}

	// data moved: 30 days of 650 Mb/s in plus out, by sum
	tb := core.Bill{ID: "t", Name: "T", Kind: "transfer", Method: "sum", Members: []core.BillMember{m1, m2}, QuotaGB: 1000, Fee: 10, PerGB: 0.01}
	r = ComputeBill(tb, from, to, to+10, per, false)
	wantGB := 0.0
	for i := 0; i < n; i++ {
		in := 100e6
		if i < 100 {
			in = 1e9
		}
		wantGB += (in + 200e6 + 50e6 + 300e6) * rollStep / 8 / 1e9
	}
	if math.Abs(r.Used-wantGB) > 0.001 || r.Over != r.Used-1000 || math.Abs(r.Charge-math.Round((10+r.Over*0.01)*100)/100) > 0.001 {
		t.Errorf("transfer: used %v (want %v) over %v charge %v", r.Used, wantGB, r.Over, r.Charge)
	}

	// a period still running, and a gap: coverage says how much there is
	half := from + 10*86400
	short := map[string][]RollPoint{memberKey(m1): p1[:2880]} // the first 10 days of one interface
	r = ComputeBill(b, from, to, half, short, false)
	if !r.Open || r.Expected != 2880 || r.Slots != 2880 || r.Coverage != 100 {
		t.Errorf("open period, complete so far: %+v", r)
	}
	r = ComputeBill(b, from, to, to+10, short, false)
	if r.Slots != 2880 || r.Coverage < 33 || r.Coverage > 34 {
		t.Errorf("a third of the period: slots %d coverage %v", r.Slots, r.Coverage)
	}
	if r := ComputeBill(b, from, to, to+10, nil, false); r.Slots != 0 || r.Charge != 500 || len(r.Members) != 2 {
		t.Errorf("nothing known: %+v", r)
	}
}

func TestRollFilesAndMonths(t *testing.T) {
	st, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := core.BillMember{Device: "edge1", Interface: "Te0/0/1"}
	key := memberKey(m)
	last := time.Date(2026, 11, 30, 23, 55, 0, 0, time.UTC).Unix()
	pts := []RollPoint{{last - rollStep, 1, 2}, {last, 3, 4}, {last + rollStep, 5, 6}} // the last is in December
	if err := st.AppendRoll("acme", key, pts); err != nil {
		t.Fatal(err)
	}
	got := st.Roll("acme", key, last-rollStep, last+2*rollStep)
	if len(got) != 3 || got[2][1] != 5 {
		t.Fatalf("across a month: %v", got)
	}
	if got := st.Roll("acme", key, last, last+rollStep); len(got) != 1 || got[0][0] != last {
		t.Errorf("the end is not included: %v", got)
	}
	if l := st.lastRoll("acme", key, last+2*rollStep); l != last+rollStep {
		t.Errorf("lastRoll: %d", l)
	}
	if l := st.lastRoll("acme", memberKey(core.BillMember{Device: "x", Interface: "y"}), last); l != 0 {
		t.Errorf("none: %d", l)
	}
	if st.AppendRoll("../x", key, pts) == nil || st.AppendRoll("acme", "../x", pts) == nil {
		t.Error("a path is not made from what is not a bill")
	}
	if memberKey(core.BillMember{Device: "a b/c", Interface: "Gi1/0/1"}) == memberKey(core.BillMember{Device: "a b/c", Interface: "Gi1/0/2"}) {
		t.Error("two interfaces, one key")
	}
	st.tidyRoll(time.Date(2029, 12, 1, 0, 0, 0, 0, time.UTC))
	if got := st.Roll("acme", key, last-rollStep, last+2*rollStep); len(got) != 0 {
		t.Errorf("old months are deleted: %v", got)
	}
}

// the poller's samples, rolled up and reported, through the service
func TestBillingEndToEnd(t *testing.T) {
	clk := &clock{t: time.Date(2026, 12, 5, 12, 2, 30, 0, time.UTC)}
	n := &fakeNet{now: clk.now, gi2Up: map[string]bool{}, probeBad: map[string]bool{}, dead: map[string]bool{}, fanState: map[string]string{}, serial: map[string]string{}, opens: map[string]int{}}
	ds := devs(1)
	ms := []Member{{NodeID: "a", Up: true, Offnet: map[int]bool{}}}
	A := testService(t, "a", n, clk, ds, &ms)
	bill := core.Bill{ID: "acme", Name: "ACME", Members: []core.BillMember{{Device: ds[0].Name, Interface: "Te0/0/1"}}, Fee: 100, PerMbps: 1}
	A.billsFn = func() []core.Bill { return []core.Bill{bill} }
	// two hours of samples a minute apart, 1 MB/s in and 0.5 MB/s out; every slot is 8 Mb/s in, 4 out
	start := clk.now().Add(-2 * time.Hour).Unix()
	start -= start % 60
	for t0 := start; t0 <= clk.now().Unix(); t0 += 60 {
		k := t0 - start
		if err := A.Store.Append(ds[0].Name, Sample{T: t0, If: ifs(k*1_000_000, k*500_000)}); err != nil {
			t.Fatal(err)
		}
	}
	A.rollBilling(clk.now())
	rep := A.Billing(context.Background(), "", 0)
	if len(rep.Bills) != 1 {
		t.Fatalf("reply: %+v", rep)
	}
	b := rep.Bills[0]
	if b.Slots < 22 || b.Slots > 24 || b.Billable95BPS != 8e6 || b.In95BPS != 8e6 || b.Out95BPS != 4e6 {
		t.Errorf("two hours: slots %d billed %v in %v out %v", b.Slots, b.Billable95BPS, b.In95BPS, b.Out95BPS)
	}
	if b.Charge != 108 || !b.Open || b.Used != 8 {
		t.Errorf("fee and 8 Mb/s at 1 each: charge %v used %v", b.Charge, b.Used)
	}
	if len(b.Chart) != 0 {
		t.Error("the list has no chart")
	}
	// rolled again: nothing is written twice
	A.rollBilling(clk.now())
	if again := A.Billing(context.Background(), "acme", 0).Bills[0]; again.Slots != b.Slots || len(again.Chart) == 0 {
		t.Errorf("rolled twice: %d slots, chart %d", again.Slots, len(again.Chart))
	}
	// five minutes later the new slot is added, from where it stopped
	clk.add(5 * time.Minute)
	for t0 := clk.now().Add(-5 * time.Minute).Unix(); t0 <= clk.now().Unix(); t0 += 60 {
		k := t0 - start
		_ = A.Store.Append(ds[0].Name, Sample{T: t0, If: ifs(k*1_000_000, k*500_000)})
	}
	A.rollBilling(clk.now())
	if later := A.Billing(context.Background(), "acme", 0).Bills[0]; later.Slots != b.Slots+1 {
		t.Errorf("one slot more: %d then %d", b.Slots, later.Slots)
	}
	// the one before has nothing
	if prev := A.Billing(context.Background(), "", 1).Bills[0]; prev.Slots != 0 || prev.Open {
		t.Errorf("last period: %+v", prev)
	}
}

func TestBillTakesTaggedInterfaces(t *testing.T) {
	s := &Service{}
	s.invFn = func() ([]device.Device, map[string]device.Credential, []core.GroupConfig) {
		return []device.Device{
			{Name: "edge2", IfTags: map[string][]string{"Te0/0/2": {"acme", "transit"}, "Te0/0/9": {"other"}}},
			{Name: "edge1", IfTags: map[string][]string{"Te0/0/1": {"acme"}}},
		}, nil, nil
	}
	in := []core.Bill{{ID: "a", Tag: "acme", Members: []core.BillMember{{Device: "edge1", Interface: "Te0/0/1"}, {Device: "core", Interface: "Gi0/1"}}}, {ID: "b", Members: []core.BillMember{{Device: "x", Interface: "y"}}}}
	out := s.withTagged(in)
	got := ""
	for _, m := range out[0].Members {
		got += m.Device + ":" + m.Interface + " "
	}
	if got != "edge1:Te0/0/1 core:Gi0/1 edge2:Te0/0/2 " {
		t.Errorf("members = %q", got)
	}
	if len(out[1].Members) != 1 || len(in[0].Members) != 2 {
		t.Error("a bill without a tag changed, or the settings were changed")
	}
}
