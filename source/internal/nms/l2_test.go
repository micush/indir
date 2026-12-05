package nms

import (
	"context"
	"errors"
	"testing"
	"time"

	"indir/device"
)

// l2Drv is the test driver with the MAC, ARP and VLAN tables (what the table says, or the error to answer with).
type l2Drv struct {
	*fakeDrv
	t   *device.L2
	err *error
}

func (d *l2Drv) L2(context.Context) (device.L2, error) {
	if *d.err != nil {
		return device.L2{}, *d.err
	}
	return *d.t, nil
}

func TestPollKeepsL2(t *testing.T) {
	clk := &clock{t: time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)}
	n := &fakeNet{now: clk.now, gi2Up: map[string]bool{}, probeBad: map[string]bool{}, dead: map[string]bool{}, fanState: map[string]string{}, serial: map[string]string{}, opens: map[string]int{}}
	ds := devs(1)
	ds[0].Credential = "x"
	n.gi2Up[ds[0].Name], n.fanState[ds[0].Name], n.serial[ds[0].Name] = true, "ok", "PSU-A"
	ms := []Member{{NodeID: "a", Up: true, Offnet: map[int]bool{}}}
	A := testService(t, "a", n, clk, ds, &ms)
	tbl := &device.L2{
		MACs:  []device.MACEntry{{MAC: "aa:bb:cc:00:00:01", VLAN: 10, Port: "Gi1/0/1", Status: "learned"}},
		ARP:   []device.ARPEntry{{IP: "10.1.10.50", MAC: "aa:bb:cc:00:00:01", Interface: "Vl10", Type: "dynamic"}},
		VLANs: []device.VLAN{{ID: 10, Name: "users"}},
	}
	var l2err error
	A.open = func(d device.Device, c device.Credential) (device.Driver, error) {
		drv, err := n.open(d, c)
		if err != nil {
			return nil, err
		}
		return &l2Drv{fakeDrv: drv.(*fakeDrv), t: tbl, err: &l2err}, nil
	}
	A.roundAndWait(t)
	sn := A.Store.LoadSnapshot(ds[0].Name)
	if sn == nil || sn.L2 == nil || len(sn.L2.MACs) != 1 || sn.L2.MACCount != 1 || sn.L2.ARPCount != 1 || sn.L2At == 0 || sn.L2Err != "" {
		t.Fatalf("first poll: %+v", sn)
	}
	if lt := light(sn); lt.L2 != nil {
		t.Error("the lists carry no tables")
	}

	// a failed read: the device stays ok (it answers), the tables of the last good read stay, the reason is kept
	clk.add(6 * time.Minute)
	l2err = errors.New("l2: timeout")
	A.roundAndWait(t)
	sn = A.Store.LoadSnapshot(ds[0].Name)
	if sn.Status != "ok" || sn.L2 == nil || sn.L2Err != "timeout" {
		t.Errorf("failed read: status %s, l2 %v, err %q", sn.Status, sn.L2 != nil, sn.L2Err)
	}
	// and the next good read clears it
	clk.add(6 * time.Minute)
	l2err = nil
	A.roundAndWait(t)
	if sn = A.Store.LoadSnapshot(ds[0].Name); sn.L2Err != "" {
		t.Errorf("a good read clears the reason: %q", sn.L2Err)
	}
	// a driver that says it has no such tables is not asked again
	clk.add(6 * time.Minute)
	l2err = device.ErrUnsupported
	A.roundAndWait(t)
	if sn = A.Store.LoadSnapshot(ds[0].Name); !sn.Unsupported["l2"] || sn.Status != "ok" {
		t.Errorf("unsupported: %+v", sn.Unsupported)
	}
}

func TestKeepL2Trims(t *testing.T) {
	var big device.L2
	for i := 0; i < maxL2Kept+10; i++ {
		big.MACs = append(big.MACs, device.MACEntry{MAC: "aa:bb:cc:00:00:01"})
	}
	for i := 0; i < maxL2Kept+10; i++ {
		big.ARP = append(big.ARP, device.ARPEntry{IP: "10.0.0.1", MAC: "aa:bb:cc:00:00:01"})
	}
	k := keepL2(big)
	if len(k.MACs) != maxL2Kept || k.MACCount != maxL2Kept+10 || len(k.ARP) != maxL2Kept || k.ARPCount != maxL2Kept+10 {
		t.Errorf("kept %d MACs of %d, %d ARP of %d", len(k.MACs), k.MACCount, len(k.ARP), k.ARPCount)
	}
}

func TestSearchL2(t *testing.T) {
	sn := &Snapshot{Device: "sw1", At: 100, L2: &device.L2{
		MACs:  []device.MACEntry{{MAC: "aa:bb:cc:00:00:01", VLAN: 10, Port: "Gi1/0/1", Status: "learned"}, {MAC: "11:22:33:44:55:66", VLAN: 20, Port: "Gi1/0/2", Status: "learned"}},
		ARP:   []device.ARPEntry{{IP: "10.1.10.50", MAC: "aa:bb:cc:00:00:01", Interface: "Vl10", Type: "dynamic"}},
		VLANs: []device.VLAN{{ID: 10, Name: "users"}},
	}}
	find := func(q string) []Hit { hs := SearchSnapshot(sn, ParseQuery(q)); SortHits(hs); return hs }
	for _, q := range []string{"aa:bb:cc:00:00:01", "aabb.cc00.0001", "AA-BB-CC-00-00-01", "aabbcc000001", "bb:cc:00"} {
		if got := titles(find(q), "mac"); len(got) != 1 || got[0] != "aa:bb:cc:00:00:01" {
			t.Errorf("%s: %v", q, got)
		}
	}
	hs := find("aa:bb:cc:00:00:01")
	if got := titles(hs, "arp"); len(got) != 1 || got[0] != "10.1.10.50" {
		t.Errorf("the IP behind a MAC address: %v", got)
	}
	if got := titles(find("10.1.10.50"), "arp"); len(got) != 1 {
		t.Errorf("a MAC address behind an IP address: %v", got)
	}
	if got := titles(find("users"), "vlan"); len(got) != 1 || got[0] != "VLAN 10" {
		t.Errorf("a VLAN by its name: %v", got)
	}
	for _, h := range find("gi1/0/2") {
		if h.Kind == "mac" && h.Tab != "Layer 2" {
			t.Errorf("tab: %+v", h)
		}
	}
}
