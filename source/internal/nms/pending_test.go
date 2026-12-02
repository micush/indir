package nms

import (
	"context"
	"testing"
	"time"

	"indir/device"
)

// A device added since the last assignment has no poller yet: it is "not polled yet" (gray), not "no poller" (red).  Once
// an assignment has looked at it and no node of its site can poll it, it is "no poller".
func TestNewDeviceIsPendingNotOrphan(t *testing.T) {
	clk := &clock{t: time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)}
	n := &fakeNet{now: clk.now, gi2Up: map[string]bool{}, probeBad: map[string]bool{}, dead: map[string]bool{}, fanState: map[string]string{}, serial: map[string]string{}, opens: map[string]int{}}
	ms := []Member{{NodeID: "a", Up: true, Offnet: map[int]bool{1: true}}}
	s := testService(t, "a", n, clk, []device.Device{{Name: "new1", Platform: "eos", Address: "10.0.0.9"}}, &ms)
	ctx := context.Background()
	if r := s.Devices(ctx).Devices[0]; r.Poller != "" || !r.Pending {
		t.Fatalf("before any assignment: poller %q pending %v", r.Poller, r.Pending)
	}
	if st := s.Dashboard(ctx).States; st["orphan"] != 0 || st["none"] != 1 {
		t.Fatalf("before any assignment the dashboard counts %v", st)
	}
	s.roundAndWait(t)
	if r := s.Devices(ctx).Devices[0]; r.Poller != "" || r.Pending {
		t.Fatalf("after an assignment with no node on its site: poller %q pending %v", r.Poller, r.Pending)
	}
	if st := s.Dashboard(ctx).States; st["orphan"] != 1 {
		t.Fatalf("after an assignment the dashboard counts %v", st)
	}
}
