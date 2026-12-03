package nms

import (
	"context"
	"testing"
	"time"
)

// The Dashboard adds up what each device's interfaces carried, leaves out the interfaces that count traffic twice (VLAN
// interfaces, port channels), skips a counter that went back, and ranks the busiest interfaces.
func TestDashTrafficTotalsAndTop(t *testing.T) {
	smp := []Sample{
		{T: 1000, If: map[string][10]int64{"Gi1": {0, 0}, "Gi2": {1000, 0}, "Vlan10": {0, 0}, "Po1": {0, 0}}},
		{T: 1060, If: map[string][10]int64{"Gi1": {60e6, 30e6}, "Gi2": {500, 0}, "Vlan10": {60e6, 60e6}, "Po1": {60e6, 0}}},
	}
	p := dashPart{Device: "sw1"}
	p.dashTraffic(smp, map[string]string{"Gi1": "uplink"}, map[string]int64{"Gi1": 1000}, nil)
	if p.InBps != 8e6 || p.OutBps != 4e6 {
		t.Fatalf("totals: in %v out %v (VLAN and port-channel left out, Gi2 went back)", p.InBps, p.OutBps)
	}
	if len(p.Top) == 0 || p.Top[0].Name != "Gi1" || p.Top[0].Desc != "uplink" || p.Top[0].InUtil == nil || *p.Top[0].InUtil != 0.8 {
		t.Fatalf("top: %+v", p.Top)
	}
	for _, f := range p.Top { // Vlan10 and Po1 carry more than Gi1, but they are not ports: they would count it twice
		if f.Name == "Vlan10" || f.Name == "Po1" {
			t.Errorf("a virtual interface in the top list: %+v", f)
		}
	}
	if len(p.HistT) != 1 || p.HistIn[0] != 8e6 || p.HistT[0]%dashStep != 0 {
		t.Fatalf("history: %v %v", p.HistT, p.HistIn)
	}
}

// A single node polling three devices: the Dashboard counts them, their ports and traffic, and charts the traffic.
func TestDashboardOneNode(t *testing.T) {
	clk := &clock{t: time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)}
	n := &fakeNet{now: clk.now, gi2Up: map[string]bool{}, probeBad: map[string]bool{}, dead: map[string]bool{}, fanState: map[string]string{}, serial: map[string]string{}, opens: map[string]int{}}
	ds := devs(3)
	for i := range ds {
		ds[i].Credential = "x"
		n.gi2Up[ds[i].Name] = i != 0 // one port down on the first
		n.fanState[ds[i].Name] = "ok"
		n.serial[ds[i].Name] = "PSU-A"
	}
	ms := []Member{{NodeID: "a", Up: true, Offnet: map[int]bool{}}}
	s := testService(t, "a", n, clk, ds, &ms)
	s.fanFn = func(_ context.Context, m queryMsg, _ time.Duration) ([]queryReply, []NodeError) {
		return []queryReply{s.answer(m)}, nil
	}
	for i := 0; i < 4; i++ {
		s.roundAndWait(t)
		clk.add(61 * time.Second)
	}
	d := s.Dashboard(context.Background())
	if d.Total != 3 || d.States["ok"] != 3 || len(d.Devices) != 3 {
		t.Fatalf("devices: %d %v", d.Total, d.States)
	}
	if d.Ports["up"] != 5 || d.Ports["down"] != 1 {
		t.Fatalf("ports: %v", d.Ports)
	}
	if d.InBps < 3*7.9e6 || d.InBps > 3*8.1e6 || len(d.TopIfs) == 0 || d.TopIfs[0].Name != "Gi1" {
		t.Fatalf("traffic: %v, top %+v", d.InBps, d.TopIfs)
	}
	have := 0
	for _, v := range d.Series.In {
		if v != nil {
			have++
		}
	}
	if have == 0 || len(d.Series.T) != len(d.Series.In) || len(d.Hours) != 24 {
		t.Fatalf("series: %d points of %d, hours %d", have, len(d.Series.T), len(d.Hours))
	}
}
