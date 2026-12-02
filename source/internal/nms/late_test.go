package nms

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"indir/device"
)

// A poll that starts well after it was due (no free slot) says how late it was; one on time says nothing.
func TestLatePollSaysSo(t *testing.T) {
	clk := &clock{t: time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)}
	d := device.Device{Name: "rtr", Platform: "eos", Address: "10.0.0.9"}
	var members []Member
	n := &fakeNet{now: clk.now, gi2Up: map[string]bool{}, probeBad: map[string]bool{}, dead: map[string]bool{}, fanState: map[string]string{}, serial: map[string]string{}, opens: map[string]int{}}
	s := testService(t, "n1", n, clk, []device.Device{d}, &members)
	s.open = func(device.Device, device.Credential) (device.Driver, error) {
		return routeDrv{&atomic.Int32{}, &atomic.Int32{}}, nil
	}
	ctx := context.Background()
	s.pollOne(ctx, d, device.Credential{}, time.Minute, time.Hour)
	if sn := s.Store.LoadSnapshot("rtr"); sn == nil || sn.LateS != 0 {
		t.Fatalf("first poll: %+v", sn)
	}
	clk.t = clk.t.Add(time.Minute + 3*time.Second) // 3 s after due: on time
	s.pollOne(ctx, d, device.Credential{}, time.Minute, time.Hour)
	if sn := s.Store.LoadSnapshot("rtr"); sn.LateS != 0 {
		t.Fatalf("3 s after due counted late: %d", sn.LateS)
	}
	// the polls keep their rhythm: the second was due at 2:00 whatever the 3 s it started late, so at 5:03 it is 3 min 3 s late
	clk.t = clk.t.Add(4 * time.Minute)
	s.pollOne(ctx, d, device.Credential{}, time.Minute, time.Hour)
	if sn := s.Store.LoadSnapshot("rtr"); sn.LateS != 183 {
		t.Fatalf("late_s %d, want 183", sn.LateS)
	}
}

// With every slot taken a round does not wait for one: it returns, and the devices it could not start are not left busy.
func TestRoundDoesNotWaitForASlot(t *testing.T) {
	clk := &clock{t: time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)}
	n := &fakeNet{now: clk.now, gi2Up: map[string]bool{}, probeBad: map[string]bool{}, dead: map[string]bool{}, fanState: map[string]string{}, serial: map[string]string{}, opens: map[string]int{}}
	ms := []Member{{NodeID: "a", Up: true, Offnet: map[int]bool{}}}
	s := testService(t, "a", n, clk, []device.Device{{Name: "d1", Platform: "eos", Address: "10.0.0.9"}}, &ms)
	for i := 0; i < cap(s.sem); i++ {
		s.sem <- struct{}{}
	}
	done := make(chan struct{})
	go func() { s.Round(context.Background()); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the round waits for a poll slot")
	}
	s.mu.Lock()
	busy := s.devs["d1"] != nil && s.devs["d1"].busy
	s.mu.Unlock()
	if busy {
		t.Fatal("a device that got no slot is left busy")
	}
}
