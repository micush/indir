package nms

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"indir/device"
)

// clockDrv is a ping that takes as long (on the test's clock) as the test says.
type clockDrv struct {
	pingDrv
	took func()
}

func (d clockDrv) Reach(context.Context) (time.Duration, error) {
	d.took()
	return time.Millisecond, nil
}

func overrunService(t *testing.T, ds []device.Device, opened func(string)) (*Service, *clock) {
	clk := &clock{t: time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)}
	members := []Member{{NodeID: "n1", Up: true, Offnet: map[int]bool{}}}
	n := &fakeNet{now: clk.now, gi2Up: map[string]bool{}, probeBad: map[string]bool{}, dead: map[string]bool{}, fanState: map[string]string{}, serial: map[string]string{}, opens: map[string]int{}}
	s := testService(t, "n1", n, clk, ds, &members)
	s.open = func(d device.Device, _ device.Credential) (device.Driver, error) {
		opened(d.Name)
		return clockDrv{pingDrv{&atomic.Bool{}}, func() {}}, nil
	}
	return s, clk
}

// A late poll says which it was: its own poll before it ran past the interval, or it waited for a slot.
func TestLateSaysWhy(t *testing.T) {
	d := device.Device{Name: "a", Platform: "ping", Address: "10.0.0.1"}
	s, clk := overrunService(t, []device.Device{d}, func(string) {})
	var takes time.Duration
	s.open = func(device.Device, device.Credential) (device.Driver, error) {
		return clockDrv{pingDrv{&atomic.Bool{}}, func() { clk.add(takes) }}, nil
	}
	poll := func(wait, took time.Duration) *Snapshot {
		clk.add(wait)
		takes = took
		s.pollOne(context.Background(), d, device.Credential{}, time.Minute, time.Hour)
		return s.Store.Snapshots()[0]
	}
	poll(0, 0)                                                       // due again at 60 s
	poll(time.Minute, 100*time.Second)                               // on time, ran until 160 s; due again at 120 s
	if sn := poll(2*time.Second, 0); sn.LateS != 42 || !sn.LateOwn { // starts at 162 s; due again at 222 s
		t.Fatalf("after an overrun: late %d, own %v", sn.LateS, sn.LateOwn)
	}
	if sn := poll(90*time.Second, 0); sn.LateS != 30 || sn.LateOwn { // free since 162 s, starts at 252 s
		t.Fatalf("after waiting: late %d, own %v", sn.LateS, sn.LateOwn)
	}
	if sn := poll(time.Minute, 0); sn.LateS != 0 || sn.LateOwn {
		t.Fatalf("on time: late %d, own %v", sn.LateS, sn.LateOwn)
	}
}

// With fewer slots than due devices, the longest overdue goes first, whatever its name.
func TestMostOverduePolledFirst(t *testing.T) {
	ds := []device.Device{{Name: "a", Platform: "ping", Address: "10.0.0.1"}, {Name: "z", Platform: "ping", Address: "10.0.0.2"}}
	var mu sync.Mutex
	var got []string
	s, clk := overrunService(t, ds, func(n string) { mu.Lock(); got = append(got, n); mu.Unlock() })
	s.sem = make(chan struct{}, 1)
	s.devs["a"] = &devState{nextFast: clk.now().Add(-time.Second)}
	s.devs["z"] = &devState{nextFast: clk.now().Add(-time.Minute)}
	s.Round(context.Background())
	s.wg.Wait()
	if len(got) == 0 || got[0] != "z" {
		t.Fatalf("polled %v, want z first", got)
	}
}
