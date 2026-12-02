package nms

import (
	"context"
	"testing"
	"time"

	"indir/device"
)

// collectorDrv is a flowdir or logdir device as the poller sees it: facts and resources, no interfaces and no neighbors.
type collectorDrv struct{ asked map[string]int }

func (c *collectorDrv) Facts(context.Context) (device.Facts, error) {
	return device.Facts{Hostname: "flowdir", Vendor: "FlowDirector", OSVersion: "v76"}, nil
}
func (c *collectorDrv) Interfaces(context.Context) ([]device.Interface, error) {
	c.asked["interfaces"]++
	return nil, device.ErrUnsupported
}
func (c *collectorDrv) Neighbors(context.Context) ([]device.Neighbor, error) {
	c.asked["neighbors"]++
	return nil, device.ErrUnsupported
}
func (c *collectorDrv) Config(context.Context) (string, error)       { return "", device.ErrUnsupported }
func (c *collectorDrv) Show(context.Context, string) (string, error) { return "", nil }
func (c *collectorDrv) Close(context.Context)                        {}
func (c *collectorDrv) Resources(context.Context) (device.Resources, error) {
	return device.Resources{CPU: &device.CPU{Now: 5}}, nil
}

// A collector was amber ("1 of 3 reads failed: interfaces: not supported on this platform"): a read the platform does not
// have is not a failed read, and it is not asked again.
func TestCollectorWithoutInterfacesIsGreen(t *testing.T) {
	clk := &clock{t: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)}
	n := &fakeNet{now: clk.now, opens: map[string]int{}}
	ds := []device.Device{{Name: "flowdir", Platform: "flowdir", Address: "flowdir.cush.local", Credential: "x"}}
	ms := []Member{{NodeID: "a", Up: true, Offnet: map[int]bool{}}}
	s := testService(t, "a", n, clk, ds, &ms)
	cd := &collectorDrv{asked: map[string]int{}}
	s.open = func(device.Device, device.Credential) (device.Driver, error) { return cd, nil }
	s.roundAndWait(t)
	sn := s.Store.LoadSnapshot("flowdir")
	if sn == nil || sn.Status != "ok" || sn.Facts == nil || sn.Resources == nil {
		t.Fatalf("snapshot %+v", sn)
	}
	if !sn.Unsupported["interfaces"] {
		t.Errorf("interfaces not marked unsupported: %v", sn.Unsupported)
	}
	clk.add(2 * time.Minute)
	s.roundAndWait(t)
	if sn = s.Store.LoadSnapshot("flowdir"); sn.Status != "ok" {
		t.Errorf("second round: %s %q", sn.Status, sn.Detail)
	}
	if cd.asked["interfaces"] != 1 {
		t.Errorf("interfaces asked %d times, want once", cd.asked["interfaces"])
	}
}
