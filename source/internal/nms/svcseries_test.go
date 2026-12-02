package nms

import (
	"testing"

	"indir/device"
)

func TestServicePick(t *testing.T) {
	smp := []Sample{{T: 100, Svc: map[string]float64{"sshd": 1}}, {T: 160, Svc: map[string]float64{"sshd": 0}}, {T: 220}}
	got := GaugeSeries(smp, ServicePick("sshd"), 300)
	if len(got.T) < 2 {
		t.Fatalf("%+v", got)
	}
	if v := ServicePick("nope")(smp[0]); len(v) != 0 {
		t.Errorf("%v", v)
	}
}

func TestSampleUptime(t *testing.T) {
	sn := &Snapshot{At: 1000, FactsAt: 900, Facts: &device.Facts{UptimeS: 5000}}
	if s := SampleOf(sn); s.Up == nil || *s.Up != 5100 {
		t.Fatalf("%v", s.Up)
	}
	if s := SampleOf(&Snapshot{At: 1000}); s.Up != nil {
		t.Error("uptime without facts")
	}
}

func TestEndGap(t *testing.T) {
	v := 1.0
	s := Series{T: []int64{100, 160}, Values: map[string][]*float64{"a": {&v, &v}}}
	if g := EndGap(s, 200, 180); len(g.T) != 2 {
		t.Error("a recent last point got a gap")
	}
	g := EndGap(s, 1000, 180)
	if len(g.T) != 3 || g.T[2] != 1000 || g.Values["a"][2] != nil || len(s.T) != 2 {
		t.Errorf("%+v", g)
	}
}

func TestTrimLead(t *testing.T) {
	v := 1.0
	s := Series{T: []int64{1, 2, 3, 4}, Values: map[string][]*float64{"a": {nil, nil, &v, &v}}}
	g := TrimLead(s)
	if len(g.T) != 2 || g.T[0] != 3 || len(g.Values["a"]) != 2 {
		t.Errorf("%+v", g)
	}
	if len(TrimLead(Series{T: []int64{1}, Values: map[string][]*float64{"a": {nil}}}).T) != 1 {
		t.Error("an empty series changed")
	}
}

func TestServicesDown(t *testing.T) {
	sn := &Snapshot{Services: []device.Service{{Name: "sshd", Up: true}, {Name: "nginx"}}}
	if got := servicesDown(sn); got != "service not running: nginx" {
		t.Errorf("%q", got)
	}
	sn.Services[0].Up = false
	if got := servicesDown(sn); got != "services not running: sshd, nginx" {
		t.Errorf("%q", got)
	}
	if servicesDown(&Snapshot{}) != "" || servicesDown(&Snapshot{Services: []device.Service{{Name: "a", Up: true}}}) != "" {
		t.Error("all running")
	}
}
