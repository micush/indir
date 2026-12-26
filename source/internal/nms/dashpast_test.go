package nms

import (
	"context"
	"math"
	"testing"
	"time"

	"indir/device"
	"indir/internal/core"
)

// The throughput chart of an earlier stretch: the same buckets and figures as the Dashboard had then, from two samples of each five
// minutes; a device no longer in the inventory is not in it, and a node that does not know the question is named.
func TestThroughputOfThePast(t *testing.T) {
	end := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC).Unix()
	clk := &clock{t: time.Unix(end, 0)}
	s, err := NewService(nil, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.now = clk.now
	s.invFn = func() ([]device.Device, map[string]device.Credential, []core.GroupConfig) {
		return []device.Device{{Name: "a"}, {Name: "b"}}, nil, nil
	}
	for _, dev := range []string{"a", "b", "gone"} {
		if err := s.Store.SaveSnapshot(&Snapshot{Device: dev, At: end, Status: "ok"}); err != nil {
			t.Fatal(err)
		}
		var in, out int64
		for x := end - 10*3600; x <= end; x += 60 {
			if x > end-7*3600 && x <= end-6*3600 { // an hour without a poll
				continue
			}
			in, out = (x-end+36000)*1000, (x-end+36000)*250 // 8000 and 2000 bits a second
			if err := s.Store.Append(dev, Sample{T: x, If: IfCounters{"Gi1": {in, out, 0, 0, 0, 0, 0, 0, 1, 1000}, "Vlan5": {in, out, 0, 0, 0, 0, 0, 0, 1, 1000}}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	old := false
	s.fanFn = func(_ context.Context, m queryMsg, _ time.Duration) ([]queryReply, []NodeError) {
		l := []queryReply{s.answer(m)}
		if old {
			l = append(l, queryReply{node: "n9"})
		}
		return l, nil
	}
	to := end - 3*3600
	rep := s.Throughput(context.Background(), to)
	if len(rep.Series.T) != dashHours*12+1 || rep.Series.T[0] != to-dashHours*3600 || rep.Series.T[len(rep.Series.T)-1] != to || len(rep.Errors) != 0 {
		t.Fatalf("%d buckets from %d, errors %v", len(rep.Series.T), rep.Series.T[0], rep.Errors)
	}
	for i, x := range rep.Series.T {
		in, out := rep.Series.In[i], rep.Series.Out[i]
		if x == end-7*3600 {
			continue // its one sample, the last before the hour without a poll, may be passed over: two of five minutes are read
		}
		hole := x > end-7*3600 && x < end-6*3600
		if hole != (in == nil) {
			t.Errorf("%s: %v", time.Unix(x, 0).UTC().Format("15:04"), in)
		} else if !hole && (math.Abs(*in-16000) > 1 || math.Abs(*out-4000) > 1) {
			t.Errorf("%s: %v %v, want 16000 4000", time.Unix(x, 0).UTC().Format("15:04"), *in, *out)
		}
	}
	old = true
	if rep = s.Throughput(context.Background(), to); len(rep.Errors) != 1 || rep.Errors[0].Node != "n9" {
		t.Errorf("a node that is older: %v", rep.Errors)
	}
}
