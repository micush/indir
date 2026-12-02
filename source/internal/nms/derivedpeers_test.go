package nms

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"indir/device"
)

// routeDrv reads its routing protocols, whose answer holds its neighbors, and counts the reads.
type routeDrv struct{ routing, peers *atomic.Int32 }

func (routeDrv) Facts(context.Context) (device.Facts, error) {
	return device.Facts{Hostname: "rtr"}, nil
}
func (routeDrv) Interfaces(context.Context) ([]device.Interface, error) {
	return nil, device.ErrUnsupported
}
func (routeDrv) Neighbors(context.Context) ([]device.Neighbor, error) {
	return nil, device.ErrUnsupported
}
func (routeDrv) Config(context.Context) (string, error)       { return "", device.ErrUnsupported }
func (routeDrv) Show(context.Context, string) (string, error) { return "", device.ErrUnsupported }
func (routeDrv) Close(context.Context)                        {}

func (r routeDrv) Routes(context.Context) ([]device.Route, error) { return nil, nil }
func (r routeDrv) Routing(context.Context) (device.Routing, error) {
	r.routing.Add(1)
	return device.Routing{Protocols: map[string]any{"bgp": []any{map[string]any{"ip": "10.0.0.1", "state": "Established"}}}}, nil
}
func (r routeDrv) RoutingPeers(context.Context) (device.PeerReport, error) {
	r.peers.Add(1)
	return device.PeerReport{}, nil
}
func (r routeDrv) PeersFrom(rt device.Routing) device.PeerReport {
	return device.PeerReport{Peers: []device.Peer{{Protocol: "bgp", Address: "10.0.0.1", State: "established", Up: true}}}
}

// A driver whose routing answer holds its neighbors is asked once per poll: the neighbors come from that answer.
func TestPeersComeFromTheRoutingRead(t *testing.T) {
	clk := &clock{t: time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)}
	d := device.Device{Name: "rtr", Platform: "eos", Address: "10.0.0.9"}
	var members []Member
	n := &fakeNet{now: clk.now, gi2Up: map[string]bool{}, probeBad: map[string]bool{}, dead: map[string]bool{}, fanState: map[string]string{}, serial: map[string]string{}, opens: map[string]int{}}
	s := testService(t, "n1", n, clk, []device.Device{d}, &members)
	drv := routeDrv{&atomic.Int32{}, &atomic.Int32{}}
	s.open = func(device.Device, device.Credential) (device.Driver, error) { return drv, nil }
	s.pollOne(context.Background(), d, device.Credential{}, time.Minute, time.Hour)
	if drv.routing.Load() != 1 || drv.peers.Load() != 0 {
		t.Fatalf("routing read %d times, peers %d times", drv.routing.Load(), drv.peers.Load())
	}
	for _, sn := range s.Store.Snapshots() {
		if sn.Device == "rtr" {
			if sn.Peers == nil || len(sn.Peers.Peers) != 1 || !sn.Peers.Peers[0].Up {
				t.Fatalf("peers %+v", sn.Peers)
			}
			return
		}
	}
	t.Fatal("no snapshot")
}

// slowDrv answers its interfaces only when the poll's context ends.
type slowDrv struct{ routeDrv }

func (slowDrv) Ports(ctx context.Context) ([]device.Port, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

// A poll cut off because the poller stops (a restart, an update) is not kept: no snapshot, no "Partly answering" event.
// One cut off by its own time limit is kept, and says the limit ran out.
func TestStoppedPollIsNotKept(t *testing.T) {
	clk := &clock{t: time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)}
	d := device.Device{Name: "rtr", Platform: "eos", Address: "10.0.0.9"}
	var members []Member
	n := &fakeNet{now: clk.now, gi2Up: map[string]bool{}, probeBad: map[string]bool{}, dead: map[string]bool{}, fanState: map[string]string{}, serial: map[string]string{}, opens: map[string]int{}}
	s := testService(t, "n1", n, clk, []device.Device{d}, &members)
	s.open = func(device.Device, device.Credential) (device.Driver, error) {
		return slowDrv{routeDrv{&atomic.Int32{}, &atomic.Int32{}}}, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(100 * time.Millisecond); cancel() }()
	s.pollOne(ctx, d, device.Credential{}, time.Minute, time.Hour)
	for _, sn := range s.Store.Snapshots() {
		if sn.Device == "rtr" {
			t.Fatalf("a poll stopped by the poller was kept: %s %q", sn.Status, sn.Detail)
		}
	}
	if evs := s.Store.Events("rtr", 0, clk.now().Unix()+1, 50); len(evs) != 0 {
		t.Fatalf("events from a stopped poll: %+v", evs)
	}
	s.mu.Lock()
	busy := s.devs["rtr"] != nil && s.devs["rtr"].busy
	s.mu.Unlock()
	if busy {
		t.Fatal("the device stays busy after a stopped poll")
	}
}

// A read that runs out of the poll's time says so, with the limit, rather than "context deadline exceeded".
func TestTimedOutReadSaysTheLimit(t *testing.T) {
	clk := &clock{t: time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)}
	d := device.Device{Name: "rtr", Platform: "eos", Address: "10.0.0.9"}
	var members []Member
	n := &fakeNet{now: clk.now, gi2Up: map[string]bool{}, probeBad: map[string]bool{}, dead: map[string]bool{}, fanState: map[string]string{}, serial: map[string]string{}, opens: map[string]int{}}
	s := testService(t, "n1", n, clk, []device.Device{d}, &members)
	s.open = func(device.Device, device.Credential) (device.Driver, error) {
		return slowDrv{routeDrv{&atomic.Int32{}, &atomic.Int32{}}}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	nu := &Snapshot{Device: "rtr", At: clk.now().Unix()}
	s.read(ctx, d, device.Credential{}, nu, false, false)
	if e := nu.Errors["ports"]; !strings.Contains(e, "no answer within the poll's time limit (2 s)") {
		t.Fatalf("ports error %q", e)
	}
}
