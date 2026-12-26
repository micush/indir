package nms

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"indir/device"
)

// pingDrv is a device.Reacher whose answer the test switches.
type pingDrv struct{ down *atomic.Bool }

func (p pingDrv) Reach(context.Context) (time.Duration, error) {
	if p.down.Load() {
		return 0, errors.New("no reply to ping from 10.0.0.9 (3 tries): timed out")
	}
	return time.Millisecond, nil
}
func (pingDrv) Facts(context.Context) (device.Facts, error) { return device.Facts{}, nil }
func (pingDrv) Interfaces(context.Context) ([]device.Interface, error) {
	return nil, device.ErrUnsupported
}
func (pingDrv) Neighbors(context.Context) ([]device.Neighbor, error) {
	return nil, device.ErrUnsupported
}
func (pingDrv) Config(context.Context) (string, error)       { return "", device.ErrUnsupported }
func (pingDrv) Show(context.Context, string) (string, error) { return "", device.ErrUnsupported }
func (pingDrv) Close(context.Context)                        {}

// A ping device is up while it answers and down when it does not, with the reason in its detail and an event either way.
func TestPingDeviceUpAndDown(t *testing.T) {
	clk := &clock{t: time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)}
	d := device.Device{Name: "printer", Platform: "ping", Address: "10.0.0.9"}
	var members []Member
	n := &fakeNet{now: clk.now, gi2Up: map[string]bool{}, probeBad: map[string]bool{}, dead: map[string]bool{}, fanState: map[string]string{}, serial: map[string]string{}, opens: map[string]int{}}
	s := testService(t, "n1", n, clk, []device.Device{d}, &members)
	down := &atomic.Bool{}
	s.open = func(device.Device, device.Credential) (device.Driver, error) { return pingDrv{down}, nil }
	status := func() *Snapshot {
		for _, sn := range s.Store.Snapshots() {
			if sn.Device == "printer" {
				return sn
			}
		}
		t.Fatal("no snapshot")
		return nil
	}
	s.pollOne(context.Background(), d, device.Credential{}, time.Minute, time.Hour)
	if sn := status(); sn.Status != "ok" || len(sn.Errors) != 0 {
		t.Fatalf("answering: %s %v", sn.Status, sn.Errors)
	}
	down.Store(true)
	clk.add(time.Minute)
	s.pollOne(context.Background(), d, device.Credential{}, time.Minute, time.Hour)
	if sn := status(); sn.Status != "bad" || !strings.HasPrefix(sn.Detail, "ping: no reply") {
		t.Fatalf("silent: %s %q", sn.Status, sn.Detail)
	}
	down.Store(false)
	clk.add(time.Minute)
	s.pollOne(context.Background(), d, device.Credential{}, time.Minute, time.Hour)
	if sn := status(); sn.Status != "ok" {
		t.Fatalf("back: %s %q", sn.Status, sn.Detail)
	}
	var texts []string
	for _, e := range s.Store.Events("printer", 0, clk.now().Unix()+1, 50) {
		texts = append(texts, e.Text)
	}
	all := strings.Join(texts, " | ")
	if !strings.Contains(all, "Not answering: ping: no reply") || !strings.Contains(all, "Answering again") {
		t.Errorf("events: %s", all)
	}
}

// An outage of a ping device is on its latency chart: 100% loss and no round trip for as long as it lasts, also when the samples are an
// hour's summaries, and in a stretch of which it is only a part.
func TestPingOutageOnTheChart(t *testing.T) {
	clk := &clock{t: time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)}
	d := device.Device{Name: "printer", Platform: "ping", Address: "10.0.0.9"}
	var members []Member
	n := &fakeNet{now: clk.now, gi2Up: map[string]bool{}, probeBad: map[string]bool{}, dead: map[string]bool{}, fanState: map[string]string{}, serial: map[string]string{}, opens: map[string]int{}}
	s := testService(t, "n1", n, clk, []device.Device{d}, &members)
	down := &atomic.Bool{}
	s.open = func(device.Device, device.Credential) (device.Driver, error) { return pingDrv{down}, nil }
	from := clk.now().Unix()
	for i := range 60 { // 18 minutes of an hour
		down.Store(i >= 20 && i < 38)
		s.pollOne(context.Background(), d, device.Credential{}, time.Minute, time.Hour)
		clk.add(time.Minute)
	}
	smp := s.Store.Samples("printer", from, clk.now().Unix())
	ser := GaugeSeries(smp, ProbePick(OwnProbe), 180)
	if len(ser.T) != 60 {
		t.Fatalf("%d points", len(ser.T))
	}
	for i := range ser.T {
		loss, rtt := ser.Values["loss"][i], ser.Values["rtt"][i]
		out := i >= 20 && i < 38
		if loss == nil || (*loss == 100) != out || !out && *loss != 0 || (rtt == nil) != out {
			t.Fatalf("minute %d: loss %v rtt %v", i, loss, rtt)
		}
	}
	h := hourly(smp)
	if len(h) != 1 {
		t.Fatalf("%d hours", len(h))
	}
	if v := ProbePick(OwnProbe)(h[0]); v["loss"] == nil || *v["loss"] < 29.9 || *v["loss"] > 30.1 || v["rtt"] == nil {
		t.Errorf("the hour: %v", v)
	}
	if v := ProbePick("sla:1")(smp[25]); len(v) != 0 {
		t.Errorf("another device's probe has nothing in a failed poll: %v", v)
	}
}
