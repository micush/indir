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
