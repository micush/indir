package nms

import (
	"context"
	"testing"
	"time"

	"indir/device"
)

type liveDrv struct {
	collectorDrv
	reads int
}

func (l *liveDrv) Inventory(context.Context) ([]device.Component, error) {
	l.reads++
	return []device.Component{{Index: "qemu/100", Class: "VM", Status: []string{"", "running", "stopped"}[min(l.reads, 2)]}}, nil
}
func (l *liveDrv) LiveInventory() {}

// Which VMs run is read on every poll, not only with the facts.
func TestLiveInventoryReadEveryPoll(t *testing.T) {
	clk := &clock{t: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)}
	n := &fakeNet{now: clk.now, opens: map[string]int{}}
	ds := []device.Device{{Name: "pve", Platform: "proxmox", Address: "pve", Credential: "x"}}
	ms := []Member{{NodeID: "a", Up: true, Offnet: map[int]bool{}}}
	s := testService(t, "a", n, clk, ds, &ms)
	ld := &liveDrv{collectorDrv: collectorDrv{asked: map[string]int{}}}
	s.open = func(device.Device, device.Credential) (device.Driver, error) { return ld, nil }
	s.roundAndWait(t)
	clk.add(2 * time.Minute)
	s.roundAndWait(t)
	sn := s.Store.LoadSnapshot("pve")
	if ld.reads != 2 || sn == nil || len(sn.Inventory) != 1 || sn.Inventory[0].Status != "stopped" || sn.InventoryAt != clk.now().Unix() {
		t.Fatalf("reads %d snapshot %+v", ld.reads, sn)
	}
}
