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

// dnsDrv is a DNS check whose answer the test switches to a wrong one.
type dnsDrv struct {
	pingDrv
}

func (d dnsDrv) Reach(context.Context) (time.Duration, error) {
	if d.down.Load() {
		return time.Millisecond, errors.New("www.example.com A: expected 10.0.0.5, got 10.0.0.9")
	}
	return time.Millisecond, nil
}
func (dnsDrv) ProbeAs() (string, string) { return "dns A", "www.example.com @ 10.0.0.2" }

// A wrong answer makes the device down, says what came, and keeps the time the reply took.
func TestDNSCheckWrongAnswerIsDown(t *testing.T) {
	clk := &clock{t: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)}
	d := device.Device{Name: "ns", Platform: "dns", Address: "10.0.0.2", Options: map[string]string{"question": "www.example.com"}}
	var members []Member
	n := &fakeNet{now: clk.now, gi2Up: map[string]bool{}, probeBad: map[string]bool{}, dead: map[string]bool{}, fanState: map[string]string{}, serial: map[string]string{}, opens: map[string]int{}}
	s := testService(t, "n1", n, clk, []device.Device{d}, &members)
	wrong := &atomic.Bool{}
	s.open = func(device.Device, device.Credential) (device.Driver, error) { return dnsDrv{pingDrv{wrong}}, nil }
	for _, bad := range []bool{false, true} {
		wrong.Store(bad)
		s.pollOne(context.Background(), d, device.Credential{}, time.Minute, time.Hour)
		clk.add(time.Minute)
		sn := s.Store.Snapshots()[0]
		if len(sn.Probes) != 1 || sn.Probes[0].Type != "dns A" || sn.Probes[0].RTTms == nil {
			t.Fatalf("probe: %+v", sn.Probes)
		}
		if !bad && sn.Status != "ok" {
			t.Fatalf("right answer: %s %v", sn.Status, sn.Errors)
		}
		if bad && (sn.Status != "bad" || !strings.HasPrefix(sn.Detail, "dns: www.example.com A: expected 10.0.0.5") || sn.Probes[0].State != "wrong answer") {
			t.Fatalf("wrong answer: %s %q %+v", sn.Status, sn.Detail, sn.Probes)
		}
	}
}
