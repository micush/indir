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

// httpDrv is an HTTP check whose answer the test switches to a wrong one (the page came, but not the right one).
type httpDrv struct{ pingDrv }

func (d httpDrv) Reach(context.Context) (time.Duration, error) {
	if d.down.Load() {
		return 40 * time.Millisecond, errors.New("https://10.0.0.2/health answered 503 Service Unavailable, expected 200-399")
	}
	return 40 * time.Millisecond, nil
}
func (httpDrv) ProbeAs() (string, string) { return "https GET", "https://10.0.0.2/health" }

// A wrong answer makes the device down, says what came, and keeps the time it took.
func TestHTTPCheckWrongAnswerIsDown(t *testing.T) {
	clk := &clock{t: time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)}
	d := device.Device{Name: "web", Platform: "http", Address: "10.0.0.2", Options: map[string]string{"path": "/health"}}
	var members []Member
	n := &fakeNet{now: clk.now, gi2Up: map[string]bool{}, probeBad: map[string]bool{}, dead: map[string]bool{}, fanState: map[string]string{}, serial: map[string]string{}, opens: map[string]int{}}
	s := testService(t, "n1", n, clk, []device.Device{d}, &members)
	wrong := &atomic.Bool{}
	s.open = func(device.Device, device.Credential) (device.Driver, error) { return httpDrv{pingDrv{wrong}}, nil }
	for _, bad := range []bool{false, true} {
		wrong.Store(bad)
		s.pollOne(context.Background(), d, device.Credential{}, time.Minute, time.Hour)
		clk.add(time.Minute)
		sn := s.Store.Snapshots()[0]
		if len(sn.Probes) != 1 || sn.Probes[0].Type != "https GET" || sn.Probes[0].Target != "https://10.0.0.2/health" || sn.Probes[0].RTTms == nil {
			t.Fatalf("probe: %+v", sn.Probes)
		}
		if !bad && sn.Status != "ok" {
			t.Fatalf("right answer: %s %v", sn.Status, sn.Errors)
		}
		if bad && (sn.Status != "bad" || !strings.HasPrefix(sn.Detail, "http: https://10.0.0.2/health answered 503") || sn.Probes[0].State != "wrong answer") {
			t.Fatalf("wrong answer: %s %q %+v", sn.Status, sn.Detail, sn.Probes)
		}
	}
}
